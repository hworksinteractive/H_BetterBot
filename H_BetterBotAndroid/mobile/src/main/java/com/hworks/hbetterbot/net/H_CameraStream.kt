package com.hworks.hbetterbot.net

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import java.io.IOException
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
import kotlin.coroutines.coroutineContext

/** [Refused]: the robot doesn't allow the camera from here (403); final until the screen is opened again. */
enum class H_CameraStatus { Off, Connecting, Live, Reconnecting, Busy, Failed, Refused }

/** One camera picture as the robot sent it (JPEG bytes), for saving a picture or a video. */
class H_RawFrame(val jpeg: ByteArray)

data class H_CameraSessionRecord(val id: String, val durationMs: Long, val frames: Int, val reason: String)

data class H_CameraStats(
    val status: H_CameraStatus = H_CameraStatus.Off,
    val message: String? = null,
    val sessionId: String? = null,
    val sessionStartMs: Long = 0,
    val sessionFrames: Int = 0,
    val fps: Float = 0f,
    val reconnects: Int = 0,
    val lastReason: String? = null,
    val history: List<H_CameraSessionRecord> = emptyList(),
)

/**
 * The live camera: GET /api/camera/live, multipart JPEG at ~8 fps. Reconnects on its own when frames stop,
 * the way the web UI does (first frame within 5 s, then a frame at least every 3.5 s, 800 ms pause before
 * a new attempt). The robot allows one viewer: 409 means the web page (or a slot not yet freed) holds it.
 */
class H_CameraStream<F : Any>(
    private val api: H_RobotApi,
    private val scope: CoroutineScope,
    private val decode: (ByteArray) -> F?,
    private val nowMs: () -> Long = { System.nanoTime() / 1_000_000 },
    /** Pause before a new attempt; the web page uses 800 ms. */
    private val retryMs: Long = 800,
    /** Wall clock (unix ms), to compare with the robot's X-Frame-Time. */
    private val wallMs: () -> Long = { System.currentTimeMillis() },
) {
    private val _frame = MutableStateFlow<F?>(null)
    val frame: StateFlow<F?> = _frame
    private val _stats = MutableStateFlow(H_CameraStats())
    val stats: StateFlow<H_CameraStats> = _stats
    private val _raw = MutableSharedFlow<H_RawFrame>(extraBufferCapacity = 16, onBufferOverflow = BufferOverflow.DROP_OLDEST)
    /** Every shown frame as it came, for a recording. */
    val raw: SharedFlow<H_RawFrame> = _raw
    /** The newest shown frame, for a picture; null while nothing is shown. */
    @Volatile var lastRaw: H_RawFrame? = null
        private set

    private var job: Job? = null
    /** Held while a frame is shown and while the camera stops, so a frame that was still being decoded can't come after the stop. */
    private val showing = Any()
    @Volatile private var stopReason: String? = null

    val running: Boolean get() = job?.isActive == true

    fun start() {
        if (running) return
        stopReason = null
        _stats.update { it.copy(status = H_CameraStatus.Connecting, message = null, reconnects = 0) }
        job = scope.launch(Dispatchers.IO) { loop() }
    }

    fun stop(reason: String = "stopped") {
        stopReason = reason
        synchronized(showing) {
            job?.cancel()
            job = null
            _frame.value = null
            lastRaw = null
            _stats.update { it.copy(status = H_CameraStatus.Off, message = null, fps = 0f) }
        }
    }

    private suspend fun loop() {
        var busy = 0
        var failures = 0
        var authRetried = false
        while (coroutineContext.isActive) {
            val end = session()
            if (!coroutineContext.isActive) return
            when (end.kind) {
                EndKind.Busy -> {
                    busy++
                    if (busy >= 5) {
                        finish(H_CameraStatus.Busy, "The camera is open somewhere else (the web page?). Close it there and tap Retry.")
                        return
                    }
                    _stats.update { it.copy(status = H_CameraStatus.Reconnecting, message = "Camera busy, retrying") }
                    delay(retryMs * busy)
                    continue
                }
                EndKind.Auth -> {
                    // a robot that makes sign-ins wait, or a line that drops right now, ends the camera with its reason
                    val renewed = if (authRetried) false else try {
                        api.refreshAfter401(end.token)
                    } catch (e: IOException) {
                        finish(H_CameraStatus.Failed, e.readable())
                        return
                    }
                    if (!renewed) {
                        finish(H_CameraStatus.Failed, "Sign in again to see the camera")
                        return
                    }
                    authRetried = true
                    continue
                }
                EndKind.Relay -> {
                    api.onRelayRefused()
                    finish(H_CameraStatus.Failed, end.reason)
                    return
                }
                // Switched off on the robot for callers from outside the home: retrying would only repeat it.
                EndKind.Refused -> {
                    finish(H_CameraStatus.Refused, end.reason)
                    return
                }
                EndKind.Stale -> {
                    // The old stream may hold the robot's one viewer slot for a moment: wait, and don't
                    // count the 409s that follow as "open somewhere else".
                    busy = 0; failures = 0; authRetried = false
                    _stats.update { it.copy(status = H_CameraStatus.Reconnecting, reconnects = it.reconnects + 1, message = end.reason) }
                    delay(staleRetryMs)
                    continue
                }
                EndKind.Dropped -> {
                    busy = 0; failures = 0; authRetried = false
                    _stats.update { it.copy(status = H_CameraStatus.Reconnecting, reconnects = it.reconnects + 1, message = end.reason) }
                }
                EndKind.Failed -> {
                    failures++
                    if (failures >= 6) {
                        finish(H_CameraStatus.Failed, end.reason)
                        return
                    }
                    _stats.update { it.copy(status = H_CameraStatus.Reconnecting, message = end.reason) }
                }
            }
            delay(if (failures > 2) retryMs * 3 else retryMs)
        }
    }

    private fun finish(status: H_CameraStatus, message: String) {
        _frame.value = null
        lastRaw = null
        _stats.update { it.copy(status = status, message = message, fps = 0f) }
    }

    private enum class EndKind { Dropped, Failed, Busy, Auth, Relay, Refused, Stale }
    private class End(val kind: EndKind, val reason: String, val token: String? = null)

    /** One HTTP stream from connect to its end. */
    private suspend fun session(): End {
        val base = api.base ?: return End(EndKind.Auth, "not signed in")
        val token = api.token
        val client = api.http.newBuilder()
            .readTimeout(6, TimeUnit.SECONDS) // the watchdog below is stricter and knows the reason
            .callTimeout(0, TimeUnit.SECONDS)
            .build()
        val call = client.newCall(api.authorized(H_Endpoint.api(base, "camera/live")).build())
        val response = try {
            call.await()
        } catch (e: IOException) {
            return End(EndKind.Failed, e.readable())
        }
        if (!response.isSuccessful) {
            val message = response.use { api.errorMessage(it) }
            val url = call.request().url
            return when {
                api.relayRefused(url, response.code, message) -> End(EndKind.Relay, RELAY_REFUSED)
                api.relayWithoutRobot(url, response.code, message) -> End(EndKind.Failed, RELAY_NO_ROBOT)
                response.code == 401 -> End(EndKind.Auth, message, token)
                response.code == 403 -> End(EndKind.Refused, message.ifEmpty { "The robot doesn't allow the camera from here" })
                response.code == 409 -> End(EndKind.Busy, message)
                // 503 = the robot's camera isn't ready: retried like any failure
                response.code == 503 -> End(EndKind.Failed, message.ifEmpty { "The robot is offline" })
                else -> End(EndKind.Failed, "Camera: ${message.ifEmpty { "error ${response.code}" }}")
            }
        }
        val boundary = H_MjpegReader.boundaryOf(response.header("Content-Type"))
        if (boundary == null) {
            response.close()
            return End(EndKind.Failed, "The robot did not send a video stream")
        }
        val sessionId = response.header("X-Camera-Session") ?: "?"
        val started = nowMs()
        // Shared with the watchdog coroutine on another thread, hence atomics.
        val frames = AtomicInteger(0)
        val lastFrame = AtomicLong(started)
        val watchdogFired = AtomicReference<String?>(null)
        val stamps = ArrayDeque<Long>()
        val lateness = H_Lateness()
        var stale = false
        _stats.update { it.copy(sessionId = sessionId, sessionStartMs = started, sessionFrames = 0, fps = 0f) }

        var reason = "the robot ended the stream"
        try {
            coroutineScope {
                // Closes a stalled stream: a blocked read cannot see coroutine cancellation, cancelling the call can.
                val watchdog = launch {
                    try {
                        while (true) {
                            delay(250)
                            val limit = if (frames.get() == 0) 5000 else 3500
                            if (nowMs() - lastFrame.get() > limit) {
                                watchdogFired.set(if (frames.get() == 0) "no first frame within 5 s" else "no frame for 3.5 s")
                                call.cancel()
                                break
                            }
                        }
                    } finally {
                        call.cancel()
                    }
                }
                try {
                    val reader = H_MjpegReader(response.body!!.byteStream(), boundary)
                    while (true) {
                        val bytes = reader.nextFrame() ?: break
                        reader.frameTime?.let { taken ->
                            if (lateness.late(wallMs() - taken)) {
                                stale = true
                                reason = "video fell behind (slow connection)"
                            }
                        }
                        if (stale) break
                        val decoded = decode(bytes) ?: continue
                        val now = nowMs()
                        val count = frames.incrementAndGet()
                        lastFrame.set(now)
                        stamps.addLast(now)
                        while (stamps.size > 1 && now - stamps.first() > 2000) stamps.removeFirst()
                        val fps = if (stamps.size > 1) (stamps.size - 1) * 1000f / (now - stamps.first()).coerceAtLeast(1) else 0f
                        synchronized(showing) {
                            ensureActive()
                            _frame.value = decoded
                            H_RawFrame(bytes).let { lastRaw = it; _raw.tryEmit(it) }
                            _stats.update { it.copy(status = H_CameraStatus.Live, message = null, sessionFrames = count, fps = fps) }
                        }
                    }
                } catch (e: IOException) {
                    reason = watchdogFired.get() ?: stopReason ?: e.readable()
                } finally {
                    watchdog.cancel()
                    response.close()
                }
            }
        } finally {
            val duration = nowMs() - started
            val finalReason = watchdogFired.get() ?: stopReason ?: reason
            _stats.update {
                it.copy(
                    lastReason = finalReason,
                    history = (listOf(H_CameraSessionRecord(sessionId, duration, frames.get(), finalReason)) + it.history).take(20),
                )
            }
        }
        val why = watchdogFired.get() ?: reason
        if (stale) return End(EndKind.Stale, why)
        return if (frames.get() > 0) End(EndKind.Dropped, why) else End(EndKind.Failed, why)
    }

    private companion object {
        const val staleRetryMs = 2000L
    }
}

/**
 * Tells when video is piling up on the way (a slow line keeps delivering old frames). Each frame's lag is
 * the wall clock minus the robot's X-Frame-Time; the smallest lag of the session is the baseline, so a phone
 * clock a few seconds off cancels out. Three frames in a row more than [limitMs] above it = fall behind.
 */
class H_Lateness(private val limitMs: Long = 1500, private val inARow: Int = 3) {
    private var best = Long.MAX_VALUE
    private var count = 0

    fun late(lagMs: Long): Boolean {
        if (lagMs < best) best = lagMs
        count = if (lagMs - best > limitMs) count + 1 else 0
        return count >= inARow
    }
}
