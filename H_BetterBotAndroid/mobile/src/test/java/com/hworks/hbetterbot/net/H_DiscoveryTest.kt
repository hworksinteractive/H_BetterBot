package com.hworks.hbetterbot.net

import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class H_DiscoveryTest {
    @Test fun searchesTheWholeSlash24ButNotItself() {
        val hosts = H_Discovery.hostsAround("192.168.1.37")
        assertEquals(253, hosts.size)
        assertEquals("192.168.1.1", hosts.first())
        assertEquals("192.168.1.254", hosts.last())
        assertFalse("192.168.1.37" in hosts)
        assertTrue(H_Discovery.hostsAround("not an address").isEmpty())
    }

    @Test fun findsOnlyOurRobots() = runBlocking {
        val robot = MockWebServer()
        val fresh = MockWebServer()
        val stranger = MockWebServer()
        val other = MockWebServer()
        robot.dispatcher = answer("""{"needsPassword":false,"product":"H Better Bot","version":"1.0.0"}""")
        fresh.dispatcher = answer("""{"needsPassword":true,"product":"H Better Bot","version":"1.6.6"}""")
        stranger.dispatcher = answer("""{"needsPassword":true,"product":"","version":"0.3.0"}""")
        other.dispatcher = answer("""{"hello":"router page"}""")
        listOf(robot, fresh, stranger, other).forEach { it.start() }
        val d = H_Discovery(OkHttpClient())

        val found = d.scan(listOf(other.url("/"), stranger.url("/"), fresh.url("/"), robot.url("/")))
        assertEquals(setOf(robot.url("/"), fresh.url("/")), found.map { it.base }.toSet())
        assertEquals("1.0.0", found.first { it.base == robot.url("/") }.version)
        assertTrue("a new robot without a password yet", found.first { it.base == fresh.url("/") }.needsPassword)
        assertNull("another program at the robot's address", d.probe(stranger.url("/")))
        assertNull(d.probe(other.url("/")))
        listOf(robot, fresh, stranger, other).forEach { it.shutdown() }
    }

    @Test fun aSecondSearchStillFindsARobotThatClosedTheConnection() = runBlocking {
        // the robot closes a kept-alive connection (idle, or restarted): the next search must still find it
        val robot = MockWebServer()
        val status = """{"needsPassword":false,"product":"H Better Bot","version":"1.0.0"}"""
        robot.enqueue(MockResponse().setBody(status).setSocketPolicy(okhttp3.mockwebserver.SocketPolicy.SHUTDOWN_OUTPUT_AT_END))
        robot.enqueue(MockResponse().setBody(status))
        robot.start()
        val d = H_Discovery(OkHttpClient())
        assertNotNull(d.probe(robot.url("/")))
        assertNotNull("found again", d.probe(robot.url("/")))
        robot.shutdown()
    }

    private fun answer(body: String) = object : Dispatcher() {
        override fun dispatch(request: RecordedRequest) =
            if (request.path == "/api/robot") MockResponse().setBody(body) else MockResponse().setResponseCode(404)
    }
}
