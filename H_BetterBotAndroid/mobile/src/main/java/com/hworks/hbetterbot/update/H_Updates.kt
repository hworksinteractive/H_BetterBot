package com.hworks.hbetterbot.update

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.core.content.FileProvider
import com.hworks.hbetterbot.net.await
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import okhttp3.ConnectionPool
import okhttp3.OkHttpClient
import okhttp3.Request
import java.io.File
import java.io.IOException
import java.security.MessageDigest
import java.time.Duration

/** A newer app on the project's GitHub releases page. */
data class H_AppRelease(
    val version: String,
    val notes: String,
    val pageUrl: String,
    val apkUrl: String,
    val apkName: String,
    val apkSize: Long,
    val sumsUrl: String,
    /** When it was published, as GitHub writes it (ISO 8601); empty when unknown. */
    val published: String = "",
)

@Serializable
private data class H_GitHubRelease(
    @SerialName("tag_name") val tag: String = "",
    val body: String? = null,
    @SerialName("html_url") val page: String = "",
    @SerialName("published_at") val published: String? = null,
    val draft: Boolean = false,
    val prerelease: Boolean = false,
    val assets: List<H_GitHubAsset> = emptyList(),
)

@Serializable
private data class H_GitHubAsset(
    val name: String = "",
    val size: Long = 0,
    @SerialName("browser_download_url") val url: String = "",
)

/**
 * Looks for a newer app on GitHub releases ([repo] = "owner/name"; blank = updates switched off in this build) and
 * downloads it. The APK is checked against the release's SHA256SUMS; Android itself refuses an update that isn't
 * signed with the same key as the installed app.
 */
class H_Updates(
    private val http: OkHttpClient,
    private val repo: String,
    private val installed: String,
    private val apiBase: String = "https://api.github.com",
    checkWithin: Duration = Duration.ofSeconds(12),
) {
    /** A check is one short answer: somebody watches "Checking…" meanwhile, so a silent line doesn't get a download's patience. */
    private val checking = http.newBuilder().callTimeout(checkWithin).build()
    private val json = Json { ignoreUnknownKeys = true; explicitNulls = false; coerceInputValues = true }

    val enabled: Boolean get() = repo.isNotBlank()

    /** GitHub answered with an error: 404 = no published release yet (or the repository isn't public). */
    class H_GitHubAnswer(val code: Int) : IOException("GitHub answered $code")

    /** The newest release when it is newer than the installed app, else null. */
    suspend fun newer(): H_AppRelease? = withContext(Dispatchers.IO) {
        if (!enabled) return@withContext null
        val request = Request.Builder().url("$apiBase/repos/$repo/releases/latest")
            .header("Accept", "application/vnd.github+json").build()
        val answer = try {
            ask(request)
        } catch (e: H_GitHubAnswer) {
            throw e
        } catch (e: IOException) {
            ask(request) // one lost connection is no "can't reach GitHub" yet
        }
        val release = json.decodeFromString(H_GitHubRelease.serializer(), answer)
        val version = release.tag.removePrefix("v")
        if (release.draft || release.prerelease || !isNewer(version, installed)) return@withContext null
        val apk = release.assets.firstOrNull { it.name == "H_BetterBot-$version.apk" } ?: return@withContext null
        val sums = release.assets.firstOrNull { it.name == "SHA256SUMS" } ?: return@withContext null
        H_AppRelease(version, release.body.orEmpty().trim(), release.page, apk.url, apk.name, apk.size, sums.url, release.published.orEmpty())
    }

    private suspend fun ask(request: Request): String = checking.newCall(request).await().use { r ->
        if (!r.isSuccessful) throw H_GitHubAnswer(r.code)
        r.body?.string().orEmpty()
    }

    /**
     * Downloads the APK into [dir] (the app's cache/updates) and checks it; [progress] gets 0..1. Throws with a readable message.
     * Cancelling stops it at once, even on a stalled line; a cancelled or broken download leaves no file behind.
     */
    suspend fun download(dir: File, release: H_AppRelease, progress: (Float) -> Unit): File = withContext(Dispatchers.IO) {
        val expected = http.newCall(Request.Builder().url(release.sumsUrl).build()).await().use { r ->
            if (!r.isSuccessful) throw IOException("Couldn't read the release's checksums (${r.code})")
            sumFor(r.body?.string().orEmpty(), release.apkName)
        } ?: throw IOException("The release has no checksum for ${release.apkName}")

        dir.mkdirs()
        dir.listFiles()?.forEach { it.delete() } // only one download is ever kept
        val file = File(dir, release.apkName)
        // Each download writes its own part file and takes the APK's name only once checked: a cancelled one that
        // wakes late (Cancel, then Update now at once) cleans up its own part, never the file of the one after it.
        val part = File(dir, "${release.apkName}.${System.nanoTime()}.part")
        val digest = MessageDigest.getInstance("SHA-256")
        val call = http.newCall(Request.Builder().url(release.apkUrl).build())
        try {
            coroutineScope {
                // A cancel closes the connection right away, so a read waiting on a stalled line ends now and not at the
                // read timeout. Cancelling a call that has finished does nothing.
                val stopper = launch { try { awaitCancellation() } finally { call.cancel() } }
                try {
                    call.await().use { r ->
                        if (!r.isSuccessful) throw IOException("The download failed (${r.code})")
                        val body = r.body ?: throw IOException("The download was empty")
                        val total = body.contentLength().takeIf { it > 0 } ?: release.apkSize
                        body.byteStream().use { input ->
                            part.outputStream().use { out ->
                                val buf = ByteArray(64 * 1024)
                                var done = 0L
                                while (true) {
                                    ensureActive()
                                    val n = input.read(buf)
                                    if (n < 0) break
                                    out.write(buf, 0, n)
                                    digest.update(buf, 0, n)
                                    done += n
                                    if (total > 0) progress((done.toFloat() / total).coerceIn(0f, 1f))
                                }
                            }
                        }
                    }
                } finally {
                    stopper.cancel()
                }
            }
            val actual = digest.digest().joinToString("") { "%02x".format(it) }
            if (actual != expected) throw IOException("The download doesn't match the release's checksum. Nothing was installed.")
            ensureActive()
            if (!part.renameTo(file)) throw IOException("Couldn't keep the download.")
        } catch (e: Throwable) {
            part.delete()
            // cancelled: the caller hears that, not the error of the connection the cancel closed
            ensureActive()
            throw e
        }
        file
    }

    companion object {
        /** Debug builds only: a stand-in for GitHub (repo, API address) taken from the test's launch intent. */
        @Volatile var debugSource: Pair<String, String>? = null

        /**
         * Downloads of a few MB over mobile data: no overall time limit, only for a stalled line. No connection is kept:
         * after a change from Wi-Fi to mobile data a kept one is dead, and the next check would wait on it for 30 seconds.
         */
        fun client(): OkHttpClient = OkHttpClient.Builder()
            .connectionPool(ConnectionPool(0, 1, java.util.concurrent.TimeUnit.SECONDS))
            .connectTimeout(10, java.util.concurrent.TimeUnit.SECONDS)
            .readTimeout(30, java.util.concurrent.TimeUnit.SECONDS)
            .build()

        /** Where downloads go; the file provider shares exactly this folder with the installer. */
        fun folder(context: Context) = File(context.cacheDir, "updates")

        /** "1.10.0" > "1.9.2"; anything after "-" (like "-debug") is ignored. */
        fun isNewer(candidate: String, installed: String): Boolean {
            fun parts(v: String) = v.trim().removePrefix("v").substringBefore('-').split('.').map { it.toIntOrNull() ?: 0 }
            val a = parts(candidate)
            val b = parts(installed)
            for (i in 0 until maxOf(a.size, b.size)) {
                val x = a.getOrElse(i) { 0 }
                val y = b.getOrElse(i) { 0 }
                if (x != y) return x > y
            }
            return false
        }

        /** The hash for [name] in a SHA256SUMS file ("<hex>  <name>" lines, a leading * marks binary mode). */
        fun sumFor(sums: String, name: String): String? = sums.lineSequence()
            .map { it.trim().split(Regex("\\s+"), limit = 2) }
            .firstOrNull { it.size == 2 && it[1].removePrefix("*") == name && it[0].matches(Regex("[0-9a-fA-F]{64}")) }
            ?.get(0)?.lowercase()

        /** Android 8+ asks once whether this app may install apps; false = send the user to that switch first. */
        fun mayInstall(context: Context): Boolean =
            Build.VERSION.SDK_INT < Build.VERSION_CODES.O || context.packageManager.canRequestPackageInstalls()

        fun allowInstallsIntent(context: Context): Intent =
            Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:${context.packageName}"))

        /** Hands the checked APK to Android's installer, which shows its own confirmation. */
        fun installIntent(context: Context, apk: File): Intent {
            val uri = FileProvider.getUriForFile(context, "${context.packageName}.updates", apk)
            return Intent(Intent.ACTION_VIEW)
                .setDataAndType(uri, "application/vnd.android.package-archive")
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
        }
    }
}
