package com.hworks.hbetterbot.net

import kotlinx.coroutines.runBlocking
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.SocketPolicy
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test

/** The away side of the app: addresses under a relay path, the relay key, what the relay's answers mean, stale video. */
class H_RemoteTest {
    private lateinit var server: MockWebServer
    private val key = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

    @Before fun setUp() { server = MockWebServer(); server.start() }
    @After fun tearDown() { runCatching { server.shutdown() } }

    @Test fun aConnectionTheRobotClosedIsNotTakenForNoAnswer() = runBlocking {
        // "The robot has no password yet", set it at the computer, Try again: by then the robot has closed the
        // kept-alive connection of the first check (here: right after its answer)
        val status = """{"needsPassword":false,"product":"h-better-bot","version":"1.0.0"}"""
        server.enqueue(MockResponse().setBody(status).setSocketPolicy(SocketPolicy.SHUTDOWN_OUTPUT_AT_END))
        server.enqueue(MockResponse().setBody(status))
        val api = H_RobotApi()
        val base = server.url("/")
        assertTrue(api.check(base, null, 2500) is H_RobotCheck.Answered)
        val again = api.check(base, null, 2500)
        assertTrue("the second check got $again", again is H_RobotCheck.Answered)
    }

    @Test fun addressesKeepTheRelayPath() {
        val remote = H_Endpoint.parse("https://relay.example.org/robot", keepPath = true).getOrThrow()
        assertEquals("https://relay.example.org/robot/", remote.toString())
        assertEquals("https://relay.example.org/robot/api/status", H_Endpoint.api(remote, "status").toString())
        assertEquals("https://relay.example.org/robot/api/drive", H_Endpoint.drive(remote).toString())
        // a test relay on the LAN keeps its path too (plain http is allowed there)
        assertEquals("http://10.0.2.2:18090/robot/api/status",
            H_Endpoint.api(H_Endpoint.parse("http://10.0.2.2:18090/robot", keepPath = true).getOrThrow(), "status").toString())
        // the robot at home is still at the root, also when a page address is pasted
        val home = H_Endpoint.parse("http://192.168.1.20:8080/remote").getOrThrow()
        assertEquals("http://192.168.1.20:8080/api/status", H_Endpoint.api(home, "status").toString())
    }

    @Test fun isUnderMatchesOnlyTheRelay() {
        val remote = "https://relay.example.org/robot/".toHttpUrl()
        assertTrue(H_Endpoint.isUnder("https://relay.example.org/robot/api/status".toHttpUrl(), remote))
        assertFalse(H_Endpoint.isUnder("https://relay.example.org/api/status".toHttpUrl(), remote))
        assertFalse(H_Endpoint.isUnder("https://relay.example.org/robotx/api".toHttpUrl(), remote))
        assertFalse(H_Endpoint.isUnder("http://relay.example.org/robot/api".toHttpUrl(), remote))
        assertFalse(H_Endpoint.isUnder("http://192.168.1.20:8080/api/status".toHttpUrl(), remote))
    }

    @Test fun theKeyGoesOnlyToTheRelay() = runBlocking {
        val relay = server.url("/robot/")
        val api = H_RobotApi()
        api.relay = H_Relay(relay, key)
        repeat(2) { server.enqueue(MockResponse().setBody("""{"needsPassword":false}""")) }
        api.authStatus(relay)
        assertEquals(key, server.takeRequest().getHeader("X-Relay-Key"))
        // the same server, but not under the relay path (stands in for the robot at home): no key
        api.authStatus(server.url("/"))
        assertNull(server.takeRequest().getHeader("X-Relay-Key"))
    }

    @Test fun theLongCallsCarryTheKeyToo() = runBlocking {
        // they use a client with longer limits of their own: without the key the relay refuses them, and the app would
        // forget the relay over it
        val relay = server.url("/robot/")
        val api = H_RobotApi()
        api.relay = H_Relay(relay, key)
        api.restore(relay, "t")
        val calls = listOf<Pair<String, suspend () -> Unit>>(
            "/robot/api/software/check" to { api.checkRobotUpdate(anywhere = true) },
            "/robot/api/water/extra-levels" to { api.installExtraWaterLevels() },
            "/robot/api/water/custom" to { api.setCustomWater(200, 800) },
        )
        for ((path, call) in calls) {
            server.enqueue(MockResponse().setBody("{}"))
            runCatching { call() }
            val sent = server.takeRequest()
            assertEquals(path, sent.path)
            assertEquals(path, key, sent.getHeader("X-Relay-Key"))
        }
    }

    @Test fun theKeyNeverShowsInALogLine() {
        assertFalse(H_Relay("https://relay.example.org/".toHttpUrl(), key).toString().contains(key))
    }

    // An empty 404 from the relay = the key was refused: said once, the robot's password never tried.
    @Test fun aRefusedKeyIsReportedAndNeverAnsweredWithThePassword() = runBlocking {
        val relay = server.url("/robot/")
        var robotLogins = 0
        var refused = 0
        val api = H_RobotApi(savedPassword = { robotLogins++; "robot-pw" })
        api.relay = H_Relay(relay, key)
        api.onRelayRefused = { refused++ }
        api.restore(relay, "robot-token")
        server.enqueue(MockResponse().setResponseCode(404))
        try {
            api.state()
            fail("no exception")
        } catch (e: H_RelayException) {
            assertEquals(RELAY_REFUSED, e.readable())
        }
        assertEquals(1, refused)
        assertEquals("no robot re-login", 0, robotLogins)
        assertEquals("robot token kept for home", "robot-token", api.token)
        assertEquals(1, server.requestCount)
    }

    // The robot's own 404 (an older robot build without a route) has a body: never mistaken for the relay.
    @Test fun theRobotsOwn404IsNotARefusedKey() = runBlocking {
        val relay = server.url("/robot/")
        val api = H_RobotApi()
        api.relay = H_Relay(relay, key)
        api.onRelayRefused = { fail("relay forgotten on a robot 404") }
        api.restore(relay, "robot-token")
        server.enqueue(MockResponse().setResponseCode(404).setBody("404 page not found"))
        try { api.waterLevels(); fail("no exception") } catch (e: H_ApiException) { assertEquals(404, e.status) }
    }

    // At home nothing is ever read as the relay's answer.
    @Test fun anEmpty404AtHomeIsTheRobots() = runBlocking {
        val api = H_RobotApi()
        api.relay = H_Relay("https://relay.example.org/robot/".toHttpUrl(), key)
        api.onRelayRefused = { fail("relay forgotten at home") }
        api.restore(server.url("/"), "robot-token")
        server.enqueue(MockResponse().setResponseCode(404))
        try { api.state(); fail("no exception") } catch (e: H_ApiException) { assertEquals(404, e.status) }
    }

    @Test fun a502FromTheRelayMeansTheRobotIsNotConnected() = runBlocking {
        val relay = server.url("/robot/")
        val api = H_RobotApi()
        api.relay = H_Relay(relay, key)
        api.restore(relay, "robot-token")
        server.enqueue(MockResponse().setResponseCode(502))
        try { api.state(); fail("no exception") } catch (e: H_ApiException) { assertEquals(RELAY_NO_ROBOT, e.readable()) }
    }

    // Some relays say it with a 503 and words; the robot's own 503 (camera not ready) is left as it is.
    @Test fun a503RobotOfflineFromTheRelayMeansTheSame() = runBlocking {
        val relay = server.url("/robot/")
        val api = H_RobotApi()
        api.relay = H_Relay(relay, key)
        api.restore(relay, "robot-token")
        server.enqueue(MockResponse().setResponseCode(503).setBody("""{"title":"robot offline","status":503}"""))
        try { api.state(); fail("no exception") } catch (e: H_ApiException) { assertEquals(RELAY_NO_ROBOT, e.readable()) }
        server.enqueue(MockResponse().setResponseCode(503).setBody("""{"title":"camera not ready"}"""))
        try { api.state(); fail("no exception") } catch (e: H_ApiException) { assertEquals("Camera not ready", e.readable()) }
    }

    // Too many wrong passwords: the robot's words, as a sentence; no retry.
    @Test fun aLockedLoginShowsTheWait() = runBlocking {
        server.enqueue(MockResponse().setResponseCode(429).addHeader("Retry-After", "60")
            .setBody("""{"title":"too many wrong passwords: try again in 1 min","status":429}"""))
        try {
            H_RobotApi().login(server.url("/"), "bad")
            fail("no exception")
        } catch (e: H_ApiException) {
            assertEquals(429, e.status)
            assertEquals("Too many wrong passwords: try again in 1 min", e.readable())
        }
        assertEquals(1, server.requestCount)
    }

    // Without a relay set up (an address typed by hand that sits behind some proxy) the robot's words are shown.
    @Test fun robotOfflineReadsWell() = runBlocking {
        val relay = server.url("/robot/")
        val api = H_RobotApi()
        api.restore(relay, "t")
        server.enqueue(MockResponse().setResponseCode(503).setBody(
            """{"title":"robot offline","status":503,"detail":"The robot is offline: check that it is on and on the home Wi-Fi.","error":"robot offline"}"""))
        try {
            api.state()
            fail("no exception")
        } catch (e: H_ApiException) {
            assertEquals("The robot is offline: check that it is on and on the home Wi-Fi.", e.readable())
        }
    }

    @Test fun latenessIgnoresClockSkewAndCountsInARow() {
        val l = H_Lateness()
        // the phone clock is 4 s off: a steady 4 s "lag" is the baseline, not lateness
        repeat(20) { assertFalse(l.late(4000L + (it % 3) * 50)) }
        assertFalse(l.late(5700)); assertFalse(l.late(5800)) // two late frames: not yet
        assertFalse(l.late(4100)) // back to normal resets the count
        assertFalse(l.late(5600)); assertFalse(l.late(5700))
        assertTrue(l.late(5800)) // three in a row
    }

    @Test fun readerReadsTheFrameTime() {
        val jpeg = byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 1, 2, 0xFF.toByte(), 0xD9.toByte())
        val stream = java.io.ByteArrayOutputStream()
        stream.write("--b\r\nContent-Type: image/jpeg\r\nContent-Length: 6\r\nX-Frame-Time: 1797540000123\r\n\r\n".toByteArray())
        stream.write(jpeg)
        stream.write("\r\n--b\r\nContent-Length: 6\r\n\r\n".toByteArray())
        stream.write(jpeg)
        val r = H_MjpegReader(stream.toByteArray().inputStream(), "b")
        r.nextFrame()
        assertEquals(1797540000123L, r.frameTime)
        r.nextFrame()
        assertNull("a part without it has none", r.frameTime)
    }
}
