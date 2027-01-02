package com.hworks.hbetterbot.net

import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/**
 * Where the robot API lives. Every request (REST, camera, drive socket) is built from this one base URL,
 * so moving from the home Wi-Fi to the relay is a different Endpoint, not different code.
 */
object H_Endpoint {
    /** The robot listens here unless its settings say otherwise. */
    const val DEFAULT_PORT = 8080

    /**
     * Accepts "192.168.1.20", "192.168.1.20:8080" or a full URL; returns the base URL or an error message.
     * [keepPath]: a relay may serve the robot under a path; a robot address typed by hand is always its root
     * (so a pasted page address like .../remote still means the robot itself).
     */
    fun parse(input: String, keepPath: Boolean = false): Result<HttpUrl> {
        var text = input.trim().trimEnd('/')
        if (text.isEmpty()) return Result.failure(IllegalArgumentException("Enter the robot address"))
        if (!text.contains("://")) {
            text = "http://$text"
            // A bare host means the robot's default port.
            val hostPart = text.removePrefix("http://")
            if (!hostPart.contains(':')) text += ":$DEFAULT_PORT"
        }
        val url = text.toHttpUrlOrNull()
            ?: return Result.failure(IllegalArgumentException("That is not a valid address"))
        if (url.scheme == "http" && !isPrivateHost(url.host)) {
            // Plain HTTP carries the password and the drive socket unencrypted; allow it only on a home network.
            return Result.failure(IllegalArgumentException("Plain http:// is allowed only for a local address. Use https:// for anything on the internet."))
        }
        val path = if (keepPath) url.encodedPath.trimEnd('/') + "/" else "/"
        return Result.success(url.newBuilder().encodedPath(path).query(null).fragment(null).build())
    }

    fun isPrivateHost(host: String): Boolean {
        val h = host.lowercase().trim('[', ']')
        if (h == "localhost" || h.endsWith(".local") || h.endsWith(".lan") || h.endsWith(".home.arpa")) return true
        val parts = h.split('.')
        if (parts.size == 4 && parts.all { it.toIntOrNull() in 0..255 }) {
            val (a, b) = parts[0].toInt() to parts[1].toInt()
            return a == 10 || a == 127 || (a == 172 && b in 16..31) || (a == 192 && b == 168) || (a == 169 && b == 254) ||
                (a == 100 && b in 64..127) // CGNAT range, used by WireGuard / Tailscale style tunnels
        }
        if (h.contains(':')) {
            return h == "::1" || h.startsWith("fc") || h.startsWith("fd") || h.startsWith("fe80")
        }
        return false
    }

    fun api(base: HttpUrl, path: String): HttpUrl = under(base, "api/$path")

    /** A path below the base, keeping the base's own path (a relay at ".../robot" serves ".../robot/api/status"). */
    fun under(base: HttpUrl, path: String): HttpUrl =
        base.newBuilder().encodedPath(base.encodedPath.trimEnd('/') + "/" + path).build()

    /** True when [url] is on [base]'s server and below its path. */
    fun isUnder(url: HttpUrl, base: HttpUrl): Boolean =
        url.scheme == base.scheme && url.host == base.host && url.port == base.port &&
            (url.encodedPath + "/").startsWith(base.encodedPath.trimEnd('/') + "/")

    /** The drive socket address: OkHttp takes http(s) URLs for WebSockets and upgrades them itself. */
    fun drive(base: HttpUrl): HttpUrl = api(base, "drive")

    /** The driver's voice, the same way. */
    fun talk(base: HttpUrl): HttpUrl = api(base, "drive/talk")
}
