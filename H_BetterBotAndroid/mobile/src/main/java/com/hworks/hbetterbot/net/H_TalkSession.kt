package com.hworks.hbetterbot.net

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString.Companion.toByteString
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread

sealed interface H_TalkState {
    /** [problem]: why it went off by itself, for the user. */
    data class Off(val problem: String? = null) : H_TalkState
    data object Starting : H_TalkState
    /** The robot plays what the microphone hears. */
    data object On : H_TalkState
}

/**
 * The driver's voice, played by the robot over its /api/drive/talk WebSocket while the controls are armed. The robot
 * answers "talking" when it can be heard, then every binary message is a piece of sound, answered with "heard"; "ended:
 * <words>" is its own end. A connection of its own, so a stop on the drive socket never waits behind sound. Off is off: it never starts again by
 * itself, whoever stands near the phone must not be heard without knowing.
 */
class H_TalkSession(private val api: H_RobotApi, private val openMicrophone: () -> H_Microphone? = H_PhoneMicrophone::open) {
    private val _state = MutableStateFlow<H_TalkState>(H_TalkState.Off())
    val state: StateFlow<H_TalkState> = _state

    private val lock = Any()
    private var generation = 0
    private var socket: WebSocket? = null
    private val unheard = AtomicInteger() // pieces of sound the robot hasn't answered yet
    @Volatile private var answeredAt = 0L

    fun start() {
        val base = api.base ?: return
        synchronized(lock) {
            if (_state.value !is H_TalkState.Off) return
            _state.value = H_TalkState.Starting
            val gen = ++generation
            unheard.set(0)
            val client = api.http.newBuilder().pingInterval(0, TimeUnit.SECONDS).build()
            socket = client.newWebSocket(api.authorized(H_Endpoint.talk(base)).build(), object : WebSocketListener() {
                override fun onMessage(webSocket: WebSocket, text: String) {
                    if (text == "talking") thread(name = "talk") { listen(gen, webSocket) }
                    else if (text == "heard") {
                        unheard.decrementAndGet()
                        answeredAt = System.nanoTime()
                    } else if (text.startsWith("ended:")) end(gen, text.removePrefix("ended:").trim())
                }

                override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                    webSocket.close(1000, null)
                    end(gen, LOST)
                }

                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    // the robot says why it refuses
                    val why = response?.takeIf { it.code == 403 }?.let { r -> runCatching { api.errorMessage(r) }.getOrNull() }
                    response?.close()
                    end(gen, why?.ifEmpty { null } ?: LOST)
                }
            })
        }
    }

    /** [problem]: what to tell the user when it wasn't their tap. */
    fun stop(problem: String? = null) = synchronized(lock) { if (_state.value !is H_TalkState.Off) end(generation, problem) }

    private fun end(gen: Int, problem: String?) = synchronized(lock) {
        if (gen != generation) return
        generation++
        socket?.close(1000, null)
        socket = null
        _state.value = H_TalkState.Off(problem)
    }

    /** Sends the microphone until the talk ends, on a thread of its own. */
    private fun listen(gen: Int, line: WebSocket) {
        val microphone = openMicrophone() ?: return end(gen, "The microphone is in use by another app.")
        try {
            synchronized(lock) {
                if (gen != generation) return
                _state.value = H_TalkState.On
            }
            val piece = ByteArray(PIECE)
            while (synchronized(lock) { gen == generation }) {
                val n = microphone.read(piece)
                if (n < 1) return end(gen, "The microphone stopped.")
                // a line that is too slow gets no more, or a stop would wait behind old words
                if (unheard.get() == 0) answeredAt = System.nanoTime()
                if (unheard.get() < MOST_UNHEARD) {
                    unheard.incrementAndGet()
                    line.send(piece.toByteString(0, n))
                } else if (System.nanoTime() - answeredAt > NO_ANSWER_NS) return end(gen, LOST)
            }
        } finally {
            microphone.close()
        }
    }

    private companion object {
        const val PIECE = 1280 // 40 ms
        const val MOST_UNHEARD = 15 // 0.6 s
        const val NO_ANSWER_NS = 3_000_000_000L
        const val LOST = "Your voice doesn't reach the robot. Tap Talk again."
    }
}
