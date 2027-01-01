package com.hworks.hbetterbot.net

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test
import java.util.concurrent.CopyOnWriteArrayList

/**
 * A token or a password goes to the home address only when the robot there is the one this phone signed in to:
 * a stand-in robot whose id can change records every request, and none to a stranger may carry a secret.
 */
class H_RobotIdTest {
    private lateinit var server: MockWebServer
    private lateinit var scope: CoroutineScope
    private val ours = "0123456789abcdef0123456789abcdef"
    private val theirs = "fedcba9876543210fedcba9876543210"
    @Volatile private var robotId: String? = ours
    @Volatile private var tokenWorks = true
    @Volatile private var statusCode = 200
    private val seen = CopyOnWriteArrayList<RecordedRequest>()

    private fun status(): String {
        val id = robotId?.let { ",\"robotId\":\"$it\"" } ?: ""
        return "{\"needsPassword\":false,\"product\":\"H Better Bot\",\"version\":\"1.0.2\",\"ready\":true$id}"
    }

    @Before fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                seen += request
                val path = request.path.orEmpty()
                return when {
                    path.endsWith("/api/robot") -> MockResponse().setResponseCode(statusCode).setBody(status())
                    path.endsWith("/api/session/start") -> MockResponse().setBody("{\"token\":\"new-token\"}")
                    !tokenWorks -> MockResponse().setResponseCode(401).setBody("{\"error\":\"unauthorized\"}")
                    path.endsWith("/api/session") -> MockResponse().setBody("{}")
                    else -> MockResponse().setResponseCode(404).setBody("not here")
                }
            }
        }
        server.start()
        scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    }

    @After fun tearDown() {
        scope.cancel()
        runCatching { server.shutdown() }
    }

    private fun api(pinned: String? = ours, password: String? = "robot-pw") = H_RobotApi(savedPassword = { password }).apply {
        pinnedId = pinned
        restore(server.url("/"), "t")
    }

    private fun secrets() = seen.filter { it.getHeader("Authorization") != null || it.path.orEmpty().endsWith("/api/session/start") }
    private fun statusReads() = seen.count { it.path.orEmpty().endsWith("/api/robot") }

    private fun expectOtherRobot(block: suspend () -> Unit) = runBlocking {
        try {
            block()
            fail("the request went out")
        } catch (e: H_OtherRobotException) {
            assertEquals(OTHER_ROBOT, e.readable())
        }
    }

    @Test fun ourRobotGetsTheTokenAfterOneLook() = runBlocking {
        val api = api()
        api.session()
        api.session()
        assertEquals("one look at the robot for both requests", 1, statusReads())
        assertEquals(listOf("Bearer t", "Bearer t"), secrets().map { it.getHeader("Authorization") })
    }

    @Test fun aDifferentRobotGetsNeitherTokenNorPassword() {
        robotId = theirs
        val api = api()
        expectOtherRobot { api.session() }
        assertTrue("sent: ${secrets().map { it.path }}", secrets().isEmpty())
        assertEquals("the saved sign-in stays for home", "t", api.token)
    }

    @Test fun aRobotWithoutAnIdIsNotTakenForOurs() {
        robotId = null
        val api = api()
        expectOtherRobot { api.session() }
        assertTrue(secrets().isEmpty())
    }

    @Test fun aTypedPasswordIsNotSentToAStranger() {
        robotId = theirs
        val api = api()
        expectOtherRobot { api.login(server.url("/"), "typed-pw") }
        assertTrue(secrets().isEmpty())
    }

    // The robot changed between two polls (inside the few minutes one look counts): the old token may reach it once,
    // it refuses it, and the silent sign-in with the saved password looks again first and sends nothing.
    @Test fun afterA401TheSavedPasswordGoesOnlyToOurRobot() {
        val api = api()
        runBlocking { api.session() }
        robotId = theirs
        tokenWorks = false
        expectOtherRobot { api.session() }
        assertTrue("no login: ${seen.map { it.path }}", seen.none { it.path.orEmpty().endsWith("/api/session/start") })
        assertEquals("t", api.token)
    }

    @Test fun ourRobotAfterA401GetsTheSavedPassword() = runBlocking {
        tokenWorks = false
        val api = api()
        try { api.session() } catch (e: H_AuthException) { }
        assertTrue(seen.any { it.path.orEmpty().endsWith("/api/session/start") })
        // the login looked again, never on the cached answer
        assertEquals(2, statusReads())
    }

    @Test fun anotherNetworkLooksAgain() = runBlocking {
        var network = 1
        val api = api().apply { networkKey = { network } }
        api.session()
        api.session()
        assertEquals(1, statusReads())
        network = 2
        api.session()
        assertEquals(2, statusReads())
        robotId = theirs
        network = 3
        try {
            api.session()
            fail("sent to a stranger")
        } catch (e: H_OtherRobotException) { }
        assertEquals("only the first three carried the token", 3, secrets().size)
    }

    @Test fun backOnOurOwnWifiItWorksAgain() = runBlocking {
        var network = 1
        robotId = theirs
        val api = api().apply { networkKey = { network } }
        try { api.session(); fail() } catch (e: H_OtherRobotException) { }
        robotId = ours
        network = 2
        api.session()
        assertEquals(1, secrets().size)
    }

    @Test fun aBusyRobotIsNotCalledADifferentOne() = runBlocking {
        statusCode = 503
        val api = api()
        try {
            api.session()
            fail("sent without a look")
        } catch (e: H_ApiException) {
            assertEquals(503, e.status)
        }
        statusCode = 200
        api.session()
        assertEquals("the failed look was not kept", 2, statusReads())
        assertEquals(1, secrets().size)
    }

    @Test fun withoutAPinNothingChanges() = runBlocking {
        robotId = theirs
        val api = api(pinned = null)
        api.session()
        assertEquals(0, statusReads())
        assertEquals(1, secrets().size)
    }

    @Test fun theRelayIsNotChecked() = runBlocking {
        robotId = theirs
        val api = H_RobotApi().apply {
            pinnedId = ours
            relay = H_Relay(server.url("/robot/"), "k".repeat(64))
            restore(server.url("/robot/"), "t")
        }
        api.session()
        assertEquals(0, statusReads())
        assertEquals("k".repeat(64), seen.single().getHeader("X-Relay-Key"))
    }

    @Test fun reachableMeansOurRobot() = runBlocking {
        val base = server.url("/")
        val api = api()
        assertTrue(api.reachable(base, 1500))
        robotId = theirs
        assertFalse(api.reachable(base, 1500))
        robotId = null
        assertFalse(api.reachable(base, 1500))
        api.pinnedId = null
        assertTrue("without a pin any robot counts, as before", api.reachable(base, 1500))
        assertTrue(secrets().isEmpty())
    }

    @Test fun theCameraSendsNoTokenToAStranger() {
        robotId = theirs
        val api = api()
        val cam = H_CameraStream(api, scope, decode = { it }, retryMs = 50)
        cam.start()
        Thread.sleep(600)
        cam.stop("test over")
        // its retries reuse the one look (same network, a few minutes): no traffic to the stranger at all
        assertEquals(1, statusReads())
        assertTrue("sent: ${secrets().map { it.path }}", secrets().isEmpty())
        assertTrue(seen.none { it.path.orEmpty().contains("camera") })
    }

    @Test fun theDriveSendsNoTokenToAStranger() {
        robotId = theirs
        val api = api()
        val drive = H_DriveSession(api, scope)
        drive.arm(vacuumOff = true)
        Thread.sleep(600)
        drive.disarm("test over")
        assertTrue("sent: ${secrets().map { it.path }}", secrets().isEmpty())
        assertTrue(seen.none { it.path.orEmpty().contains("drive") })
    }
}
