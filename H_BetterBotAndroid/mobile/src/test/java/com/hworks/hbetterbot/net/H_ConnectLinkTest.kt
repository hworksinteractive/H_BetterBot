package com.hworks.hbetterbot.net

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The robot's connect code: what it may carry, and what is refused before the user is even asked. */
class H_ConnectLinkTest {
    private val key = "0123456789ABCDEF0123456789abcdef0123456789abcdef0123456789abcdef"

    @Test fun readsTheRobotsOwnLink() {
        // exactly what the robot's System page makes (url.Values.Encode, keys in order)
        val link = H_ConnectLink.parse(
            "hbetterbot://connect?home=http%3A%2F%2F192.168.1.20%3A8080&key=$key&name=S20&remote=https%3A%2F%2Frelay.example.org%2Frobot&v=1"
        ).getOrThrow()
        assertEquals("S20", link.name)
        assertEquals("http://192.168.1.20:8080/", link.home.toString())
        assertEquals("https://relay.example.org/robot/", link.relay!!.base.toString())
        assertEquals("the key is kept in lower case", key.lowercase(), link.relay!!.key)
        assertFalse(link.toString().contains(link.relay!!.key))
    }

    @Test fun aLinkWithoutARelayIsHomeOnly() {
        val link = H_ConnectLink.parse("hbetterbot://connect?v=1&name=&home=http%3A%2F%2F192.168.1.20%3A8080").getOrThrow()
        assertNull(link.relay)
        assertEquals("no name: the screens show a plain one", "", link.name)
    }

    @Test fun refusesWhatItMustNot() {
        val home = "home=http%3A%2F%2F192.168.1.20%3A8080"
        val bad = mapOf(
            "another app's link" to "https://example.org/connect?v=1&$home",
            "a newer code" to "hbetterbot://connect?v=2&$home",
            "no home" to "hbetterbot://connect?v=1",
            "plain http to the internet" to "hbetterbot://connect?v=1&home=http%3A%2F%2Fexample.org",
            "a home address on the internet" to "hbetterbot://connect?v=1&home=https%3A%2F%2Fexample.org",
            "a relay without its key" to "hbetterbot://connect?v=1&$home&remote=https%3A%2F%2Frelay.example.org",
            "a key without its relay" to "hbetterbot://connect?v=1&$home&key=$key",
            "a relay over plain http" to "hbetterbot://connect?v=1&$home&remote=http%3A%2F%2F10.0.0.5&key=$key",
            "a short key" to "hbetterbot://connect?v=1&$home&remote=https%3A%2F%2Frelay.example.org&key=abcd",
            "a key that isn't hex" to "hbetterbot://connect?v=1&$home&remote=https%3A%2F%2Frelay.example.org&key=${"z".repeat(64)}",
        )
        for ((why, text) in bad) {
            val r = H_ConnectLink.parse(text)
            assertTrue(why, r.isFailure)
            assertTrue("$why: says why", !r.exceptionOrNull()?.message.isNullOrBlank())
        }
    }

    @Test fun aTestBuildTakesTheMocksPlainRelay() {
        val text = "hbetterbot://connect?v=1&home=http%3A%2F%2F10.0.2.2%3A18090&remote=http%3A%2F%2F10.0.2.2%3A18090%2Frelay&key=$key"
        assertTrue("a release build refuses it", H_ConnectLink.parse(text).isFailure)
        assertEquals("http://10.0.2.2:18090/relay/", H_ConnectLink.parse(text, testRelay = true).getOrThrow().relay!!.base.toString())
    }

    @Test fun aLongNameIsCut() {
        val link = H_ConnectLink.parse("hbetterbot://connect?v=1&home=192.168.1.20&name=${"a".repeat(80)}").getOrThrow()
        assertEquals(40, link.name.length)
        assertEquals("a bare address gets the robot's port", "http://192.168.1.20:8080/", link.home.toString())
    }

    @Test fun whatAConfirmedRobotChanges() {
        val home = "http://192.168.1.20:8080"
        val relayUrl = "https://relay.example.org/robot/"
        fun link(q: String) = H_ConnectLink.parse("hbetterbot://connect?v=1&home=192.168.1.20$q").getOrThrow()
        val withRelay = link("&remote=https%3A%2F%2Frelay.example.org%2Frobot&key=$key")
        val plain = link("")
        assertEquals(H_ConnectChange.First, H_ConnectChange.of(null, null, null, withRelay))
        assertEquals(H_ConnectChange.Same, H_ConnectChange.of(home, relayUrl, key.lowercase(), withRelay))
        assertEquals(H_ConnectChange.NewKey, H_ConnectChange.of(home, relayUrl, "0".repeat(64), withRelay))
        assertEquals(H_ConnectChange.RelayAdded, H_ConnectChange.of(home, null, null, withRelay))
        assertEquals(H_ConnectChange.RelayChanged, H_ConnectChange.of(home, "https://old.example.org/", "0".repeat(64), withRelay))
        assertEquals("a code without a relay keeps the saved one (a relay can hand out its own key)", H_ConnectChange.Same, H_ConnectChange.of(home, relayUrl, key, plain))
        assertEquals(H_ConnectChange.OtherRobot, H_ConnectChange.of("http://192.168.1.30:8080", null, null, plain))
        // the same robot, only its address is new
        assertEquals(H_ConnectChange.HomeChanged, H_ConnectChange.of("http://192.168.1.30:8080", null, null, plain, sameRobot = true))
        assertTrue(H_ConnectChange.HomeChanged.signsInAgain)
        assertFalse(H_ConnectChange.First.signsInAgain || H_ConnectChange.Same.signsInAgain)
        assertEquals("a robot found on the Wi-Fi keeps the saved relay", H_ConnectChange.Same, H_ConnectChange.of(home, relayUrl, key, plain))
        assertFalse(H_ConnectChange.NewKey.signsInAgain)
        assertTrue(H_ConnectChange.RelayChanged.signsInAgain && H_ConnectChange.RelayAdded.signsInAgain && H_ConnectChange.OtherRobot.signsInAgain)
    }

    @Test fun aRobotSetUpAwayWithOnlyItsRelay() {
        // the portal hands out only the relay's link: with no robot saved it sets one up with no home address
        val relay = H_RelayLink.parse("https://example.com/hbetterbot/connect?key=$key").getOrThrow()
        val relayUrl = relay.base.toString()
        val away = H_ConnectLink("", null, relay)
        assertEquals(H_ConnectChange.First, H_ConnectChange.of(null, null, null, away))
        assertEquals("the same link again", H_ConnectChange.Same, H_ConnectChange.of(null, relayUrl, key.lowercase(), away))
        assertEquals(H_ConnectChange.NewKey, H_ConnectChange.of(null, relayUrl, "0".repeat(64), away))
        assertEquals(H_ConnectChange.RelayChanged, H_ConnectChange.of(null, "https://old.example.org/", key.lowercase(), away))
        // at home the robot's code (or the search, or a typed address) adds the home address: the password once more
        val code = H_ConnectLink.parse("hbetterbot://connect?v=1&home=192.168.1.20&remote=https%3A%2F%2Fexample.com%2Fhbetterbot&key=$key").getOrThrow()
        assertEquals(H_ConnectChange.HomeAdded, H_ConnectChange.of(null, relayUrl, key.lowercase(), code))
        assertEquals(H_ConnectChange.HomeAdded, H_ConnectChange.of(null, relayUrl, key.lowercase(), H_ConnectLink("", code.home, null)))
        assertTrue(H_ConnectChange.HomeAdded.signsInAgain)
    }

    @Test fun aRelaysOwnLink() {
        val kit = H_RelayLink.parse("https://relay.example.org/connect?key=$key").getOrThrow()
        assertEquals("the relay kit serves the robot at its root", "https://relay.example.org/", kit.base.toString())
        assertEquals(key.lowercase(), kit.key)
        val portal = H_RelayLink.parse(" https://example.com/hbetterbot/connect?key=$key ").getOrThrow()
        assertEquals("a relay under a path keeps it, the same as a code's remote", "https://example.com/hbetterbot/", portal.base.toString())
        val code = H_ConnectLink.parse("hbetterbot://connect?v=1&home=192.168.1.20&remote=https%3A%2F%2Fexample.com%2Fhbetterbot&key=$key").getOrThrow()
        assertEquals("both ways give the same saved relay", code.relay!!.base, portal.base)
        assertTrue(H_RelayLink.looksLikeOne("https://example.com/hbetterbot/connect/?key=abc"))
        assertFalse(H_RelayLink.looksLikeOne("https://example.com/hbetterbot/connect"))
        assertTrue("the address bar's copy, key cut off", H_RelayLink.missingKey("https://example.com/hbetterbot/connect"))
        assertTrue(H_RelayLink.missingKey("https://example.com/hbetterbot/connect?key="))
        assertFalse(H_RelayLink.missingKey("https://example.com/hbetterbot/connect?key=$key"))
        assertFalse(H_RelayLink.missingKey("https://example.com/hbetterbot"))
        assertFalse(H_RelayLink.missingKey("hello"))
        assertFalse(H_RelayLink.looksLikeOne("https://example.com/other?key=$key"))
        assertFalse(H_RelayLink.looksLikeOne("hbetterbot://connect?v=1&home=192.168.1.20"))
        assertEquals(H_ConnectLink.RELAY_NOT_SECURE, H_RelayLink.parse("http://203.0.113.7/connect?key=$key").exceptionOrNull()?.message)
        assertEquals(H_RelayLink.INCOMPLETE, H_RelayLink.parse("https://example.com/connect?key=short").exceptionOrNull()?.message)
        assertTrue("debug builds take a plain-http relay at home", H_RelayLink.parse("http://10.0.2.2:18096/relay/connect?key=$key", testRelay = true).isSuccess)
    }
}
