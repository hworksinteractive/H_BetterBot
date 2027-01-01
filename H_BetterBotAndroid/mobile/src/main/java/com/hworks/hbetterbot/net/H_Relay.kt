package com.hworks.hbetterbot.net

import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import java.io.IOException

/**
 * The user's own relay on their own server: the robot's API under [base], opened with [key]. The key goes in the
 * X-Relay-Key header, and only to requests below [base].
 */
data class H_Relay(val base: HttpUrl, val key: String) {
    override fun toString() = "H_Relay($base)" // never the key, not even in a log line
}

/** The relay refused this phone's key: it was changed on the robot, or the code was scanned for another robot. */
class H_RelayException(message: String = RELAY_REFUSED) : IOException(message)

const val RELAY_REFUSED = "Your relay doesn't accept this phone's key anymore. In Settings, tap Scan a new code and paste the relay's current link, " +
    "or scan the robot's code at home."
const val RELAY_NO_ROBOT = "The robot isn't connected to your relay right now. It reconnects by itself while it's on and online."

/** Why the robot can't be reached right now. Home picks its words from it; the relay turning this phone away is told apart (relayProblem). */
enum class H_Offline {
    /** The home address gave no answer. */
    Home,
    /** The relay answers, but the robot's tunnel to it is down. */
    RelayNoRobot,
    /** Through the relay: neither the home address nor the relay answered. */
    Relay,
    /** The robot answered, but with an error. */
    RobotError,
    /** Too many wrong passwords were typed: the robot makes this phone wait before it may sign in again. */
    SignInWaits,
    /** A robot that isn't this phone's answers at the home address: nothing was sent to it. */
    OtherRobot;

    companion object {
        fun of(e: Throwable, away: Boolean): H_Offline = when {
            e is H_OtherRobotException -> OtherRobot
            e is H_ApiException && e.noRobot -> RelayNoRobot
            e is H_ApiException && e.status == 429 -> SignInWaits
            e is H_ApiException -> RobotError
            away -> Relay
            else -> Home
        }
    }
}

/**
 * A robot to connect: its name ("" = none), its home address and its relay, as the robot's QR code carries them:
 * `hbetterbot://connect?v=1&name=..&home=..&remote=..&key=..`, never the password. A scanned code is untrusted until the
 * user has seen and confirmed both addresses. [home] null = a relay's own link on a phone with no robot saved (set up
 * away from home): the app goes through the relay until the robot's code adds the home address.
 */
data class H_ConnectLink(val name: String, val home: HttpUrl?, val relay: H_Relay?) {
    override fun toString() = "H_ConnectLink($name, $home, ${relay?.base})"

    companion object {
        const val SCHEME = "hbetterbot"
        private const val PREFIX = "$SCHEME://connect"

        const val NOT_OURS = "That is not an H Better Bot code."
        const val INCOMPLETE = "This code is incomplete. Open System > Connect a phone or computer on the robot's page and scan again."
        const val NEWER = "This code is from a newer H Better Bot. Update this app, then scan again."
        const val NOT_HOME = "This code points to an address on the internet, not to a robot at home. The app won't use it. " +
            "Open the robot's page at home and scan the code there."
        const val RELAY_NOT_SECURE = "The relay address in this code is not secure, so the app won't use it. Set the relay up again and scan a fresh code."

        /** Text that is meant to be one of our links (the scanner keeps looking at anything else). */
        fun looksLikeOurs(text: String) = text.trim().startsWith(PREFIX, ignoreCase = true)

        /** [testRelay]: debug builds also take a plain-http relay on the home network (the mock robot's). */
        fun parse(text: String, testRelay: Boolean = false): Result<H_ConnectLink> = runCatching {
            val t = text.trim()
            if (!looksLikeOurs(t)) fail(NOT_OURS)
            // OkHttp only reads http(s) URLs, so the query is read through a stand-in address.
            val q = ("https://link.invalid/" + t.substring(PREFIX.length).trimStart('/')).toHttpUrlOrNull() ?: fail(INCOMPLETE)
            when (q.queryParameter("v")) {
                "1" -> {}
                null -> fail(INCOMPLETE)
                else -> fail(NEWER)
            }

            val home = H_Endpoint.parse(q.queryParameter("home").orEmpty()).getOrElse {
                if (q.queryParameter("home").isNullOrBlank()) fail(INCOMPLETE) else fail(NOT_HOME)
            }
            // the robot itself only ever puts its home-network address here; anything else is not from the robot
            if (!H_Endpoint.isPrivateHost(home.host)) fail(NOT_HOME)
            val remote = q.queryParameter("remote")?.takeIf { it.isNotBlank() }
            val key = q.queryParameter("key")?.takeIf { it.isNotBlank() }
            if ((remote == null) != (key == null)) fail(INCOMPLETE)

            val relay = if (remote != null && key != null) {
                val base = H_Endpoint.parse(remote, keepPath = true).getOrElse { fail(RELAY_NOT_SECURE) }
                if (base.scheme != "https" && !(testRelay && H_Endpoint.isPrivateHost(base.host))) fail(RELAY_NOT_SECURE)
                if (!key.matches(Regex("[0-9a-fA-F]{32,128}"))) fail(INCOMPLETE)
                H_Relay(base, key.lowercase())
            } else null

            H_ConnectLink(q.queryParameter("name").orEmpty().trim().take(40), home, relay)
        }

        private fun fail(message: String): Nothing = throw IllegalArgumentException(message)
    }
}

/**
 * A relay's own connect link, `https://<relay>/connect?key=..`: the relay kit's setup.sh prints it, and a relay with a key
 * per person hands one to each of them. It has no home address, so it only adds a relay to the robot this phone already has.
 */
object H_RelayLink {
    const val INCOMPLETE = "This relay link is incomplete. Copy the whole link and paste it again."

    /** An http(s) address whose last path part is "connect" and that carries a key. */
    fun looksLikeOne(text: String): Boolean {
        val u = text.trim().toHttpUrlOrNull()
        return u != null && u.pathSegments.lastOrNull { it.isNotEmpty() } == "connect" && u.queryParameter("key") != null
    }

    /** A relay's connect address with its key cut off, as a browser's address bar shows it once the link was opened. */
    fun missingKey(text: String): Boolean {
        val u = text.trim().toHttpUrlOrNull()
        return u != null && u.pathSegments.lastOrNull { it.isNotEmpty() } == "connect" && u.queryParameter("key").isNullOrBlank()
    }

    /** The relay = the link's address without "/connect" and the query, read the way a code's `remote` is read. */
    fun parse(text: String, testRelay: Boolean = false): Result<H_Relay> = runCatching {
        val u = text.trim().toHttpUrlOrNull()?.takeIf { looksLikeOne(text) } ?: fail(H_ConnectLink.NOT_OURS)
        val key = u.queryParameter("key").orEmpty()
        if (!key.matches(Regex("[0-9a-fA-F]{32,128}"))) fail(INCOMPLETE)
        if (u.scheme != "https" && !(testRelay && H_Endpoint.isPrivateHost(u.host))) fail(H_ConnectLink.RELAY_NOT_SECURE)
        val path = u.encodedPathSegments.filter { it.isNotEmpty() }.dropLast(1).joinToString("") { "/$it" }
        val base = H_Endpoint.parse(u.newBuilder().encodedPath("/").query(null).fragment(null).build().toString().trimEnd('/') + path, keepPath = true)
            .getOrElse { fail(H_ConnectLink.RELAY_NOT_SECURE) }
        H_Relay(base, key.lowercase())
    }

    private fun fail(message: String): Nothing = throw IllegalArgumentException(message)
}

/** What a robot waiting on the Confirm screen changes, compared with what this phone has saved. */
enum class H_ConnectChange {
    First, Same, NewKey, RelayAdded, RelayChanged, HomeAdded, HomeChanged, OtherRobot;

    /**
     * Any address added or changed means typing the robot's password again, so a link can never quietly point a saved
     * password at a new place. A new key for the same relay keeps the sign-in.
     */
    val signsInAgain get() = this != First && this != Same && this != NewKey

    companion object {
        /**
         * A link without a relay keeps the saved one: the robot's own code, the Wi-Fi search and a typed address don't
         * always know it (a relay can hand this phone its key itself). Settings > Remove the relay takes it away.
         * [sameRobot]: the robot there shows the id this phone knows, so the router only gave it another address.
         */
        fun of(savedHome: String?, savedRelay: String?, savedKey: String?, link: H_ConnectLink, sameRobot: Boolean = false): H_ConnectChange {
            val relay = link.relay
            val home = link.home?.toString()?.trimEnd('/')
            return when {
                savedHome == null && savedRelay == null -> First
                // a robot saved with only its relay (set up away): its code at home adds the home address
                savedHome == null && home != null -> HomeAdded
                savedHome != null && home != null && savedHome != home -> if (sameRobot) HomeChanged else OtherRobot
                relay == null -> Same
                savedRelay == null -> RelayAdded
                savedRelay != relay.base.toString() -> RelayChanged
                savedKey != relay.key -> NewKey
                else -> Same
            }
        }
    }
}
