package com.hworks.hbetterbot.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.NavigationRail
import androidx.compose.material3.NavigationRailItem
import androidx.compose.material3.NavigationRailItemDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Snackbar
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import android.text.format.DateFormat
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.SaveableStateHolder
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.hworks.hbetterbot.H_AppViewModel
import com.hworks.hbetterbot.R
import com.hworks.hbetterbot.H_Route
import com.hworks.hbetterbot.H_Session
import com.hworks.hbetterbot.robotTitle
import com.hworks.hbetterbot.net.H_DriveState
import com.hworks.hbetterbot.net.H_RobotState

private enum class H_Tab(val label: String, val icon: ImageVector) {
    Home("Home", H_Icons.Home),
    Map("Map", H_Icons.Map),
    Rc("RC", H_Icons.Drive),
    Settings("Settings", H_Icons.Settings),
}

@Composable
fun AppRoot(vm: H_AppViewModel) {
    val home by vm.homeAddress.collectAsState()
    val relay by vm.relayAddress.collectAsState()
    val choosing by vm.choosingRobot.collectAsState()
    Box(Modifier.fillMaxSize()) {
        when (val session = vm.session.collectAsState().value) {
            H_Session.Checking -> Splash()
            // no robot saved (or "Change" on the sign-in screen): the first-run screens; otherwise sign in to the saved one
            // (a robot set up away from home is saved with only its relay)
            is H_Session.SignedOut -> if ((home == null && relay == null) || choosing) FirstRun(vm) else SignInScreen(vm, session.message)
            // "Find my robot" on Home when the robot can't be reached: the search, and back to Home
            H_Session.SignedIn -> if (choosing) FirstRun(vm) else MainScaffold(vm)
        }
        // Confirm and its messages show over every screen, so a link opened while the app is in use is seen first
        ConnectOverlay(vm)
    }
}

@Composable
private fun Splash() {
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        Column(horizontalAlignment = Alignment.CenterHorizontally) {
            Image(painterResource(R.drawable.ic_brand), null, Modifier.size(96.dp))
            Spacer(Modifier.height(24.dp))
            CircularProgressIndicator(Modifier.size(28.dp), strokeWidth = 3.dp)
        }
    }
}

@Composable
private fun MainScaffold(vm: H_AppViewModel) {
    var tab by rememberSaveable { mutableStateOf(H_Tab.Home) }
    // Settings > Advanced is its own screen: the top bar shows "Advanced" with a back arrow instead of "Settings".
    // Kept here (not in the tab) because the bar is drawn here; tapping the Settings tab again goes back to Settings.
    var advanced by rememberSaveable { mutableStateOf(false) }
    val pick: (H_Tab) -> Unit = { t -> if (t == tab) advanced = false; tab = t }
    val robot by vm.robot.collectAsState()
    val link by vm.link.collectAsState()
    val name by vm.robotName.collectAsState()
    val route by vm.route.collectAsState()
    // Home's status card already shows the state and battery; the bar shows them once the card has scrolled away
    var homeCardShown by remember { mutableStateOf(true) }
    val snackbar = remember { SnackbarHostState() }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    // each tab keeps its own saved state by name: turning the phone moves the tab to another place in the layout
    // (beside the rail), which alone would start it over (the Map's mode, its picked rooms, a locked area run)
    val tabStates = rememberSaveableStateHolder()
    // how far the message bar sits above the bottom: the Map tab's bottom panel reports its height
    var messageLift by remember { mutableStateOf(0.dp) }
    // times and dates in the phone's own way (12 / 24 hours, day or month first), read again on every return
    val context = LocalContext.current
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
        H_TimeStyle.is24h = DateFormat.is24HourFormat(context)
        val order = DateFormat.getBestDateTimePattern(java.util.Locale.getDefault(), "dMMM")
        H_TimeStyle.dayFirst = order.indexOf('d').let { it >= 0 && it < order.indexOf('M').let { m -> if (m < 0) Int.MAX_VALUE else m } }
    }

    LaunchedEffect(Unit) { vm.messages.collect { snackbar.showSnackbar(it) } }
    // One status poll for every tab, only while the app is on screen (the web page polls at the same 3 s).
    LaunchedEffect(lifecycle) { lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { vm.pollState() } }
    // the app's own update check: when it comes to the front, at most once a day (the view model keeps the count)
    LaunchedEffect(lifecycle) { lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { vm.checkForUpdate(byHand = false) } }
    val update by vm.update.collectAsState()
    val skipped by vm.skippedVersion.collectAsState()
    val robotUpdate by vm.robotUpdate.collectAsState()
    // the red dot on the Settings tab while a version of the app waits that wasn't skipped, or one for the robot
    val dot = (update != null && update?.version != skipped) || robotUpdate.status?.available == true
    val drive by vm.drive.state.collectAsState()
    val driving = drive is H_DriveState.Armed
    BackHandler(enabled = tab != H_Tab.Home) { tab = H_Tab.Home }

    BoxWithConstraints(Modifier.fillMaxSize()) {
        // Landscape: the tabs move to a side rail and the top bar goes, so the RC screen gets the full height.
        val wide = maxWidth > maxHeight
        Scaffold(
            containerColor = H_Palette.Background,
            topBar = {
                val inAdvanced = tab == H_Tab.Settings && advanced
                if (!wide) TopBar(
                    when { tab == H_Tab.Home -> robotTitle(name); inAdvanced -> "Advanced"; else -> tab.label },
                    robot, link, route, showState = tab != H_Tab.Home || !homeCardShown, driving = driving,
                    onBack = if (inAdvanced) ({ advanced = false }) else null,
                )
            },
            bottomBar = {
                if (!wide) NavigationBar(containerColor = H_Palette.Surface) {
                    H_Tab.entries.forEach { t ->
                        NavigationBarItem(
                            selected = tab == t,
                            onClick = { pick(t) },
                            icon = { TabIcon(t, dot) },
                            label = { TabLabel(t, dot) },
                            colors = NavigationBarItemDefaults.colors(
                                selectedIconColor = H_Palette.Text,
                                selectedTextColor = H_Palette.Text,
                                indicatorColor = H_Palette.AccentDim,
                                unselectedIconColor = H_Palette.Muted,
                                unselectedTextColor = H_Palette.Muted,
                            ),
                        )
                    }
                }
            },
            snackbarHost = {
                SnackbarHost(snackbar, Modifier.padding(bottom = if (tab == H_Tab.Map) messageLift else 0.dp)) { data ->
                    Snackbar(data, containerColor = H_Palette.SurfaceHigh, contentColor = H_Palette.Text, shape = RoundedCornerShape(14.dp))
                }
            },
        ) { padding ->
            // One call site for the tab in both layouts: saved state is matched by its place in the tree,
            // so two places (rail / bottom bar) would lose a tab's state when the phone turns.
            Row(Modifier.fillMaxSize().padding(if (wide) padding else PaddingValues(0.dp))) {
                if (wide) {
                    NavigationRail(
                        containerColor = H_Palette.Surface,
                        header = { RailStatus(robot, link, driving) },
                    ) {
                        H_Tab.entries.forEach { t ->
                            NavigationRailItem(
                                selected = tab == t,
                                onClick = { pick(t) },
                                icon = { TabIcon(t, dot) },
                                label = { TabLabel(t, dot) },
                                colors = NavigationRailItemDefaults.colors(
                                    selectedIconColor = H_Palette.Text,
                                    selectedTextColor = H_Palette.Text,
                                    indicatorColor = H_Palette.AccentDim,
                                    unselectedIconColor = H_Palette.Muted,
                                    unselectedTextColor = H_Palette.Muted,
                                ),
                            )
                        }
                    }
                }
                Box(Modifier.weight(1f).fillMaxHeight()) {
                    TabContent(tab, tabStates, vm, if (wide) PaddingValues(0.dp) else padding, { homeCardShown = it }, { messageLift = it },
                        advanced, { advanced = it }, ownBackRow = wide)
                }
            }
        }
        UpdateSheet(vm)
    }
}

/** A tab's icon; Settings carries a small red dot while an update waits (TalkBack hears it through [TabLabel]). */
@Composable
private fun TabIcon(t: H_Tab, dot: Boolean) {
    if (t == H_Tab.Settings && dot) {
        BadgedBox(badge = { Badge(containerColor = H_Palette.Accent) }) { Icon(t.icon, null) }
    } else {
        Icon(t.icon, null)
    }
}

/**
 * A tab's name. The bar clears its icons' own semantics when names are shown, so the red dot is read out here:
 * "Settings, update available". The text stays "Settings" for everything that reads the text.
 */
@Composable
private fun TabLabel(t: H_Tab, dot: Boolean) {
    Text(t.label, Modifier.semantics { if (t == H_Tab.Settings && dot) contentDescription = "${t.label}, update available" })
}

@Composable
private fun TabContent(
    tab: H_Tab, states: SaveableStateHolder, vm: H_AppViewModel, padding: PaddingValues, onHomeCard: (Boolean) -> Unit, onMessageLift: (Dp) -> Unit,
    advanced: Boolean, onAdvanced: (Boolean) -> Unit, ownBackRow: Boolean,
) {
    states.SaveableStateProvider(tab.name) {
        when (tab) {
            H_Tab.Home -> HomeScreen(vm, padding, onHomeCard)
            H_Tab.Map -> MapScreen(vm, padding, onMessageLift)
            H_Tab.Rc -> DriveScreen(vm, padding)
            H_Tab.Settings -> SettingsScreen(vm, padding, advanced, onAdvanced, ownBackRow)
        }
    }
}

/** The state, in its short word, and the battery on top of the landscape rail. */
@Composable
private fun RailStatus(robot: H_RobotState?, link: String?, driving: Boolean) {
    val look = robot.look(offline = link != null, driving = driving)
    Column(Modifier.padding(vertical = 8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        StateMark(look, size = 10)
        Text(look.short, style = MaterialTheme.typography.labelSmall, color = H_Palette.Muted, textAlign = TextAlign.Center, modifier = Modifier.width(72.dp).padding(vertical = 4.dp))
        BatteryBadge(robot, offline = link != null)
    }
}

/**
 * The title, the globe while the app goes through the user's relay, then the state pill and the battery ([showState]:
 * hidden on Home while its status card is in sight). The pill's words are white; only the dot carries the color.
 * [onBack] puts a back arrow before the title (a screen inside a tab: Settings > Advanced).
 */
@Composable
private fun TopBar(title: String, robot: H_RobotState?, link: String?, route: H_Route, showState: Boolean, driving: Boolean, onBack: (() -> Unit)? = null) {
    // a title too long for the bar keeps its room: the pill drops its word and keeps the dot (the word is still read out)
    var compact by remember(title, LocalConfiguration.current.screenWidthDp) { mutableStateOf(false) }
    Surface(color = H_Palette.Background) {
        Row(
            Modifier.statusBarsPadding().fillMaxWidth().height(56.dp).padding(start = if (onBack != null) 4.dp else 16.dp, end = 16.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically) {
                if (onBack != null) IconButton(onClick = onBack) { Icon(H_Icons.Back, "Back") }
                Text(
                    title, style = MaterialTheme.typography.titleLarge, maxLines = 1, overflow = TextOverflow.Ellipsis,
                    onTextLayout = { if (it.hasVisualOverflow) compact = true },
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (route == H_Route.Away && link == null) {
                    Spacer(Modifier.width(8.dp))
                    Icon(H_Icons.LinkAway, "Through your relay", tint = H_Palette.Muted, modifier = Modifier.size(18.dp))
                }
            }
            AnimatedVisibility(showState, enter = fadeIn(), exit = fadeOut()) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    val look = robot.look(offline = link != null, driving = driving)
                    Surface(
                        shape = RoundedCornerShape(50), color = H_Palette.SurfaceHigh,
                        modifier = if (compact) Modifier.semantics { contentDescription = look.short } else Modifier,
                    ) {
                        Row(Modifier.padding(horizontal = 10.dp, vertical = 5.dp), verticalAlignment = Alignment.CenterVertically) {
                            StateMark(look)
                            if (!compact) {
                                Spacer(Modifier.width(6.dp))
                                Text(look.short, style = MaterialTheme.typography.labelMedium, color = H_Palette.Text)
                            }
                        }
                    }
                    BatteryBadge(robot, offline = link != null)
                }
            }
        }
    }
}
