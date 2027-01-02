package com.hworks.hbetterbot.net

import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okio.ByteString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.util.concurrent.CopyOnWriteArrayList

/** The driver's voice against a WebSocket server that behaves like the robot's (H_Talk.go), with a made-up microphone. */
class H_TalkSessionTest {
    private lateinit var server: MockWebServer
    private lateinit var api: H_RobotApi
    private val heard = CopyOnWriteArrayList<ByteString>()
    private val microphones = CopyOnWriteArrayList<Microphone>()
    @Volatile private var robotSide: WebSocket? = null
    @Volatile private var closedByApp = false
    @Volatile private var answers = true

    private class Microphone(private val pieces: Int) : H_Microphone {
        @Volatile var closed = false
        private var read = 0
        override fun read(into: ByteArray): Int {
            if (read++ == pieces) return -3
            Thread.sleep(5)
            into.fill(7)
            return into.size
        }
        override fun close() { closed = true }
    }

    private fun talk(pieces: Int = Int.MAX_VALUE) = H_TalkSession(api) { Microphone(pieces).also(microphones::add) }

    private fun robot(answer: String?) = MockResponse().withWebSocketUpgrade(object : WebSocketListener() {
        override fun onOpen(webSocket: WebSocket, response: Response) {
            robotSide = webSocket
            if (answer != null) webSocket.send(answer)
        }
        override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
            heard += bytes
            if (answers) webSocket.send("heard")
        }
        override fun onClosing(webSocket: WebSocket, code: Int, reason: String) { closedByApp = true; webSocket.close(1000, null) }
    })

    private fun waitFor(what: String, seconds: Int = 3, check: () -> Boolean) {
        val end = System.nanoTime() + seconds * 1_000_000_000L
        while (System.nanoTime() < end) { if (check()) return; Thread.sleep(10) }
        throw AssertionError("timed out waiting for: $what")
    }

    @Before fun setUp() {
        server = MockWebServer()
        server.start()
        api = H_RobotApi()
        api.restore(server.url("/"), "tok-1")
    }

    @After fun tearDown() = server.shutdown()

    @Test fun sendsTheMicrophoneUntilItIsStopped() {
        server.enqueue(robot("talking"))
        val talk = talk()
        talk.start()
        waitFor("sound at the robot, more than what may wait for an answer") { heard.size > 40 }
        assertEquals(H_TalkState.On, talk.state.value)
        val asked = server.takeRequest()
        assertEquals("/api/drive/talk", asked.path)
        assertEquals("Bearer tok-1", asked.getHeader("Authorization"))
        assertEquals("40 ms a piece", 1280, heard.first().size)

        talk.stop()
        assertEquals(H_TalkState.Off(), talk.state.value)
        waitFor("the microphone to close") { microphones.single().closed }
        waitFor("the line to close") { closedByApp }
        val before = heard.size
        Thread.sleep(100)
        assertEquals("nothing is sent after the stop", before, heard.size)
        assertNull((talk.state.value as H_TalkState.Off).problem)
    }

    @Test fun theMicrophoneStaysClosedUntilTheRobotPlays() {
        server.enqueue(robot(null))
        val talk = talk()
        talk.start()
        waitFor("the line") { robotSide != null }
        Thread.sleep(100)
        assertEquals(H_TalkState.Starting, talk.state.value)
        assertTrue("no microphone yet", microphones.isEmpty())
        talk.stop()
        robotSide!!.send("talking")
        Thread.sleep(100)
        assertEquals("a late answer starts nothing", H_TalkState.Off(), talk.state.value)
        assertTrue(microphones.all { it.closed })
    }

    @Test fun theRobotsOwnEndIsSaid() {
        server.enqueue(robot("talking"))
        val talk = talk()
        talk.start()
        waitFor("on") { talk.state.value == H_TalkState.On }
        robotSide!!.send("ended: The robot stopped playing your voice.")
        waitFor("off") { talk.state.value == H_TalkState.Off("The robot stopped playing your voice.") }
        waitFor("the microphone to close") { microphones.single().closed }
    }

    @Test fun aRefusalIsSaidAsTheRobotWritesIt() {
        server.enqueue(MockResponse().setResponseCode(403).setBody("""{"error":"Turn on Arm controls first."}"""))
        val talk = talk()
        talk.start()
        waitFor("off") { talk.state.value == H_TalkState.Off("Turn on Arm controls first.") }
    }

    @Test fun aLineTooSlowForSoundGetsNoMoreAndIsGivenUp() {
        server.enqueue(robot("talking"))
        answers = false
        val talk = talk()
        talk.start()
        waitFor("sound at the robot") { heard.size == 15 }
        Thread.sleep(500)
        assertEquals("no more without an answer", 15, heard.size)
        assertEquals(H_TalkState.On, talk.state.value)
        repeat(4) { robotSide!!.send("heard") }
        waitFor("as many more as were answered") { heard.size == 19 }
        waitFor("off", seconds = 5) { (talk.state.value as? H_TalkState.Off)?.problem == "Your voice doesn't reach the robot. Tap Talk again." }
        waitFor("the microphone to close") { microphones.single().closed }
    }

    @Test fun aLostLineEndsIt() {
        server.enqueue(robot("talking"))
        val talk = talk()
        talk.start()
        waitFor("on") { talk.state.value == H_TalkState.On }
        server.shutdown()
        waitFor("off") { (talk.state.value as? H_TalkState.Off)?.problem == "Your voice doesn't reach the robot. Tap Talk again." }
        waitFor("the microphone to close") { microphones.single().closed }
    }

    @Test fun aMicrophoneThatIsGoneOrTakenIsSaid() {
        server.enqueue(robot("talking"))
        val stops = talk(pieces = 3)
        stops.start()
        waitFor("the stop") { stops.state.value == H_TalkState.Off("The microphone stopped.") }
        assertTrue(microphones.single().closed)

        server.enqueue(robot("talking"))
        val taken = H_TalkSession(api) { null }
        taken.start()
        waitFor("the words") { taken.state.value == H_TalkState.Off("The microphone is in use by another app.") }
    }

    @Test fun aStopThatWasntTheirTapSaysWhyAndOnlyOnce() {
        server.enqueue(robot("talking"))
        val talk = talk()
        talk.stop("The connection dropped.")
        assertEquals("nothing was on", H_TalkState.Off(), talk.state.value)
        talk.start()
        waitFor("on") { talk.state.value == H_TalkState.On }
        talk.stop("The connection dropped.")
        assertEquals(H_TalkState.Off("The connection dropped."), talk.state.value)
        talk.stop()
        assertEquals("the words stay", H_TalkState.Off("The connection dropped."), talk.state.value)
    }

    @Test fun itCanBeTurnedOnAgain() {
        val talk = talk()
        repeat(2) { round ->
            server.enqueue(robot("talking"))
            talk.start()
            talk.start() // a second tap while it starts changes nothing
            waitFor("on, round $round") { talk.state.value == H_TalkState.On }
            talk.stop()
        }
        assertEquals(2, server.requestCount)
    }
}
