package com.hworks.hbetterbot.net

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.util.concurrent.CopyOnWriteArrayList

/**
 * The drive session against a WebSocket server that behaves like the robot's (H_Remote.go): answers "armed" to the first
 * arm message and records every word with its arrival time.
 */
class H_DriveSessionTest {
    private lateinit var server: MockWebServer
    private lateinit var scope: CoroutineScope
    private lateinit var api: H_RobotApi
    private val got = CopyOnWriteArrayList<Pair<Long, String>>()
    @Volatile private var serverSocket: WebSocket? = null
    @Volatile private var closedByClient = false
    @Volatile private var authHeader: String? = null

    private fun now() = System.nanoTime() / 1_000_000

    private val robot = object : WebSocketListener() {
        override fun onOpen(webSocket: WebSocket, response: Response) { serverSocket = webSocket }
        override fun onMessage(webSocket: WebSocket, text: String) {
            got += now() to text
            if (text == "arm" || text == "arm-quiet") webSocket.send("armed")
        }
        override fun onClosing(webSocket: WebSocket, code: Int, reason: String) { closedByClient = true; webSocket.close(1000, null) }
    }

    @Before fun setUp() {
        server = MockWebServer()
        server.start()
        scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        api = H_RobotApi()
        api.restore(server.url("/"), "tok-1")
    }

    @After fun tearDown() {
        scope.cancel()
        server.shutdown()
    }

    private fun waitFor(timeoutMs: Long = 3000, what: String, check: () -> Boolean) {
        val end = now() + timeoutMs
        while (now() < end) { if (check()) return; Thread.sleep(10) }
        throw AssertionError("timed out waiting for: $what")
    }

    private fun upgrade() = server.enqueue(MockResponse().withWebSocketUpgrade(robot))

    /** Stands in for the RC screen's 100 ms "UI alive" tick while a test holds a button. */
    private fun ticking(drive: H_DriveSession): Thread = Thread {
        try { while (true) { drive.uiAlive(); Thread.sleep(50) } } catch (e: InterruptedException) { }
    }.apply { isDaemon = true; start() }

    @Test fun armsDrivesReleasesAndDisarms() {
        upgrade()
        val drive = H_DriveSession(api, scope)
        val ui = ticking(drive)
        drive.arm(vacuumOff = true)
        waitFor(what = "armed") { drive.state.value is H_DriveState.Armed }
        assertEquals("arm-quiet", got.first().second)
        assertEquals("Bearer tok-1", server.takeRequest().getHeader("Authorization"))

        // Idle heartbeats keep the session alive while nothing is held.
        Thread.sleep(500)
        assertTrue("idle heartbeats", got.count { it.second == "idle" } >= 2)

        val pressedAt = now()
        drive.press(H_Direction.Forward)
        waitFor(what = "forward") { got.any { it.second == "forward" } }
        assertTrue("forward sent at once", got.first { it.second == "forward" }.first - pressedAt < 100)

        // Held: repeated at the heartbeat rate, well inside the robot's 650 ms dead-man.
        Thread.sleep(700)
        val forwards = got.filter { it.second == "forward" }.map { it.first }
        assertTrue("forward repeated (${forwards.size})", forwards.size >= 4)
        assertTrue("no gap near 650 ms", forwards.zipWithNext { a, b -> b - a }.all { it < 400 })

        val releasedAt = now()
        val before = got.size
        drive.release(H_Direction.Forward)
        waitFor(what = "idle after release") { got.drop(before).any { it.second == "idle" } }
        assertTrue("idle sent at once", got.drop(before).first { it.second == "idle" }.first - releasedAt < 100)

        drive.disarm(null)
        ui.interrupt()
        assertTrue(drive.state.value is H_DriveState.Disarmed)
        waitFor(what = "close reaches the robot") { closedByClient }
    }

    @Test fun frozenUiDropsTheHeldDirection() {
        upgrade()
        val drive = H_DriveSession(api, scope)
        val ui = ticking(drive)
        drive.arm(vacuumOff = false)
        waitFor(what = "armed") { drive.state.value is H_DriveState.Armed }
        drive.press(H_Direction.Forward)
        Thread.sleep(300)
        ui.interrupt() // the UI freezes with the finger "down": no release will ever arrive
        val frozenAt = now()
        waitFor(1500, "idle after the stall") { got.any { it.first > frozenAt && it.second == "idle" } }
        val firstIdle = got.first { it.first > frozenAt && it.second == "idle" }.first
        assertTrue("idle within ~0.6 s of the freeze (${firstIdle - frozenAt} ms)", firstIdle - frozenAt < 700)
        Thread.sleep(400)
        assertTrue("no forward after the idle", got.none { it.first > firstIdle && it.second == "forward" })
        assertEquals(null, (drive.state.value as H_DriveState.Armed).direction)
        drive.disarm(null)
    }

    @Test fun lastPressedWinsAndReleasingFallsBack() {
        upgrade()
        val drive = H_DriveSession(api, scope)
        drive.arm(vacuumOff = false)
        waitFor(what = "armed") { drive.state.value is H_DriveState.Armed }
        drive.press(H_Direction.Forward)
        drive.press(H_Direction.Left)
        assertEquals(H_Direction.Left, (drive.state.value as H_DriveState.Armed).direction)
        drive.release(H_Direction.Left)
        assertEquals(H_Direction.Forward, (drive.state.value as H_DriveState.Armed).direction)
        drive.release(H_Direction.Forward)
        assertEquals(null, (drive.state.value as H_DriveState.Armed).direction)
        waitFor(what = "forward, left, then idle") {
            val words = got.map { it.second }
            "forward" in words && "left" in words && words.last() == "idle"
        }
        drive.disarm(null)
    }

    // Through a relay a dropped line is common: the robot holds manual mode (stopped) for 20 s, so the app comes
    // back on its own - but the held direction is gone: nothing moves until a button is pressed again.
    @Test fun droppedSessionReconnectsWithoutTheHeldDirection() {
        upgrade()
        val drive = H_DriveSession(api, scope, reconnectPauseMs = 100)
        drive.arm(vacuumOff = false)
        waitFor(what = "armed") { drive.state.value is H_DriveState.Armed }
        drive.press(H_Direction.Right)
        waitFor(what = "right") { got.any { it.second == "right" } }
        upgrade() // the reconnect's upgrade
        serverSocket!!.close(1000, "relay leg gone")
        waitFor(what = "reconnecting") { (drive.state.value as? H_DriveState.Arming)?.reconnecting == true }
        waitFor(what = "armed again") { drive.state.value is H_DriveState.Armed && server.requestCount == 2 }
        assertEquals("no direction after a reconnect", null, (drive.state.value as H_DriveState.Armed).direction)
        assertEquals("armed twice", 2, got.count { it.second == "arm" })
        drive.disarm(null)
    }

    // A tunnel blip: the relay answers 503 for a moment; the robot is still holding manual mode.
    @Test fun relay503WhileReconnectingIsRetried() {
        upgrade()
        val drive = H_DriveSession(api, scope, reconnectPauseMs = 100)
        drive.arm(vacuumOff = false)
        waitFor(what = "armed") { drive.state.value is H_DriveState.Armed }
        repeat(2) { server.enqueue(MockResponse().setResponseCode(503).setBody("""{"error":"robot offline"}""")) }
        upgrade()
        serverSocket!!.close(1000, "blip")
        waitFor(4000, "armed after the blip") { drive.state.value is H_DriveState.Armed && server.requestCount == 4 }
        drive.disarm(null)
    }

    @Test fun reconnectGivesUpAfterTheWindow() {
        upgrade()
        val drive = H_DriveSession(api, scope, reconnectMs = 1200, reconnectPauseMs = 100)
        drive.arm(vacuumOff = false)
        waitFor(what = "armed") { drive.state.value is H_DriveState.Armed }
        repeat(30) { server.enqueue(MockResponse().setResponseCode(502)) } // the relay can't reach the robot
        serverSocket!!.close(1000, "gone")
        waitFor(4000, "gave up") { drive.state.value is H_DriveState.Disarmed }
        assertTrue("several tries (${server.requestCount})", server.requestCount >= 4)
        val reason = (drive.state.value as H_DriveState.Disarmed).reason ?: ""
        assertTrue(reason, reason.startsWith("Connection lost") || reason.contains("ended"))
    }

    /** A reconnect that opens after the window must not arm: the robot's hold may be over, and "arm" would start afresh. */
    @Test fun aLateReconnectDoesNotArmAgain() {
        upgrade()
        val clock = java.util.concurrent.atomic.AtomicLong(1_000_000)
        val drive = H_DriveSession(api, scope, reconnectMs = 15000, reconnectPauseMs = 300, nowMs = { clock.get() })
        drive.arm(vacuumOff = false)
        waitFor(what = "armed") { drive.state.value is H_DriveState.Armed }
        upgrade() // the reconnect's upgrade opens fine, only too late
        serverSocket!!.close(1000, "gone")
        waitFor(what = "reconnecting") { (drive.state.value as? H_DriveState.Arming)?.reconnecting == true }
        clock.addAndGet(15000) // the attempt opens when the window is over
        waitFor(what = "ended") { drive.state.value is H_DriveState.Disarmed }
        Thread.sleep(200)
        assertEquals("the reconnect was opened", 2, server.requestCount)
        assertEquals("armed only once", 1, got.count { it.second == "arm" })
        assertEquals(H_DriveStop.Dropped, (drive.state.value as H_DriveState.Disarmed).cause)
    }

    @Test fun disarmSendsTheWordSoTheRobotLeavesManualModeAtOnce() {
        upgrade()
        val drive = H_DriveSession(api, scope)
        drive.arm(vacuumOff = false)
        waitFor(what = "armed") { drive.state.value is H_DriveState.Armed }
        drive.disarm(null)
        waitFor(what = "disarm word") { got.any { it.second == "disarm" } }
        waitFor(what = "closed") { closedByClient }
    }

    /** The robot's idle limit: "ended: <words>" then a close. Shown as it says, and no reconnect (that would arm again). */
    @Test fun robotEndsTheSessionForGoodWithoutReconnecting() {
        upgrade()
        val drive = H_DriveSession(api, scope, reconnectPauseMs = 100)
        drive.arm(vacuumOff = false)
        waitFor(what = "armed") { drive.state.value is H_DriveState.Armed }
        upgrade() // a reconnect would find a robot ready to arm
        serverSocket!!.send("ended: Driving stopped after 15 minutes without a move.")
        serverSocket!!.close(1000, null)
        waitFor(what = "ended") { drive.state.value is H_DriveState.Disarmed }
        Thread.sleep(600)
        val end = drive.state.value as H_DriveState.Disarmed
        assertEquals("Driving stopped after 15 minutes without a move.", end.reason)
        assertEquals(H_DriveStop.Other, end.cause)
        assertEquals("no reconnect", 1, server.requestCount)
    }

    /** A start the robot refuses with its reason (on the dock under 20%): shown as it is, not retried. */
    @Test fun aRefusalWithAReasonIsShownAndNotRetried() {
        val why = "The battery is at 12%. Driving off the dock waits until it has charged to 20%."
        server.enqueue(MockResponse().setResponseCode(403).setBody("{\"error\":\"$why\"}"))
        val drive = H_DriveSession(api, scope)
        drive.arm(vacuumOff = false)
        waitFor(what = "refused") { drive.state.value is H_DriveState.Disarmed }
        val end = drive.state.value as H_DriveState.Disarmed
        assertEquals(why, end.reason)
        assertEquals(H_DriveStop.Other, end.cause)
        Thread.sleep(400)
        assertEquals(1, server.requestCount)
    }

    @Test fun busyRobotIsRetriedThenReported() {
        repeat(5) { server.enqueue(MockResponse().setResponseCode(409).setBody("another remote session is active")) }
        val drive = H_DriveSession(api, scope, armTimeoutMs = 10_000)
        drive.arm(vacuumOff = false)
        waitFor(6000, "gives up") { drive.state.value is H_DriveState.Disarmed }
        assertEquals("Another device is driving the robot", (drive.state.value as H_DriveState.Disarmed).reason)
        assertEquals(5, server.requestCount)
    }

    @Test fun busyOnceThenArms() {
        server.enqueue(MockResponse().setResponseCode(409))
        upgrade()
        val drive = H_DriveSession(api, scope)
        drive.arm(vacuumOff = false)
        waitFor(what = "armed after one retry") { drive.state.value is H_DriveState.Armed }
        drive.disarm(null)
    }

    @Test fun silentRobotTimesOutTheArm() {
        // Upgrades but never answers "armed".
        server.enqueue(MockResponse().withWebSocketUpgrade(object : WebSocketListener() {}))
        val drive = H_DriveSession(api, scope, armTimeoutMs = 400)
        drive.arm(vacuumOff = false)
        waitFor(what = "arm timeout") { drive.state.value is H_DriveState.Disarmed }
        assertEquals("The robot did not confirm the session", (drive.state.value as H_DriveState.Disarmed).reason)
    }

    /** Bypass sensors: only while armed, kept across steering, off in a new session and after a dropped line. */
    @Test fun bypassOnlyWhileArmedAndOffInANewSession() {
        upgrade(); upgrade()
        val drive = H_DriveSession(api, scope)
        drive.setBypass(true)
        assertTrue("no bypass word while disarmed", got.none { it.second.startsWith("bypass") })
        val ui = ticking(drive)
        drive.arm(vacuumOff = true)
        waitFor(what = "armed") { drive.state.value is H_DriveState.Armed }
        assertEquals("starts off", false, (drive.state.value as H_DriveState.Armed).bypass)
        drive.setBypass(true)
        drive.setBypass(true)
        waitFor(what = "bypass-on") { got.any { it.second == "bypass-on" } }
        assertEquals("sent once", 1, got.count { it.second == "bypass-on" })
        drive.press(H_Direction.Forward)
        drive.release(H_Direction.Forward)
        assertEquals(true, (drive.state.value as H_DriveState.Armed).bypass)
        drive.setBypass(false)
        waitFor(what = "bypass-off") { got.any { it.second == "bypass-off" } }
        drive.setBypass(true)
        drive.disarm()
        waitFor(what = "disarmed") { drive.state.value is H_DriveState.Disarmed }
        drive.arm(vacuumOff = true)
        waitFor(what = "armed again") { drive.state.value is H_DriveState.Armed }
        assertEquals("a new session starts with the sensors", false, (drive.state.value as H_DriveState.Armed).bypass)
        ui.interrupt()
        drive.disarm()
    }

    /** The headlight: only while armed, kept across steering, and a new session starts with it off. */
    @Test fun headlightOnlyWhileArmedAndOffInANewSession() {
        upgrade(); upgrade()
        val drive = H_DriveSession(api, scope)
        drive.setLight(true)
        assertTrue("no light word while disarmed", got.none { it.second.startsWith("light") })
        val ui = ticking(drive)
        drive.arm(vacuumOff = true)
        waitFor(what = "armed") { drive.state.value is H_DriveState.Armed }
        drive.setLight(true)
        drive.setLight(true)
        waitFor(what = "light-on") { got.any { it.second == "light-on" } }
        assertEquals("sent once", 1, got.count { it.second == "light-on" })
        drive.press(H_Direction.Left)
        assertEquals(true, (drive.state.value as H_DriveState.Armed).light)
        drive.release(H_Direction.Left)
        assertEquals(true, (drive.state.value as H_DriveState.Armed).light)
        drive.setLight(false)
        waitFor(what = "light-off") { got.any { it.second == "light-off" } }
        drive.setLight(true)
        drive.disarm()
        waitFor(what = "disarmed") { drive.state.value is H_DriveState.Disarmed }
        drive.arm(vacuumOff = true)
        waitFor(what = "armed again") { drive.state.value is H_DriveState.Armed }
        assertEquals("a new session starts dark", false, (drive.state.value as H_DriveState.Armed).light)
        ui.interrupt()
        drive.disarm()
    }

    @Test fun pressWhileDisarmedDoesNothing() {
        val drive = H_DriveSession(api, scope)
        drive.press(H_Direction.Forward)
        assertTrue(drive.state.value is H_DriveState.Disarmed)
        assertEquals(0, server.requestCount)
    }
}
