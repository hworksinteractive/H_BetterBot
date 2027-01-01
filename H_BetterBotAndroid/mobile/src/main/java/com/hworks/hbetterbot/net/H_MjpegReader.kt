package com.hworks.hbetterbot.net

import java.io.BufferedInputStream
import java.io.ByteArrayOutputStream
import java.io.EOFException
import java.io.IOException
import java.io.InputStream

/**
 * Splits a multipart/x-mixed-replace body into JPEG frames. The robot (Go's multipart.Writer) sends
 * "--boundary", the part headers with a Content-Length, a blank line, then the JPEG bytes.
 * Without a Content-Length it falls back to scanning for the JPEG end marker.
 */
class H_MjpegReader(input: InputStream, boundary: String) {
    private val stream = BufferedInputStream(input, 64 * 1024)
    private val delimiter = "--$boundary"
    private val closing = "--$boundary--"

    /** The last frame's X-Frame-Time (unix ms, when the robot took it), or null if the robot sends none. */
    var frameTime: Long? = null
        private set

    /** The next frame, or null when the stream ended cleanly. */
    fun nextFrame(): ByteArray? {
        // Skip to the next delimiter line (also skips the CRLF that ends the previous part).
        while (true) {
            val line = readLine() ?: return null
            if (line == closing) return null
            if (line == delimiter) break
            if (line.length > MAX_LINE) throw IOException("camera stream is not multipart")
        }
        var length = -1
        frameTime = null
        while (true) {
            val header = readLine() ?: throw EOFException("camera stream ended inside a part header")
            if (header.isEmpty()) break
            val colon = header.indexOf(':')
            if (colon <= 0) continue
            val name = header.substring(0, colon).trim()
            val value = header.substring(colon + 1).trim()
            if (name.equals("Content-Length", ignoreCase = true)) length = value.toIntOrNull() ?: -1
            if (name.equals("X-Frame-Time", ignoreCase = true)) frameTime = value.toLongOrNull()
        }
        if (length > MAX_FRAME) throw IOException("camera frame too large ($length bytes)")
        return if (length >= 0) readExactly(length) else readUntilJpegEnd()
    }

    private fun readExactly(length: Int): ByteArray {
        val out = ByteArray(length)
        var read = 0
        while (read < length) {
            val n = stream.read(out, read, length - read)
            if (n < 0) throw EOFException("camera stream ended inside a frame")
            read += n
        }
        return out
    }

    private fun readUntilJpegEnd(): ByteArray {
        val out = ByteArrayOutputStream(64 * 1024)
        var previous = -1
        while (true) {
            val b = stream.read()
            if (b < 0) throw EOFException("camera stream ended inside a frame")
            out.write(b)
            if (previous == 0xFF && b == 0xD9) return out.toByteArray()
            if (out.size() > MAX_FRAME) throw IOException("camera frame too large")
            previous = b
        }
    }

    /** One ASCII line without its CR LF; null at end of stream. */
    private fun readLine(): String? {
        val sb = StringBuilder()
        while (true) {
            val b = stream.read()
            if (b < 0) return if (sb.isEmpty()) null else sb.toString()
            if (b == '\n'.code) {
                if (sb.isNotEmpty() && sb[sb.length - 1] == '\r') sb.setLength(sb.length - 1)
                return sb.toString()
            }
            sb.append(b.toChar())
            if (sb.length > MAX_LINE) return sb.toString()
        }
    }

    companion object {
        const val MAX_LINE = 1024
        const val MAX_FRAME = 4 * 1024 * 1024

        /** The boundary from a Content-Type such as `multipart/x-mixed-replace; boundary=abc`. */
        fun boundaryOf(contentType: String?): String? {
            if (contentType == null || !contentType.startsWith("multipart/", ignoreCase = true)) return null
            return contentType.split(';')
                .map { it.trim() }
                .firstOrNull { it.startsWith("boundary=", ignoreCase = true) }
                ?.substringAfter('=')
                ?.trim('"')
                ?.takeIf { it.isNotEmpty() }
        }
    }
}
