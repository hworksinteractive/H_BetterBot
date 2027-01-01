package com.hworks.hbetterbot.ui

import android.content.Intent
import android.os.Build
import android.provider.Settings
import android.view.HapticFeedbackConstants
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.hworks.hbetterbot.H_AppViewModel
import com.hworks.hbetterbot.H_Search
import com.hworks.hbetterbot.H_Session
import com.hworks.hbetterbot.net.H_FoundRobot
import com.hworks.hbetterbot.robotTitle
import kotlinx.coroutines.launch

/** The first-run steps before Confirm. Confirm, its checks and Sign in live elsewhere (they also open from a link). */
private enum class H_Step { Welcome, Find, Scan, Type }

/**
 * Welcome -> Find my robot / Scan code or paste a link / Type the address. Each way ends on the Confirm screen (ConnectOverlay), which
 * shows over this one. Shown while no robot is saved, after "Change" on the sign-in screen, or (at the search) after
 * "Find my robot" on Home.
 */
@Composable
fun FirstRun(vm: H_AppViewModel) {
    val fromHome = remember { vm.session.value == H_Session.SignedIn }
    var step by rememberSaveable { mutableStateOf(if (fromHome) H_Step.Find else H_Step.Welcome) }
    val choosing by vm.choosingRobot.collectAsState()
    val home by vm.homeAddress.collectAsState()
    val relay by vm.relayAddress.collectAsState()
    val toWelcome = { step = H_Step.Welcome }
    when (step) {
        H_Step.Welcome -> WelcomeScreen(
            onFind = { step = H_Step.Find },
            onScan = { step = H_Step.Scan },
            onType = { step = H_Step.Type },
            // a robot is saved and "Change" brought the user here: back goes to its sign-in
            onBack = if (choosing && (home != null || relay != null)) ({ vm.chooseAnotherRobot(false) }) else null,
        )
        H_Step.Find -> FindScreen(vm, onBack = if (fromHome) ({ vm.chooseAnotherRobot(false) }) else toWelcome, onScan = { step = H_Step.Scan }, onType = { step = H_Step.Type })
        H_Step.Scan -> ScanScreen(onCode = { vm.offerConnectLink(it); step = H_Step.Welcome }, onClose = toWelcome, onType = { step = H_Step.Type })
        H_Step.Type -> TypeScreen(vm, onBack = toWelcome)
    }
}

@Composable
private fun WelcomeScreen(onFind: () -> Unit, onScan: () -> Unit, onType: () -> Unit, onBack: (() -> Unit)?) {
    val uri = LocalUriHandler.current
    FirstRunPage(onBack = onBack, center = true) {
        Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
            BrandMark(96)
            Spacer(Modifier.height(16.dp))
            Text("H Better Bot", style = MaterialTheme.typography.headlineSmall)
            Spacer(Modifier.height(4.dp))
            Text("Unofficial app for the SwitchBot S20", style = MaterialTheme.typography.bodyMedium, color = H_Palette.Muted)
        }
        Spacer(Modifier.height(36.dp))
        // each way in says when it is the one to use, so nobody has to guess
        MainButton("Find my robot", onFind, icon = H_Icons.Search)
        Spacer(Modifier.height(6.dp))
        Helper("At home, with this phone on the robot's Wi-Fi.", align = TextAlign.Center)
        Spacer(Modifier.height(18.dp))
        QuietButton("Scan code or paste a link", onScan, icon = H_Icons.Scan)
        Spacer(Modifier.height(6.dp))
        Helper("Away from home: paste your relay's link.", align = TextAlign.Center)
        Spacer(Modifier.height(18.dp))
        QuietButton("Type the address", onType, icon = H_Icons.Edit)
        Spacer(Modifier.height(6.dp))
        Helper("With a VPN, or when you know the robot's address.", align = TextAlign.Center)
        guideUrl("install-robot.md")?.let { url ->
            Spacer(Modifier.height(16.dp))
            LinkButton("The robot isn't set up yet?", { uri.openUri(url) }, Modifier.align(Alignment.CenterHorizontally))
        }
        Spacer(Modifier.height(28.dp))
        Helper(
            "A hobby project by H Software, a brand of H Works Interactive. Free, open source and not affiliated with SwitchBot.",
            align = TextAlign.Center,
        )
    }
}

@Composable
private fun FindScreen(vm: H_AppViewModel, onBack: () -> Unit, onScan: () -> Unit, onType: () -> Unit) {
    val search by vm.search.collectAsState()
    val context = LocalContext.current
    val view = LocalView.current
    // a new search every time the screen opens; "Look again" starts another
    DisposableEffect(Unit) {
        vm.findRobots()
        onDispose { vm.stopSearch() }
    }
    LaunchedEffect(search) {
        if ((search as? H_Search.Done)?.robots?.isNotEmpty() == true) {
            view.performHapticFeedback(if (Build.VERSION.SDK_INT >= 30) HapticFeedbackConstants.CONFIRM else HapticFeedbackConstants.VIRTUAL_KEY)
        }
    }

    FirstRunPage(title = "Find my robot", onBack = onBack) {
        when (val s = search) {
            H_Search.Idle, is H_Search.Running -> {
                Text("Looking for your robot…", style = MaterialTheme.typography.titleMedium)
                Spacer(Modifier.height(16.dp))
                // a real bar that fills as the devices answer, not a spinner
                LinearProgressIndicator(
                    progress = { (s as? H_Search.Running)?.progress ?: 0f },
                    modifier = Modifier.fillMaxWidth(),
                    color = H_Palette.Accent,
                    trackColor = H_Palette.SurfaceHigh,
                )
                Spacer(Modifier.height(16.dp))
                Helper("The app asks the devices on this Wi-Fi whether they are the robot. Nothing leaves your network.")
            }
            H_Search.NoWifi -> {
                Text("Connect this phone to your home Wi-Fi first.", style = MaterialTheme.typography.headlineSmall)
                Spacer(Modifier.height(8.dp))
                Helper("The search only works on the Wi-Fi the robot is on.")
                Spacer(Modifier.height(24.dp))
                MainButton("Open Wi-Fi settings", { context.startActivity(Intent(Settings.ACTION_WIFI_SETTINGS)) }, icon = H_Icons.Wifi)
                Spacer(Modifier.height(12.dp))
                OtherWays(onScan, onType, lookAgain = { vm.findRobots() })
            }
            is H_Search.Done -> if (s.robots.isEmpty()) {
                Text("No robot found on this Wi-Fi.", style = MaterialTheme.typography.headlineSmall)
                Spacer(Modifier.height(12.dp))
                Steps(
                    "The robot is switched on and connected to this Wi-Fi.",
                    "This phone is on the same Wi-Fi, not on a guest network.",
                    "Some routers keep devices apart. Then scan the code or type the address.",
                )
                Spacer(Modifier.height(24.dp))
                MainButton("Look again", { vm.findRobots() })
                Spacer(Modifier.height(12.dp))
                OtherWays(onScan, onType, lookAgain = null)
            } else {
                Text("Found on this Wi-Fi", style = MaterialTheme.typography.titleMedium)
                Spacer(Modifier.height(12.dp))
                Surface(shape = MaterialTheme.shapes.large, color = H_Palette.Surface) {
                    Column {
                        s.robots.forEachIndexed { i, robot ->
                            if (i > 0) HorizontalDivider(color = H_Palette.Outline.copy(alpha = 0.6f))
                            FoundRow(robot) { vm.offerFound(robot) }
                        }
                    }
                }
                Spacer(Modifier.height(16.dp))
                OtherWays(onScan, onType, lookAgain = { vm.findRobots() })
            }
        }
    }
}

/** One robot of the search: the whole row is the button. */
@Composable
private fun FoundRow(robot: H_FoundRobot, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = 64.dp).clickable(onClick = onClick).padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(H_Icons.Robot, null, tint = H_Palette.Text)
        Spacer(Modifier.width(14.dp))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(robotTitle(null), style = MaterialTheme.typography.titleMedium)
            Text("H Better Bot ${robot.version.removePrefix("v")}".trim(),
                style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
            Text(robot.base.host, style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
        }
        Icon(H_Icons.ChevronRight, null, tint = H_Palette.Muted)
    }
}

/**
 * The other ways in, the same on every search screen and in the same order: Scan code or paste a link, Type the address, then Look again
 * when that isn't already the screen's main button ([lookAgain] null).
 */
@Composable
private fun OtherWays(onScan: () -> Unit, onType: () -> Unit, lookAgain: (() -> Unit)?) {
    Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
        QuietButton("Scan code or paste a link", onScan, icon = H_Icons.Scan)
        Spacer(Modifier.height(10.dp))
        QuietButton("Type the address", onType, icon = H_Icons.Edit)
        if (lookAgain != null) {
            Spacer(Modifier.height(10.dp))
            QuietButton("Look again", lookAgain, icon = H_Icons.Refresh)
        }
    }
}

@Composable
private fun TypeScreen(vm: H_AppViewModel, onBack: () -> Unit) {
    var address by rememberSaveable { mutableStateOf("") }
    var error by rememberSaveable { mutableStateOf<String?>(null) }
    var checking by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val submit: () -> Unit = {
        if (!checking) {
            checking = true
            error = null
            scope.launch {
                error = vm.checkTyped(address)
                checking = false
            }
        }
    }

    FirstRunPage(title = "Type the robot's address", onBack = onBack) {
        OutlinedTextField(
            value = address,
            onValueChange = { address = it; error = null },
            label = { Text("Robot address") },
            placeholder = { Text("192.168.1.50") },
            isError = error != null,
            supportingText = {
                FieldNote(
                    error ?: "You find it in your router's list of devices, or in the address bar while the robot's page is open. " +
                        "The port (:8080) is added for you.",
                    problem = error != null,
                )
            },
            colors = fieldColors(),
            shape = FieldShape,
            singleLine = true,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
            keyboardActions = KeyboardActions(onGo = { submit() }),
            modifier = Modifier.fillMaxWidth(),
        )
        Spacer(Modifier.height(20.dp))
        MainButton("Continue", submit, busy = checking, busyText = "Looking for the robot…")
    }
}
