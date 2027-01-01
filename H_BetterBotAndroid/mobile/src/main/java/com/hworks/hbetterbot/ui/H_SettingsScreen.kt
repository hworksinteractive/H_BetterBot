package com.hworks.hbetterbot.ui

import android.content.ActivityNotFoundException
import android.content.Intent
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import com.hworks.hbetterbot.media.H_Captures
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.clickable
import androidx.compose.material3.RadioButton
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.font.FontFamily
import com.hworks.hbetterbot.robotTitle
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import android.net.Uri
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.material3.IconButton
import androidx.compose.foundation.layout.heightIn
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.hworks.hbetterbot.H_AppViewModel
import com.hworks.hbetterbot.BuildConfig
import com.hworks.hbetterbot.net.H_DriveState
import com.hworks.hbetterbot.H_Route
import com.hworks.hbetterbot.H_RobotUpdatePhase
import androidx.compose.material3.OutlinedTextField

/**
 * Settings, or its Advanced screen. The app's top bar shows Advanced's title and back arrow ([advanced] lives there);
 * in landscape there is no top bar, so Advanced draws its own back row ([ownBackRow]).
 */
@Composable
fun SettingsScreen(vm: H_AppViewModel, padding: PaddingValues, advanced: Boolean, onAdvanced: (Boolean) -> Unit, ownBackRow: Boolean) {
    if (advanced) {
        AdvancedSettings(vm, padding, ownBackRow, onBack = { onAdvanced(false) })
    } else {
        MainSettings(vm, padding, onAdvanced = { onAdvanced(true) })
    }
}

@Composable
private fun MainSettings(vm: H_AppViewModel, padding: PaddingValues, onAdvanced: () -> Unit) {
    val context = LocalContext.current
    val uri = LocalUriHandler.current
    val robot by vm.robot.collectAsState()
    val link by vm.link.collectAsState()
    val route by vm.route.collectAsState()
    val name by vm.robotName.collectAsState()
    val version by vm.robotVersion.collectAsState()
    // decided once, when this screen opens: Updates must not move away from under the finger that pressed Check now
    val updatesFirst = remember { vm.update.value.let { it != null && it.version != vm.skippedVersion.value } }
    val list = rememberLazyListState()
    // the page remembers how far it was scrolled; an update that is new at the top since then must be seen
    var wasFirst by rememberSaveable { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        if (updatesFirst && !wasFirst) list.scrollToItem(0)
        wasFirst = updatesFirst
    }
    var remember by remember { mutableStateOf(vm.store.rememberPassword) }
    var quiet by remember { mutableStateOf(vm.store.vacuumOffWhileDriving) }
    var forgetting by remember { mutableStateOf(false) }
    val online = link == null && robot != null

    SettingsList(padding, list) {
        // the red dot on the tab leads here: a waiting update comes first
        if (updatesFirst) item { UpdatesSection(vm) }
        item {
            Section("Robot") {
                Text(robotTitle(name), style = MaterialTheme.typography.titleMedium)
                Spacer(Modifier.height(4.dp))
                // never "home Wi-Fi": with a VPN the home address answers anywhere, so the app can't know where the phone is
                Row(verticalAlignment = Alignment.CenterVertically) {
                    StatusDot(if (online) H_Palette.Calm else H_Palette.Amber)
                    Spacer(Modifier.width(8.dp))
                    Text(
                        when {
                            !online -> "Offline"
                            route == H_Route.Away -> "Connected through your relay"
                            else -> "Connected"
                        },
                        style = MaterialTheme.typography.bodyMedium,
                    )
                    if (online && route == H_Route.Away) {
                        Spacer(Modifier.width(6.dp))
                        Icon(H_Icons.LinkAway, null, tint = H_Palette.Muted, modifier = Modifier.size(16.dp))
                    }
                }
                RobotSoftware(vm, route, online, version)
                if (online) robot?.let { Text("SwitchBot cloud: " + if (it.cloudConnected) "connected" else "not connected", style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted) }
                // only at home: through a relay the page wants the relay's key, which a browser doesn't have
                val page = vm.homeUrl
                if (page != null && route == H_Route.Home) {
                    Spacer(Modifier.height(12.dp))
                    QuietButton("Open the robot's page", { context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(page))) }, icon = H_Icons.External)
                }
            }
        }
        item { ConnectionSection(vm, route) }
        item {
            Section("Sign-in") {
                SwitchRow("Remember the password", "Stored encrypted on this phone, so the app can sign in again by itself.", remember) {
                    remember = it; vm.setRememberPassword(it)
                }
                Spacer(Modifier.height(12.dp))
                QuietButton("Sign out", vm::signOut, icon = H_Icons.SignOut)
                Spacer(Modifier.height(8.dp))
                QuietButton("Connect a different robot", { forgetting = true }, icon = H_Icons.Search)
            }
        }
        item {
            Section("Driving") {
                SwitchRow("Vacuum off while driving", "Default for the RC screen. The robot's cleaning settings are not changed.", quiet) {
                    quiet = it; vm.setVacuumOffWhileDriving(it)
                }
            }
        }
        item { CaptureSection(vm) }
        if (!updatesFirst) item { UpdatesSection(vm) }
        item { Section("For developers") { LinkRow("Advanced", onAdvanced) } }
        item {
            Section("About") {
                repoUrl()?.let { url -> LinkRow("Help and guides") { uri.openUri(url) } }
                repoUrl("issues")?.let { url -> LinkRow("Report a problem") { uri.openUri(url) } }
                repoUrl("blob/main/THIRD_PARTY_NOTICES.md")?.let { url -> LinkRow("Open source licenses") { uri.openUri(url) } }
                Spacer(Modifier.height(8.dp))
                Text(
                    "H Better Bot ${BuildConfig.VERSION_NAME} is developed by H Software, a brand of H Works Interactive. It's a hobby side project " +
                        "our team made for our own SwitchBot robots, free and open source.\n\n" +
                        "It's an unofficial app: not affiliated with SwitchBot, and not backed or supported by them.",
                    style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted,
                )
            }
        }
        item { StudioFooter(vm::say) }
    }

    if (forgetting) {
        AskDialog("Forget ${robotTitle(name)} on this phone?", "Forget", { forgetting = false; vm.forgetRobot() }, { forgetting = false }) {
            Text("Its address and saved password are removed.")
        }
    }
}

/**
 * The robot's own software: the version it runs, an update that waits, and an install started here, from anywhere.
 * While the robot can't take one the button is locked and says why; the robot refuses for the same reasons.
 */
@Composable
private fun RobotSoftware(vm: H_AppViewModel, route: H_Route, online: Boolean, version: String?) {
    val u by vm.robotUpdate.collectAsState()
    var asking by remember { mutableStateOf(false) }
    LaunchedEffect(online, route) { if (online) vm.refreshRobotUpdate(look = true) }
    val robot by vm.robot.collectAsState()
    val s = u.status
    val running = (s?.current?.ifBlank { null } ?: version)?.removePrefix("v")
    val next = s?.latest?.removePrefix("v").orEmpty()
    val small = MaterialTheme.typography.bodySmall
    running?.let { Text("Robot software: H Better Bot $it", style = small, color = H_Palette.Muted) }
    val line: String? = when (val p = u.phase) {
        H_RobotUpdatePhase.None -> when {
            s == null || !online -> null
            s.available -> "H Better Bot $next is ready for the robot."
            !s.online -> "This robot gets its updates from the H Better Bot Windows app (Updates)."
            else -> s.checkError
        }
        H_RobotUpdatePhase.Starting -> "Asking the robot to update…"
        is H_RobotUpdatePhase.Installing -> "The robot is downloading and checking H Better Bot ${p.to}…"
        is H_RobotUpdatePhase.Restarting -> "H Better Bot is restarting on the robot. This takes about a minute."
        is H_RobotUpdatePhase.Done -> "Updated to H Better Bot ${p.version}."
        is H_RobotUpdatePhase.WentBack -> "The new version didn't start, so the robot went back to version ${p.version} by itself. Nothing else changed."
        is H_RobotUpdatePhase.Failed -> p.message
        H_RobotUpdatePhase.NoAnswer -> if (route == H_Route.Away) "The robot hasn't answered for a few minutes. Give it some more time. " +
            "If it still doesn't answer, switch it off and on with its switch when you're home: it starts the version that works."
        else "The robot hasn't answered for a few minutes. Check that it is on its dock and switched on. " +
            "If it still doesn't answer, switch it off and on with its switch: it starts the version that works."
    }
    line?.let {
        Spacer(Modifier.height(6.dp))
        Text(it, style = if (u.phase == H_RobotUpdatePhase.None) small else MaterialTheme.typography.bodyMedium,
            color = if (u.phase == H_RobotUpdatePhase.None) H_Palette.Muted else H_Palette.Text)
    }
    val busy = u.phase == H_RobotUpdatePhase.Starting || u.phase is H_RobotUpdatePhase.Installing || u.phase is H_RobotUpdatePhase.Restarting
    when {
        busy -> {}
        u.phase != H_RobotUpdatePhase.None -> SmallButton("OK", vm::dismissRobotUpdate, Modifier.padding(vertical = 8.dp))
        s != null && online && s.available -> {
            val r = robot
            val locked = when {
                route == H_Route.Away && !s.fromAnywhere ->
                    "The robot still runs a version that takes updates only on your home Wi-Fi. Do this one at home: after it, updates work from anywhere."
                r == null -> null
                r.state == "cleaning" || r.state == "paused" -> "The robot is cleaning. Update it when it's back on its dock."
                r.state == "returning" -> "The robot is on its way to its dock. Update it when it's there."
                !r.docked -> "The robot isn't on its dock, and it has to be there for an update. Dock on Home sends it there."
                r.battery in 0..19 -> "The battery is at ${r.battery}%. Let it charge to 20% first."
                else -> null
            }
            Spacer(Modifier.height(10.dp))
            MainButton("Update the robot", { asking = true }, enabled = locked == null, icon = if (locked == null) null else H_Icons.Lock)
            locked?.let {
                Spacer(Modifier.height(6.dp))
                Text(it, style = small, color = H_Palette.Muted)
            }
            Spacer(Modifier.height(8.dp))
        }
    }
    if (asking) {
        AskDialog(
            "Update the robot to H Better Bot $next?", "Update now", { asking = false; vm.startRobotUpdate() }, { asking = false }, cancel = "Not now",
        ) {
            Text(
                "Before you update, make sure that:\n" +
                    "• the robot is on its dock and charging,\n" +
                    "• it is switched on, on your home Wi-Fi and has internet,\n" +
                    "• nobody drives it or starts a clean until it's done.\n\n" +
                    "The robot checks that the update comes from H Better Bot, installs it next to the version it runs now and " +
                    "restarts H Better Bot: about a minute without the app. If the new version doesn't start, the robot goes " +
                    "back to the one it had by itself. Don't switch the robot off while it updates.\n\n" +
                    "H Better Bot is an unofficial hobby project by H Software, not affiliated with SwitchBot or supported by them, and you " +
                    "update at your own risk. It never changes SwitchBot's own system, " +
                    "and a factory reset of the robot removes it completely."
            )
        }
    }
}

/**
 * Where the RC screen's pictures and videos go: Pictures/H Better Bot and Movies/H Better Bot by default, or a folder
 * the user picks (the system's folder picker, so the app never needs the storage permission for it).
 */
@Composable
private fun CaptureSection(vm: H_AppViewModel) {
    val folders by vm.captureFolders.collectAsState()
    val pickPictures = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocumentTree()) { tree ->
        tree?.let { vm.setCaptureFolder(H_Captures.Kind.Picture, it) }
    }
    val pickVideos = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocumentTree()) { tree ->
        tree?.let { vm.setCaptureFolder(H_Captures.Kind.Video, it) }
    }
    Section("Pictures and videos") {
        listOf(
            Triple(H_Captures.Kind.Picture, "Pictures", folders.pictures to folders.picturesPicked),
            Triple(H_Captures.Kind.Video, "Videos", folders.videos to folders.videosPicked),
        ).forEachIndexed { i, (kind, title, where) ->
            if (i > 0) Spacer(Modifier.height(8.dp))
            val (path, picked) = where
            Row(
                Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable(onClickLabel = "Change the folder") {
                    // a phone without a files app has no folder picker
                    try {
                        (if (kind == H_Captures.Kind.Picture) pickPictures else pickVideos).launch(null)
                    } catch (e: ActivityNotFoundException) {
                        vm.say("This phone has no folder picker. $title stay in $path.")
                    }
                },
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f)) {
                    Text(title, style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
                    Text(path, style = MaterialTheme.typography.bodyMedium)
                }
                Icon(H_Icons.ChevronRight, null, tint = H_Palette.Muted)
            }
            if (picked) SmallButton("Use the default folder", { vm.setCaptureFolder(kind, null) })
        }
        Spacer(Modifier.height(4.dp))
        Text("Taken with the buttons on the camera picture in RC.", style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
    }
}

/** The settings lists: one column, centered and at most 600 dp wide on a wide screen; it still scrolls from anywhere. */
@Composable
private fun SettingsList(padding: PaddingValues, state: LazyListState = rememberLazyListState(), content: LazyListScope.() -> Unit) {
    BoxWithConstraints(Modifier.fillMaxSize()) {
        val side = maxOf(16.dp, (maxWidth - 600.dp) / 2)
        LazyColumn(
            Modifier.fillMaxSize(),
            state = state,
            contentPadding = PaddingValues(start = side, end = side, top = padding.calculateTopPadding() + 8.dp, bottom = padding.calculateBottomPadding() + 16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
            content = content,
        )
    }
}

/** A row that opens something (a page, a sub-screen): the whole row is the button. */
@Composable
private fun LinkRow(title: String, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable(onClick = onClick),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(title, style = MaterialTheme.typography.bodyLarge, modifier = Modifier.weight(1f))
        Icon(H_Icons.ChevronRight, null, tint = H_Palette.Muted)
    }
}

/**
 * The home address and the user's own relay. Without a relay there is no Away choice at all: a VPN user is fully set
 * up with the home address. "How to connect" exists only while a relay is saved.
 */
@Composable
private fun ConnectionSection(vm: H_AppViewModel, route: H_Route) {
    val home by vm.homeAddress.collectAsState()
    val relay by vm.relayAddress.collectAsState()
    val problem by vm.relayProblem.collectAsState()
    var mode by remember { mutableStateOf(vm.store.connection) }
    var explain by remember { mutableStateOf(false) }
    val uri = LocalUriHandler.current
    Section("Connection") {
        Text("Home address", style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
        val h = home
        if (h == null) {
            // set up away from home with the relay's link: everything goes through the relay until the robot's code adds this
            Text("Not set yet", style = MaterialTheme.typography.bodyMedium)
            Text("At home, tap Scan a new code and scan the code on the robot's page.", style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
        } else {
            Text(h, style = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace))
        }
        Spacer(Modifier.height(12.dp))
        Row(
            Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable(enabled = relay == null) { explain = !explain },
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f)) {
                Text("Your relay", style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
                val r = relay
                if (r == null) {
                    Text("None", style = MaterialTheme.typography.bodyMedium)
                } else {
                    val state = when {
                        problem != null -> "Key not accepted"
                        route == H_Route.Away -> "In use now"
                        else -> "Ready"
                    }
                    Text("${r.toHttpUrlOrNull()?.host ?: r} · $state", style = MaterialTheme.typography.bodyMedium)
                }
            }
            // it opens the words below in place, so the arrow points down / up, not right like a link
            if (relay == null) Icon(if (explain) H_Icons.ChevronUp else H_Icons.ChevronDown, null, tint = H_Palette.Muted)
        }
        if (relay == null && explain) {
            Text(
                "To use the robot away from home, the simple way is a VPN on this phone: then the home address works everywhere and " +
                    "nothing changes here. Or use your own relay: tap Scan a new code and scan the robot's code or paste the relay's link.",
                style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted,
            )
            guideUrl("away-relay.md")?.let { url -> LinkButton("Read the guide", { uri.openUri(url) }, alignStart = true) }
        }
        problem?.let {
            Spacer(Modifier.height(8.dp))
            NoticeRow(it, H_Icons.Alert, H_Palette.Amber)
        }
        // with only the relay saved there is nothing to choose, and removing it would leave no way to the robot
        if (relay != null && home != null) {
            Spacer(Modifier.height(12.dp))
            Text("How to connect", style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
            listOf(
                "auto" to "Automatic (home first, then your relay)",
                "home" to "Only the home address",
                "away" to "Only your relay",
            ).forEach { (key, label) ->
                Row(
                    Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable { mode = key; vm.setConnection(key) },
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    RadioButton(selected = mode == key, onClick = { mode = key; vm.setConnection(key) })
                    Text(label, style = MaterialTheme.typography.bodyMedium)
                }
            }
            SmallButton("Remove the relay", vm::forgetRelay, Modifier.padding(vertical = 8.dp))
        }
        Spacer(Modifier.height(12.dp))
        QuietButton("Scan a new code", { vm.openScanner(true) }, icon = H_Icons.Scan)
    }
}

/** What a normal user never needs: SSH, the camera's and driving's diagnostics. */
@Composable
private fun AdvancedSettings(vm: H_AppViewModel, padding: PaddingValues, ownBackRow: Boolean, onBack: () -> Unit) {
    BackHandler(onBack = onBack)
    val stats by vm.camera.stats.collectAsState()
    val drive by vm.drive.state.collectAsState()
    val route by vm.route.collectAsState()
    val lastError by vm.lastError.collectAsState()
    SettingsList(padding) {
        if (ownBackRow) item {
            Row(verticalAlignment = Alignment.CenterVertically) {
                IconButton(onClick = onBack) { Icon(H_Icons.Back, "Back") }
                Text("Advanced", style = MaterialTheme.typography.titleLarge)
            }
        }
        item {
            if (route == H_Route.Home) RobotAccessSection(vm)
            else Section("SSH access") {
                Text("Only at home.", style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
            }
        }
        item {
            Section("Diagnostics") {
                val last = (drive as? H_DriveState.Disarmed)?.reason
                if (last != null) {
                    Text("Last drive session: $last", style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
                    Spacer(Modifier.height(10.dp))
                }
                // the small bar says it in plain words; the robot's or the network's own reason is kept here
                lastError?.let {
                    Text("Last action that didn't go through: $it", style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
                    Spacer(Modifier.height(10.dp))
                }
                Text("Camera sessions", style = MaterialTheme.typography.labelLarge)
                Spacer(Modifier.height(6.dp))
                // the RC screen's badge shows only the clock; the frame rate and the drops of the open session are here
                if (stats.status == com.hworks.hbetterbot.net.H_CameraStatus.Live) {
                    Text("Now: %.1f fps · %d drop%s".format(stats.fps, stats.reconnects, if (stats.reconnects == 1) "" else "s"),
                        style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
                    Spacer(Modifier.height(6.dp))
                }
                if (stats.history.isEmpty()) {
                    Text("None yet. Open the RC tab to start the camera.", style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
                } else {
                    stats.history.forEachIndexed { i, s ->
                        if (i > 0) HorizontalDivider(Modifier.padding(vertical = 8.dp), color = H_Palette.Outline)
                        Row {
                            Text("#${s.id}", style = MaterialTheme.typography.labelMedium, color = H_Palette.Muted, modifier = Modifier.width(48.dp))
                            Column(Modifier.weight(1f)) {
                                Text("${formatDuration(s.durationMs)}  ·  ${s.frames} frames", style = MaterialTheme.typography.bodyMedium)
                                Text("Ended: ${s.reason}", style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
                            }
                        }
                    }
                }
            }
        }
    }
}

/**
 * Robot access (SSH): lets a PC log in to the robot to update our robot software. Off by default and meant
 * to stay off; the switch and the key list are the robot's own (`/api/home/ssh`).
 */
@Composable
private fun RobotAccessSection(vm: H_AppViewModel) {
    val ssh by vm.ssh.collectAsState()
    val busy by vm.busy.collectAsState()
    var adding by remember { mutableStateOf(false) }
    var removing by remember { mutableStateOf<com.hworks.hbetterbot.net.H_SshKey?>(null) }
    val failed by vm.sshFailed.collectAsState()
    LaunchedEffect(Unit) { vm.refreshSsh() }
    val working = "ssh" in busy

    Section("SSH access") {
        val state = ssh
        if (state == null && failed) {
            Text("Couldn't read this from the robot.", style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
            SmallButton("Try again", { vm.refreshSsh() }, Modifier.padding(top = 8.dp))
        } else if (state == null) {
            Text("Checking…", style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
        } else {
            SwitchRow(
                if (state.enabled) "SSH is on" else "SSH is off",
                "For developers: lets a PC with an allowed key log in to the robot. Updates don't need it. " +
                    (state.untilMs?.let { "It turns itself off on ${dayDate(it)} at ${clock(it)}." } ?: "Turn it off when you are done."),
                state.enabled,
            ) { if (!working) vm.setSsh(it) }
            Spacer(Modifier.height(10.dp))
            val keys = state.keys.orEmpty()
            if (keys.isEmpty()) {
                Text("No keys allowed.", style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
            } else {
                keys.forEach { k ->
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(k.comment.ifBlank { "(no name)" }, style = MaterialTheme.typography.bodyMedium)
                            Text("${k.type} …${k.key.takeLast(10)}", style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
                        }
                        SmallButton("Remove", { removing = k }, enabled = !working)
                    }
                }
            }
            Spacer(Modifier.height(8.dp))
            QuietButton("Add a PC key", { adding = true }, enabled = !working)
        }
    }

    if (adding) {
        var text by remember { mutableStateOf("") }
        AskDialog(
            "Add a PC key", "Add", { adding = false; vm.addSshKey(text) }, { adding = false },
            enabled = text.trim().startsWith("ssh-") && !text.contains("PRIVATE"),
        ) {
            OutlinedTextField(
                value = text, onValueChange = { text = it },
                label = { Text("Public key (ssh-ed25519 ...)") },
                colors = fieldColors(),
                shape = FieldShape,
                minLines = 3, maxLines = 5,
            )
        }
    }
    removing?.let { k ->
        AskDialog("Remove this key?", "Remove", { removing = null; vm.removeSshKey(k.key) }, { removing = null }) {
            Text("\"${k.comment.ifBlank { k.type }}\" can no longer log in to the robot.")
        }
    }
}
