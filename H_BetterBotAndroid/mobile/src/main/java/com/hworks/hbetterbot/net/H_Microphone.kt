package com.hworks.hbetterbot.net

import android.annotation.SuppressLint
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.MediaRecorder
import android.media.audiofx.NoiseSuppressor

/** An open microphone: 16-bit mono sound at 16 kHz. */
interface H_Microphone {
    /** Waits for sound and answers how many bytes it put into [into]; below 1 = the microphone is gone. */
    fun read(into: ByteArray): Int
    fun close()
}

/** The phone's microphone. Its loudness is left as it is: the robot evens it out and takes its own sound out of it. */
class H_PhoneMicrophone private constructor(private val record: AudioRecord) : H_Microphone {
    private val quieter = if (NoiseSuppressor.isAvailable()) NoiseSuppressor.create(record.audioSessionId) else null

    init { quieter?.enabled = true }

    override fun read(into: ByteArray): Int = record.read(into, 0, into.size)

    override fun close() {
        quieter?.release()
        record.release()
    }

    companion object {
        const val RATE = 16000

        /** Null when Android doesn't give it, e.g. during a call. The caller has asked for the permission. */
        @SuppressLint("MissingPermission")
        fun open(): H_Microphone? {
            val least = AudioRecord.getMinBufferSize(RATE, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT)
            val record = try {
                AudioRecord(MediaRecorder.AudioSource.VOICE_RECOGNITION, RATE, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT, maxOf(least, RATE / 5))
            } catch (e: RuntimeException) { // no permission, no such microphone
                return null
            }
            if (record.state == AudioRecord.STATE_INITIALIZED) {
                try {
                    record.startRecording()
                    if (record.recordingState == AudioRecord.RECORDSTATE_RECORDING) return H_PhoneMicrophone(record)
                } catch (e: IllegalStateException) { /* in use by another app */ }
            }
            record.release()
            return null
        }
    }
}
