package com.hworks.hbetterbot.net

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.Call
import okhttp3.Callback
import okhttp3.ConnectionPool
import okhttp3.HttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/** The robot answered with an error status. [noRobot] = the user's relay answered instead: it runs, the robot's tunnel to it is down. */
class H_ApiException(val status: Int, message: String, val retryAfterSec: Long? = null, val noRobot: Boolean = false) : IOException(message)

/** The robot refused the credentials or the token (wrong password, or the robot restarted and every token died). */
class H_AuthException(message: String) : IOException(message)

/**
 * The robot at the home address is not the one this phone signed in to (another network's robot at the same address):
 * the request was never sent, so it got neither the token nor the password. An IOException, so OkHttp passes it on.
 */
class H_OtherRobotException : IOException(OTHER_ROBOT)

const val OTHER_ROBOT = "A different robot answers at the home address"

/** What an address answered when the app asked it who it is, before anything is saved (the Confirm screen's check). */
sealed interface H_RobotCheck {
    data class Answered(val status: H_AuthStatusDto) : H_RobotCheck
    data object NoAnswer : H_RobotCheck
    /** Something answered, but not the robot's status. */
    data object NotARobot : H_RobotCheck
    /** The robot only answers on the home network or through the owner's VPN. */
    data object HomeOnly : H_RobotCheck
    /** A relay turned the key away (an empty 404). */
    data object RelayRefused : H_RobotCheck
    /** A relay answered, but the robot is not connected to it. */
    data object RelayNoRobot : H_RobotCheck
}

/**
 * The robot's web API plus the session it needs. Holds the base URL and the bearer token; camera and drive
 * build their requests through [authorized] so all three share one session and one re-login path.
 */
class H_RobotApi(
    // not called "http": in a property's initializer that name would hide the client below, which adds the relay key
    transport: OkHttpClient = defaultClient(),
    /** The remembered password, or null when the user chose not to keep it on the phone. */
    private val savedPassword: () -> String? = { null },
) {
    /** The user's own relay, when one is set up; requests below its address carry its key, nothing else ever does. */
    @Volatile var relay: H_Relay? = null

    /** The relay refused this phone's key (REST, camera or drive): the app forgets the relay and says why. */
    var onRelayRefused: () -> Unit = {}

    // Without the relay key: a code's relay is checked with the code's own key before anything is saved.
    private val plain: OkHttpClient = transport

    // One place adds the relay key, so REST calls, the camera and the drive upgrade all carry it,
    // and a request to the robot on the home Wi-Fi never does. The same place keeps the token and the
    // password away from a robot at the home address that isn't this phone's (see requireOurRobot).
    val http: OkHttpClient = transport.newBuilder().addInterceptor { chain ->
        val request = chain.request()
        val r = relay
        if (r != null && H_Endpoint.isUnder(request.url, r.base)) {
            chain.proceed(request.newBuilder().header("X-Relay-Key", r.key).build())
        } else {
            val login = request.url.encodedPath.endsWith("/api/session/start")
            if (login || request.header("Authorization") != null) requireOurRobot(request.url, fresh = login)
            try {
                // a 401 or a dropped connection may mean another robot now: the next secret request looks again
                chain.proceed(request).also { if (it.code == 401) forgetHomeCheck() }
            } catch (e: IOException) {
                forgetHomeCheck()
                throw e
            }
        }
    }.build()

    /**
     * The id of the robot this phone signed in to. Null = not known yet: then nothing is checked.
     */
    @Volatile var pinnedId: String? = null
        set(v) {
            field = v
            verdict = null
        }

    /** The network the phone is on now: when it changes, the next token or password for home asks the robot again. */
    var networkKey: () -> Any? = { null }

    // The last look at the home address: where, on which network, for which pinned id, when, and whether it was ours.
    private class HomeVerdict(val origin: HttpUrl, val network: Any?, val pinned: String, val at: Long, val ours: Boolean)
    @Volatile private var verdict: HomeVerdict? = null
    private val verdictLock = Any()

    /** Forgets the last look at the home address (back from the background, Try again). */
    fun forgetHomeCheck() {
        verdict = null
    }

    /**
     * Before a token or a password goes to the home address: with an id pinned, the robot there must show it. The answer
     * is kept per address and network (ours: a few minutes, so a poll costs nothing; a stranger: half a minute, so the
     * app sees its own robot back by itself); a sign-in ([fresh]) always asks again.
     * Runs on OkHttp's thread inside the interceptor, so the status read is a plain blocking call without the secret.
     */
    private fun requireOurRobot(url: HttpUrl, fresh: Boolean) {
        val pin = pinnedId ?: return
        val origin = url.newBuilder().encodedPath("/").query(null).fragment(null).build()
        val network = networkKey()
        synchronized(verdictLock) {
            val v = verdict
            val known = !fresh && v != null && v.origin == origin && v.network == network && v.pinned == pin &&
                System.currentTimeMillis() - v.at < if (v.ours) HOME_CHECK_MS else OTHER_CHECK_MS
            val ours = if (known) v!!.ours else (homeStatus(origin)?.robotId == pin).also {
                verdict = HomeVerdict(origin, network, pin, System.currentTimeMillis(), it)
            }
            if (!ours) throw H_OtherRobotException()
        }
    }

    /**
     * The status at [origin] on a connection of its own; null = what answered is not a robot. No answer or an error
     * throws, so a secret request is never sent unchecked and a robot that is just busy isn't called a different one.
     */
    private fun homeStatus(origin: HttpUrl): H_AuthStatusDto? {
        val client = plain.newBuilder().connectTimeout(2500, TimeUnit.MILLISECONDS).callTimeout(4000, TimeUnit.MILLISECONDS).build()
        client.newCall(Request.Builder().url(H_Endpoint.api(origin, "robot")).build()).execute().use { r ->
            val body = r.body?.string().orEmpty()
            if (!r.isSuccessful) throw H_ApiException(r.code, "The robot answered ${r.code}")
            return H_AuthStatusDto.read(json, body)
        }
    }

    /** True when [url] went through the relay and the relay turned the key away: an empty 404 (the robot's own 404s carry a body). */
    fun relayRefused(url: HttpUrl, code: Int, body: String): Boolean {
        val r = relay ?: return false
        return code == 404 && body.isBlank() && H_Endpoint.isUnder(url, r.base)
    }

    /**
     * The relay runs, but the robot's tunnel to it is down: the relay kit answers 502, some relays 503 "robot offline".
     * The robot's own 503s (its camera not ready) never say offline.
     */
    fun relayWithoutRobot(url: HttpUrl, code: Int, body: String): Boolean {
        val r = relay ?: return false
        return H_Endpoint.isUnder(url, r.base) && noRobotBehind(code, body)
    }

    private fun noRobotBehind(code: Int, body: String) = code == 502 || (code == 503 && body.contains("offline", ignoreCase = true))

    /** Whether the robot answers at [base] within [timeoutMs] (the home Wi-Fi check). */
    suspend fun reachable(base: HttpUrl, timeoutMs: Long): Boolean = withContext(Dispatchers.IO) {
        val quick = http.newBuilder().connectTimeout(timeoutMs, TimeUnit.MILLISECONDS)
            .callTimeout(timeoutMs + 500, TimeUnit.MILLISECONDS).build()
        // the robot's own answer, not just any 200: another network's device at that address must not get the token.
        // With an id pinned only this phone's robot counts, so auto mode stays on the relay beside a stranger's robot.
        runCatching {
            quick.newCall(Request.Builder().url(H_Endpoint.api(base, "robot")).build()).execute().use {
                val robot = H_AuthStatusDto.read(json, it.body?.string().orEmpty())
                val pin = pinnedId
                it.isSuccessful && robot != null && (pin == null || robot.robotId == pin)
            }
        }.getOrDefault(false)
    }

    /**
     * Asks [base] for the robot's public status. [relayKey] is sent only when [base] is a relay from a code; nothing
     * here touches the saved relay, so a refused key in a code never makes the app forget the one that works.
     */
    suspend fun check(base: HttpUrl, relayKey: String?, timeoutMs: Long): H_RobotCheck = withContext(Dispatchers.IO) {
        // A connection of its own every time. A kept-alive one that the robot closed meanwhile (it restarted, or sat idle
        // while the user set its password) fails at once, and with retries off (so an away robot is said quickly) that
        // would read as "Can't reach the robot" with the robot right there.
        val client = plain.newBuilder().connectionPool(ConnectionPool(0, 1, TimeUnit.SECONDS))
            .connectTimeout(timeoutMs, TimeUnit.MILLISECONDS)
            .callTimeout(timeoutMs + 1500, TimeUnit.MILLISECONDS).retryOnConnectionFailure(false).build()
        val request = Request.Builder().url(H_Endpoint.api(base, "robot"))
            .apply { if (relayKey != null) header("X-Relay-Key", relayKey) }.build()
        try {
            client.newCall(request).execute().use { r ->
                val body = r.body?.string().orEmpty()
                val robot = if (r.isSuccessful) H_AuthStatusDto.read(json, body) else null
                when {
                    robot != null -> H_RobotCheck.Answered(robot)
                    relayKey != null && r.code == 404 && body.isBlank() -> H_RobotCheck.RelayRefused
                    relayKey != null && noRobotBehind(r.code, body) -> H_RobotCheck.RelayNoRobot
                    r.code == 403 -> H_RobotCheck.HomeOnly
                    else -> H_RobotCheck.NotARobot
                }
            }
        } catch (e: IOException) {
            H_RobotCheck.NoAnswer
        }
    }

    @Volatile var base: HttpUrl? = null
        private set
    @Volatile var token: String? = null
        private set

    /** Called whenever the token changes (sign in, silent re-login, sign out) so it can be persisted. */
    var onSessionChanged: (HttpUrl?, String?) -> Unit = { _, _ -> }

    private val relogin = Mutex()

    /** Raised by every sign-out: a sign-in that was under way then must not bring the session back. */
    @Volatile private var signOuts = 0

    val json = Json { ignoreUnknownKeys = true; explicitNulls = false; coerceInputValues = true; encodeDefaults = true }

    fun restore(base: HttpUrl?, token: String?) {
        this.base = base
        this.token = token
    }

    fun signOut() {
        signOuts++
        reloginPausedUntil = 0
        token = null
        onSessionChanged(base, null)
    }

    suspend fun authStatus(base: HttpUrl): H_AuthStatusDto = withContext(Dispatchers.IO) {
        decode(execute(Request.Builder().url(H_Endpoint.api(base, "robot")).build()))
    }

    suspend fun login(base: HttpUrl, password: String) {
        val before = signOuts
        val body = encode(H_PasswordDto.serializer(), H_PasswordDto(password))
        val dto: H_TokenDto = withContext(Dispatchers.IO) {
            decode(execute(Request.Builder().url(H_Endpoint.api(base, "session/start")).post(body).build()))
        }
        if (dto.token.isEmpty()) throw H_ApiException(500, "The robot returned no token")
        if (signOuts != before) throw H_AuthException("Signed out")
        this.base = base
        token = dto.token
        onSessionChanged(base, dto.token)
    }

    // After a 429 (too many wrong passwords) no silent sign-in until the robot's wait is over.
    @Volatile private var reloginPausedUntil = 0L

    /**
     * Gets a fresh token after a 401. [stale] is the token that failed: if another caller already replaced
     * it, this returns at once instead of logging in twice. False = no saved password or it was refused.
     * Throws while the robot makes sign-ins wait (429), and when the robot can't be reached.
     */
    suspend fun refreshAfter401(stale: String?): Boolean = relogin.withLock {
        if (token == null) return@withLock false // the password was refused, or the user signed out: not tried again
        if (token != stale) return@withLock true
        val b = base ?: return@withLock false
        val wait = reloginPausedUntil - System.currentTimeMillis()
        if (wait > 0) throw signInWaits(wait / 1000)
        val password = savedPassword() ?: run { signOutQuietly(); return@withLock false }
        try {
            login(b, password)
            true
        } catch (e: H_AuthException) {
            signOutQuietly()
            false
        } catch (e: H_ApiException) {
            if (e.status != 429) throw e
            val seconds = e.retryAfterSec ?: 60
            reloginPausedUntil = System.currentTimeMillis() + seconds * 1000
            throw signInWaits(seconds)
        }
    }

    private fun signInWaits(seconds: Long) =
        H_ApiException(429, "Too many wrong passwords were typed. The app signs in again by itself in ${(seconds + 59) / 60} min.", seconds)

    private fun signOutQuietly() {
        token = null
        onSessionChanged(base, null)
    }

    fun authorized(url: HttpUrl): Request.Builder =
        Request.Builder().url(url).apply { token?.let { header("Authorization", "Bearer $it") } }

    // ---- endpoints ----

    suspend fun session(): Boolean = call("session") { true }
    suspend fun state(): H_RobotState = call("status") { decode(it) }
    suspend fun rooms(): List<H_Room> = call("rooms") { decodeOrEmpty(it) }
    /** Saves the room layout on the robot (shared with the web page and the other phone); answers the rooms in it. */
    suspend fun setRoomOrder(ids: List<String>): List<H_Room> =
        call("rooms/order", "PUT", encode(H_RoomOrderRequest.serializer(), H_RoomOrderRequest(ids))) { decodeOrEmpty(it) }
    suspend fun cleanMode(): H_CleanMode = call("mode") { decode(it) }
    suspend fun waterLevels(): H_WaterInfo = call("water") { decode(it) }
    /** Installs High / Very high / Custom into the robot's own pump table; only while it rests on the dock. */
    suspend fun installExtraWaterLevels(): H_WaterInfo =
        call("water/extra-levels", "POST", ByteArray(0).toRequestBody(JSON), slow = true) { decode(it) }
    /** Sets how long each Custom squirt lasts and the pause after it; only while it rests on the dock. */
    suspend fun setCustomWater(onMs: Int, offMs: Int): H_WaterInfo =
        call("water/custom", "PUT", encode(H_CustomWaterRequest.serializer(), H_CustomWaterRequest(onMs, offMs)), slow = true) { decode(it) }
    suspend fun setCleanMode(mode: H_CleanMode): H_CleanMode =
        call("mode", "PUT", encode(H_CleanMode.serializer(), mode)) { decode(it) }
    suspend fun clean(roomIds: List<String>) =
        call("cleaning/rooms", "POST", encode(H_CleanRequest.serializer(), H_CleanRequest(roomIds))) { }
    /** dock, pause, resume, stop, locate - the body-less commands. */
    suspend fun command(name: String) = call(name, "POST", ByteArray(0).toRequestBody(JSON)) { }
    suspend fun selfClean(action: Int) =
        call("station", "POST", encode(H_SelfCleanRequest.serializer(), H_SelfCleanRequest(action))) { }
    suspend fun cleanAreas(areas: List<List<Double>>) =
        call("cleaning/areas", "POST", encode(H_CleanAreasRequest.serializer(), H_CleanAreasRequest(areas))) { }
    suspend fun addZone(kind: String, geometry: List<Double>, name: String = "") =
        call("map/zones", "POST", encode(H_AddZoneRequest.serializer(), H_AddZoneRequest(kind, name, geometry))) { }
    suspend fun updateZone(id: String, geometry: List<Double>, name: String = "") =
        call("map/zones/change", "POST", encode(H_UpdateZoneRequest.serializer(), H_UpdateZoneRequest(id, name, geometry))) { }
    suspend fun deleteZone(id: String) =
        call("map/zones/remove", "POST", encode(H_ZoneIdRequest.serializer(), H_ZoneIdRequest(id))) { }
    suspend fun renameRoom(id: String, name: String) =
        call("map/rooms/name", "PUT", encode(H_RenameRoomRequest.serializer(), H_RenameRoomRequest(id, name))) { }
    suspend fun setRoomFloor(id: String, floor: String) =
        call("map/rooms/floor", "PUT", encode(H_RoomFloorRequest.serializer(), H_RoomFloorRequest(id, floor))) { }
    suspend fun mergeRooms(ids: List<String>, name: String) =
        call("map/rooms/merge", "POST", encode(H_MergeRoomsRequest.serializer(), H_MergeRoomsRequest(ids, name))) { }
    suspend fun splitRoom(id: String, line: List<Double>, newName: String) =
        call("map/rooms/split", "POST", encode(H_SplitRoomRequest.serializer(), H_SplitRoomRequest(id, line, newName))) { }
    suspend fun sshStatus(): H_SshStatus = call("home/ssh") { decode(it) }
    suspend fun setSsh(enabled: Boolean) =
        call("home/ssh", "PUT", encode(H_EnabledRequest.serializer(), H_EnabledRequest(enabled))) { }
    /** [line] is a whole public key line ("ssh-ed25519 AAAA... comment"). */
    suspend fun addSshKey(line: String) =
        call("home/ssh/keys", "POST", encode(H_KeyRequest.serializer(), H_KeyRequest(line))) { }
    /** The robot removes by the key's base64 part. */
    suspend fun removeSshKey(blob: String) =
        call("home/ssh/keys/remove", "POST", encode(H_KeyRequest.serializer(), H_KeyRequest(blob))) { }
    suspend fun map(): H_MapDto = call("map") { decode(it) }
    suspend fun track(): H_TrackDto = call("map/trail") { decode(it) }
    suspend fun runs(): List<H_RunDto> = call("history") { decodeOrEmpty(it) }
    suspend fun robotSettings(): List<H_RobotSetting> = call("robot/settings") { decodeOrEmpty(it) }
    suspend fun changeRobotSetting(key: String, value: Int): H_RobotSetting =
        call("robot/settings/$key", "PUT", encode(H_SettingValue.serializer(), H_SettingValue(value))) { decode(it) }

    /** The robot's software and its update. [anywhere] = the robot knows the calls that work through a relay too. */
    suspend fun robotUpdate(): H_RobotUpdateDto = call("software") { decode(it) }
    suspend fun checkRobotUpdate(anywhere: Boolean): H_RobotUpdateDto = call(if (anywhere) "software/check" else "home/software/check", "POST", ByteArray(0).toRequestBody(JSON), slow = true) { decode(it) }
    /** Starts the install and answers at once; the robot restarts H Better Bot at the end. */
    suspend fun applyRobotUpdate(anywhere: Boolean): H_RobotUpdateDto = call(if (anywhere) "software/install" else "home/software/install", "POST", ByteArray(0).toRequestBody(JSON)) { decode(it) }
    suspend fun run(id: String): H_RunDto = call("history/$id") { decode(it) }

    // ---- plumbing ----

    // A pump table change restarts the robot's motor driver and waits until it has loaded the new values.
    private val slowHttp: OkHttpClient by lazy {
        http.newBuilder().readTimeout(60, TimeUnit.SECONDS).callTimeout(75, TimeUnit.SECONDS).build()
    }

    private suspend fun <T> call(path: String, method: String = "GET", body: RequestBody? = null, slow: Boolean = false, read: (Response) -> T): T {
        val b = base ?: throw H_AuthException("Not signed in")
        repeat(2) { attempt ->
            val used = token
            val request = authorized(H_Endpoint.api(b, path)).method(method, body).build()
            try {
                // await() only waits for the headers; the body is read here, so it must not be the UI thread
                // (Android throws NetworkOnMainThreadException once a body is bigger than what is buffered).
                return withContext(Dispatchers.IO) { execute(request, client = if (slow) slowHttp else http).use(read) }
            } catch (e: H_AuthException) {
                if (attempt == 1 || !refreshAfter401(used)) throw e
            }
        }
        throw H_AuthException("Not signed in")
    }

    // Bytes, not a String: OkHttp would append "; charset=utf-8" to a String body, and the robot's web page
    // sends a plain application/json, so the app sends exactly the same.
    private fun <T> encode(serializer: kotlinx.serialization.KSerializer<T>, value: T): RequestBody =
        json.encodeToString(serializer, value).toByteArray(Charsets.UTF_8).toRequestBody(JSON)

    private inline fun <reified T> decode(response: Response): T = response.use {
        json.decodeFromString<T>(it.body?.string().orEmpty())
    }

    private inline fun <reified T> decodeOrEmpty(response: Response): List<T> = response.use {
        val text = it.body?.string().orEmpty().trim()
        if (text.isEmpty() || text == "null") emptyList() else json.decodeFromString<List<T>>(text)
    }

    /**
     * Runs the call; 2xx comes back open, everything else is turned into a readable exception. Reads the
     * error body, so callers run it off the UI thread (every caller here does, through Dispatchers.IO).
     */
    suspend fun execute(request: Request, client: OkHttpClient = http): Response {
        val response = client.newCall(request).await()
        if (response.isSuccessful) return response
        val message = response.use { errorMessage(it) }
        if (relayRefused(request.url, response.code, message)) {
            onRelayRefused()
            throw H_RelayException()
        }
        if (relayWithoutRobot(request.url, response.code, message)) throw H_ApiException(response.code, RELAY_NO_ROBOT, noRobot = true)
        if (response.code == 401) throw H_AuthException(message.ifEmpty { "Sign in again" })
        throw H_ApiException(response.code, message.ifEmpty { "The robot answered ${response.code}" }, response.header("Retry-After")?.toLongOrNull())
    }

    /** fuego errors are JSON with detail / title; the auth guard sends {"error":...}; anything else is plain text. */
    fun errorMessage(response: Response): String {
        val text = response.body?.string().orEmpty().trim()
        if (text.startsWith("{")) {
            runCatching {
                val obj = json.parseToJsonElement(text) as JsonObject
                for (key in listOf("detail", "title", "error", "message")) {
                    obj[key]?.jsonPrimitive?.contentOrNull?.takeIf { it.isNotBlank() }?.let { return sentence(it) }
                }
            }
        }
        return sentence(text.take(200))
    }

    companion object {
        val JSON = "application/json".toMediaType()

        /** How long one look at the home address counts on the same network. */
        const val HOME_CHECK_MS = 5 * 60_000L

        /** How long "a different robot answers" counts before the app looks again (a status read, nothing secret). */
        const val OTHER_CHECK_MS = 30_000L

        /** The robot words its errors like Go does ("too many wrong passwords: ..."); the app shows sentences. */
        fun sentence(text: String): String = text.trim().replaceFirstChar { it.uppercaseChar() }

        fun defaultClient(): OkHttpClient = OkHttpClient.Builder()
            // a TLS handshake over mobile data can take a few seconds; the home check has its own short limit
            .connectTimeout(8, TimeUnit.SECONDS)
            .readTimeout(10, TimeUnit.SECONDS)
            .writeTimeout(10, TimeUnit.SECONDS)
            .callTimeout(20, TimeUnit.SECONDS)
            .retryOnConnectionFailure(true)
            .build()
    }
}

suspend fun Call.await(): Response = suspendCancellableCoroutine { cont ->
    cont.invokeOnCancellation { cancel() }
    enqueue(object : Callback {
        override fun onResponse(call: Call, response: Response) {
            if (cont.isActive) cont.resume(response) else response.close()
        }

        override fun onFailure(call: Call, e: IOException) {
            if (cont.isActive) cont.resumeWithException(e)
        }
    })
}

/** A short human message for any failure from this layer. */
fun Throwable.readable(): String = when (this) {
    is H_AuthException -> message ?: "Sign in again"
    is H_RelayException -> message ?: RELAY_REFUSED
    is H_ApiException -> message ?: "The robot answered $status"
    is java.net.SocketTimeoutException -> "The robot did not answer in time"
    is java.net.ConnectException, is java.net.NoRouteToHostException -> "Can't reach the robot. Same Wi-Fi?"
    is java.net.UnknownHostException -> "Unknown address"
    is java.net.ProtocolException -> "The robot gave an unexpected answer"
    is java.io.EOFException, is java.net.SocketException -> "The connection dropped"
    is IOException -> when {
        message?.startsWith("unexpected end of stream") == true -> "The connection dropped"
        else -> message?.takeIf { it.isNotBlank() } ?: "Connection problem"
    }
    else -> message ?: javaClass.simpleName
}
