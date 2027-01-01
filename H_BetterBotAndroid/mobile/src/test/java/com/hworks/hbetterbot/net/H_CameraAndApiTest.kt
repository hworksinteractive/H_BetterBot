package com.hworks.hbetterbot.net

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.runBlocking
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okio.Buffer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger

class H_CameraAndApiTest {
    private lateinit var server: MockWebServer
    private lateinit var scope: CoroutineScope

    @Before fun setUp() {
        server = MockWebServer()
        server.start()
        scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    }

    @After fun tearDown() {
        scope.cancel()
        // The stalled-stream test leaves a deliberately never-finishing response behind; the server
        // may give up waiting for it, which is fine here.
        runCatching { server.shutdown() }
    }

    private fun now() = System.nanoTime() / 1_000_000
    private fun waitFor(timeoutMs: Long = 4000, what: String, check: () -> Boolean) {
        val end = now() + timeoutMs
        while (now() < end) { if (check()) return; Thread.sleep(10) }
        throw AssertionError("timed out waiting for: $what")
    }

    private fun stream(frames: Int, boundary: String = "xyz"): MockResponse {
        val body = Buffer()
        repeat(frames) { i ->
            if (i > 0) body.writeUtf8("\r\n")
            val jpeg = byteArrayOf(0xFF.toByte(), 0xD8.toByte(), i.toByte(), 0xFF.toByte(), 0xD9.toByte())
            body.writeUtf8("--$boundary\r\nContent-Length: ${jpeg.size}\r\nContent-Type: image/jpeg\r\n\r\n").write(jpeg)
        }
        body.writeUtf8("\r\n--$boundary--\r\n")
        return MockResponse()
            .setHeader("Content-Type", "multipart/x-mixed-replace; boundary=$boundary")
            .setHeader("X-Camera-Session", "7")
            .setBody(body)
            .throttleBody(5, 40, TimeUnit.MILLISECONDS) // a trickle, like 8 fps
    }

    @Test fun cameraShowsFramesAndReconnectsAfterTheStreamEnds() {
        server.enqueue(stream(6))
        server.enqueue(stream(3))
        val api = H_RobotApi().apply { restore(server.url("/"), "t") }
        val cam = H_CameraStream(api, scope, decode = { it }, retryMs = 50)
        cam.start()
        waitFor(what = "live") { cam.stats.value.status == H_CameraStatus.Live }
        waitFor(what = "second session") { cam.stats.value.history.isNotEmpty() && server.requestCount >= 2 }
        val first = cam.stats.value.history.last()
        assertEquals("7", first.id)
        assertEquals(6, first.frames)
        assertTrue(cam.stats.value.reconnects >= 1)
        cam.stop("test over")
        assertEquals(H_CameraStatus.Off, cam.stats.value.status)
        assertEquals("Bearer t", server.takeRequest().getHeader("Authorization"))
    }

    @Test fun cameraStalledStreamIsCutByTheWatchdog() {
        // Headers then nothing: no first frame within 5 s must end the session, not hang it.
        server.enqueue(
            MockResponse().setHeader("Content-Type", "multipart/x-mixed-replace; boundary=b")
                .setBody(Buffer().writeUtf8("--b\r\n")).throttleBody(1, 60, TimeUnit.SECONDS)
        )
        server.enqueue(stream(2))
        val api = H_RobotApi().apply { restore(server.url("/"), "t") }
        val cam = H_CameraStream(api, scope, decode = { it }, retryMs = 50)
        cam.start()
        waitFor(9000, "watchdog ends the stalled session") { cam.stats.value.history.isNotEmpty() }
        val reason = cam.stats.value.history.last().reason
        assertTrue(reason, reason.contains("frame") || reason.contains("time"))
        cam.stop()
    }

    @Test fun cameraBusyIsReportedAfterRetries() {
        repeat(5) { server.enqueue(MockResponse().setResponseCode(409).setBody("camera preview already in use")) }
        val api = H_RobotApi().apply { restore(server.url("/"), "t") }
        val cam = H_CameraStream(api, scope, decode = { it }, retryMs = 20)
        cam.start()
        waitFor(what = "busy") { cam.stats.value.status == H_CameraStatus.Busy }
        assertEquals(5, server.requestCount)
    }

    @Test fun cameraReloginsOnceAfter401() {
        val logins = AtomicInteger()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse = when (request.path) {
                "/api/session/start" -> { logins.incrementAndGet(); MockResponse().setBody("{\"token\":\"fresh\"}") }
                "/api/camera/live" ->
                    if (request.getHeader("Authorization") == "Bearer fresh") stream(2)
                    else MockResponse().setResponseCode(401).setBody("{\"error\":\"invalid or expired token\"}")
                else -> MockResponse().setResponseCode(404)
            }
        }
        val api = H_RobotApi(savedPassword = { "pw" }).apply { restore(server.url("/"), "stale") }
        val cam = H_CameraStream(api, scope, decode = { it }, retryMs = 20)
        cam.start()
        waitFor(what = "frames after re-login") { (cam.stats.value.history.firstOrNull()?.frames ?: 0) > 0 || cam.stats.value.sessionFrames > 0 }
        assertEquals(1, logins.get())
        assertEquals("fresh", api.token)
        cam.stop()
    }

    @Test fun restRetriesOnceWithANewTokenAndReadsErrors() = runBlocking {
        val calls = AtomicInteger()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse = when (request.path) {
                "/api/session/start" -> MockResponse().setBody("{\"token\":\"new\"}")
                "/api/status" -> {
                    calls.incrementAndGet()
                    if (request.getHeader("Authorization") == "Bearer new")
                        MockResponse().setBody("""{"robotName":"S20","state":"docked","battery":87,"charging":true,"docked":true,"extra":1}""")
                    else MockResponse().setResponseCode(401).setBody("""{"error":"invalid or expired token"}""")
                }
                "/api/map/rooms/name" -> MockResponse().setResponseCode(400).setBody("""{"title":"Bad Request","status":400,"detail":"room name too long"}""")
                "/api/rooms" -> MockResponse().setBody("null")
                else -> MockResponse().setResponseCode(404)
            }
        }
        var saved: String? = null
        val api = H_RobotApi(savedPassword = { "pw" }).apply {
            restore(server.url("/"), "old")
            onSessionChanged = { _, t -> saved = t }
        }
        val state = api.state()
        assertEquals("docked", state.state)
        assertEquals(87, state.battery)
        assertEquals("new", saved)
        assertEquals(2, calls.get())
        assertEquals(emptyList<H_Room>(), api.rooms())
        val failure = runCatching { api.command("map/rooms/name") }.exceptionOrNull()
        assertTrue(failure is H_ApiException)
        assertEquals("the robot's words, as a sentence", "Room name too long", failure!!.message)
    }

    // A password changed on the robot: three requests in flight must cost one wrong try, not three (the robot allows five).
    @Test fun aRefusedPasswordIsTriedOnce() = runBlocking {
        val logins = AtomicInteger()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                if (request.path == "/api/session/start") {
                    logins.incrementAndGet()
                    return MockResponse().setResponseCode(401).setBody("{\"error\":\"wrong password\"}")
                }
                return MockResponse().setResponseCode(401).setBody("{\"error\":\"invalid or expired token\"}")
            }
        }
        val api = H_RobotApi(savedPassword = { "old password" }).apply { restore(server.url("/"), "stale") }
        val answers = (1..3).map { async(Dispatchers.IO) { runCatching { api.state() } } }.awaitAll()
        assertTrue(answers.all { it.exceptionOrNull() is H_AuthException })
        assertEquals(1, logins.get())
    }

    // Sign out while the silent sign-in is on its way: its answer must not bring the session back.
    @Test fun signingOutWinsOverASignInThatIsUnderWay() = runBlocking {
        val asked = java.util.concurrent.CountDownLatch(1)
        val answer = java.util.concurrent.CountDownLatch(1)
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                if (request.path != "/api/session/start") return MockResponse().setResponseCode(401).setBody("{}")
                asked.countDown()
                answer.await(5, java.util.concurrent.TimeUnit.SECONDS)
                return MockResponse().setBody("{\"token\":\"new\"}")
            }
        }
        var saved: String? = "stale"
        val api = H_RobotApi(savedPassword = { "pw" }).apply {
            restore(server.url("/"), "stale")
            onSessionChanged = { _, t -> saved = t }
        }
        val request = async(Dispatchers.IO) { runCatching { api.state() } }
        assertTrue(asked.await(5, java.util.concurrent.TimeUnit.SECONDS))
        api.signOut()
        answer.countDown()
        assertTrue(request.await().exceptionOrNull() is H_AuthException)
        assertEquals(null, api.token)
        assertEquals(null, saved)
    }

    @Test fun bodiesAreNeverReadOnTheCallingThread() {
        // Android forbids network reads on the UI thread; the JVM doesn't, so check which thread reads the body.
        val big = "{\"uuid\":\"m\",\"imagePng\":\"data:image/png;base64," + "A".repeat(400_000) + "\"}"
        server.enqueue(MockResponse().setBody(big))
        server.enqueue(MockResponse().setBody("{\"state\":\"idle\"}"))
        val readers = java.util.concurrent.CopyOnWriteArrayList<String>()
        val client = H_RobotApi.defaultClient().newBuilder().eventListener(object : okhttp3.EventListener() {
            override fun responseBodyStart(call: okhttp3.Call) { readers += Thread.currentThread().name }
        }).build()
        val api = H_RobotApi(transport = client).apply { restore(server.url("/"), "t") }
        val ui = java.util.concurrent.Executors.newSingleThreadExecutor { Thread(it, "fake-ui-thread") }
        try {
            runBlocking(ui.asCoroutineDispatcher()) {
                assertEquals(400_000 + 22, api.map().imagePng.length)
                assertEquals("idle", api.state().state)
            }
        } finally { ui.shutdown() }
        assertEquals(2, readers.size)
        assertTrue("read on $readers", readers.none { it == "fake-ui-thread" })
    }

    @Test fun loginSendsPlainJsonLikeTheWebPage() = runBlocking {
        server.enqueue(MockResponse().setBody("{\"token\":\"abc\"}"))
        val api = H_RobotApi()
        api.login(server.url("/"), "pässword")
        val request = server.takeRequest()
        assertEquals("/api/session/start", request.path)
        assertEquals("application/json", request.getHeader("Content-Type"))
        assertEquals("{\"password\":\"pässword\"}", request.body.readUtf8())
        assertEquals("abc", api.token)
    }

    @Test fun sshSaysWhenItTurnsItselfOff() {
        val json = kotlinx.serialization.json.Json { ignoreUnknownKeys = true }
        fun read(body: String) = json.decodeFromString(H_SshStatus.serializer(), body)
        assertEquals(1798911240123, read("""{"enabled":true,"until":"2027-01-02T17:34:00.123Z","keys":[]}""").untilMs)
        assertEquals(null, read("""{"enabled":true,"keys":[]}""").untilMs) // a robot before 1.7.1
    }

    @Test fun aRobotSettingIsChangedByItsKey() = runBlocking {
        val drying = """{"key":"dry_duration","name":"Drying Duration","kind":"choice","on":true,"value":"4 h","number":4,"options":[{"label":"2 h","value":2},{"label":"4 h","value":4}],"locked":false}"""
        server.enqueue(MockResponse().setBody("[$drying]"))
        server.enqueue(MockResponse().setBody(drying.replace("4 h\",\"number\":4", "2 h\",\"number\":2")))
        val api = H_RobotApi().apply { restore(server.url("/"), "t") }
        val before = api.robotSettings().single()
        assertEquals(false, before.locked)
        assertEquals("2 h", before.at(2).value)
        val after = api.changeRobotSetting(before.key, 2)
        assertEquals(before.at(2), after)
        server.takeRequest()
        val change = server.takeRequest()
        assertEquals("PUT /api/robot/settings/dry_duration", "${change.method} ${change.path}")
        assertEquals("""{"value":2}""", change.body.readUtf8())
    }

    @Test fun anOlderRobotsSettingsAreLocked() = runBlocking {
        server.enqueue(MockResponse().setBody("""[{"key":"is_enable_key","name":"Child Lock","kind":"toggle","on":true,"value":"","number":1}]"""))
        val child = H_RobotApi().apply { restore(server.url("/"), "t") }.robotSettings().single()
        assertTrue(child.locked && child.on && child.options == null)
        assertEquals(false, child.at(0).on)
    }

    @Test fun wrongSavedPasswordSignsOut() = runBlocking {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse = when (request.path) {
                "/api/session/start" -> MockResponse().setResponseCode(401).setBody("""{"title":"incorrect password"}""")
                else -> MockResponse().setResponseCode(401).setBody("""{"error":"invalid or expired token"}""")
            }
        }
        var token: String? = "x"
        val api = H_RobotApi(savedPassword = { "nope" }).apply {
            restore(server.url("/"), "old")
            onSessionChanged = { _, t -> token = t }
        }
        val failure = runCatching { api.state() }.exceptionOrNull()
        assertTrue(failure is H_AuthException)
        assertEquals(null, token)
    }
}
