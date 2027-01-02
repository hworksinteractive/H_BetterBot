package com.hworks.hbetterbot

import android.app.Application
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.util.Base64
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.hworks.hbetterbot.data.H_Store
import com.hworks.hbetterbot.net.H_Offline
import com.hworks.hbetterbot.net.H_AuthException
import com.hworks.hbetterbot.net.H_CameraStream
import com.hworks.hbetterbot.net.H_CleanMode
import com.hworks.hbetterbot.net.H_RobotSetting
import com.hworks.hbetterbot.net.H_RobotUpdateDto
import com.hworks.hbetterbot.net.H_RunDto
import com.hworks.hbetterbot.net.H_TrackDto
import com.hworks.hbetterbot.net.H_WaterInfo
import com.hworks.hbetterbot.net.H_DriveSession
import com.hworks.hbetterbot.net.H_DriveStop
import com.hworks.hbetterbot.net.H_DriveState
import com.hworks.hbetterbot.net.H_Endpoint
import com.hworks.hbetterbot.net.H_ConnectChange
import com.hworks.hbetterbot.net.H_ConnectLink
import com.hworks.hbetterbot.net.H_RelayLink
import com.hworks.hbetterbot.net.H_Discovery
import com.hworks.hbetterbot.net.H_FoundRobot
import com.hworks.hbetterbot.net.RELAY_NO_ROBOT
import com.hworks.hbetterbot.net.H_RobotCheck
import com.hworks.hbetterbot.update.H_AppRelease
import com.hworks.hbetterbot.update.H_Updates
import android.net.ConnectivityManager
import java.io.File
import java.io.IOException
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import com.hworks.hbetterbot.net.RELAY_REFUSED
import com.hworks.hbetterbot.net.H_Relay
import com.hworks.hbetterbot.net.H_RelayException
import com.hworks.hbetterbot.net.H_OtherRobotException
import android.os.SystemClock
import android.net.Uri
import com.hworks.hbetterbot.media.H_Captures
import com.hworks.hbetterbot.media.H_VideoRecorder
import com.hworks.hbetterbot.net.H_CameraStatus
import okhttp3.HttpUrl
import com.hworks.hbetterbot.net.H_MapDto
import com.hworks.hbetterbot.net.H_RobotApi
import com.hworks.hbetterbot.net.H_RobotState
import com.hworks.hbetterbot.net.H_Room
import com.hworks.hbetterbot.net.H_ApiException
import com.hworks.hbetterbot.net.H_SshStatus
import com.hworks.hbetterbot.net.H_TalkSession
import com.hworks.hbetterbot.net.H_TalkState
import com.hworks.hbetterbot.ui.H_RoomOrder
import com.hworks.hbetterbot.net.readable
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancelChildren
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

sealed interface H_Session {
    data object Checking : H_Session
    data class SignedOut(val message: String? = null) : H_Session
    data object SignedIn : H_Session
}

class H_MapUi(val dto: H_MapDto, val image: ImageBitmap?)

/** The clean going on now: [started] by the robot's clock (unix ms), [pausedAt] by the phone's, while paused. */
data class H_RunClock(val started: Long, val pausedAt: Long? = null)

/** How the app reaches the robot right now: its home address (home Wi-Fi or the user's VPN), or the user's relay. */
enum class H_Route { Home, Away }

/** What Settings shows about the robot's own software update. */
data class H_RobotUpdateUi(val status: H_RobotUpdateDto? = null, val phase: H_RobotUpdatePhase = H_RobotUpdatePhase.None)

sealed interface H_RobotUpdatePhase {
    data object None : H_RobotUpdatePhase
    data object Starting : H_RobotUpdatePhase
    /** The robot downloads, checks and installs [to]. */
    data class Installing(val to: String) : H_RobotUpdatePhase
    /** It doesn't answer: H Better Bot is restarting on the robot. */
    data class Restarting(val to: String) : H_RobotUpdatePhase
    data class Done(val version: String) : H_RobotUpdatePhase
    /** The new version didn't start, so the robot went back to [version] by itself. */
    data class WentBack(val version: String) : H_RobotUpdatePhase
    data class Failed(val message: String) : H_RobotUpdatePhase
    /** No answer for minutes after the restart. */
    data object NoAnswer : H_RobotUpdatePhase
}

/** Where a robot waiting on the Confirm screen came from. Only a code says for sure whether the robot has a relay. */
enum class H_LinkSource { Code, Found, Typed }

/** Why the check after "Connect" stopped; each has its own full-screen message. */
enum class H_ConnectProblem { NoAnswer, NotARobot, NoPassword, NotOurs, TooOld, HomeOnly, RelayRefused, RelayNoRobot }

/** A robot waiting for the user's yes, and how its Confirm screen stands. [savedName] / [savedRelay] = what it replaces. */
data class H_PendingConnect(
    val link: H_ConnectLink,
    val source: H_LinkSource,
    val change: H_ConnectChange,
    val savedName: String?,
    val savedRelay: String?,
    val checking: Boolean = false,
    val problem: H_ConnectProblem? = null,
    val robotVersion: String = "",
)

/** The Wi-Fi search on the Find my robot screen. */
sealed interface H_Search {
    data object Idle : H_Search
    data class Running(val progress: Float) : H_Search
    data class Done(val robots: List<H_FoundRobot>) : H_Search
    data object NoWifi : H_Search
}

/** What the update sheet shows; it changes in place through the steps. */
sealed interface H_UpdateState {
    /** What's new, with Update now / Later / Skip this version. */
    data object Notes : H_UpdateState
    /** On mobile data: asked once before a download of this size. */
    data object MobileData : H_UpdateState
    /** Android's "Install unknown apps" switch is still off for this app. */
    data class Allow(val stillOff: Boolean) : H_UpdateState
    data class Downloading(val progress: Float) : H_UpdateState
    /** The checksum is compared (a second or two). */
    data object Checking : H_UpdateState
    /** Checked and handed to Android's installer, which asks the user. */
    data object Ready : H_UpdateState
    data class Failed(val why: H_UpdateFailure, val again: Boolean) : H_UpdateState
    /** The first start after an update. */
    data class Updated(val version: String, val notes: String) : H_UpdateState
}

enum class H_UpdateFailure { Checksum, Connection, NoSpace }

/** The robot's name for the screens: the one from its code, or the model's name when it has none. */
fun robotTitle(name: String?): String = name?.takeIf { it.isNotBlank() } ?: "SwitchBot S20"

/** A robot that never cleaned has no map: it answers 404, or sends an empty one. */
internal fun isNoMap(e: Exception): Boolean = e is H_NoMapException || (e is H_ApiException && !e.noRobot && e.status == 404)

/** The robot sent a map with no picture or no size. */
internal class H_NoMapException : IOException("No map yet")

/** The oldest robot software this app works with. */
const val MIN_ROBOT_VERSION = "1.6.6"

class H_AppViewModel(app: Application) : AndroidViewModel(app) {
    val store = H_Store(app)

    // When the user chose not to keep the password on the phone, it still lives in memory for this run,
    // so a robot restart mid-session does not send them back to the sign-in screen.
    private var sessionPassword: String? = null

    val api = H_RobotApi(savedPassword = { if (store.rememberPassword) store.password ?: sessionPassword else sessionPassword })
    val camera = H_CameraStream(api, viewModelScope, H_FrameDecoder()::decode)
    val drive = H_DriveSession(api, viewModelScope)
    val talk = H_TalkSession(api)

    private val _session = MutableStateFlow<H_Session>(H_Session.Checking)
    val session: StateFlow<H_Session> = _session

    private val _signingIn = MutableStateFlow(false)
    val signingIn: StateFlow<Boolean> = _signingIn
    private val _signInError = MutableStateFlow<String?>(null)
    val signInError: StateFlow<String?> = _signInError
    /** Sign in found a different robot at the home address than the one this phone knows: the password was not sent. */
    private val _otherRobot = MutableStateFlow(false)
    val otherRobot: StateFlow<Boolean> = _otherRobot

    private val _robot = MutableStateFlow<H_RobotState?>(null)
    val robot: StateFlow<H_RobotState?> = _robot
    /** Null while the last poll worked; otherwise why the robot can't be reached. */
    private val _link = MutableStateFlow<String?>(null)
    val link: StateFlow<String?> = _link
    /** Why the robot can't be reached, set together with [link] (null while it answers). */
    private val _offline = MutableStateFlow<H_Offline?>(null)
    val offline: StateFlow<H_Offline?> = _offline
    /** The clean going on now: when it started and when the app saw it paused. Null = not cleaning, or not known. */
    private val _runClock = MutableStateFlow<H_RunClock?>(null)
    val runClock: StateFlow<H_RunClock?> = _runClock
    /** The raw reason of the last action that didn't go through, for Settings > Advanced > Diagnostics. */
    private val _lastError = MutableStateFlow<String?>(null)
    val lastError: StateFlow<String?> = _lastError
    /** False until the robot's room list came in once; Home shows placeholders meanwhile. */
    private val _roomsLoaded = MutableStateFlow(false)
    val roomsLoaded: StateFlow<Boolean> = _roomsLoaded

    private val _rooms = MutableStateFlow<List<H_Room>>(emptyList())
    val rooms: StateFlow<List<H_Room>> = _rooms
    private val _cleanMode = MutableStateFlow<H_CleanMode?>(null)
    val cleanMode: StateFlow<H_CleanMode?> = _cleanMode
    /** Null = not loaded yet: the app offers Low - High. */
    private val _water = MutableStateFlow<H_WaterInfo?>(null)
    val water: StateFlow<H_WaterInfo?> = _water
    private val _map = MutableStateFlow<H_MapUi?>(null)
    val map: StateFlow<H_MapUi?> = _map
    private val _mapError = MutableStateFlow<String?>(null)
    val mapError: StateFlow<String?> = _mapError
    /** The robot has no map yet (a robot that never cleaned): the Map tab says so instead of an error. */
    private val _mapMissing = MutableStateFlow(false)
    val mapMissing: StateFlow<Boolean> = _mapMissing
    private val _track = MutableStateFlow(H_TrackDto())
    val track: StateFlow<H_TrackDto> = _track
    /** The robot's saved runs (newest first), null until loaded. */
    private val _runs = MutableStateFlow<List<H_RunDto>?>(null)
    val runs: StateFlow<List<H_RunDto>?> = _runs
    /** The last read of the runs failed and none are shown: the history sheet says so with Try again. */
    private val _runsFailed = MutableStateFlow(false)
    val runsFailed: StateFlow<Boolean> = _runsFailed
    /** The robot's own settings; null = not loaded, empty = they couldn't be read. */
    private val _robotSettings = MutableStateFlow<List<H_RobotSetting>?>(null)
    val robotSettings: StateFlow<List<H_RobotSetting>?> = _robotSettings

    /** Actions in flight, by key, so their buttons can show progress and ignore double taps. */
    private val _busy = MutableStateFlow<Set<String>>(emptySet())
    val busy: StateFlow<Set<String>> = _busy

    private val _messages = MutableSharedFlow<String>(extraBufferCapacity = 8)
    val messages: SharedFlow<String> = _messages

    /** The camera was turned off on the Drive screen; it stays off until it is turned on again. */
    private val _cameraWanted = MutableStateFlow(true)
    val cameraWanted: StateFlow<Boolean> = _cameraWanted

    val baseUrl: String get() = api.base?.toString()?.trimEnd('/') ?: homeUrl.orEmpty()
    /** The robot's address at home as the user set it; null until a code was scanned or an address typed. */
    val homeUrl: String? get() = store.baseUrl
    private val homeBase: HttpUrl? get() = homeUrl?.let { H_Endpoint.parse(it).getOrNull() }

    private val _route = MutableStateFlow(H_Route.Home)
    val route: StateFlow<H_Route> = _route

    /** The relay's address while one is set up (Settings shows it); null = home Wi-Fi or VPN only. */
    private val _relayAddress = MutableStateFlow<String?>(null)
    val relayAddress: StateFlow<String?> = _relayAddress
    /** Why the relay was forgotten (it refused this phone), shown until a new code is scanned. */
    private val _relayProblem = MutableStateFlow<String?>(null)
    val relayProblem: StateFlow<String?> = _relayProblem

    /** The robot's name from its connect code. */
    private val _robotName = MutableStateFlow(store.robotName)
    val robotName: StateFlow<String?> = _robotName

    /** The saved robot's home address, for the screens (the store itself can't be watched). */
    private val _homeAddress = MutableStateFlow(store.baseUrl)
    val homeAddress: StateFlow<String?> = _homeAddress

    /** A robot waiting on the Confirm screen (from a code, the search or a typed address), shown over every screen. */
    private val _pendingConnect = MutableStateFlow<H_PendingConnect?>(null)
    val pendingConnect: StateFlow<H_PendingConnect?> = _pendingConnect
    /** A link that could not be used (opened from outside, scanned or pasted), shown until it is closed. */
    private val _linkError = MutableStateFlow<String?>(null)
    val linkError: StateFlow<String?> = _linkError
    /** "Change" on the sign-in screen: the first-run screens show although a robot is saved. */
    private val _choosingRobot = MutableStateFlow(false)
    val choosingRobot: StateFlow<Boolean> = _choosingRobot

    /** Settings > Scan a new code (and "Scan code" on a problem page): the scanner over every screen. */
    private val _scanning = MutableStateFlow(false)
    val scanning: StateFlow<Boolean> = _scanning
    fun openScanner(on: Boolean) {
        _scanning.value = on
    }

    // ---- the app's own updates: GitHub releases, checked at most once a day while the app is in front ----

    private val updates = H_Updates.debugSource.let { test ->
        if (test == null) H_Updates(H_Updates.client(), BuildConfig.UPDATE_REPO, BuildConfig.VERSION_NAME)
        else H_Updates(H_Updates.client(), test.first, BuildConfig.VERSION_NAME, test.second)
    }
    val updatesEnabled: Boolean get() = updates.enabled
    /** A newer release than this app, null = none known. */
    private val _update = MutableStateFlow<H_AppRelease?>(null)
    val update: StateFlow<H_AppRelease?> = _update
    private val _updateState = MutableStateFlow<H_UpdateState>(H_UpdateState.Notes)
    val updateState: StateFlow<H_UpdateState> = _updateState
    private val _updateSheet = MutableStateFlow(false)
    val updateSheet: StateFlow<Boolean> = _updateSheet
    /** Settings' line after "Check now" ("Checking…", "You have the newest version.", ...). */
    private val _updateCheck = MutableStateFlow<String?>(null)
    val updateCheck: StateFlow<String?> = _updateCheck
    /** The last check reached GitHub, now or earlier today, and found nothing newer: only then may Settings say "Up to date". */
    private val _updateChecked = MutableStateFlow(
        System.currentTimeMillis() - store.lastUpdateCheck < DAY_MS && !H_Updates.isNewer(store.foundVersion.orEmpty(), BuildConfig.VERSION_NAME),
    )
    val updateChecked: StateFlow<Boolean> = _updateChecked
    private val _skippedVersion = MutableStateFlow(store.skippedVersion)
    val skippedVersion: StateFlow<String?> = _skippedVersion
    private val _updateLaterUntil = MutableStateFlow(store.updateLaterUntil)
    val updateLaterUntil: StateFlow<Long> = _updateLaterUntil
    private var downloadJob: Job? = null
    private var checksumFails = 0
    /** The checked APK, handed to Android's installer by the screen (only an activity can start it). */
    var downloadedApk: File? = null
        private set

    /** The robot's own software version (H Better Bot x.y.z), read after signing in. */
    private val _robotVersion = MutableStateFlow<String?>(null)
    val robotVersion: StateFlow<String?> = _robotVersion

    /** The robot's software update: what waits for it and an install started from this phone. */
    private val _robotUpdate = MutableStateFlow(H_RobotUpdateUi())
    val robotUpdate: StateFlow<H_RobotUpdateUi> = _robotUpdate
    private var robotUpdateJob: Job? = null

    private val discovery = H_Discovery(api.http)
    private var searchJob: Job? = null
    private val _search = MutableStateFlow<H_Search>(H_Search.Idle)
    val search: StateFlow<H_Search> = _search

    /** Until when (elapsedRealtime) the robot makes sign-ins wait after too many wrong passwords; 0 = no wait. */
    private val _signInWaitUntil = MutableStateFlow(0L)
    val signInWaitUntil: StateFlow<Long> = _signInWaitUntil

    /** Everything asked of the signed-in robot runs in here, so a sign-out ends it and no late answer fills the next robot's screens. */
    private val robotWork = CoroutineScope(viewModelScope.coroutineContext + SupervisorJob(viewModelScope.coroutineContext[Job]))
    private var signInJob: Job? = null
    private var connectJob: Job? = null

    private var homeCheckedAt = 0L
    /** Polls in a row that got no answer at all (not an error answer). */
    @Volatile private var unreachable = 0

    init {
        setRelay(storedRelay())
        // the robot this phone signed in to; a Wi-Fi change makes the next token or password for home look again
        api.pinnedId = store.robotId
        api.networkKey = { app.getSystemService(ConnectivityManager::class.java)?.activeNetwork }
        // called from OkHttp's threads: the state changes on the main thread
        api.onRelayRefused = { viewModelScope.launch { relayRefused() } }
        api.onSessionChanged = { _, token ->
            store.token = token
            if (token == null && _session.value == H_Session.SignedIn) {
                stopLive("signed out")
                _session.value = H_Session.SignedOut(SIGN_IN_AGAIN)
            }
        }
        restore()
        // the first start after an update says so once, with the notes saved when it was downloaded
        val last = store.lastRunVersion
        if (last != null && H_Updates.isNewer(BuildConfig.VERSION_NAME, last)) {
            val notes = if (store.downloadedVersion == BuildConfig.VERSION_NAME) store.downloadedNotes.orEmpty() else ""
            _updateState.value = H_UpdateState.Updated(BuildConfig.VERSION_NAME, notes)
            _updateSheet.value = true
        }
        store.lastRunVersion = BuildConfig.VERSION_NAME
    }

    private fun restore() {
        val token = store.token
        // a robot is saved with its home address, or with only its relay (set up away from home)
        if (token == null || (homeBase == null && storedRelay() == null)) {
            _session.value = H_Session.SignedOut()
            return
        }
        sessionPassword = store.password
        viewModelScope.launch {
            // One robot token works both ways (the relay passes it to the same robot), so only the route is picked.
            useRoute(pickRoute(), token)
            // signed in before robots had ids (or before this update): the id is read before the token goes out and
            // kept only once the robot accepted the token, so it is the robot this phone really signed in to
            val seen = if (store.robotId == null) api.base?.let { b -> runCatching { api.authStatus(b) }.getOrNull() } else null
            try {
                api.session()
                seen?.robotId?.let(::pin)
                _session.value = H_Session.SignedIn
                loadBasics()
            } catch (e: H_AuthException) {
                _session.value = H_Session.SignedOut(SIGN_IN_AGAIN)
            } catch (e: H_RelayException) {
                // relayRefused() has said why; the session stays for the home Wi-Fi
                _session.value = H_Session.SignedIn
            } catch (e: Exception) {
                // Offline at launch: keep the session, the status bar says the robot is unreachable.
                _session.value = H_Session.SignedIn
                setLink(e)
            }
        }
    }

    /** Signs in to the saved robot. Away from home with a relay set up, the sign-in goes through the relay. */
    fun signIn(password: String, remember: Boolean) {
        val url = homeBase
        val relay = api.relay
        if (url == null && relay == null) return
        if (password.isEmpty()) {
            _signInError.value = "Enter the robot's password."
            return
        }
        if (SystemClock.elapsedRealtime() < _signInWaitUntil.value) return
        signInJob = viewModelScope.launch {
            _signingIn.value = true
            _signInError.value = null
            try {
                // no home address yet (set up away): always the relay
                val target = when {
                    url == null -> relay!!.base
                    relay != null && !api.reachable(url, 1500) -> relay.base
                    else -> url
                }
                val status = api.authStatus(target)
                if (status.setupRequired) {
                    _signInError.value = "The robot has no password yet. Open the robot's page on a computer at home and set it there."
                    return@launch
                }
                // signed in to another robot before: the one at the home address now gets no password (the relay
                // reaches the user's own robot by its key, so a sign-in through it may change the pinned id)
                val pinned = store.robotId
                if (target == url && pinned != null && status.robotId != pinned) {
                    _otherRobot.value = true
                    return@launch
                }
                api.login(target, password)
                pin(status.robotId)
                _otherRobot.value = false
                _route.value = if (target == url) H_Route.Home else H_Route.Away
                homeCheckedAt = SystemClock.elapsedRealtime()
                store.rememberPassword = remember
                store.password = if (remember) password else null
                sessionPassword = password
                _session.value = H_Session.SignedIn
                loadBasics()
            } catch (e: CancellationException) {
                throw e
            } catch (e: H_AuthException) {
                _signInError.value = "Wrong password."
            } catch (e: H_RelayException) {
                _signInError.value = RELAY_REFUSED
            } catch (e: H_OtherRobotException) {
                _otherRobot.value = true
            } catch (e: H_ApiException) {
                when {
                    // the robot counts wrong passwords; the screen counts down its wait and keeps the button off until then
                    e.status == 429 -> _signInWaitUntil.value = SystemClock.elapsedRealtime() + (e.retryAfterSec ?: 60) * 1000
                    e.message == RELAY_NO_ROBOT -> _signInError.value = RELAY_NO_ROBOT
                    else -> _signInError.value = "The robot couldn't sign you in right now. Try again."
                }
            } catch (e: Exception) {
                _signInError.value = "Couldn't reach the robot. Check the connection and try again."
            } finally {
                _signingIn.value = false
            }
        }
    }

    /** The robot this phone signed in to (null = none known): kept, and handed to the requests' check. */
    private fun pin(id: String?) {
        store.robotId = id
        api.pinnedId = id
    }

    /**
     * "It's my robot" (the robot was reset or replaced, so it shows a new id): the phone forgets the old id. Nothing is
     * sent by this; the user's next sign-in by hand pins the robot that accepts the password.
     */
    fun trustTheRobotHere() {
        pin(null)
        _otherRobot.value = false
        _signInError.value = null
    }

    /** Home's banner when a different robot answers: forget the old id and the saved sign-in, then sign in by hand. */
    fun signInToTheRobotHere() {
        trustTheRobotHere()
        signOut()
    }

    // ---- connecting a robot: a code or link, the Wi-Fi search or a typed address -> Confirm -> Sign in ----

    /** A link opened from outside the app, scanned or pasted: shown on Confirm, never applied on its own (any app can open one). */
    fun offerConnectLink(text: String) {
        if (H_RelayLink.looksLikeOne(text)) {
            // a relay's own link: added to the saved robot through the same Confirm screen (RelayAdded / RelayChanged / NewKey);
            // with no robot saved it sets one up through the relay alone (the portal hands out only this link)
            val home = store.baseUrl?.let { H_Endpoint.parse(it).getOrNull() }
            H_RelayLink.parse(text, testRelay = BuildConfig.DEBUG)
                .onSuccess { relay -> offer(H_ConnectLink(store.robotName.orEmpty(), home, relay), H_LinkSource.Code) }
                .onFailure { _linkError.value = it.message ?: H_ConnectLink.INCOMPLETE }
        } else {
            H_ConnectLink.parse(text, testRelay = BuildConfig.DEBUG)
                .onSuccess { offer(it, H_LinkSource.Code) }
                .onFailure { _linkError.value = it.message ?: H_ConnectLink.INCOMPLETE }
        }
    }

    fun dismissLinkError() {
        _linkError.value = null
    }

    /** A robot from the search. */
    fun offerFound(robot: H_FoundRobot) {
        offer(H_ConnectLink("", robot.base, null), H_LinkSource.Found, robot.robotId)
    }

    private fun offer(link: H_ConnectLink, source: H_LinkSource, robotId: String? = null) {
        val sameRobot = robotId != null && robotId == store.robotId
        val change = H_ConnectChange.of(store.baseUrl, store.relayUrl, store.relayKey, link, sameRobot)
        _linkError.value = null
        _pendingConnect.value = H_PendingConnect(link, source, change, store.robotName, store.relayUrl)
    }

    fun cancelConnect() {
        connectJob?.cancel()
        _pendingConnect.value = null
    }

    /** From a problem page back to the Confirm screen. */
    fun backToConfirm() {
        _pendingConnect.update { it?.copy(problem = null) }
    }

    /**
     * The user said yes. The robot is asked who it is first (at home, or through the code's relay when home doesn't
     * answer), so a robot that can't be used never costs the saved sign-in. Only then is the change applied.
     */
    fun confirmConnect() {
        val p = _pendingConnect.value ?: return
        if (p.checking) return
        if (p.change == H_ConnectChange.Same && _session.value == H_Session.SignedIn) {
            _pendingConnect.value = null // "Already connected": nothing to change
            _choosingRobot.value = false
            return
        }
        _pendingConnect.value = p.copy(checking = true, problem = null)
        connectJob = viewModelScope.launch {
            val (problem, version) = checkCandidate(p)
            if (_pendingConnect.value?.link != p.link) return@launch // cancelled or replaced meanwhile
            if (problem != null) {
                _pendingConnect.value = p.copy(checking = false, problem = problem, robotVersion = version)
            } else {
                applyConnect(p)
            }
        }
    }

    private suspend fun checkCandidate(p: H_PendingConnect): Pair<H_ConnectProblem?, String> {
        val home = p.link.home
        var answer = if (home != null) api.check(home, null, 2500) else H_RobotCheck.NoAnswer
        val relay = p.link.relay
        if (answer == H_RobotCheck.NoAnswer && relay != null) answer = api.check(relay.base, relay.key, 8000)
        return when (answer) {
            is H_RobotCheck.Answered -> {
                val s = answer.status
                when {
                    s.product != H_Discovery.PRODUCT -> H_ConnectProblem.NotOurs to s.version
                    s.setupRequired -> H_ConnectProblem.NoPassword to s.version
                    // a development build says "dev": not older than anything
                    s.version.firstOrNull()?.isDigit() == true && H_Updates.isNewer(MIN_ROBOT_VERSION, s.version) -> H_ConnectProblem.TooOld to s.version
                    else -> null to s.version
                }
            }
            H_RobotCheck.NoAnswer -> H_ConnectProblem.NoAnswer to ""
            H_RobotCheck.NotARobot -> H_ConnectProblem.NotARobot to ""
            H_RobotCheck.HomeOnly -> H_ConnectProblem.HomeOnly to ""
            H_RobotCheck.RelayRefused -> H_ConnectProblem.RelayRefused to ""
            H_RobotCheck.RelayNoRobot -> H_ConnectProblem.RelayNoRobot to ""
        }
    }

    /**
     * Saves the confirmed robot. A changed address of any kind drops the remembered password and the session first
     * (H_ConnectChange.signsInAgain); only a new key for the same relay keeps the sign-in.
     */
    private suspend fun applyConnect(p: H_PendingConnect) {
        val link = p.link
        val again = p.change.signsInAgain
        if (again) {
            stopLive("connected to another address", H_DriveStop.AddressChanged)
            store.password = null
            sessionPassword = null
            api.signOut()
            clearRobotData()
            // the same robot at a new address stays pinned: only that robot gets the password typed next
            if (p.change != H_ConnectChange.HomeChanged) pin(null)
            _otherRobot.value = false
        }
        if (p.change == H_ConnectChange.OtherRobot) forgetRelayQuietly()
        // a relay's own link set up away from home has no home address: the saved one (none) stays until the robot's code adds it
        link.home?.toString()?.trimEnd('/')?.let { home ->
            store.baseUrl = home
            _homeAddress.value = home
        }
        // a code names the robot; the search or a typed address keeps the name of the same robot, a new one has none
        val name = when {
            link.name.isNotBlank() -> link.name
            p.change == H_ConnectChange.OtherRobot -> null
            else -> store.robotName
        }
        store.robotName = name
        _robotName.value = name
        val relay = link.relay
        if (p.source == H_LinkSource.Code && relay != null) {
            // a link with a relay sets it; one without keeps the saved relay (Settings > Remove the relay takes it away)
            _relayProblem.value = null
            store.relayUrl = relay.base.toString()
            store.relayKey = relay.key
            if (p.change == H_ConnectChange.First || p.change == H_ConnectChange.RelayAdded || p.change == H_ConnectChange.RelayChanged || p.change == H_ConnectChange.HomeAdded) store.connection = "auto"
        }
        setRelay(storedRelay())
        _pendingConnect.value = null
        _choosingRobot.value = false
        if (_session.value == H_Session.SignedIn && !again) {
            switchRoute(pickRoute())
            _messages.tryEmit(if (p.change == H_ConnectChange.NewKey) "Relay key updated" else "Saved")
        } else {
            _session.value = H_Session.SignedOut()
        }
    }

    /** "Change" on the sign-in screen or "Find my robot" on Home (true) and back again (false). */
    fun chooseAnotherRobot(on: Boolean) {
        _choosingRobot.value = on
        if (!on) _search.value = H_Search.Idle
    }

    /** Settings > Connect a different robot: this phone forgets the robot, its relay and its saved password. */
    fun forgetRobot() {
        signOut()
        pin(null)
        _otherRobot.value = false
        forgetRelayQuietly()
        store.baseUrl = null
        _homeAddress.value = null
        store.robotName = null
        _robotName.value = null
        _relayProblem.value = null
        store.connection = "auto"
        _search.value = H_Search.Idle
    }

    /** The search screen was left: a robot found later must not open Confirm over whatever is on screen by then. */
    fun stopSearch() {
        searchJob?.cancel()
        _search.value = H_Search.Idle
    }

    /** Find my robot: asks every device on this phone's part of the Wi-Fi for the robot's status (about 2 s). */
    fun findRobots() {
        searchJob?.cancel()
        searchJob = viewModelScope.launch {
            // Debug builds only: files/debug_search.txt chooses what the search sees,
            // one robot address per line, or "nowifi". Without it they also ask the mock robot on the PC.
            val feed = if (BuildConfig.DEBUG) withContext(Dispatchers.IO) {
                File(getApplication<Application>().filesDir, "debug_search.txt").takeIf { it.exists() }?.readLines()?.map { it.trim() }?.filter { it.isNotEmpty() }
            } else null
            val own = H_Discovery.wifiAddress(getApplication())
            val candidates = feed?.mapNotNull { it.toHttpUrlOrNull() }
                ?: (own?.let { H_Discovery.candidates(it) }.orEmpty() + if (BuildConfig.DEBUG) DEBUG_ROBOTS else emptyList())
            if (feed?.contains("nowifi") ?: (own == null && !BuildConfig.DEBUG)) {
                _search.value = H_Search.NoWifi
                return@launch
            }
            _search.value = H_Search.Running(0f)
            val found = discovery.scan(candidates) { _search.value = H_Search.Running(it) }
            _search.value = H_Search.Done(found)
            // exactly one robot: no list, straight to Confirm
            if (found.size == 1) offerFound(found[0])
        }
    }

    /** Type the address: null = the robot answered and waits on Confirm; otherwise the words to show under the field. */
    suspend fun checkTyped(text: String): String? {
        if (text.isBlank()) return "Enter the robot's address."
        // a link pasted here instead of on the Scan screen (the robot's code, or the relay's link from the portal) works the same
        val t = text.trim()
        if (t.startsWith(H_ConnectLink.SCHEME + "://") || H_RelayLink.looksLikeOne(t)) {
            offerConnectLink(t)
            return null
        }
        val url = H_Endpoint.parse(text).getOrElse {
            return if (it.message?.startsWith("Plain http") == true) TYPED_INTERNET else "That is not a valid address."
        }
        if (!H_Endpoint.isPrivateHost(url.host)) return TYPED_INTERNET
        val robot = discovery.probe(url)
        return when {
            robot != null -> {
                offer(H_ConnectLink("", url, null), H_LinkSource.Typed, robot.robotId)
                null
            }
            api.check(url, null, 2500) == H_RobotCheck.NoAnswer ->
                "Nothing answered at that address. At home, check that this phone is on the robot's Wi-Fi and the robot is switched on. " +
                    "Away from home, turn your VPN on, or go back and paste your relay link instead."
            else -> "Something answered there, but it is not a robot running H Better Bot."
        }
    }

    /** From Settings: away from home only through the VPN from now on. */
    fun forgetRelay() {
        forgetRelayQuietly()
        viewModelScope.launch { if (_route.value == H_Route.Away) switchRoute(H_Route.Home) }
        _messages.tryEmit("Relay removed: the app now uses the home Wi-Fi or your VPN only")
    }

    private fun forgetRelayQuietly() {
        store.relayUrl = null
        store.relayKey = null
        setRelay(null)
    }

    private fun storedRelay(): H_Relay? {
        val base = store.relayUrl?.let { H_Endpoint.parse(it, keepPath = true).getOrNull() } ?: return null
        val key = store.relayKey ?: return null // its key was wiped by the system: scan the code again
        return H_Relay(base, key)
    }

    private fun setRelay(r: H_Relay?) {
        api.relay = r
        _relayAddress.value = r?.base?.toString()?.trimEnd('/')
    }

    /**
     * The relay turned this phone's key away: not used anymore this run, what ran through it stops, and the app says
     * what to do. The key stays stored until a new code replaces it, so one odd answer can't strand someone away from home.
     */
    private suspend fun relayRefused() {
        if (api.relay == null) return
        setRelay(null)
        _relayProblem.value = RELAY_REFUSED
        if (_route.value == H_Route.Away) {
            stopLive("the relay refused this phone")
            useRoute(H_Route.Home)
        }
        _messages.tryEmit(RELAY_REFUSED)
    }

    // ---- the route: the robot's home address or the user's relay ----

    private suspend fun pickRoute(): H_Route {
        val home = homeBase
        val relay = api.relay
        return when {
            relay == null || store.connection == "home" -> H_Route.Home
            store.connection == "away" || home == null -> H_Route.Away
            api.reachable(home, 1500) -> H_Route.Home
            else -> H_Route.Away
        }
    }

    private fun useRoute(r: H_Route, token: String? = api.token) {
        val base = if (r == H_Route.Away) api.relay?.base else homeBase
        _route.value = if (base == null) H_Route.Home else r
        api.restore(base ?: homeBase, token)
        homeCheckedAt = SystemClock.elapsedRealtime()
    }

    /**
     * Moves the session to the other route. Driving stops first (a drive socket can't move with it); the camera
     * reconnects by itself on the new address.
     */
    private suspend fun switchRoute(r: H_Route) {
        if (r == _route.value) return
        drive.disarm(if (r == H_Route.Away) "Left the home Wi-Fi: now through your relay" else "Back on the home Wi-Fi")
        useRoute(r)
        setLink(null)
        refreshState()
    }

    /**
     * Auto mode, from the status poll: the home address gone quiet -> the relay; on the relay, every 20 s a quick look
     * whether the robot answers at home again - but never in the middle of driving.
     */
    private suspend fun checkRoute() {
        if (store.connection != "auto" || api.relay == null) return
        when (_route.value) {
            // three silent polls (~9 s), and never under a driver's hands
            H_Route.Home -> if (_link.value != null && unreachable >= 3 && drive.state.value is H_DriveState.Disarmed) switchRoute(H_Route.Away)
            H_Route.Away -> {
                val now = SystemClock.elapsedRealtime()
                if (now - homeCheckedAt > 20_000 && !drive.isArmed) {
                    homeCheckedAt = now
                    val home = homeBase
                    if (home != null && api.reachable(home, 1200)) switchRoute(H_Route.Home)
                }
            }
        }
    }

    fun setConnection(mode: String) {
        store.connection = mode
        viewModelScope.launch { switchRoute(pickRoute()) }
    }

    fun signOut() {
        stopLive("signed out")
        store.password = null
        sessionPassword = null
        _session.value = H_Session.SignedOut()
        api.signOut()
        clearRobotData()
    }

    /** What the app shows and does with the robot: ended and cleared, so nothing of it turns up at another robot. */
    private fun clearRobotData() {
        signInJob?.cancel()
        robotWork.coroutineContext.cancelChildren()
        wantedMode = null
        wantedOrder = null
        wantedSettings.clear()
        _robot.value = null
        _rooms.value = emptyList()
        _roomsLoaded.value = false
        _runClock.value = null
        _cleanMode.value = null
        _water.value = null
        _map.value = null
        _mapMissing.value = false
        _track.value = H_TrackDto()
        _runs.value = null
        _runsFailed.value = false
        _mapError.value = null
        _robotSettings.value = null
        _ssh.value = null
        _sshFailed.value = false
        _robotVersion.value = null
        _robotUpdate.value = H_RobotUpdateUi()
        _signInError.value = null
        _signInWaitUntil.value = 0
        unreachable = 0
        setLink(null)
    }

    fun setRememberPassword(remember: Boolean) {
        store.rememberPassword = remember
        store.password = if (remember) sessionPassword else null
        if (remember && sessionPassword == null) _messages.tryEmit("The password will be remembered the next time you sign in.")
    }

    fun setVacuumOffWhileDriving(on: Boolean) {
        store.vacuumOffWhileDriving = on
    }

    fun setCameraWanted(on: Boolean) {
        _cameraWanted.value = on
        if (!on) camera.stop("turned off")
    }

    // ---- pictures and videos of the camera ----

    val captures = H_Captures(app, store)

    /** Where pictures and videos go, as Settings shows it; [picturesPicked] / [videosPicked]: a folder the user chose. */
    data class H_CaptureFolders(val pictures: String, val videos: String, val picturesPicked: Boolean, val videosPicked: Boolean)
    private val _captureFolders = MutableStateFlow(captureFolders())
    val captureFolders: StateFlow<H_CaptureFolders> = _captureFolders
    private fun captureFolders() = H_CaptureFolders(
        captures.folderLabel(H_Captures.Kind.Picture), captures.folderLabel(H_Captures.Kind.Video),
        captures.picked(H_Captures.Kind.Picture) != null, captures.picked(H_Captures.Kind.Video) != null,
    )

    /** Settings > Pictures and videos: a picked folder, or null for the default one. */
    fun setCaptureFolder(kind: H_Captures.Kind, tree: Uri?) {
        try {
            captures.setFolder(kind, tree)
        } catch (e: SecurityException) {
            _messages.tryEmit("That folder can't be used. Pick another one.")
        }
        _captureFolders.value = captureFolders()
    }

    /** A video being written; [startedAt] (System.nanoTime in ms, the LIVE badge's clock) runs the REC clock. */
    class H_Recording(val startedAt: Long)
    private val _recording = MutableStateFlow<H_Recording?>(null)
    val recording: StateFlow<H_Recording?> = _recording
    private var recordJob: Job? = null
    @Volatile private var recordStopWhy: String? = null

    init {
        // a recording ends when the camera does (a short reconnect keeps it going). Here, after the fields it reads:
        // the collector starts at once on the main thread, inside the constructor.
        viewModelScope.launch {
            camera.stats.collect { s ->
                if (_recording.value != null && s.status != H_CameraStatus.Live && s.status != H_CameraStatus.Reconnecting) {
                    stopRecording("the camera went off")
                }
            }
        }
        // the microphone is never on without the controls, whatever ended the drive
        viewModelScope.launch {
            drive.state.collect {
                if (it is H_DriveState.Arming) talk.stop("The connection dropped, so Talk is off. Tap it again to go on.")
                else if (it is H_DriveState.Disarmed) talk.stop()
            }
        }
        viewModelScope.launch { talk.state.collect { s -> (s as? H_TalkState.Off)?.problem?.let(::say) } }
    }

    fun say(text: String) {
        _messages.tryEmit(text)
    }

    /** Saves the frame on screen as the robot sent it (full size, no app overlay). */
    fun takePicture() {
        val frame = camera.lastRaw
        if (frame == null) {
            _messages.tryEmit("No picture yet. Wait for the camera.")
        } else {
            viewModelScope.launch(Dispatchers.IO) {
                val said = try {
                    savedWords("Picture", captures.savePicture(frame.jpeg), null)
                } catch (e: Exception) {
                    "Couldn't save the picture: ${e.readable()}"
                }
                _messages.tryEmit(said)
            }
        }
    }

    /**
     * Records every camera frame into an MP4 until [stopRecording], or until the camera stops (the screen was left, the
     * app went to the background, the stream ended): the file is finished on every way out, or it would not play.
     */
    fun startRecording() {
        val first = camera.lastRaw
        if (_recording.value != null) return
        if (first == null) {
            _messages.tryEmit("No picture yet. Wait for the camera.")
            return
        }
        recordStopWhy = null
        _recording.value = H_Recording(System.nanoTime() / 1_000_000)
        recordJob = viewModelScope.launch(Dispatchers.IO) {
            var target: H_Captures.Target? = null
            var recorder: H_VideoRecorder? = null
            var problem: Throwable? = null
            try {
                target = captures.create(H_Captures.Kind.Video)
                val file = captures.open(target)
                recorder = try {
                    H_VideoRecorder(file, first.jpeg)
                } catch (e: Exception) {
                    file.close()
                    throw e
                }
                recorder.add(first.jpeg)
                camera.raw.collect { recorder.add(it.jpeg) }
            } catch (e: Exception) {
                if (e !is CancellationException) problem = e
            } finally {
                withContext(NonCancellable) {
                    val said = when {
                        recorder != null -> try {
                            val ms = recorder.finish()
                            captures.finish(target!!)
                            savedWords("Video", target, ms)
                        } catch (e: Exception) {
                            captures.discard(target!!)
                            "Couldn't save the video: ${e.readable()}"
                        }
                        else -> {
                            target?.let(captures::discard)
                            "Couldn't record: ${(problem ?: IOException("stopped")).readable()}"
                        }
                    }
                    _recording.value = null
                    _messages.tryEmit(recordStopWhy?.let { "Recording stopped: $it. $said" } ?: said)
                }
            }
        }
    }

    /** Ends a recording; [why] is said with the result when it was not the user's own tap. */
    fun stopRecording(why: String? = null) {
        if (recordStopWhy == null) recordStopWhy = why
        recordJob?.cancel()
    }

    private fun savedWords(what: String, target: H_Captures.Target, ms: Long?): String {
        val length = ms?.let { " (%d:%02d)".format(it / 60000, it / 1000 % 60) }.orEmpty()
        return if (target.fellBack) "The picked folder can't be used anymore. $what$length saved to ${target.label}."
        else "$what$length saved to ${target.label}."
    }

    /** The app left the screen: nothing may keep driving or streaming in the background; a download starts again next time. */
    fun onBackground() {
        stopLive("the app went to the background", H_DriveStop.LeftApp)
        // the phone may be on another Wi-Fi when it comes back: the robot is asked again before anything secret
        api.forgetHomeCheck()
        if (downloadJob?.isActive == true) cancelDownload()
    }

    private fun stopLive(reason: String, cause: H_DriveStop = H_DriveStop.Other) {
        drive.disarm("Stopped: $reason", cause)
        camera.stop(reason)
    }

    // ---- polling (driven by the screens, only while visible) ----

    suspend fun pollState() {
        var n = 0
        while (true) {
            refreshState()
            checkRoute()
            // The mode can change from the SwitchBot app too; reload it every ~12 s so the card never shows a stale value.
            when (n++ % 4) { 0 -> refreshCleanMode(); 2 -> loadMissing() }
            delay(3000)
        }
    }

    private suspend fun refreshCleanMode() {
        if (modeJob?.isActive == true) return // a save of the user's own choice is on its way; don't flicker it back
        runCatching { _cleanMode.value = api.cleanMode() }
        refreshWater()
    }

    /** The pump table can change on the robot (installed, or reset by a firmware update), so it is re-read with the mode. */
    private suspend fun refreshWater() {
        try {
            _water.value = api.waterLevels()
        } catch (e: CancellationException) {
            throw e
        } catch (e: H_ApiException) {
            if (e.status == 404 || e.status == 405) _water.value = null
        } catch (e: Exception) {
            // unreachable for a moment: keep what we had
        }
    }

    private suspend fun refreshState() {
        try {
            val before = _robot.value?.state
            val now = api.state()
            _robot.value = now
            setLink(null)
            unreachable = 0
            noteRun(before, now.state)
        } catch (e: H_AuthException) {
            // onSessionChanged already moved us to the sign-in screen if re-login failed. No address at all = set up with
            // only a relay, and the relay refused the key: nothing is left to ask.
            if (api.base == null) setLink(H_RelayException())
        } catch (e: H_RelayException) {
            // relayRefused() handled it
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            unreachable = when {
                // a stranger's robot at home: in auto mode the relay takes over at the next check, no three polls
                e is H_OtherRobotException -> 3
                e is java.io.IOException && e !is H_ApiException -> unreachable + 1
                else -> 0
            }
            setLink(e)
        }
    }

    private fun setLink(e: Exception?) {
        _link.value = e?.readable()
        _offline.value = e?.let { H_Offline.of(it, _route.value == H_Route.Away) }
    }

    private var clockAsked = 0L

    /**
     * Keeps Home's detail line true: while a clean runs, when it started (the robot's track knows, read once) and when
     * it was paused; when a clean has just ended, the history is read again so "Last clean" names it.
     */
    private fun noteRun(before: String?, state: String) {
        val active = setOf("cleaning", "paused", "returning")
        val clock = _runClock.value
        if (state !in active) {
            _runClock.value = null
            if (before in active) loadRuns(quiet = true)
        } else if (clock == null) {
            // the track carries every point of the run, so it is read at most every 30 s until the robot has started one
            if (System.currentTimeMillis() - clockAsked > 30_000) {
                clockAsked = System.currentTimeMillis()
                robotWork.launch {
                    runCatching { api.track() }.getOrNull()?.takeIf { it.running && it.started > 0 }?.let {
                        _runClock.value = H_RunClock(it.started, if (_robot.value?.state == "paused") System.currentTimeMillis() else null)
                    }
                }
            }
        } else if ((state == "paused") != (clock.pausedAt != null)) {
            _runClock.value = clock.copy(pausedAt = if (state == "paused") System.currentTimeMillis() else null)
        }
    }

    /** Pull down on Home, and Try again: the state, the rooms, the cleaning mode and the last clean, then [done]. */
    fun refreshAll(done: () -> Unit) = robotWork.launch {
        api.forgetHomeCheck()
        try {
            refreshState()
            refreshCleanMode()
            runCatching { setRooms(api.rooms()) }
            loadRuns(quiet = true).join()
            loadRobotSettings().join()
        } finally {
            done()
        }
    }

    /**
     * The words of the small bar when something didn't go through: what did not happen, never the raw error (that goes
     * to Diagnostics). The robot's own refusals are full sentences and are shown as they are.
     */
    private fun failed(e: Exception, what: String? = null): String {
        _lastError.value = e.readable()
        val robotSaid = (e as? H_ApiException)?.takeIf { !it.noRobot && it.status in 400..499 }?.message
        return when {
            e is H_ApiException && !e.noRobot && (e.status == 404 || e.status == 405) -> "That needs a newer version on the robot."
            // the first seconds after a start: the robot's server answers, its controller not yet
            e is H_ApiException && !e.noRobot && e.status == 503 && e.message.orEmpty().contains("still starting") -> "The robot is still starting. Try again in a moment."
            e is H_ApiException && e.status == 403 && _route.value == H_Route.Away -> "That can only be changed at home."
            e is H_OtherRobotException -> "A different robot answers at the home address. Nothing was sent to it."
            e is H_RelayException -> "Your relay refused this phone. Nothing was changed."
            e is H_AuthException -> "Sign in again first. Nothing was changed."
            robotSaid != null && robotSaid.length < 160 && robotSaid.firstOrNull()?.isUpperCase() == true && robotSaid.trimEnd().endsWith('.') -> robotSaid
            what != null -> what
            e is H_ApiException && !e.noRobot -> "The robot couldn't do that right now."
            else -> "Couldn't reach the robot. Nothing was changed."
        }
    }

    suspend fun pollTrack() {
        while (true) {
            runCatching { _track.value = api.track() }
            delay(3000)
        }
    }

    private fun loadBasics() {
        robotWork.launch { refreshState() }
        robotWork.launch { runCatching { _cleanMode.value = api.cleanMode() } }
        robotWork.launch { refreshWater() }
        loadRooms()
        loadRuns(quiet = true)
        loadVersion()
        refreshRobotUpdate()
    }

    /** What is read once after signing in, asked again while it isn't there: that one answer can get lost. */
    private fun loadMissing() {
        if (_robot.value == null) return
        if (!_roomsLoaded.value) loadRooms()
        if (_runs.value == null && !_runsFailed.value) loadRuns(quiet = true)
        if (_robotVersion.value == null) loadVersion()
    }

    private fun loadRooms() = robotWork.launch { runCatching { setRooms(api.rooms()) } }

    private fun loadVersion() = robotWork.launch {
        api.base?.let { b -> runCatching { _robotVersion.value = api.authStatus(b).version.ifBlank { null } } }
    }

    // ---- the robot's own software update ----

    /**
     * Reads what the robot says about its update. [look] = Settings is open: the robot is asked to look on GitHub, from
     * away only one that takes that (it answers from its last look when that was minutes ago). When the look fails: the read.
     */
    fun refreshRobotUpdate(look: Boolean = false) {
        if (robotUpdateJob?.isActive == true) return
        robotWork.launch {
            val known = _robotUpdate.value.status
            val ask = look && known?.online == true && (_route.value == H_Route.Home || known.fromAnywhere)
            val s = (if (ask) runCatching { api.checkRobotUpdate(known?.fromAnywhere == true) }.getOrNull() else null) ?: runCatching { api.robotUpdate() }.getOrNull()
            if (s != null && robotUpdateJob?.isActive != true) _robotUpdate.update { it.copy(status = s) }
        }
    }

    private fun robotUpdatePhase(p: H_RobotUpdatePhase) = _robotUpdate.update { it.copy(phase = p) }

    /**
     * Installs the update that waits. The robot answers at once and works behind it; the app follows its status,
     * through the restart (no answer for about a minute), to the version it comes back on.
     */
    fun startRobotUpdate() {
        val from = _robotUpdate.value.status ?: return
        if (robotUpdateJob?.isActive == true) return
        val to = from.latest.removePrefix("v")
        robotUpdateJob = robotWork.launch {
            robotUpdatePhase(H_RobotUpdatePhase.Starting)
            try {
                api.applyRobotUpdate(from.fromAnywhere)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                robotUpdatePhase(H_RobotUpdatePhase.Failed(failed(e)))
                return@launch
            }
            robotUpdatePhase(H_RobotUpdatePhase.Installing(to))
            val began = SystemClock.elapsedRealtime()
            var quietSince = 0L
            var restarted = false // it was silent once: only then can an old version mean that it went back
            while (true) {
                delay(2_000)
                val now = SystemClock.elapsedRealtime()
                var signedOut = false
                val s = try {
                    api.robotUpdate()
                } catch (e: CancellationException) {
                    throw e
                } catch (e: H_AuthException) {
                    signedOut = true
                    null
                } catch (e: Exception) {
                    null
                }
                // the robot's restart ends every sign-in; with no saved password the app can't sign in again, but the
                // public status still says which build came up
                if (signedOut) {
                    val seen = api.base?.let { b ->
                        try {
                            api.authStatus(b)
                        } catch (e: CancellationException) {
                            throw e
                        } catch (e: Exception) {
                            null
                        }
                    }?.version?.removePrefix("v")
                    if (!seen.isNullOrBlank()) {
                        // the robot fetches the newest release itself, which may be newer than the one offered here
                        val updated = H_Updates.isNewer(seen, from.current)
                        if (!updated && !restarted && now - began < ROBOT_UPDATE_LONGEST_MS) continue // still installing
                        _robotVersion.value = seen
                        robotUpdatePhase(if (updated) H_RobotUpdatePhase.Done(seen) else H_RobotUpdatePhase.WentBack(seen))
                        return@launch
                    }
                }
                if (s == null) {
                    restarted = true
                    if (quietSince == 0L) {
                        quietSince = now
                        robotUpdatePhase(H_RobotUpdatePhase.Restarting(to))
                    }
                    if (now - quietSince > ROBOT_UPDATE_SILENCE_MS) break
                    continue
                }
                quietSince = 0L
                _robotUpdate.update { it.copy(status = s) }
                when {
                    s.state == "error" -> {
                        robotUpdatePhase(H_RobotUpdatePhase.Failed(s.error ?: "The update didn't install. The robot keeps version ${from.current}."))
                        return@launch
                    }
                    s.state == "applying" -> {
                        if (now - began > ROBOT_UPDATE_LONGEST_MS) break
                        robotUpdatePhase(H_RobotUpdatePhase.Installing(to))
                    }
                    // after the install only a restart sets idle again: the version tells which build came up
                    H_Updates.isNewer(s.current, from.current) -> {
                        _robotVersion.value = s.current
                        robotUpdatePhase(H_RobotUpdatePhase.Done(s.current.removePrefix("v")))
                        return@launch
                    }
                    else -> {
                        robotUpdatePhase(H_RobotUpdatePhase.WentBack(s.current.removePrefix("v")))
                        return@launch
                    }
                }
            }
            robotUpdatePhase(H_RobotUpdatePhase.NoAnswer)
        }
    }

    /** Clears a finished install's line (never one that still runs). */
    fun dismissRobotUpdate() {
        if (robotUpdateJob?.isActive != true) robotUpdatePhase(H_RobotUpdatePhase.None)
    }

    fun loadMap(force: Boolean = false) {
        if (!force && _map.value != null) return
        robotWork.launch {
            _mapError.value = null
            _mapMissing.value = false
            try {
                fetchMap()
            } catch (e: Exception) {
                when {
                    e is CancellationException -> throw e
                    isNoMap(e) -> _mapMissing.value = true
                    _map.value != null -> _messages.tryEmit(failed(e, "The map couldn't be loaded. You see the last one."))
                    else -> _mapError.value = e.readable()
                }
            }
        }
    }

    private suspend fun fetchMap() {
        val dto = api.map()
        if (dto.width <= 0 || dto.height <= 0 || dto.imagePng.isBlank()) throw H_NoMapException()
        val image = withContext(Dispatchers.Default) { decodeDataUrl(dto.imagePng) }
        _map.value = H_MapUi(dto, image)
    }

    /**
     * A map change on the robot (zones, room names / merge / split). On success the map and the room list
     * are reloaded so every screen shows the robot's new state; on failure the robot's own message is shown.
     */
    private fun mapEdit(done: String, onDone: () -> Unit = {}, block: suspend () -> Unit) {
        if ("map" in _busy.value) return
        _busy.update { it + "map" }
        robotWork.launch {
            try {
                block()
                _messages.tryEmit(done)
                onDone()
                runCatching { fetchMap() }
                runCatching { setRooms(api.rooms()) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                _messages.tryEmit(failed(e))
            } finally {
                _busy.update { it - "map" }
            }
        }
    }

    fun addZone(kind: String, polygon: List<Double>, onDone: () -> Unit) =
        mapEdit("Zone added", onDone) { api.addZone(kind, polygon) }
    fun updateZone(id: String, polygon: List<Double>, onDone: () -> Unit) =
        mapEdit("Zone saved", onDone) { api.updateZone(id, polygon) }
    fun deleteZone(id: String, onDone: () -> Unit) =
        mapEdit("Zone deleted", onDone) { api.deleteZone(id) }
    fun renameRoom(id: String, name: String, onDone: () -> Unit) =
        mapEdit("Room renamed", onDone) { api.renameRoom(id, name) }
    fun setRoomFloor(id: String, floor: String, onDone: () -> Unit) =
        mapEdit("Floor saved", onDone) { api.setRoomFloor(id, floor) }
    fun mergeRooms(ids: List<String>, name: String, onDone: () -> Unit) =
        mapEdit("Rooms merged", onDone) { api.mergeRooms(ids, name) }
    fun splitRoom(id: String, line: List<Double>, newName: String, onDone: () -> Unit) =
        mapEdit("Room split", onDone) { api.splitRoom(id, line, newName) }

    // ---- robot access (SSH), for updating the robot from a PC ----

    private val _ssh = MutableStateFlow<H_SshStatus?>(null)
    val ssh: StateFlow<H_SshStatus?> = _ssh

    private val _sshFailed = MutableStateFlow(false)
    val sshFailed: StateFlow<Boolean> = _sshFailed

    fun refreshSsh() = robotWork.launch {
        _sshFailed.value = false
        try {
            _ssh.value = api.sshStatus()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            _sshFailed.value = true
        }
    }

    private fun sshAct(done: String, block: suspend () -> Unit) = act("ssh", done) {
        block()
        _ssh.value = api.sshStatus()
    }

    fun setSsh(enabled: Boolean) = sshAct(if (enabled) "SSH is on" else "SSH is off") { api.setSsh(enabled) }
    fun addSshKey(line: String) = sshAct("Key added") { api.addSshKey(line.trim()) }
    fun removeSshKey(blob: String) = sshAct("Key removed") { api.removeSshKey(blob) }

    fun cleanAreas(areas: List<List<Double>>, onFail: () -> Unit) =
        act("clean", if (areas.size == 1) "Cleaning 1 area" else "Cleaning ${areas.size} areas", onFail) { api.cleanAreas(areas) }

    // ---- actions ----

    /** Runs one robot action; [onFail] is told when it didn't go through (the screen may undo what it showed). */
    private fun act(key: String, done: String? = null, onFail: (() -> Unit)? = null, block: suspend () -> Unit) {
        if (key in _busy.value) return
        _busy.update { it + key }
        robotWork.launch {
            try {
                block()
                done?.let { _messages.tryEmit(it) }
                delay(600)
                refreshState()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                _messages.tryEmit(failed(e))
                onFail?.invoke()
            } finally {
                _busy.update { it - key }
            }
        }
    }

    fun cleanAll() = act("clean", "Cleaning the whole home") { api.clean(emptyList()) }

    fun cleanRooms(ids: List<String>) {
        if (ids.isEmpty()) return // for the robot no rooms means the whole home
        act("clean", if (ids.size == 1) "Cleaning 1 room" else "Cleaning ${ids.size} rooms") { api.clean(ids) }
    }

    /** While driving, the session ends first and the robot gets a moment to leave manual mode: it is still being steered. */
    fun dock() = act("robot/dock", "Going back to the dock") {
        if (drive.state.value !is H_DriveState.Disarmed) {
            drive.disarm(null)
            delay(1500)
        }
        api.command("robot/dock")
    }

    fun command(name: String, done: String? = null) = act(name, done) { api.command(name) }
    fun selfClean(action: Int, done: String) = act("self$action", done) { api.selfClean(action) }

    private var modeJob: Job? = null
    @Volatile private var wantedMode: H_CleanMode? = null

    /** True while a pump table change runs on the robot (about ten seconds). */
    private val _waterBusy = MutableStateFlow(false)
    val waterBusy: StateFlow<Boolean> = _waterBusy

    fun installExtraWaterLevels(done: () -> Unit) =
        changeWater("Very high and Custom are ready.", done) { api.installExtraWaterLevels() }

    fun setCustomWater(onMs: Int, offMs: Int, done: () -> Unit) =
        changeWater("Custom water saved.", done) { api.setCustomWater(onMs, offMs) }

    // One pump table change at a time; the robot refuses it unless it rests on the dock and says why.
    private fun changeWater(ok: String, done: () -> Unit, change: suspend () -> H_WaterInfo) {
        if (_waterBusy.value) return
        _waterBusy.value = true
        robotWork.launch {
            try {
                _water.value = change()
                _messages.tryEmit(ok)
                done()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                _messages.tryEmit(failed(e))
                runCatching { _water.value = api.waterLevels() }
            } finally {
                _waterBusy.value = false
            }
        }
    }

    /**
     * Shown at once and saved by one sender: the robot needs 1-2 s per save, so taps made meanwhile are neither fired in
     * parallel nor cancelled half-way; the sender sends the newest choice when the current save is done.
     */
    fun updateCleanMode(mode: H_CleanMode) {
        _cleanMode.value = mode
        wantedMode = mode
        if (modeJob?.isActive == true) return
        modeJob = robotWork.launch {
            delay(350)
            while (true) {
                val target = wantedMode ?: break
                try {
                    val saved = api.setCleanMode(target)
                    if (wantedMode == target) {
                        wantedMode = null
                        _cleanMode.value = saved
                        break
                    }
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    wantedMode = null
                    _messages.tryEmit(failed(e, "The cleaning mode was not saved. Try again."))
                    runCatching { _cleanMode.value = api.cleanMode() } // show what the robot really has
                    break
                }
            }
        }
    }

    private var orderJob: Job? = null
    @Volatile private var wantedOrder: List<String>? = null

    /** Rooms from the robot, kept in the layout being saved right now (a refresh mid-save must not snap it back). */
    private fun setRooms(list: List<H_Room>) {
        _roomsLoaded.value = true
        val w = wantedOrder
        _rooms.value = if (w == null) list else H_RoomOrder.apply(list, w)
    }

    /**
     * The rooms were dragged into a new layout: shown at once and saved on the robot by ONE sender, the newest layout
     * winning (like the cleaning mode). A failed save shows why and reloads the robot's real order.
     */
    fun reorderRooms(ids: List<String>) {
        _rooms.value = H_RoomOrder.apply(_rooms.value, ids)
        wantedOrder = ids
        if (orderJob?.isActive == true) return
        orderJob = robotWork.launch {
            while (true) {
                val target = wantedOrder ?: break
                try {
                    val saved = api.setRoomOrder(target)
                    if (wantedOrder == target) {
                        wantedOrder = null
                        if (saved.isNotEmpty()) _rooms.value = saved
                        break
                    }
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    wantedOrder = null
                    _messages.tryEmit(failed(e, "The room order was not saved. Try again."))
                    runCatching { setRooms(api.rooms()) }
                    break
                }
            }
        }
    }

    fun loadRobotSettings() = robotWork.launch {
        // after a failure the card goes back to its loading shapes, so Try again visibly does something
        if (_robotSettings.value?.isEmpty() == true) _robotSettings.value = null
        try {
            _robotSettings.value = api.robotSettings()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            // the ones read before stay on the screen
            _robotSettings.update { it.orEmpty() }
        }
    }

    /** The newest value of each setting that is being saved, by its key. */
    private val wantedSettings = mutableMapOf<String, Int>()

    /** Shown at once and saved by one sender per setting, the newest value winning; when the robot refuses, its own values show again. */
    fun changeRobotSetting(setting: H_RobotSetting, value: Int) {
        fun show(now: H_RobotSetting) = _robotSettings.update { list -> list?.map { if (it.key == now.key) now else it } }
        val key = setting.key
        show(setting.at(value))
        val sending = key in wantedSettings
        wantedSettings[key] = value
        if (sending) return
        robotWork.launch {
            try {
                do {
                    val target = wantedSettings.getValue(key)
                    val saved = api.changeRobotSetting(key, target)
                    val newest = wantedSettings[key] == target
                    if (newest) show(saved)
                } while (!newest)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                show(setting)
                _messages.tryEmit(failed(e))
                loadRobotSettings()
            } finally {
                wantedSettings.remove(key)
            }
        }
    }

    /** [quiet] = Home's own read for "Last clean": a failure says nothing and leaves the list as it was. */
    fun loadRuns(quiet: Boolean = false) = robotWork.launch {
        try {
            _runsFailed.value = false
            _runs.value = api.runs()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            // no list yet: the sheet says it in place; an older list stays on screen and the message bar tells
            if (!quiet) {
                if (_runs.value == null) _runsFailed.value = true
                else _messages.tryEmit(failed(e, "Couldn't load the history."))
            }
        }
    }

    /** One run with its path, for drawing it on the map; null (and a message) if it can't be loaded. */
    suspend fun fetchRun(id: String): H_RunDto? = try {
        api.run(id)
    } catch (e: CancellationException) {
        throw e
    } catch (e: Exception) {
        _messages.tryEmit(failed(e, "Couldn't load that run."))
        null
    }

    /** [byHand] = Settings > Check now; otherwise at most once a day, only with "Check for updates" on, and silent when it fails. */
    fun checkForUpdate(byHand: Boolean): Job? {
        if (!updates.enabled) return null
        if (!byHand) {
            // the release found last time is not kept over a restart of the app: then it is looked up again at once
            val lost = _update.value == null && H_Updates.isNewer(store.foundVersion.orEmpty(), BuildConfig.VERSION_NAME)
            if (!store.checkUpdates || (!lost && System.currentTimeMillis() - store.lastUpdateCheck < DAY_MS)) return null
        }
        return viewModelScope.launch {
            if (byHand) _updateCheck.value = "Checking…"
            try {
                val r = updates.newer()
                store.lastUpdateCheck = System.currentTimeMillis()
                store.foundVersion = r?.version
                // a newer one than the one that was downloaded: that download is no longer what the card names
                if (r?.version != _update.value?.version && _updateState.value == H_UpdateState.Ready) _updateState.value = H_UpdateState.Notes
                _update.value = r
                _updateChecked.value = true
                if (byHand) _updateCheck.value = if (r == null) "You have the newest version." else null
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                _updateChecked.value = false
                // a 404 means GitHub has no published release (or the repository isn't public yet), not a bad connection
                val code = (e as? H_Updates.H_GitHubAnswer)?.code
                if (byHand) _updateCheck.value = when (code) {
                    404 -> "GitHub has no H Better Bot release yet. Try again later."
                    null -> "Couldn't reach GitHub. Check the internet connection and try again."
                    else -> "GitHub couldn't answer the check right now ($code). Try again later."
                }
            }
        }
    }

    fun setCheckUpdates(on: Boolean) {
        store.checkUpdates = on
    }

    /** The Home card's or Settings' "What's new": the sheet at the step the update is at. */
    fun openUpdate() {
        if (_update.value == null) return
        val atWork = _updateState.value.let { it is H_UpdateState.Downloading || it == H_UpdateState.Checking || it == H_UpdateState.Ready }
        if (!atWork) _updateState.value = H_UpdateState.Notes // not back at an old "no space" or "mobile data" page
        _updateSheet.value = true
    }

    /** The sheet pulled down: a download goes on, the Home card shows it. */
    fun closeUpdateSheet() {
        _updateSheet.value = false
        if (_updateState.value is H_UpdateState.Updated) _updateState.value = H_UpdateState.Notes
    }

    /** "Later": the Home card hides for 3 days; the dot on Settings stays. */
    fun updateLater() {
        _updateSheet.value = false
        val until = System.currentTimeMillis() + 3 * DAY_MS
        store.updateLaterUntil = until
        _updateLaterUntil.value = until
    }

    fun skipUpdate() {
        val v = _update.value?.version ?: return
        store.skippedVersion = v
        _skippedVersion.value = v
        _updateSheet.value = false
        _messages.tryEmit("Skipped $v. You'll hear about the next one.")
    }

    /**
     * Update now: on mobile data it asks first ([anyway] = the user said download anyway), then Android's install
     * switch for this app must be on, then the download starts.
     */
    fun startUpdate(anyway: Boolean = false) {
        val app = getApplication<Application>()
        val metered = app.getSystemService(ConnectivityManager::class.java)?.isActiveNetworkMetered == true
        _updateSheet.value = true
        when {
            metered && !anyway -> _updateState.value = H_UpdateState.MobileData
            !H_Updates.mayInstall(app) -> _updateState.value = H_UpdateState.Allow(stillOff = false)
            else -> download()
        }
    }

    /** Back from Android's switch (the screen calls this when the app is in front again). */
    fun installSwitchChecked() {
        val state = _updateState.value as? H_UpdateState.Allow ?: return
        if (H_Updates.mayInstall(getApplication())) {
            _messages.tryEmit("Thank you.")
            download()
        } else if (!state.stillOff) {
            _updateState.value = H_UpdateState.Allow(stillOff = true)
        }
    }

    private fun download() {
        val release = _update.value ?: return
        downloadJob?.cancel()
        _updateState.value = H_UpdateState.Downloading(0f)
        downloadJob = viewModelScope.launch {
            try {
                val file = updates.download(H_Updates.folder(getApplication()), release) { p ->
                    // Only while this download is the live one and still downloading: after Cancel (or a new download) the
                    // old one's last piece must not write "Downloading" back over the sheet. update{} makes the check and
                    // the write one step, so Cancel can't slip between them.
                    _updateState.update { s ->
                        if (isActive && (s is H_UpdateState.Downloading || s == H_UpdateState.Checking)) {
                            if (p >= 1f) H_UpdateState.Checking else H_UpdateState.Downloading(p)
                        } else s
                    }
                }
                checksumFails = 0
                downloadedApk = file
                store.downloadedVersion = release.version
                store.downloadedNotes = release.notes
                _updateState.value = H_UpdateState.Ready
                _updateSheet.value = true
            } catch (e: CancellationException) {
                throw e
            } catch (e: IOException) {
                _updateState.value = when {
                    e.message?.contains("checksum") == true -> {
                        checksumFails++
                        H_UpdateState.Failed(H_UpdateFailure.Checksum, again = checksumFails >= 2)
                    }
                    e.message?.contains("ENOSPC") == true || e.message?.contains("No space", ignoreCase = true) == true ->
                        H_UpdateState.Failed(H_UpdateFailure.NoSpace, again = false)
                    else -> H_UpdateState.Failed(H_UpdateFailure.Connection, again = false)
                }
                _updateSheet.value = true
            }
        }
    }

    fun cancelDownload() {
        downloadJob?.cancel()
        downloadJob = null
        H_Updates.folder(getApplication()).listFiles()?.forEach { it.delete() }
        _updateState.value = H_UpdateState.Notes
    }

    override fun onCleared() {
        stopLive("closed")
        talk.stop()
        super.onCleared()
    }

    private fun decodeDataUrl(dataUrl: String): ImageBitmap? = runCatching {
        val raw = Base64.decode(dataUrl.substringAfter("base64,"), Base64.DEFAULT)
        BitmapFactory.decodeByteArray(raw, 0, raw.size)?.let(::styleMap)?.asImageBitmap()
    }.getOrNull()

    /**
     * The robot's raster is an occupancy grid (white free floor, black walls, grey unknown) meant for a
     * light page. Recolored once here for the dark app: floor a dark slate, walls light, unknown see-through.
     */
    private fun styleMap(source: Bitmap): Bitmap {
        val w = source.width
        val h = source.height
        val pixels = IntArray(w * h)
        source.getPixels(pixels, 0, w, 0, 0, w, h)
        // Usual grid values: 254 free, 0 occupied, 205 unknown. If the result is almost all "wall" and next to no
        // floor, the grid uses the opposite convention, so the two are swapped.
        var light = 0
        var dark = 0
        for (p in pixels) {
            val v = p and 0xFF
            if (v >= 230) light++ else if (v <= 100) dark++
        }
        val inverted = light < pixels.size / 50 && dark > pixels.size / 2
        for (i in pixels.indices) {
            val v = pixels[i] and 0xFF
            pixels[i] = when {
                v >= 230 -> if (inverted) WALL else FLOOR
                v <= 100 -> if (inverted) FLOOR else WALL
                else -> 0
            }
        }
        return Bitmap.createBitmap(pixels, w, h, Bitmap.Config.ARGB_8888)
    }

    private companion object {
        const val DAY_MS = 24L * 60 * 60 * 1000
        /** After this long without an answer a robot update counts as not come back (it normally takes about a minute). */
        const val ROBOT_UPDATE_SILENCE_MS = 4 * 60_000L
        /** The robot gives a download and install 10 minutes. */
        const val ROBOT_UPDATE_LONGEST_MS = 12 * 60_000L
        const val SIGN_IN_AGAIN = "Please sign in again. The password may have been changed, or the sign-in ran out."
        val DEBUG_ROBOTS = listOf("http://10.0.2.2:18090/".toHttpUrl())
        const val TYPED_INTERNET = "That address is on the internet. For safety the app only connects to a robot at home, through your VPN " +
            "or through your relay. Scan the code on the robot's page instead."

        const val FLOOR = 0xFF2C2C2C.toInt() // neutral charcoal floor, light grey walls
        const val WALL = 0xFFC9C9C9.toInt()
    }
}

/**
 * Decodes camera JPEGs into a ring of three reused bitmaps: no 1.2 MB allocation per frame, and the bitmap
 * being overwritten was on screen two frames (250 ms) ago, long finished drawing.
 */
class H_FrameDecoder {
    private val pool = arrayOfNulls<Bitmap>(3)
    private var next = 0

    fun decode(bytes: ByteArray): ImageBitmap? {
        val options = BitmapFactory.Options().apply {
            inMutable = true
            inPreferredConfig = Bitmap.Config.ARGB_8888
            inBitmap = pool[next]
        }
        val bitmap = try {
            BitmapFactory.decodeByteArray(bytes, 0, bytes.size, options)
        } catch (e: IllegalArgumentException) {
            // The frame size changed, so the pooled bitmap does not fit; start a fresh one.
            options.inBitmap = null
            BitmapFactory.decodeByteArray(bytes, 0, bytes.size, options)
        } ?: return null
        pool[next] = bitmap
        next = (next + 1) % pool.size
        return bitmap.asImageBitmap()
    }
}
