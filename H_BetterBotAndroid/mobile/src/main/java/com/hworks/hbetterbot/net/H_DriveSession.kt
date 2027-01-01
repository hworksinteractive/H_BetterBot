package com.hworks.hbetterbot.net

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener

/** The robot's word for a session it ended for good (its idle limit), followed by the words to show. */
private const val ENDED = "ended:"

/** The robot turns in place and drives forward only; there is no reverse and no diagonal. */
enum class H_Direction(val wire: String) { Forward("forward"), Left("left"), Right("right") }

/** Why driving stopped: the screen picks its words from this; [H_DriveState.Disarmed.reason] keeps the details for Diagnostics. */
enum class H_DriveStop { None, Dropped, LeftApp, AddressChanged, InUse, AwayOff, Offline, Other }

sealed interface H_DriveState {
    data class Disarmed(val reason: String? = null, val cause: H_DriveStop = if (reason == null) H_DriveStop.None else H_DriveStop.Other) : H_DriveState
    /** [reconnecting]: a session that was on lost its line and is being picked up again (the robot holds it 20 s). */
    data class Arming(val reconnecting: Boolean = false) : H_DriveState
    /**
     * [light]: the headlight, only ever on inside an armed session (the robot switches it off when the session ends).
     * [bypass]: a press gets past what the robot's sensors say; off in every new session and after a reconnect.
     */
    data class Armed(val direction: H_Direction?, val quiet: Boolean, val light: Boolean = false, val bypass: Boolean = false) : H_DriveState
}

/**
 * Remote control over the robot's /api/drive WebSocket.
 *
 * Protocol (H_Remote.go): send "arm" or "arm-quiet" (vacuum off while driving), wait for "armed", then keep
 * sending "forward" / "left" / "right" / "idle"; 650 ms without a word stops the wheels (the robot's dead-man),
 * "disarm" or a clean close ends manual mode. A held button is the only way to move and release sends "idle"
 * at once. A dropped connection (common through a relay or VPN) is not the end: the robot keeps manual mode, stopped,
 * for 20 s, and this class reconnects for [reconnectMs] and resumes; nothing moves until a button is pressed
 * again. "light-on" / "light-off" switch the headlight while armed, "bypass-on" / "bypass-off" (only for a robot whose
 * status says canBypass) let a press get past its sensors; both are off again after a reconnect.
 * The robot refuses a start with a 403 and its reason (on the dock under 20%, right after an idle end), and
 * ends a session itself after 15 minutes without a drive word: it sends "ended: <words>" and closes.
 */
class H_DriveSession(
    private val api: H_RobotApi,
    private val scope: CoroutineScope,
    private val heartbeatMs: Long = 150,
    // through a relay the upgrade + first answer can take a few seconds
    private val armTimeoutMs: Long = 6000,
    private val reconnectMs: Long = 15000,
    private val reconnectPauseMs: Long = 1000,
    private val nowMs: () -> Long = { System.nanoTime() / 1_000_000 },
) {
    private val _state = MutableStateFlow<H_DriveState>(H_DriveState.Disarmed())
    val state: StateFlow<H_DriveState> = _state

    private val lock = Any()
    private var generation = 0
    private var socket: WebSocket? = null
    private var quiet = false
    private val held = LinkedHashSet<H_Direction>()
    private var heartbeat: Job? = null
    private var armTimeout: Job? = null
    /** When the connection of an armed session dropped (0 = not reconnecting). */
    private var droppedAt = 0L
    private val heartbeatDispatcher = Dispatchers.Default.limitedParallelism(1)

    // The heartbeat runs off the UI thread, so if the UI froze while a button was held, the finger lift would
    // never arrive and the heartbeat would keep repeating the direction. The screen ticks uiAlive() every
    // 100 ms while armed; when the ticks stop, the held direction is dropped and the robot gets "idle".
    @Volatile private var lastUiTick = 0L
    private val uiStallMs = 400L

    fun uiAlive() { lastUiTick = nowMs() }

    val isArmed: Boolean get() = _state.value is H_DriveState.Armed

    fun arm(vacuumOff: Boolean) {
        val gen = synchronized(lock) {
            if (_state.value !is H_DriveState.Disarmed) return
            quiet = vacuumOff
            held.clear()
            droppedAt = 0
            _state.value = H_DriveState.Arming()
            ++generation
        }
        connect(gen, attempt = 0, authRetried = false)
    }

    /** Stops driving and closes the session. Safe to call from anywhere, any number of times. */
    fun disarm(reason: String? = null, cause: H_DriveStop = if (reason == null) H_DriveStop.None else H_DriveStop.Other) {
        val ws: WebSocket?
        synchronized(lock) {
            if (_state.value is H_DriveState.Disarmed) return
            generation++
            ws = socket
            socket = null
            held.clear()
            droppedAt = 0
            heartbeat?.cancel(); heartbeat = null
            armTimeout?.cancel(); armTimeout = null
            _state.value = H_DriveState.Disarmed(reason, cause)
        }
        // "disarm" + a clean close: the robot leaves manual mode at once (a bare drop would hold it 20 s).
        ws?.send("disarm")
        ws?.close(1000, null)
    }

    fun press(direction: H_Direction) = synchronized(lock) {
        val armed = _state.value as? H_DriveState.Armed ?: return@synchronized
        lastUiTick = nowMs()
        held.remove(direction)
        held.add(direction)
        if (armed.direction != direction) {
            _state.value = armed.copy(direction = direction)
            socket?.send(direction.wire)
        }
    }

    fun release(direction: H_Direction) = synchronized(lock) {
        held.remove(direction)
        val armed = _state.value as? H_DriveState.Armed ?: return@synchronized
        val next = held.lastOrNull()
        if (armed.direction != next) {
            _state.value = armed.copy(direction = next)
            // Sent at once, not on the next heartbeat: releasing must stop the robot without delay.
            socket?.send(next?.wire ?: "idle")
        }
    }

    /** Headlight on / off; ignored unless armed. */
    fun setLight(on: Boolean) = synchronized(lock) {
        val armed = _state.value as? H_DriveState.Armed ?: return@synchronized
        if (armed.light != on) {
            _state.value = armed.copy(light = on)
            socket?.send(if (on) "light-on" else "light-off")
        }
    }

    /** Bypass sensors on / off; ignored unless armed. */
    fun setBypass(on: Boolean) = synchronized(lock) {
        val armed = _state.value as? H_DriveState.Armed ?: return@synchronized
        if (armed.bypass != on) {
            _state.value = armed.copy(bypass = on)
            socket?.send(if (on) "bypass-on" else "bypass-off")
        }
    }

    private fun connect(gen: Int, attempt: Int, authRetried: Boolean) {
        val base = api.base
        if (base == null) {
            end(gen, "Not signed in")
            return
        }
        val client = api.http.newBuilder().pingInterval(0, java.util.concurrent.TimeUnit.SECONDS).build()
        val usedToken = api.token
        val request = api.authorized(H_Endpoint.drive(base)).build()
        synchronized(lock) {
            if (gen != generation) return
            armTimeout?.cancel()
            armTimeout = scope.launch {
                delay(armTimeoutMs)
                val reconnecting = synchronized(lock) {
                    gen == generation && _state.value is H_DriveState.Arming && droppedAt != 0L && nowMs() - droppedAt < reconnectMs
                }
                // a reconnect attempt that hangs is cut and tried again; a first arm that hangs ends
                if (reconnecting) socket?.cancel() else end(gen, "The robot did not confirm the session", onlyWhileArming = true)
            }
            socket = client.newWebSocket(request, object : WebSocketListener() {
                override fun onOpen(webSocket: WebSocket, response: Response) {
                    // A reconnect that opens after the window: the robot's 20 s hold may be over, and "arm" would then
                    // start a fresh session (backing off the dock, or stopping it on its way home). Ends it instead.
                    val late = synchronized(lock) {
                        if (gen != generation) { webSocket.cancel(); return }
                        val late = droppedAt != 0L && nowMs() - droppedAt >= reconnectMs
                        if (!late) webSocket.send(if (quiet) "arm-quiet" else "arm")
                        late
                    }
                    if (late) end(gen, "Connection lost", cause = H_DriveStop.Dropped)
                }

                override fun onMessage(webSocket: WebSocket, text: String) {
                    // the robot ended the session for good: shown as it says, and not a drop to reconnect from
                    if (text.startsWith(ENDED)) {
                        if (current(webSocket)) end(gen, text.removePrefix(ENDED).trim().ifEmpty { "The robot ended the session" })
                        return
                    }
                    if (text != "armed") return
                    synchronized(lock) {
                        if (gen != generation || _state.value !is H_DriveState.Arming) return
                        armTimeout?.cancel(); armTimeout = null
                        droppedAt = 0
                        _state.value = H_DriveState.Armed(null, quiet)
                        lastUiTick = nowMs()
                        heartbeat = scope.launch(heartbeatDispatcher) { beat(gen) }
                    }
                }

                // The robot never closes cleanly itself; a close frame here comes from the relay when its other
                // leg went away, so it is treated like a drop.
                override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                    webSocket.close(1000, null)
                    if (!current(webSocket)) return
                    if (!retryAfterDrop(gen, authRetried)) end(gen, "The robot ended the session", cause = H_DriveStop.Dropped)
                }

                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    if (!current(webSocket)) return
                    if (!retryAfterDrop(gen, authRetried)) end(gen, "The robot ended the session", cause = H_DriveStop.Dropped)
                }

                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    if (!current(webSocket)) { response?.close(); return }
                    val code = response?.code
                    // the body tells a refused relay key (empty) from the robot's own answer
                    val message = response?.let { r -> runCatching { api.errorMessage(r) }.getOrDefault("") }.orEmpty()
                    response?.close()
                    val arming = synchronized(lock) { gen == generation && _state.value is H_DriveState.Arming }
                    if (code != null && api.relayRefused(request.url, code, message)) {
                        api.onRelayRefused()
                        end(gen, RELAY_REFUSED)
                        return
                    }
                    // Driving switched off on the robot for callers from outside the home: no retry.
                    if (code == 403) {
                        // only the robot's "Driving from away" switch gets the screen's own words; its other refusals are shown as they are
                        end(gen, message.ifEmpty { "The robot doesn't allow driving from here" },
                            cause = if (message.startsWith("driving is off for access from outside the home", ignoreCase = true)) H_DriveStop.AwayOff else H_DriveStop.Other)
                        return
                    }
                    // The line dropped, or a reconnect attempt failed (a tunnel blip answers 503 for a few seconds):
                    // try again while the robot holds manual mode.
                    if ((code == null || code == 409 || code >= 500) && retryAfterDrop(gen, authRetried)) return
                    if (code != null && api.relayWithoutRobot(request.url, code, message)) {
                        end(gen, RELAY_NO_ROBOT, cause = H_DriveStop.Offline)
                        return
                    }
                    if (code == 503) {
                        end(gen, "The robot is offline", cause = H_DriveStop.Offline)
                        return
                    }
                    when {
                        arming && code == 409 && attempt < 4 -> scope.launch {
                            // The previous session's slot frees only when its handler returns; give it a moment.
                            delay(350L * (attempt + 1))
                            connect(gen, attempt + 1, authRetried)
                        }
                        arming && code == 409 -> end(gen, "Another device is driving the robot", cause = H_DriveStop.InUse)
                        arming && code == 401 && !authRetried -> scope.launch {
                            try {
                                if (api.refreshAfter401(usedToken)) connect(gen, attempt, authRetried = true)
                                else end(gen, "Sign in again to drive")
                            } catch (e: java.io.IOException) {
                                end(gen, e.readable())
                            }
                        }
                        code == 401 -> end(gen, "Sign in again to drive")
                        else -> end(gen, "Connection lost: ${t.readable()}", cause = H_DriveStop.Dropped)
                    }
                }
            })
        }
    }

    /** Only the session's current socket may end or reconnect it (a closing socket reports twice). */
    private fun current(ws: WebSocket) = synchronized(lock) { socket === ws }

    /**
     * After a drop of an armed (or reconnecting) session: schedules a new connection while the robot still
     * holds manual mode. False = not live anymore, or the window is over (the caller ends the session).
     */
    private fun retryAfterDrop(gen: Int, authRetried: Boolean): Boolean {
        synchronized(lock) {
            if (gen != generation) return true // already handled
            val live = _state.value is H_DriveState.Armed || droppedAt != 0L
            if (!live) return false
            if (droppedAt == 0L) droppedAt = nowMs()
            if (nowMs() - droppedAt >= reconnectMs) return false
            socket = null
            held.clear()
            heartbeat?.cancel(); heartbeat = null
            armTimeout?.cancel(); armTimeout = null
            _state.value = H_DriveState.Arming(reconnecting = true)
        }
        scope.launch {
            delay(reconnectPauseMs)
            connect(gen, attempt = 0, authRetried = authRetried)
        }
        return true
    }

    /** Repeats the current command so the robot's 650 ms dead-man never fires while a button is held. */
    private suspend fun beat(gen: Int) {
        var lastDrained = nowMs()
        while (kotlin.coroutines.coroutineContext.isActive) {
            delay(heartbeatMs)
            val ws: WebSocket
            val message: String
            synchronized(lock) {
                if (gen != generation) return
                ws = socket ?: return
                val armed = _state.value as? H_DriveState.Armed
                if (armed?.direction != null && nowMs() - lastUiTick > uiStallMs) {
                    held.clear()
                    _state.value = armed.copy(direction = null)
                }
                message = (_state.value as? H_DriveState.Armed)?.direction?.wire ?: "idle"
            }
            if (ws.queueSize() == 0L) {
                ws.send(message)
                lastDrained = nowMs()
            } else if (nowMs() - lastDrained > 4000) {
                // Nothing has left for 4 s: the line is dead without saying so. Cut it; onFailure reconnects.
                ws.cancel()
                return
            }
            // A slower backlog is skipped, never queued: the robot stops the wheels after 650 ms without a
            // word, and old words must not arrive late.
        }
    }

    private fun end(gen: Int, reason: String, onlyWhileArming: Boolean = false, cause: H_DriveStop = H_DriveStop.Other) {
        val ws: WebSocket?
        synchronized(lock) {
            if (gen != generation) return
            if (onlyWhileArming && _state.value !is H_DriveState.Arming) return
            generation++
            ws = socket
            socket = null
            held.clear()
            droppedAt = 0
            heartbeat?.cancel(); heartbeat = null
            armTimeout?.cancel(); armTimeout = null
            _state.value = H_DriveState.Disarmed(reason, cause)
        }
        ws?.cancel()
    }
}
