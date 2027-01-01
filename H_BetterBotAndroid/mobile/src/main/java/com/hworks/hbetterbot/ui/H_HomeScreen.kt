package com.hworks.hbetterbot.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.awaitLongPressOrCancellation
import androidx.compose.foundation.gestures.drag
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.boundsInParent
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInParent
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.toSize
import androidx.compose.ui.zIndex
import com.hworks.hbetterbot.H_AppViewModel
import com.hworks.hbetterbot.H_RunClock
import com.hworks.hbetterbot.net.H_PassesProgress
import com.hworks.hbetterbot.net.H_CleanMode
import com.hworks.hbetterbot.net.H_DriveState
import com.hworks.hbetterbot.net.H_CustomWater
import com.hworks.hbetterbot.net.H_Offline
import com.hworks.hbetterbot.net.H_RobotState
import com.hworks.hbetterbot.net.H_RunDto
import com.hworks.hbetterbot.net.H_WaterInfo
import com.hworks.hbetterbot.net.H_WaterLevel
import kotlin.math.roundToInt
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch
import java.util.Locale

/**
 * Home: the status card with the main button, then Rooms, Cleaning mode and Mop and bin. One scrolling
 * column (two side by side on screens over 600 dp); pull down reloads everything. [onCardShown] tells the top bar
 * whether the card's state and battery line is in sight, so they are shown once: in the card, or in the bar.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HomeScreen(vm: H_AppViewModel, padding: PaddingValues, onCardShown: (Boolean) -> Unit) {
    val robot by vm.robot.collectAsState()
    val link by vm.link.collectAsState()
    val busy by vm.busy.collectAsState()
    val rooms by vm.rooms.collectAsState()
    val roomsLoaded by vm.roomsLoaded.collectAsState()
    val mode by vm.cleanMode.collectAsState()
    val water by vm.water.collectAsState()
    val waterBusy by vm.waterBusy.collectAsState()
    var selected by rememberSaveable { mutableStateOf(setOf<String>()) }
    // in the user's layout order, which is the order the robot cleans them in; a room that was merged away or belongs to
    // an older map is no longer picked
    val picked = rooms.map { it.id }.filter { it in selected }
    val updateNotice = updateNoticeShown(vm)
    // only while the robot answers and its state is known can a button send it something
    val online = link == null && robot != null
    val offline = link != null
    val scroll = rememberScrollState()
    val scope = rememberCoroutineScope()
    var refreshing by remember { mutableStateOf(false) }
    var cardTop by remember { mutableIntStateOf(0) }
    var stateBottom by remember { mutableIntStateOf(-1) }
    var modeTop by remember { mutableIntStateOf(0) }
    val gap = with(LocalDensity.current) { 8.dp.roundToPx() }

    // the top bar takes the state and battery over as soon as their line is under it, not only once the whole card is gone;
    // until the line is measured (-1) the card counts as shown, so the bar never flashes them on the way in
    LaunchedEffect(Unit) { snapshotFlow { stateBottom < 0 || scroll.value < cardTop + stateBottom + gap }.distinctUntilChanged().collect { onCardShown(it) } }

    val status = @Composable {
        StatusCard(
            vm, robot, link, busy, mode, water,
            Modifier.onGloballyPositioned { cardTop = it.boundsInParent().top.toInt() },
            onStateLine = { stateBottom = it },
        ) {
            // Cleaning mode to the top of the screen, just under the bar (it is taller than what is left below the card)
            scope.launch { scroll.animateScrollTo(modeTop - gap) }
        }
    }
    val roomsCard = @Composable {
        RoomsCard(
            vm,
            rooms = rooms.map { it.id to it.name.ifBlank { "Room ${it.id}" } },
            loaded = roomsLoaded,
            selected = picked.toSet(),
            onToggle = { id -> selected = if (id in selected) selected - id else selected + id },
            onClean = { vm.cleanRooms(picked); selected = emptySet() },
            onReorder = vm::reorderRooms,
            cleaning = "clean" in busy,
            online = online,
            offline = offline,
        )
    }
    val cleaningMode = @Composable {
        ModeCard(
            vm, mode, water,
            restingOnDock = robot?.docked == true && robot?.state == "docked",
            waterBusy = waterBusy,
            online = online,
            offline = offline,
            modifier = Modifier.onGloballyPositioned { modeTop = it.positionInParent().y.toInt() },
        )
    }

    val pull = rememberPullToRefreshState()
    PullToRefreshBox(
        isRefreshing = refreshing,
        onRefresh = { refreshing = true; vm.refreshAll { refreshing = false } },
        state = pull,
        modifier = Modifier.fillMaxSize(),
        indicator = {
            PullToRefreshDefaults.Indicator(
                state = pull,
                isRefreshing = refreshing,
                modifier = Modifier.align(Alignment.TopCenter).padding(top = padding.calculateTopPadding()),
                containerColor = H_Palette.SurfaceHigh,
                color = H_Palette.Text,
            )
        },
    ) {
        BoxWithConstraints(Modifier.fillMaxSize()) {
            val twoColumns = maxWidth > 600.dp
            Column(
                Modifier
                    .fillMaxSize()
                    .verticalScroll(scroll)
                    .padding(start = 16.dp, end = 16.dp, top = padding.calculateTopPadding() + 8.dp, bottom = padding.calculateBottomPadding() + 16.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                if (twoColumns) {
                    Row(Modifier.widthIn(max = 840.dp).fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                            status()
                            if (updateNotice) UpdateCard(vm)
                            roomsCard()
                        }
                        Column(Modifier.weight(1f)) { cleaningMode() }
                    }
                    Column(Modifier.widthIn(max = 840.dp).fillMaxWidth().padding(top = 12.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        MopAndBinCard(vm, busy, online, columns = 4)
                        RobotSettingsCard(vm, online)
                    }
                } else {
                    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        status()
                        if (updateNotice) UpdateCard(vm)
                        roomsCard()
                        cleaningMode()
                        MopAndBinCard(vm, busy, online, columns = 2)
                        RobotSettingsCard(vm, online)
                    }
                }
            }
        }
    }
}

/**
 * The robot's state and battery, a grey line of detail, a banner when something is wrong, then the main button (it
 * follows the state like a play / pause button), what a clean will do, and Stop / Dock / Find, which never move.
 */
@Composable
private fun StatusCard(
    vm: H_AppViewModel,
    robot: H_RobotState?,
    link: String?,
    busy: Set<String>,
    mode: H_CleanMode?,
    water: H_WaterInfo?,
    modifier: Modifier,
    onStateLine: (Int) -> Unit,
    onModeTap: () -> Unit,
) {
    val cause by vm.offline.collectAsState()
    val drive by vm.drive.state.collectAsState()
    val inset = with(LocalDensity.current) { 16.dp.roundToPx() }
    val relayProblem by vm.relayProblem.collectAsState()
    val clock by vm.runClock.collectAsState()
    val runs by vm.runs.collectAsState()
    val online = link == null && robot != null
    val look = robot.look(offline = link != null, driving = drive is H_DriveState.Armed)
    val state = robot?.state
    val connecting = robot == null && link == null
    // the minutes of a running clean count up; a minute is fine enough
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(state) {
        while (true) {
            now = System.currentTimeMillis()
            delay(20_000)
        }
    }
    Surface(modifier.fillMaxWidth(), shape = MaterialTheme.shapes.large, color = H_Palette.Surface) {
        Column(Modifier.padding(16.dp)) {
            // its bottom in the card: the Column's padding is not part of the Row's position
            Row(Modifier.onGloballyPositioned { onStateLine(inset + it.boundsInParent().bottom.toInt()) }, verticalAlignment = Alignment.CenterVertically) {
                if (connecting) {
                    Placeholder(150.dp, 26.dp)
                    Spacer(Modifier.weight(1f))
                } else {
                    StateMark(look, size = 12)
                    Spacer(Modifier.width(10.dp))
                    Text(look.label, style = MaterialTheme.typography.headlineSmall, color = H_Palette.Text, modifier = Modifier.weight(1f))
                }
                BatteryBadge(robot, offline = link != null)
            }
            val detail = detailLine(robot, link != null, clock, runs, now)
            if (connecting) {
                Spacer(Modifier.height(8.dp))
                Placeholder(210.dp, 14.dp)
            } else {
                // the line keeps its room when there is nothing to say, so the buttons under it never move when a clean starts
                Text(detail ?: " ", style = MaterialTheme.typography.bodyMedium, color = H_Palette.Muted, modifier = Modifier.padding(top = 4.dp))
            }
            val problems = robot?.problems.orEmpty()
            if (online) problems.forEach {
                Spacer(Modifier.height(14.dp))
                NoticeRow(it.says, H_Icons.Alert, if (robot!!.needsAHand) H_Palette.Danger else H_Palette.Amber, detail = it.help)
            }
            if (online && problems.isEmpty() && (robot!!.errorCode != 0 || state == "error")) {
                Spacer(Modifier.height(14.dp))
                NoticeRow(
                    "The robot reports a problem", H_Icons.Alert, H_Palette.Danger,
                    detail = "Look at the robot: brushes, wheels and water tanks are the usual causes." +
                        if (robot.errorCode != 0) " Problem number: ${robot.errorCode}." else "",
                )
            }
            // a clean of 3+ passes: the run now or what the next waits for, so the robot driving off again is no surprise
            val passes = robot?.passes
            val passesNote = robot?.passesNote
            if (online && passes != null) {
                Spacer(Modifier.height(14.dp))
                val (title, text) = passesWords(passes)
                NoticeRow(title, passesIcon(passes.total), H_Palette.Calm, detail = text) {
                    SmallButton("Cancel the other passes", { vm.command("cleaning/passes/cancel", "The other passes are canceled") })
                }
            } else if (online && passesNote != null) {
                Spacer(Modifier.height(14.dp))
                NoticeRow(passesNote, H_Icons.Info, H_Palette.Calm)
            }
            if (link != null) {
                Spacer(Modifier.height(14.dp))
                OfflineBanner(vm, cause, relayProblem != null)
            }
            Spacer(Modifier.height(16.dp))
            // one action at a time: the label changes in place, so a second tap must not pause what it just started
            val acting = busy.any { it == "clean" || it == "cleaning/pause" || it == "cleaning/resume" }
            val big = Modifier.heightIn(min = 56.dp)
            when (state) {
                "cleaning", "returning" ->
                    MainButton("Pause", { vm.command("cleaning/pause", "Paused") }, big, enabled = online, busy = acting, icon = H_Icons.RunPause, light = true)
                "paused" ->
                    MainButton("Resume", { vm.command("cleaning/resume", "Resumed") }, big, enabled = online, busy = acting, icon = H_Icons.RunResume)
                else ->
                    MainButton("Clean the whole home", vm::cleanAll, big, enabled = online, busy = acting, icon = H_Icons.RunStart)
            }
            if (mode != null) {
                Row(
                    Modifier.fillMaxWidth().heightIn(min = 48.dp).clip(RoundedCornerShape(12.dp)).clickable(onClick = onModeTap),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(modeText(mode, water, full = true), style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted, modifier = Modifier.weight(1f))
                    Icon(H_Icons.ChevronRight, "Cleaning mode", tint = H_Palette.Muted, modifier = Modifier.size(18.dp))
                }
            } else {
                Spacer(Modifier.height(12.dp))
            }
            Spacer(Modifier.height(4.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                ActionTile(
                    "Stop", H_Icons.RunStop, { vm.command("cleaning/stop", "Stopped") }, Modifier.weight(1f),
                    enabled = online && (state == "cleaning" || state == "paused" || state == "returning"), busy = "cleaning/stop" in busy, accent = H_Palette.Text,
                )
                ActionTile(
                    "Dock", H_Icons.RobotToDock, { vm.command("robot/dock", "Going back to the dock") }, Modifier.weight(1f),
                    enabled = online && state != "docked" && state != "returning", busy = "robot/dock" in busy, accent = H_Palette.Text,
                )
                ActionTile(
                    "Find", H_Icons.RobotLocate, { vm.command("robot/locate", "The robot is calling out") }, Modifier.weight(1f),
                    enabled = online, busy = "robot/locate" in busy, accent = H_Palette.Text,
                )
            }
        }
    }
}

/** The grey line under the state, or null when the app doesn't know enough to say it. [now] = the phone's clock. */
internal fun detailLine(robot: H_RobotState?, offline: Boolean, clock: H_RunClock?, runs: List<H_RunDto>?, now: Long): String? {
    if (robot == null) return null
    if (offline) return "Last known: ${robot.look().label}"
    // the run's start is by the robot's clock: a phone clock behind it would give a negative time, which is left out
    val seconds = clock?.let { ((it.pausedAt ?: now) - it.started) / 1000 }?.takeIf { it >= 0 }?.toInt()
    return when (robot.state) {
        "cleaning" -> seconds?.let { if (it < 60) "Just started" else "${duration(it)} so far" }
        "paused" -> seconds?.let { if (it < 60) "Paused after less than a minute" else "Paused after ${duration(it)}" }
        "returning" -> "On the way to the dock"
        "error" -> null
        else -> runs?.filter { it.ended > 0 }?.maxByOrNull { it.started }?.let { lastCleanText(it, now) }
    }
}

/**
 * Can't reach the robot: why, in the user's words, and what to do. The relay turning this phone away has its own
 * words and a way to scan the code again; "Connection help" opens the guide once the project's repository is set.
 */
@Composable
private fun OfflineBanner(vm: H_AppViewModel, cause: H_Offline?, relayRefused: Boolean) {
    val uri = LocalUriHandler.current
    var trying by remember { mutableStateOf(false) }
    val help = guideUrl("troubleshooting.md")
    val title = when (cause) {
        H_Offline.RobotError -> "The robot isn't answering properly"
        H_Offline.OtherRobot -> "A different robot answers here"
        H_Offline.SignInWaits -> "Too many wrong passwords"
        else -> "Can't reach the robot"
    }
    val text = when {
        cause == H_Offline.RobotError -> "It answered with an error. Try again in a moment."
        cause == H_Offline.SignInWaits -> "The robot lets nobody sign in for a few minutes. The app signs in again by itself after that."
        cause == H_Offline.OtherRobot -> "It isn't the robot this phone knows, so nothing was sent to it, not even your password. " +
            "On your own Wi-Fi your robot opens again by itself. Reset or replaced your robot? Sign in to it again."
        relayRefused -> "Your relay did not accept this phone. Scan the code again at home."
        cause == H_Offline.RelayNoRobot -> "The robot is not connected to your relay. It may be switched off or without internet."
        cause == H_Offline.Relay -> "Neither the home address nor your relay answered. Check this phone's internet."
        else -> "Is this phone on the home Wi-Fi, or is your VPN on? If the robot has a new address, find it again."
    }
    // a stranger's robot or a locked sign-in is no lost connection: no Wi-Fi-off icon there
    NoticeRow(title, if (cause == H_Offline.OtherRobot || cause == H_Offline.SignInWaits) H_Icons.Alert else H_Icons.RobotOffline, H_Palette.Amber, detail = text) {
        SmallButton(if (trying) "Trying…" else "Try again", {
            if (!trying) {
                trying = true
                vm.refreshAll { trying = false }
            }
        })
        if (relayRefused) SmallButton("Scan code or paste a link", { vm.openScanner(true) })
        if (cause == H_Offline.OtherRobot) SmallButton("Sign in again", { vm.signInToTheRobotHere() })
        if (cause == null || cause == H_Offline.Home) SmallButton("Find my robot", { vm.chooseAnotherRobot(true) })
        if (help != null) LinkButton("Connection help", { uri.openUri(help) })
    }
}

/** A grey bar in the shape of words still loading: no spinner, no "Loading" text. Null [width] = the full width. */
@Composable
internal fun Placeholder(width: Dp?, height: Dp, modifier: Modifier = Modifier) {
    Box(
        modifier
            .then(if (width == null) Modifier.fillMaxWidth() else Modifier.width(width))
            .height(height)
            .clip(RoundedCornerShape(8.dp))
            .background(H_Palette.SurfaceHigh),
    )
}

/**
 * What a card shows until its data came: [placeholder] for the first 5 s, then (or at once when the robot can't be
 * reached) "Couldn't load the [what]." with Try again.
 */
@Composable
private fun NotLoadedYet(vm: H_AppViewModel, what: String, offline: Boolean, placeholder: @Composable () -> Unit) {
    var late by remember { mutableStateOf(false) }
    var trying by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        delay(5000)
        late = true
    }
    if (late || offline) {
        Text("Couldn't load the $what.", style = MaterialTheme.typography.bodyMedium, color = H_Palette.Muted)
        SmallButton(if (trying) "Trying…" else "Try again", {
            if (!trying) {
                trying = true
                vm.refreshAll { trying = false }
            }
        }, Modifier.padding(top = 8.dp))
    } else {
        placeholder()
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun RoomsCard(
    vm: H_AppViewModel,
    rooms: List<Pair<String, String>>,
    loaded: Boolean,
    selected: Set<String>,
    onToggle: (String) -> Unit,
    onClean: () -> Unit,
    cleaning: Boolean,
    online: Boolean,
    offline: Boolean,
    onReorder: (List<String>) -> Unit,
) {
    Section("Rooms") {
        if (!loaded) {
            NotLoadedYet(vm, "rooms", offline) {
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    listOf(104, 84, 96, 112).forEach { Placeholder(it.dp, 40.dp) }
                }
            }
        } else if (rooms.isEmpty()) {
            Text("No rooms yet. They come from the robot's map.", style = MaterialTheme.typography.bodyMedium, color = H_Palette.Muted)
        } else {
            val names = rooms.toMap()
            val robotOrder = rooms.map { it.first }
            // The chips show the robot's order; only while a finger drags one do they follow a layout of their
            // own (moving live), which goes to the view model the moment the finger lifts (it shows it at once).
            var dragOrder by remember { mutableStateOf<List<String>?>(null) }
            var dragging by remember { mutableStateOf<String?>(null) }
            var finger by remember { mutableStateOf(Offset.Zero) }
            val bounds = remember { mutableStateMapOf<String, Rect>() }
            val haptics = LocalHapticFeedback.current
            val shown = dragOrder ?: robotOrder
            val latestShown by rememberUpdatedState(shown)
            val latestToggle by rememberUpdatedState(onToggle)
            val latestReorder by rememberUpdatedState(onReorder)
            val latestRobotOrder by rememberUpdatedState(robotOrder)
            // the robot can't be reached: the chips are grey and take no taps (a new order couldn't be saved either)
            val latestOffline by rememberUpdatedState(offline)
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
                // One handler for the whole row (it never moves, so its coordinates stay put while chips do):
                // a quick tap picks a room, a hold then drag moves it, a swipe before the hold scrolls the page.
                modifier = Modifier.pointerInput(Unit) {
                    // the chips are 40 dp high with 8 dp between them; half the gap each way makes every one 48 dp to touch
                    val reach = 4.dp.toPx()
                    awaitEachGesture {
                        val down = awaitFirstDown(requireUnconsumed = false)
                        if (latestOffline) return@awaitEachGesture
                        val start = latestShown
                        val id = start.firstOrNull { bounds[it]?.inflate(reach)?.contains(down.position) == true } ?: return@awaitEachGesture
                        val held = awaitLongPressOrCancellation(down.id)
                        if (held == null) {
                            val up = currentEvent.changes.firstOrNull { it.id == down.id }
                            if (up != null && !up.pressed && !up.isConsumed &&
                                (up.position - down.position).getDistance() < viewConfiguration.touchSlop
                            ) {
                                up.consume()
                                latestToggle(id)
                            }
                            return@awaitEachGesture
                        }
                        dragOrder = start
                        dragging = id
                        finger = held.position
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        try {
                            drag(held.id) { change ->
                                change.consume()
                                finger = change.position
                                val now = dragOrder ?: return@drag
                                val to = H_RoomOrder.targetIndex(now, bounds, finger)
                                if (to != null && to != now.indexOf(id)) dragOrder = H_RoomOrder.move(now, id, to)
                            }
                            val final = dragOrder
                            if (final != null && final != latestRobotOrder) latestReorder(final)
                        } finally {
                            dragOrder = null
                            dragging = null
                        }
                    }
                },
            ) {
                // Slot by slot (no key): each slot simply shows the room now at that place, so a new order
                // always lays out again; the gesture lives on the row, so nothing is lost when a room changes slot.
                shown.forEach { id ->
                    run {
                        val isDragged = dragging == id
                        val picked = id in selected
                        Surface(
                            shape = RoundedCornerShape(8.dp),
                            color = when {
                                isDragged -> H_Palette.Accent.copy(alpha = 0.35f)
                                picked && offline -> H_Palette.SurfaceHigh
                                picked -> H_Palette.AccentDim
                                else -> Color.Transparent
                            },
                            border = BorderStroke(1.dp, if ((picked || isDragged) && !offline) H_Palette.Accent else H_Palette.Outline),
                            shadowElevation = if (isDragged) 8.dp else 0.dp,
                            modifier = Modifier
                                .onGloballyPositioned { bounds[id] = Rect(it.positionInParent(), it.size.toSize()) }
                                .zIndex(if (isDragged) 1f else 0f)
                                .alpha(if (offline) 0.5f else 1f)
                                .graphicsLayer {
                                    val b = bounds[id]
                                    if (isDragged && b != null) {
                                        translationX = finger.x - b.center.x
                                        translationY = finger.y - b.center.y
                                    }
                                }
                                .semantics(mergeDescendants = true) {
                                    role = Role.Checkbox
                                    this.selected = picked
                                    onClick(label = if (picked) "Unpick" else "Pick") { latestToggle(id); true }
                                    if (offline) disabled()
                                },
                        ) {
                            Box(Modifier.heightIn(min = 40.dp).padding(horizontal = 16.dp, vertical = 6.dp), contentAlignment = Alignment.Center) {
                                Text(names[id] ?: id, style = MaterialTheme.typography.labelLarge, color = if (offline) H_Palette.Muted else H_Palette.Text)
                            }
                        }
                    }
                }
            }
            Spacer(Modifier.height(10.dp))
            Text(
                when (selected.size) {
                    0 -> "Tap rooms to clean only those. Hold and drag to change their order."
                    1 -> "1 room picked."
                    else -> "${selected.size} rooms picked. They are cleaned in the order shown."
                },
                style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted,
            )
            Spacer(Modifier.height(10.dp))
            // grey, not red: the one red button of Home is the main one, and the picked chips already carry the red
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                SmallButton(
                    when (selected.size) { 0 -> "Clean rooms"; 1 -> "Clean 1 room"; else -> "Clean ${selected.size} rooms" },
                    onClean, enabled = online && selected.isNotEmpty() && !cleaning,
                )
            }
        }
    }
}

@Composable
private fun ModeCard(
    vm: H_AppViewModel,
    mode: H_CleanMode?,
    water: H_WaterInfo?,
    restingOnDock: Boolean,
    waterBusy: Boolean,
    online: Boolean,
    offline: Boolean,
    modifier: Modifier,
) {
    var showInfo by rememberSaveable { mutableStateOf(false) }
    var showUnlock by rememberSaveable { mutableStateOf(false) }
    var showCustom by rememberSaveable { mutableStateOf(false) }
    Section("Cleaning mode", modifier, trailing = {
        // full 48 dp touch area, nudged right so the icon lines up with the card's other right edges
        IconButton(onClick = { showInfo = true }, modifier = Modifier.offset(x = 12.dp)) {
            Icon(H_Icons.Info, "What these settings do", tint = H_Palette.Muted, modifier = Modifier.size(20.dp))
        }
    }) {
        if (mode == null) {
            NotLoadedYet(vm, "cleaning mode", offline) {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    repeat(3) {
                        Placeholder(90.dp, 12.dp)
                        Placeholder(null, 48.dp)
                    }
                }
            }
            return@Section
        }
        Label("What to do")
        Segments(ModeTypes, mode.type, columns = 2, enabled = online, icon = ::modeTypeIcon) { vm.updateCleanMode(mode.copy(type = it)) }
        Spacer(Modifier.height(14.dp))
        Label("Suction")
        Segments(SuctionLevels, mode.fanLevel, enabled = online, icon = ::suctionIcon) { vm.updateCleanMode(mode.copy(fanLevel = it)) }
        Spacer(Modifier.height(14.dp))
        Label(if (mode.usesWater) "Water" else "Water (only when mopping)")
        val waterOptions = waterChoices(water)
        // Low, Medium, High on the first row; the second row is what Unlock adds (Very high, Custom)
        val customLevel = water?.takeIf { it.tuned }?.custom?.level?.takeIf { it != 0 }
        Segments(waterOptions, mode.waterLevel, columns = 3, enabled = online && mode.usesWater, icon = { waterIcon(it, customLevel) }) {
            vm.updateCleanMode(mode.copy(waterLevel = it))
        }
        if (waterOptions.none { it.first == mode.waterLevel }) {
            // e.g. Custom stored, then a firmware update put the stock pump table back: the robot refuses that level now.
            NoticeRow(
                "The robot is set to a water level its pump can't do right now. Pick a level above.",
                H_Icons.Alert, H_Palette.Amber, Modifier.padding(top = 8.dp),
            )
        }
        if (mode.usesWater && water?.tuned == true && mode.waterLevel == 4) {
            NoticeRow(VeryHighNote, H_Icons.Info, H_Palette.Calm, Modifier.padding(top = 8.dp))
        }
        if (mode.usesWater && water != null && !water.tuned) {
            WaterActionRow("More water levels (Very high and your own Custom setting) need a one-time change on the robot.", "Unlock", enabled = online) { showUnlock = true }
        } else if (mode.usesWater && water?.tuned == true && mode.waterLevel == water.custom.level) {
            WaterActionRow("Custom: a ${secs(water.custom.onMs)} squirt every ${secs(water.custom.offMs)}", "Change", enabled = online, icon = H_Icons.WaterCustom) { showCustom = true }
        }
        Spacer(Modifier.height(14.dp))
        Label("Passes")
        // 3 or more: the robot cleans twice, washes its mop and charges at the dock, then goes again
        Segments((1..mode.passesMax).map { it to passesLabel(it) }, mode.passes, columns = 3, enabled = online, icon = ::passesIcon) {
            vm.updateCleanMode(mode.copy(passes = it))
        }
        if (mode.passes > 2) {
            NoticeRow(PassesDisclaimer, H_Icons.Info, H_Palette.Calm, Modifier.padding(top = 8.dp))
        }
    }
    if (showInfo) ModeInfoSheet(water) { showInfo = false }
    if (showUnlock) UnlockWaterDialog(restingOnDock, waterBusy, vm::installExtraWaterLevels) { showUnlock = false }
    if (showCustom && water != null) CustomWaterSheet(water.custom, restingOnDock, waterBusy, vm::setCustomWater) { showCustom = false }
}

/** Shown under 3 or more passes, the same words as on the robot's page. */
internal const val PassesDisclaimer = "The SwitchBot app goes up to 2 passes. With 3 or more the battery may run low, so the robot can stop at its dock to charge between passes and then carry on. How many passes one charge covers depends on your home, so try it once to find out."

/**
 * A clean of 3+ passes in words, the same as on the robot's page: the passes under way, or how many are done and what
 * the next run waits for.
 */
internal fun passesWords(p: H_PassesProgress): Pair<String, String> {
    if (p.running > 0) {
        val title = if (p.running == 1) "Pass ${p.done + 1} of ${p.total}" else "Passes ${p.done + 1} and ${p.done + 2} of ${p.total}"
        // charge: this run got the battery low; the robot goes on by itself after charging, or the next run starts once it's full
        return title to if (p.waiting == "charge") "The battery got low: the robot charges at its dock, then carries on." else "Back on the dock, the robot washes its mop and goes again."
    }
    val next = when (p.waiting) {
        "dock" -> "The next starts once the robot is back on its dock."
        "battery" -> "The next starts when the battery reaches ${p.needBattery ?: 40}%."
        "start" -> "The next starts in a moment."
        else -> "The next starts after the mop wash."
    }
    return "${p.done} of ${p.total} passes done" to next
}

@Composable
private fun WaterActionRow(text: String, action: String, enabled: Boolean, icon: ImageVector? = null, onClick: () -> Unit) {
    Row(Modifier.fillMaxWidth().padding(top = 6.dp), verticalAlignment = Alignment.CenterVertically) {
        if (icon != null) {
            Icon(icon, null, tint = H_Palette.Muted, modifier = Modifier.size(18.dp))
            Spacer(Modifier.width(8.dp))
        }
        Text(text, style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted, modifier = Modifier.weight(1f))
        Spacer(Modifier.width(12.dp))
        SmallButton(action, onClick, enabled = enabled)
    }
}

private data class H_WaterPreset(val label: String, val onMs: Int, val offMs: Int)

private val customPresets = listOf(
    H_WaterPreset("Light", 200, 10000),
    H_WaterPreset("Wet", 200, 8000),
    H_WaterPreset("Extra wet", 200, 6000),
    H_WaterPreset("Long squirts", 500, 10000),
)

/** Lets the user pick the Custom squirt; the robot only takes it while it rests on the dock. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun CustomWaterSheet(
    custom: H_CustomWater,
    restingOnDock: Boolean,
    busy: Boolean,
    onSave: (onMs: Int, offMs: Int, done: () -> Unit) -> Unit,
    onDismiss: () -> Unit,
) {
    var onMs by rememberSaveable { mutableStateOf(custom.onMs.takeIf { it > 0 } ?: 200) }
    var offMs by rememberSaveable { mutableStateOf(custom.offMs.takeIf { it > 0 } ?: 6000) }
    val tank = custom.tankMinutes(onMs, offMs)
    val tooWet = tank < custom.minTankMinutes - 1e-9
    // the two numbers use figures of one width, so they don't jump while a slider moves
    val figures = MaterialTheme.typography.labelMedium.copy(fontFeatureSettings = "tnum")
    HomeSheet(
        "Custom water", onDismiss, canClose = !busy,
        buttons = {
            MainButton("Save", { onSave(onMs, offMs, onDismiss) }, enabled = !tooWet && restingOnDock, busy = busy, busyText = "Saving…")
            Spacer(Modifier.height(10.dp))
            QuietButton("Cancel", onDismiss, enabled = !busy)
        },
    ) {
        InfoText("The pump gives the mop short squirts while it cleans. Choose how long each squirt lasts and how long the robot waits before the next one.")
        FlowRow(Modifier.padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            customPresets.forEach { p ->
                ChoiceBox(p.label, onMs == p.onMs && offMs == p.offMs, { onMs = p.onMs; offMs = p.offMs })
            }
        }
        Row(Modifier.fillMaxWidth().padding(top = 12.dp)) {
            Text("Squirt length", style = MaterialTheme.typography.labelMedium, color = H_Palette.Text, modifier = Modifier.weight(1f))
            Text(secs(onMs), style = figures, color = H_Palette.Text)
        }
        ValueSlider(
            "Squirt length", onMs.toFloat(), custom.minOnMs.toFloat()..custom.maxOnMs.toFloat(),
            { onMs = (Math.round(it / 50f) * 50).coerceIn(custom.minOnMs, custom.maxOnMs) },
            steps = ((custom.maxOnMs - custom.minOnMs) / 50 - 1).coerceAtLeast(0),
        )
        Row(Modifier.fillMaxWidth()) {
            Text("Wait between squirts", style = MaterialTheme.typography.labelMedium, color = H_Palette.Text, modifier = Modifier.weight(1f))
            Text(secs(offMs), style = figures, color = H_Palette.Text)
        }
        ValueSlider(
            "Wait between squirts", offMs.toFloat(), custom.minOffMs.toFloat()..custom.maxOffMs.toFloat(),
            { offMs = (Math.round(it / 500f) * 500).coerceIn(custom.minOffMs, custom.maxOffMs) },
            steps = ((custom.maxOffMs - custom.minOffMs) / 500 - 1).coerceAtLeast(0),
        )
        // a preset's name only while the sliders sit exactly on it; anything else is the user's own setting
        val preset = customPresets.firstOrNull { it.onMs == onMs && it.offMs == offMs }?.label ?: "Your setting"
        Text(
            "$preset: a full tank lasts about ${Math.round(tank)}\u00A0min of mopping.",
            style = MaterialTheme.typography.bodySmall, color = H_Palette.Text, modifier = Modifier.padding(top = 4.dp),
        )
        when {
            tooWet -> NoticeRow(
                "That is wetter than the robot allows: a full tank must last at least ${Math.round(custom.minTankMinutes)}\u00A0min. Use a shorter squirt or a longer wait.",
                H_Icons.Alert, H_Palette.Danger, Modifier.padding(top = 10.dp),
            )
            tank < 8 -> NoticeRow(
                "This is a lot of water. Try it on a small area first and keep an eye on the floor, especially wood.",
                H_Icons.Alert, H_Palette.Amber, Modifier.padding(top = 10.dp),
            )
        }
        if (!restingOnDock) InfoText("Saving needs the robot on its dock: the robot restarts its motors for a few seconds.")
    }
}

/**
 * A sheet on Home (Custom water, the Cleaning mode help): the title, the content scrolling under it, the buttons
 * always in view at the bottom. [canClose] false keeps it open (a save in progress): a swipe down does nothing then.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun HomeSheet(
    title: String,
    onDismiss: () -> Unit,
    canClose: Boolean = true,
    buttons: @Composable ColumnScope.() -> Unit,
    content: @Composable ColumnScope.() -> Unit,
) {
    val closable by rememberUpdatedState(canClose)
    ModalBottomSheet(
        onDismissRequest = { if (closable) onDismiss() },
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true, confirmValueChange = { it != SheetValue.Hidden || closable }),
        containerColor = H_Palette.Surface,
        sheetMaxWidth = 640.dp,
    ) {
        Column(Modifier.fillMaxWidth().navigationBarsPadding().padding(start = 24.dp, end = 24.dp, bottom = 16.dp)) {
            Text(title, style = MaterialTheme.typography.titleLarge)
            Spacer(Modifier.height(6.dp))
            Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()), content = content)
            Spacer(Modifier.height(16.dp))
            buttons()
        }
    }
}

@Composable
private fun UnlockWaterDialog(restingOnDock: Boolean, busy: Boolean, onUnlock: (done: () -> Unit) -> Unit, onDismiss: () -> Unit) {
    AskDialog(
        "Unlock more water levels", if (busy) "Unlocking…" else "Unlock", { onUnlock(onDismiss) }, onDismiss,
        enabled = restingOnDock, busy = busy,
    ) {
        Column {
            InfoText("This adjusts the robot's own pump settings once, so that High, Very high and Custom each give more water than the level below.")
            InfoText("The robot must be resting on its dock. It takes about ten seconds, and the robot restarts its motors for a few of them. The original settings stay on the robot and can be put back on the robot's web page, under System.")
            if (!restingOnDock) {
                NoticeRow("Put the robot on its dock first.", H_Icons.Alert, H_Palette.Amber, Modifier.padding(top = 12.dp))
            }
        }
    }
}

/** The levels the robot offers; Low - High until it has said them. */
internal fun waterChoices(water: H_WaterInfo?): List<Pair<Int, String>> =
    water?.levels?.takeIf { it.isNotEmpty() }?.map { it.level to it.label.ifBlank { "Level ${it.level}" } }
        ?: listOf(1 to "Low", 2 to "Medium", 3 to "High")

private fun secs(ms: Int): String =
    when {
        ms % 1000 == 0 -> "${ms / 1000}\u00A0s"
        ms % 100 == 0 -> String.format(Locale.US, "%.1f\u00A0s", ms / 1000.0)
        else -> String.format(Locale.US, "%.2f\u00A0s", ms / 1000.0)
    }

/** Under Water when Very high is picked; the robot's page says the same. */
internal const val VeryHighNote = "Very high is curated by us: plenty of water for a really clean floor, and the trips back to refill stay reasonable."

/**
 * One line per water level for the info sheet, with the robot's own timing: Low and Medium are SwitchBot's, High and
 * Very high our tuning, Custom the user's. The robot's page says the same (waterWords).
 */
internal fun waterLevelWords(l: H_WaterLevel, water: H_WaterInfo): String {
    val custom = water.tuned && l.level == water.custom.level
    val timed = l.onMs > 0 && l.offMs > 0
    // the robot's own High pauses longer than its Low; the extra levels put that right
    val low = water.levels.firstOrNull { it.level == 1 && it.offMs > 0 }
    val lead = when {
        l.level == 1 -> "The SwitchBot app's one drop"
        l.level == 2 -> "The SwitchBot app's two drops"
        custom -> "Your own setting"
        water.tuned && l.level == 3 -> "Our tuning, wetter than the robot's own High"
        water.tuned && l.level == 4 -> "Curated by us, our pick for mopping"
        else -> "The robot's own setting"
    }
    val tail = when {
        custom -> " Pick it, then tap Change to set the squirt and the pause, within limits that keep the floor safe."
        water.tuned && l.level == 4 -> " Plenty of water for a really clean floor, and the trips back to refill stay reasonable."
        !water.tuned && l.level == 3 && timed && low != null && low.offMs < l.offMs -> " That is less water than Low until you unlock more levels."
        else -> ""
    }
    val tank = if (timed) " A full tank lasts about ${water.custom.tankMinutes(l.onMs, l.offMs).roundToInt()} min." else ""
    return lead + (if (timed) ": a ${secs(l.onMs)} squirt every ${secs(l.offMs)}." else ".") + tail + tank
}

/**
 * What every setting on the Cleaning mode card does, so it can be looked up later: one plain line per choice, the same
 * as on the robot's page. How the water is measured stays closed under Details until it is tapped.
 */
@Composable
private fun ModeInfoSheet(water: H_WaterInfo?, onDismiss: () -> Unit) {
    val levels = water?.levels.orEmpty()
    val choices = waterChoices(water)
    val fixed = choices.filter { it.first != water?.custom?.level?.takeIf { c -> c != 0 } }.ifEmpty { choices }
    var details by rememberSaveable { mutableStateOf(false) }
    HomeSheet("Cleaning mode", onDismiss, buttons = { QuietButton("Got it", onDismiss) }) {
        InfoHeading("What to do")
        InfoRow("Vacuum", "Suction only, no water.")
        InfoRow("Mop", "Water and the mop, no suction.")
        InfoRow(ModeTypes[2].second, "Both in the same pass.")
        InfoRow(ModeTypes[3].second, "Vacuums everything first, then mops it.")

        InfoHeading("Suction")
        InfoRow("Quiet", "About 65% suction power. Quietest.")
        InfoRow("Standard", "About 69% suction power.")
        InfoRow("Strong", "About 77% suction power.")
        InfoRow("Max", "100%, the robot's own top speed. Below 80% battery the robot trims it a little by itself so the battery lasts.")

        InfoHeading("Water (only when mopping)")
        if (water != null && levels.isNotEmpty()) {
            levels.forEach { InfoRow(it.label.ifBlank { "Level ${it.level}" }, waterLevelWords(it, water)) }
            InfoText("When the tank runs dry, the robot refills it at the dock by itself (under a minute) and carries on.")
        } else {
            InfoText(
                "${fixed.first().second} gives the mop the least water, ${fixed.last().second} the most" +
                    (if (fixed.size < choices.size) "; Custom is your own timing." else ".") +
                    " When the tank runs dry, the robot refills it at the dock by itself and carries on.",
            )
        }

        InfoHeading("Passes")
        InfoRow("Once", "Over the area one time.")
        InfoRow("Twice", "A second time over it: cleaner, takes about twice as long.")
        InfoRow("3 to 5 passes", "For very dirty floors. The robot cleans twice, goes back to wash its mop, charges first if the battery is under 40%, then cleans the same rooms again until all passes are done. If the battery runs low, the robot charges at its dock and carries on. Stop, Dock or another clean cancels the rest.")

        InfoText("These settings are stored on the robot, so runs started from the SwitchBot app or a schedule use them too (with 3 to 5 passes those run twice: the extra passes come only with cleans started in this app, on the robot's page or from Home Assistant).")

        Row(
            Modifier.fillMaxWidth().padding(top = 8.dp).heightIn(min = 48.dp).clickable { details = !details },
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text("Details", style = MaterialTheme.typography.labelLarge, color = H_Palette.Text, modifier = Modifier.weight(1f))
            Icon(if (details) H_Icons.ChevronUp else H_Icons.ChevronDown, null, tint = H_Palette.Muted)
        }
        if (details) {
            DetailText("Water: the pump gives the mop short squirts; each level is how long a squirt lasts and the pause after it. How long a tank lasts is an estimate from our own tank tests.")
            DetailText("Every run starts with a short soak of the mop, whatever the level. A refill at the dock takes under a minute.")
        }
    }
}

@Composable
private fun DetailText(text: String) {
    Text(text, style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted, modifier = Modifier.padding(bottom = 6.dp))
}

@Composable
private fun InfoHeading(text: String) {
    Text(text, style = MaterialTheme.typography.titleSmall, color = H_Palette.Text, modifier = Modifier.padding(top = 14.dp, bottom = 4.dp))
}

@Composable
private fun InfoRow(name: String, text: String) {
    Text(
        buildAnnotatedString {
            withStyle(SpanStyle(color = H_Palette.Text, fontWeight = FontWeight.SemiBold)) { append(name) }
            append("  ")
            append(text)
        },
        style = MaterialTheme.typography.bodyMedium, color = H_Palette.Muted, modifier = Modifier.padding(vertical = 3.dp),
    )
}

@Composable
private fun InfoText(text: String) {
    Text(text, style = MaterialTheme.typography.bodyMedium, color = H_Palette.Muted, modifier = Modifier.padding(top = 6.dp))
}

@Composable
private fun Label(text: String) {
    Text(text, style = MaterialTheme.typography.labelMedium, color = H_Palette.Muted, modifier = Modifier.padding(bottom = 6.dp))
}

/**
 * Choices as boxes with a gap between them, in rows of [columns] (the last row may be shorter), like on the robot's page.
 * A label may take two lines, but a word is never split: when the widest word doesn't fit a box (large text, narrow
 * screen), the row takes half as many columns.
 */
@Composable
private fun <T> Segments(
    options: List<Pair<T, String>>,
    selected: T,
    columns: Int = options.size,
    enabled: Boolean = true,
    icon: ((T) -> ImageVector)? = null,
    onSelect: (T) -> Unit,
) {
    val shape = RoundedCornerShape(12.dp)
    val gap = 6.dp
    val style = MaterialTheme.typography.labelLarge
    val measurer = rememberTextMeasurer()
    BoxWithConstraints {
        val density = LocalDensity.current
        val widest = remember(options, style, density) {
            options.flatMap { it.second.split(' ') }.maxOf { measurer.measure(it, style).size.width }
        }
        var cols = columns
        // a box: its share of the row, less the gaps and its padding of 4 dp on each side
        while (cols > 1 && with(density) { ((maxWidth - gap * (cols - 1)) / cols - 8.dp).toPx() } < widest) cols = (cols + 1) / 2
        Column(verticalArrangement = Arrangement.spacedBy(gap)) {
            options.chunked(cols).forEach { row ->
                Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min).heightIn(min = 56.dp), horizontalArrangement = Arrangement.spacedBy(gap)) {
                    row.forEach { (value, label) ->
                        val on = value == selected
                        Box(
                            Modifier
                                .weight(1f)
                                .fillMaxHeight()
                                .clip(shape)
                                .background(if (on) H_Palette.AccentDim.copy(alpha = if (enabled) 1f else 0.5f) else H_Palette.Surface)
                                .border(1.dp, if (on && enabled) H_Palette.Accent else H_Palette.Outline, shape)
                                .clickable(enabled = enabled && !on, role = Role.RadioButton) { onSelect(value) }
                                .padding(horizontal = 4.dp, vertical = 6.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            val color = when {
                                !enabled -> H_Palette.Muted.copy(alpha = 0.45f)
                                on -> H_Palette.Text
                                else -> H_Palette.Muted
                            }
                            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                                if (icon != null) {
                                    Icon(icon(value), null, tint = color, modifier = Modifier.padding(bottom = 4.dp).size(22.dp))
                                }
                                Text(label, maxLines = 2, textAlign = TextAlign.Center, style = style, color = color)
                            }
                        }
                    }
                }
            }
        }
    }
}

/** The dock's own jobs: two rows of two on a phone, so the words fit at large text sizes; one row on a wide screen. */
@Composable
private fun MopAndBinCard(vm: H_AppViewModel, busy: Set<String>, online: Boolean, columns: Int) {
    Section("Mop and bin") {
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            DockJobs.chunked(columns).forEach { row ->
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    row.forEach { job ->
                        ActionTile(
                            job.label, job.icon, { vm.selfClean(job.command, job.said) }, Modifier.weight(1f),
                            enabled = online, busy = "self${job.command}" in busy, accent = H_Palette.Text,
                        )
                    }
                }
            }
        }
    }
}

/** One thing the dock does: the robot's number for it, its tile, and what the message bar says once it started. */
private class H_DockJob(val command: Int, val label: String, val icon: ImageVector, val said: String)

private val DockJobs = listOf(
    H_DockJob(1, "Wash mop", H_Icons.StationWash, "Washing the mop"),
    H_DockJob(2, "Dry mop", H_Icons.StationDry, "Drying the mop"),
    H_DockJob(3, "Stop drying", H_Icons.StationDryStop, "Drying stopped"),
    H_DockJob(4, "Empty bin", H_Icons.StationEmptyBin, "Emptying the dust bin"),
)
