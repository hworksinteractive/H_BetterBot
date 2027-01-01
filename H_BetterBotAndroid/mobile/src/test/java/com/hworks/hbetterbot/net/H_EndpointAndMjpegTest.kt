package com.hworks.hbetterbot.net

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream

class H_EndpointTest {
    @Test fun bareIpGetsSchemeAndPort() {
        assertEquals("http://192.168.1.20:8080/", H_Endpoint.parse("192.168.1.20").getOrThrow().toString())
        assertEquals("http://192.168.1.20:9000/", H_Endpoint.parse(" 192.168.1.20:9000/ ").getOrThrow().toString())
        assertEquals("http://192.168.1.20:8080/", H_Endpoint.parse("http://192.168.1.20:8080/remote?x=1").getOrThrow().toString())
    }

    @Test fun plainHttpOnlyOnPrivateNetworks() {
        assertTrue(H_Endpoint.parse("http://10.0.0.5:8080").isSuccess)
        assertTrue(H_Endpoint.parse("http://172.20.1.1").isSuccess)
        assertTrue(H_Endpoint.parse("http://robot.local:8080").isSuccess)
        assertFalse(H_Endpoint.parse("http://172.32.1.1").isSuccess)
        assertFalse(H_Endpoint.parse("http://example.com").isSuccess)
        assertFalse(H_Endpoint.parse("8.8.8.8").isSuccess)
        assertTrue(H_Endpoint.parse("https://robot.example.com").isSuccess)
        assertFalse(H_Endpoint.parse("").isSuccess)
    }

    @Test fun apiPaths() {
        val base = H_Endpoint.parse("192.168.1.20").getOrThrow()
        assertEquals("http://192.168.1.20:8080/api/camera/live", H_Endpoint.api(base, "camera/live").toString())
        assertEquals("http://192.168.1.20:8080/api/drive", H_Endpoint.drive(base).toString())
    }
}

class H_MjpegReaderTest {
    private fun goMultipart(boundary: String, frames: List<ByteArray>, withLength: Boolean = true, close: Boolean = true): ByteArray {
        // Byte-for-byte what Go's multipart.Writer produces: CRLF before every delimiter after the first.
        val out = ByteArrayOutputStream()
        frames.forEachIndexed { i, f ->
            if (i > 0) out.write("\r\n".toByteArray())
            out.write("--$boundary\r\n".toByteArray())
            if (withLength) out.write("Content-Length: ${f.size}\r\n".toByteArray())
            out.write("Content-Type: image/jpeg\r\n\r\n".toByteArray())
            out.write(f)
        }
        if (close) out.write("\r\n--$boundary--\r\n".toByteArray())
        return out.toByteArray()
    }

    private fun jpeg(n: Int) = byteArrayOf(0xFF.toByte(), 0xD8.toByte()) + ByteArray(n) { (it % 7).toByte() } + byteArrayOf(0xFF.toByte(), 0xD9.toByte())

    @Test fun readsFramesWithContentLength() {
        val frames = listOf(jpeg(10), jpeg(2000), jpeg(0))
        val reader = H_MjpegReader(ByteArrayInputStream(goMultipart("abc123", frames)), "abc123")
        frames.forEach { assertArrayEquals(it, reader.nextFrame()) }
        assertNull(reader.nextFrame())
    }

    @Test fun readsFramesWithoutContentLength() {
        val frames = listOf(jpeg(50), jpeg(5))
        val reader = H_MjpegReader(ByteArrayInputStream(goMultipart("b", frames, withLength = false)), "b")
        frames.forEach { assertArrayEquals(it, reader.nextFrame()) }
        assertNull(reader.nextFrame())
    }

    @Test fun cutStreamEndsCleanlyBetweenParts() {
        val reader = H_MjpegReader(ByteArrayInputStream(goMultipart("b", listOf(jpeg(3)), close = false)), "b")
        assertArrayEquals(jpeg(3), reader.nextFrame())
        assertNull(reader.nextFrame())
    }

    @Test(expected = java.io.EOFException::class)
    fun cutInsideAFrameIsAnError() {
        val bytes = goMultipart("b", listOf(jpeg(100)))
        H_MjpegReader(ByteArrayInputStream(bytes.copyOf(60)), "b").nextFrame()
    }

    @Test fun boundaryFromContentType() {
        assertEquals("f00d", H_MjpegReader.boundaryOf("multipart/x-mixed-replace; boundary=f00d"))
        assertEquals("q", H_MjpegReader.boundaryOf("multipart/x-mixed-replace;boundary=\"q\""))
        assertNull(H_MjpegReader.boundaryOf("image/jpeg"))
        assertNull(H_MjpegReader.boundaryOf(null))
    }
}
