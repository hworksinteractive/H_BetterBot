package com.hworks.hbetterbot.update

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.SocketPolicy
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.security.MessageDigest
import java.util.concurrent.TimeUnit

class H_UpdatesTest {
    @Test fun comparesVersionsLikePeopleDo() {
        assertTrue(H_Updates.isNewer("1.0.1", "1.0.0"))
        assertTrue(H_Updates.isNewer("v1.10.0", "1.9.2"))
        assertTrue(H_Updates.isNewer("2.0", "1.99.99"))
        assertFalse(H_Updates.isNewer("1.0.0", "1.0.0"))
        assertFalse(H_Updates.isNewer("1.0.0", "1.0.0-debug"))
        assertFalse(H_Updates.isNewer("0.9.9", "1.0.0"))
        assertFalse("a garbled tag is never an update", H_Updates.isNewer("latest", "1.0.0"))
    }

    @Test fun readsTheChecksumFile() {
        val a = "a".repeat(64)
        val b = "B".repeat(64)
        val sums = "$a  H_BetterBot-1.0.1-win-x64.zip\n$b *H_BetterBot-1.0.1.apk\nnot a line\n"
        assertEquals("b".repeat(64), H_Updates.sumFor(sums, "H_BetterBot-1.0.1.apk"))
        assertEquals(a, H_Updates.sumFor(sums, "H_BetterBot-1.0.1-win-x64.zip"))
        assertNull(H_Updates.sumFor(sums, "H_BetterBot-1.0.1"))
        assertNull("a short hash is no hash", H_Updates.sumFor("abc  x.apk", "x.apk"))
    }

    @Test fun aBuildWithoutARepoNeverAsks() = runBlocking {
        val u = H_Updates(OkHttpClient(), repo = "", installed = "1.0.0")
        assertFalse(u.enabled)
        assertNull(u.newer())
    }

    private fun release(server: MockWebServer, tag: String, extra: String = "") = """{"tag_name":"$tag","body":"Fixes","html_url":"https://example.org/r",$extra
        "assets":[{"name":"H_BetterBot-${tag.removePrefix("v")}.apk","size":4,"browser_download_url":"${server.url("/apk")}"},
                  {"name":"SHA256SUMS","size":100,"browser_download_url":"${server.url("/sums")}"}]}"""

    @Test fun aCheckWithoutAnAnswerIsAskedOnceMore() = runBlocking {
        val server = MockWebServer().apply { start() }
        val u = H_Updates(H_Updates.client().newBuilder().readTimeout(300, TimeUnit.MILLISECONDS).build(), "owner/hbb", "1.0.0",
            apiBase = server.url("/").toString().trimEnd('/'))
        val silent = MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE)
        server.enqueue(silent)
        server.enqueue(MockResponse().setBody(release(server, "v1.0.1")))
        assertEquals("1.0.1", u.newer()?.version)
        assertEquals(2, server.requestCount)

        // nothing both times: then it really can't be reached
        repeat(2) { server.enqueue(silent) }
        try { u.newer(); fail("no exception") } catch (e: java.io.IOException) { assertFalse(e is H_Updates.H_GitHubAnswer) }
        assertEquals(4, server.requestCount)

        // an answer is an answer, also a bad one
        server.enqueue(MockResponse().setResponseCode(404))
        try { u.newer(); fail("no exception") } catch (e: H_Updates.H_GitHubAnswer) { assertEquals(404, e.code) }
        assertEquals(5, server.requestCount)
        server.shutdown()
    }

    @Test fun theNextCheckNeverWaitsOnAnOldConnection() = runBlocking {
        val server = MockWebServer().apply { start() }
        val u = H_Updates(H_Updates.client(), "owner/hbb", "1.0.0", apiBase = server.url("/").toString().trimEnd('/'))
        repeat(2) {
            server.enqueue(MockResponse().setBody(release(server, "v1.0.0")))
            assertNull(u.newer())
            assertEquals("a connection of its own", 0, server.takeRequest().sequenceNumber)
        }
        server.shutdown()
    }

    @Test fun findsANewerReleaseAndChecksTheDownload() = runBlocking {
        val server = MockWebServer().apply { start() }
        val apk = byteArrayOf(1, 2, 3, 4)
        val hex = MessageDigest.getInstance("SHA-256").digest(apk).joinToString("") { "%02x".format(it) }
        val u = H_Updates(OkHttpClient(), "owner/hbb", "1.0.0", apiBase = server.url("/").toString().trimEnd('/'))
        server.enqueue(MockResponse().setBody(release(server, "v1.0.1")))
        val r = u.newer()!!
        assertEquals("/repos/owner/hbb/releases/latest", server.takeRequest().path)
        assertEquals("1.0.1", r.version)
        assertEquals("Fixes", r.notes)

        val dir = kotlin.io.path.createTempDirectory("hbb").toFile()
        server.enqueue(MockResponse().setBody("$hex  H_BetterBot-1.0.1.apk\n"))
        server.enqueue(MockResponse().setBody(okio.Buffer().write(apk)))
        val file = u.download(dir, r) { }
        assertTrue(file.readBytes().contentEquals(apk))

        // a file that doesn't match its checksum is deleted, never handed to the installer
        server.enqueue(MockResponse().setBody("${"0".repeat(64)}  H_BetterBot-1.0.1.apk\n"))
        server.enqueue(MockResponse().setBody(okio.Buffer().write(apk)))
        try { u.download(dir, r) { }; fail("no exception") } catch (e: java.io.IOException) { assertTrue(e.message!!.contains("checksum")) }
        assertFalse(java.io.File(dir, "H_BetterBot-1.0.1.apk").exists())
        server.shutdown()
    }

    @Test fun aCancelledDownloadStopsAtOnceAndLeavesNoFile() = runBlocking {
        val server = MockWebServer().apply { start() }
        val apk = ByteArray(2_000_000) { it.toByte() }
        val hex = MessageDigest.getInstance("SHA-256").digest(apk).joinToString("") { "%02x".format(it) }
        val u = H_Updates(OkHttpClient(), "owner/hbb", "1.0.0", apiBase = server.url("/").toString().trimEnd('/'))
        server.enqueue(MockResponse().setBody(release(server, "v1.0.1")))
        val r = u.newer()!!
        val dir = kotlin.io.path.createTempDirectory("hbb").toFile()
        server.enqueue(MockResponse().setBody("$hex  H_BetterBot-1.0.1.apk\n"))
        // about 3 s for the whole file, so Cancel lands in the middle
        server.enqueue(MockResponse().setBody(okio.Buffer().write(apk)).throttleBody(64 * 1024, 100, TimeUnit.MILLISECONDS))
        val last = java.util.concurrent.atomic.AtomicReference(0f) // written on the download thread
        val job = launch(Dispatchers.IO) { u.download(dir, r) { last.set(it) } }
        while (last.get() == 0f) delay(20)
        job.cancelAndJoin()
        val atCancel = last.get()
        delay(400)
        assertTrue("it stopped near where Cancel came ($atCancel)", atCancel < 0.5f)
        assertEquals("no progress after Cancel", atCancel, last.get())
        assertTrue("nothing is left in the folder", dir.listFiles()!!.isEmpty())
        server.shutdown()
    }

    @Test fun aCancelledDownloadOnAStalledLineEndsAtOnceAndNeverDeletesTheNextOne() = runBlocking {
        val server = MockWebServer().apply { start() }
        val apk = ByteArray(300_000) { (it * 7).toByte() }
        val hex = MessageDigest.getInstance("SHA-256").digest(apk).joinToString("") { "%02x".format(it) }
        val u = H_Updates(OkHttpClient(), "owner/hbb", "1.0.0", apiBase = server.url("/").toString().trimEnd('/'))
        server.enqueue(MockResponse().setBody(release(server, "v1.0.1")))
        val r = u.newer()!!
        val dir = kotlin.io.path.createTempDirectory("hbb").toFile()
        // the first download: one piece, then the line stalls for 5 s; the second comes at full speed
        server.enqueue(MockResponse().setBody("$hex  H_BetterBot-1.0.1.apk\n"))
        server.enqueue(MockResponse().setBody(okio.Buffer().write(apk)).throttleBody(64 * 1024, 5, TimeUnit.SECONDS))
        server.enqueue(MockResponse().setBody("$hex  H_BetterBot-1.0.1.apk\n"))
        server.enqueue(MockResponse().setBody(okio.Buffer().write(apk)))
        val seen = java.util.concurrent.atomic.AtomicReference(0f)
        val first = launch(Dispatchers.IO) { u.download(dir, r) { seen.set(it) } }
        while (seen.get() == 0f) delay(20)
        first.cancel()
        val file = u.download(dir, r) { } // Cancel, then Update now straight away
        withTimeout(1500) { first.join() } // the stalled read ended with the cancel, not with the next piece
        assertTrue("the second download's file is still there", file.exists())
        assertTrue(file.readBytes().contentEquals(apk))
        assertEquals(listOf("H_BetterBot-1.0.1.apk"), dir.listFiles()!!.map { it.name })
        server.shutdown()
    }

    @Test fun ignoresTheSameVersionAndPrereleases() = runBlocking {
        val server = MockWebServer().apply { start() }
        val u = H_Updates(OkHttpClient(), "owner/hbb", "1.0.1", apiBase = server.url("/").toString().trimEnd('/'))
        server.enqueue(MockResponse().setBody(release(server, "v1.0.1")))
        assertNull(u.newer())
        server.enqueue(MockResponse().setBody(release(server, "v1.1.0", "\"prerelease\":true,")))
        assertNull(u.newer())
        server.shutdown()
    }
}
