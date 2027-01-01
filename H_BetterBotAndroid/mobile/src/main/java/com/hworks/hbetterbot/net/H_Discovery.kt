package com.hworks.hbetterbot.net

import android.content.Context
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import okhttp3.ConnectionPool
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request
import java.net.Inet4Address
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.TimeUnit

/** An H Better Bot robot that answered on the home network. */
data class H_FoundRobot(val base: HttpUrl, val version: String, val needsPassword: Boolean, val robotId: String? = null)

/**
 * Finds robots on the phone's Wi-Fi by asking every address of its /24 for the robot's public status. No multicast
 * (many phones and routers drop it) and no change on the robot; about two seconds on a home network.
 */
class H_Discovery(http: OkHttpClient) {
    // no kept-alive connections: one the robot has closed since the last search or sign-in would fail at once (retries
    // are off to keep the search quick) and the robot would be missed
    private val quick = http.newBuilder()
        .connectionPool(ConnectionPool(0, 1, TimeUnit.SECONDS))
        .connectTimeout(700, TimeUnit.MILLISECONDS)
        .readTimeout(1500, TimeUnit.MILLISECONDS)
        .callTimeout(2500, TimeUnit.MILLISECONDS)
        .retryOnConnectionFailure(false)
        .build()
    private val json = Json { ignoreUnknownKeys = true; coerceInputValues = true }

    /** [onProgress] gets 0..1 as the answers come in (from several threads), for a real progress bar. */
    suspend fun scan(candidates: List<HttpUrl>, onProgress: (Float) -> Unit = {}): List<H_FoundRobot> = coroutineScope {
        val gate = Semaphore(48)
        val done = AtomicInteger()
        candidates.map { base ->
            async(Dispatchers.IO) {
                gate.withPermit { probe(base) }.also { onProgress(done.incrementAndGet().toFloat() / candidates.size) }
            }
        }
            .awaitAll().filterNotNull()
            .sortedBy { it.base.host }
    }

    /** Our robot's own answer, not just any web server on port 8080. */
    suspend fun probe(base: HttpUrl): H_FoundRobot? = withContext(Dispatchers.IO) {
        runCatching {
            quick.newCall(Request.Builder().url(H_Endpoint.api(base, "robot")).build()).execute().use { r ->
                val s = H_AuthStatusDto.read(json, r.body?.string().orEmpty())
                if (r.isSuccessful && s?.product == PRODUCT) H_FoundRobot(base, s.version, s.setupRequired, s.robotId) else null
            }
        }.getOrNull()
    }

    companion object {
        const val PRODUCT = "H Better Bot"

        /** The addresses to ask: every other one of [own]'s /24, at the robot's port. */
        fun candidates(own: String): List<HttpUrl> = hostsAround(own).map { "http://$it:${H_Endpoint.DEFAULT_PORT}/".toHttpUrl() }

        /** Every other address of [own]'s /24 (a bigger network is still searched only around the phone). */
        fun hostsAround(own: String): List<String> {
            val parts = own.split('.')
            if (parts.size != 4) return emptyList()
            val prefix = parts.take(3).joinToString(".")
            return (1..254).map { "$prefix.$it" }.filter { it != own }
        }

        /** The phone's IPv4 address on Wi-Fi or Ethernet; null on mobile data only. A VPN is skipped: its tunnel is not the home network. */
        fun wifiAddress(context: Context): String? {
            val cm = context.getSystemService(ConnectivityManager::class.java) ?: return null
            for (network in cm.allNetworks) {
                val caps = cm.getNetworkCapabilities(network) ?: continue
                if (caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) continue
                if (!caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) && !caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET)) continue
                val ip = cm.getLinkProperties(network)?.linkAddresses?.firstOrNull { it.address is Inet4Address } ?: continue
                return ip.address.hostAddress
            }
            return null
        }
    }
}
