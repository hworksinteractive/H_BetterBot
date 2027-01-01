package com.hworks.hbetterbot.media

import android.graphics.BitmapFactory
import android.graphics.Paint
import android.graphics.Rect
import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaFormat
import android.media.MediaMuxer
import android.os.ParcelFileDescriptor
import android.view.Surface
import java.io.IOException

/**
 * Writes the camera's frames into an MP4 (H.264, no sound: the robot's camera has none). Each frame is drawn onto the
 * encoder's input surface the moment it arrives, so the surface stamps it with the real time and the video keeps the
 * camera's timing even when its frame rate wanders. Every way out must go through [finish]: an MP4 that was never
 * finished has no index and does not play.
 */
class H_VideoRecorder(private val pfd: ParcelFileDescriptor, firstJpeg: ByteArray) {
    val width: Int
    val height: Int
    private val codec: MediaCodec
    private val surface: Surface
    private val muxer: MediaMuxer
    private val drainer: Thread
    private val lock = Any()
    private val paint = Paint(Paint.FILTER_BITMAP_FLAG)
    private var finished = false
    private var frames = 0
    // written by the drain thread only, read after it ended
    private var track = -1
    private var started = false
    private var samples = 0
    private var firstUs = -1L
    private var lastUs = 0L
    @Volatile private var failed: Throwable? = null

    init {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(firstJpeg, 0, firstJpeg.size, bounds)
        if (bounds.outWidth < 16 || bounds.outHeight < 16) throw IOException("the camera's picture can't be read")
        // the encoder wants even sizes; a later frame of another size is scaled into this one
        width = bounds.outWidth and 1.inv()
        height = bounds.outHeight and 1.inv()
        val format = MediaFormat.createVideoFormat(MediaFormat.MIMETYPE_VIDEO_AVC, width, height).apply {
            setInteger(MediaFormat.KEY_COLOR_FORMAT, MediaCodecInfo.CodecCapabilities.COLOR_FormatSurface)
            setInteger(MediaFormat.KEY_BIT_RATE, (width * height * 4).coerceIn(500_000, 4_000_000))
            setInteger(MediaFormat.KEY_FRAME_RATE, 10)
            setInteger(MediaFormat.KEY_I_FRAME_INTERVAL, 2)
        }
        val c = MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_VIDEO_AVC)
        var s: Surface? = null
        try {
            c.configure(format, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
            s = c.createInputSurface()
            c.start()
            muxer = MediaMuxer(pfd.fileDescriptor, MediaMuxer.OutputFormat.MUXER_OUTPUT_MPEG_4)
        } catch (e: Exception) {
            s?.release()
            c.release()
            throw IOException("this phone can't record video: ${e.message}", e)
        }
        codec = c
        surface = s
        drainer = Thread(::drain, "H video").apply { start() }
    }

    /** Draws one frame into the video. Off the main thread; frames that can't be decoded are skipped. Throws once the encoder has given up. */
    fun add(jpeg: ByteArray) {
        failed?.let { throw IOException("the phone's video encoder stopped", it) }
        val bitmap = BitmapFactory.decodeByteArray(jpeg, 0, jpeg.size) ?: return
        synchronized(lock) {
            if (!finished) {
                val canvas = surface.lockHardwareCanvas()
                try {
                    canvas.drawBitmap(bitmap, null, Rect(0, 0, width, height), paint)
                } finally {
                    surface.unlockCanvasAndPost(canvas)
                }
                frames++
            }
        }
        bitmap.recycle()
    }

    /** Ends the file and returns its length in ms. Throws when nothing playable was written. A second call does nothing. */
    fun finish(): Long {
        synchronized(lock) {
            if (finished) return lastUs / 1000
            finished = true
        }
        runCatching { codec.signalEndOfInputStream() }
        drainer.join(5000)
        var problem = failed?.let { it.message ?: it.javaClass.simpleName }
        runCatching { codec.stop() }
        codec.release()
        surface.release()
        if (samples == 0 && problem == null) problem = "no frames were recorded"
        try {
            if (started) muxer.stop()
        } catch (e: Exception) {
            problem = problem ?: "the video could not be ended (${e.message})"
        }
        runCatching { muxer.release() }
        runCatching { pfd.close() }
        problem?.let { throw IOException(it) }
        return lastUs / 1000
    }

    private fun drain() {
        val info = MediaCodec.BufferInfo()
        try {
            while (true) {
                val index = codec.dequeueOutputBuffer(info, 10_000)
                if (index == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                    track = muxer.addTrack(codec.outputFormat)
                    muxer.start()
                    started = true
                } else if (index >= 0) {
                    val config = info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG != 0
                    if (!config && info.size > 0 && started) {
                        if (firstUs < 0) firstUs = info.presentationTimeUs
                        // the surface stamps frames with the phone's clock: the video starts at 0
                        val at = (info.presentationTimeUs - firstUs).coerceAtLeast(lastUs)
                        val buffer = codec.getOutputBuffer(index)!!
                        buffer.position(info.offset)
                        buffer.limit(info.offset + info.size)
                        info.set(info.offset, info.size, at, info.flags)
                        muxer.writeSampleData(track, buffer, info)
                        lastUs = at
                        samples++
                    }
                    codec.releaseOutputBuffer(index, false)
                    if (info.flags and MediaCodec.BUFFER_FLAG_END_OF_STREAM != 0) return
                }
            }
        } catch (e: Exception) {
            failed = e
        }
    }
}
