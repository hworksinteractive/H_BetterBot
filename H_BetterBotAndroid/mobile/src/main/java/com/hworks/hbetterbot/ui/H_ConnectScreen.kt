package com.hworks.hbetterbot.ui

import androidx.compose.ui.text.style.TextAlign
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import com.hworks.hbetterbot.H_AppViewModel
import com.hworks.hbetterbot.H_ConnectProblem
import com.hworks.hbetterbot.H_LinkSource
import com.hworks.hbetterbot.MIN_ROBOT_VERSION
import com.hworks.hbetterbot.H_PendingConnect
import com.hworks.hbetterbot.H_Session
import com.hworks.hbetterbot.net.H_ConnectChange
import com.hworks.hbetterbot.net.H_ConnectLink
import com.hworks.hbetterbot.robotTitle
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/**
 * Everything about a robot waiting to be connected, over whatever screen is open: a link that can't be used, the
 * Confirm screen, and the full-screen message when the check after "Connect" stops. A link opened while the app is in
 * use lands here too, so it is never applied without the user seeing it.
 */
@Composable
fun ConnectOverlay(vm: H_AppViewModel) {
    val pending by vm.pendingConnect.collectAsState()
    val linkError by vm.linkError.collectAsState()
    val session by vm.session.collectAsState()
    val scanning by vm.scanning.collectAsState()
    val p = pending
    val error = linkError
    when {
        scanning -> Cover { ScanScreen(onCode = { vm.openScanner(false); vm.offerConnectLink(it) }, onClose = { vm.openScanner(false) }) }
        error != null -> Cover { LinkErrorPage(error, onScan = { vm.dismissLinkError(); vm.openScanner(true) }, onClose = vm::dismissLinkError) }
        p != null && p.problem != null -> Cover {
            ProblemPage(
                p,
                onRetry = vm::confirmConnect,
                onBack = vm::backToConfirm,
                onScan = { vm.cancelConnect(); vm.openScanner(true) },
            )
        }
        p != null -> Cover { ConfirmPage(p, signedIn = session == H_Session.SignedIn, onConnect = vm::confirmConnect, onCancel = vm::cancelConnect) }
    }
}

/** A full-screen page over the app, in the app's background color. */
@Composable
private fun Cover(content: @Composable () -> Unit) {
    Surface(Modifier.fillMaxSize(), color = H_Palette.Background) { Box(Modifier.fillMaxSize()) { content() } }
}

/**
 * The relay for the screens: its host ("robot.example.com"), never its key. [full] adds the port and path
 * ("robot.example.com:8443/robot"), for two relays on one host that the host alone can't tell apart.
 */
private fun relayHost(url: String?, full: Boolean = false): String? = url?.toHttpUrlOrNull()?.let { u ->
    if (!full) u.host
    else u.host + (if (u.port != HttpUrl.defaultPort(u.scheme)) ":${u.port}" else "") + u.encodedPath.trimEnd('/')
}

@Composable
private fun ConfirmPage(p: H_PendingConnect, signedIn: Boolean, onConnect: () -> Unit, onCancel: () -> Unit) {
    val link = p.link
    val name = robotTitle(link.name.ifBlank { if (p.change == H_ConnectChange.OtherRobot) null else p.savedName })
    val oldName = robotTitle(p.savedName)
    val full = p.change == H_ConnectChange.RelayChanged && relayHost(link.relay?.base?.toString()) == relayHost(p.savedRelay)
    val newRelay = relayHost(link.relay?.base?.toString(), full)
    val oldRelay = relayHost(p.savedRelay, full)
    // a link with a relay shows it; one without (the search, a typed address, a code that has none) keeps the saved one
    val shownRelay = if (p.source == H_LinkSource.Code && link.relay != null) newRelay else if (p.change == H_ConnectChange.Same || p.change == H_ConnectChange.HomeChanged) oldRelay else null
    // a robot this phone isn't signed in to yet: only then the "is it yours" line and the VPN hint (not on a relay change)
    val firstLook = p.change == H_ConnectChange.First || (p.change == H_ConnectChange.Same && !signedIn)
    val uri = LocalUriHandler.current
    // nothing to type here: a keyboard left up by "Type the address" closes (it hid half the page)
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(Unit) { keyboard?.hide() }

    val (title, text, button) = when (p.change) {
        H_ConnectChange.First -> Triple("Connect to this robot?", null, "Connect")
        H_ConnectChange.Same -> if (signedIn) Triple("Already connected", "This phone is already connected to $name. Nothing to change.", "OK")
        else Triple("Connect to this robot?", null, "Connect")
        H_ConnectChange.NewKey -> Triple("Update the relay key?", "The key for $newRelay has changed. This phone takes the new one.", "Update")
        H_ConnectChange.RelayAdded -> Triple(
            "Add this relay to $name?",
            "You sign in again with the robot's password.",
            "Add the relay",
        )
        H_ConnectChange.RelayChanged -> Triple(
            "Change the relay for $name?",
            "You sign in again with the robot's password.",
            "Change the relay",
        )
        H_ConnectChange.HomeAdded -> Triple(
            "Add the home address to $name?",
            "At home the app then talks to the robot directly. You sign in again with the robot's password.",
            "Add the address",
        )
        H_ConnectChange.HomeChanged -> Triple(
            "Use the new address?",
            "$name is at a new address on your network. You sign in again with the robot's password.",
            "Use this address",
        )
        H_ConnectChange.OtherRobot -> Triple(
            "Switch to this robot?",
            "This phone forgets $oldName and its saved password. You sign in to the new robot with its password.",
            "Switch robot",
        )
    }

    FirstRunPage(title = title, onBack = onCancel) {
        Surface(shape = MaterialTheme.shapes.large, color = H_Palette.Surface) {
            Column(Modifier.fillMaxWidth().padding(20.dp)) {
                Text(name, style = MaterialTheme.typography.titleLarge)
                Spacer(Modifier.height(16.dp))
                AddressRow(H_Icons.LinkHome, "Home address", link.home?.toString()?.trimEnd('/') ?: "Not set yet")
                if (link.home == null) {
                    // set up away from home with the relay's link: the robot's own code adds the address later
                    Spacer(Modifier.height(6.dp))
                    Text(
                        "Until then the app always goes through your relay. At home, scan the code on the robot's page to add it.",
                        style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted, modifier = Modifier.padding(start = 34.dp),
                    )
                }
                Spacer(Modifier.height(14.dp))
                if (p.change == H_ConnectChange.RelayChanged) {
                    // the old and the new relay each on their own line, never inside a sentence
                    AddressRow(H_Icons.LinkAway, "Relay now", oldRelay ?: "None")
                    Spacer(Modifier.height(14.dp))
                    AddressRow(H_Icons.LinkAway, "New relay", newRelay ?: "None")
                } else {
                    AddressRow(H_Icons.LinkAway, "Your relay", shownRelay ?: "None")
                }
                if (shownRelay == null && firstLook) {
                    Spacer(Modifier.height(6.dp))
                    Text(
                        "This works at home. Away from home, use a VPN on this phone, or run your own relay and scan the robot's code again.",
                        style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted, modifier = Modifier.padding(start = 34.dp),
                    )
                    guideUrl("away-vpn.md")?.let { url -> LinkButton("How it works", { uri.openUri(url) }, Modifier.padding(start = 22.dp)) }
                }
            }
        }
        if (newRelay != null && p.change != H_ConnectChange.Same && p.change != H_ConnectChange.NewKey) {
            Spacer(Modifier.height(12.dp))
            NoticeRow(
                "Away from home the app reaches the robot through $newRelay. Go on only if you run this relay.",
                H_Icons.Alert, H_Palette.Amber,
            )
        }
        Spacer(Modifier.height(12.dp))
        if (text != null) {
            Helper(text)
            Spacer(Modifier.height(8.dp))
        }
        if (firstLook || p.change == H_ConnectChange.OtherRobot) Helper(
            if (p.source == H_LinkSource.Code) "Check that this is your robot. The code never holds your password."
            else "Check that this is your robot. You sign in with its password next.",
        )
        Spacer(Modifier.height(24.dp))
        MainButton(button, onConnect, busy = p.checking, busyText = "Connecting…")
        Spacer(Modifier.height(10.dp))
        if (!(p.change == H_ConnectChange.Same && signedIn)) QuietButton("Cancel", onCancel)
    }
}

@Composable
private fun AddressRow(icon: ImageVector, label: String, value: String) {
    Row(verticalAlignment = Alignment.Top) {
        Icon(icon, null, tint = H_Palette.Muted, modifier = Modifier.size(22.dp))
        Spacer(Modifier.width(12.dp))
        Column {
            Text(label, style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
            // numbers in one width, so an address reads like an address
            Text(value, style = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace))
        }
    }
}

/** [address]: on its own monospace line over [text]. [steps]: numbered checks under it. */
private class H_ProblemView(
    val icon: ImageVector, val title: String, val text: String, val button: String?, val action: () -> Unit,
    val steps: List<String> = emptyList(), val address: String? = null,
)

/** The full-screen message when the check after "Connect" stops: icon, title, text, one button, "Back". */
@Composable
private fun ProblemPage(p: H_PendingConnect, onRetry: () -> Unit, onBack: () -> Unit, onScan: () -> Unit) {
    val uri = LocalUriHandler.current
    val address = p.link.home?.toString()?.trimEnd('/') ?: relayHost(p.link.relay?.base?.toString(), full = true).orEmpty()
    val guide = { page: String -> guideUrl(page)?.let { url -> { uri.openUri(url) } } }
    val page = when (p.problem!!) {
        H_ConnectProblem.NoAnswer -> H_ProblemView(
            H_Icons.RobotOffline, "Can't reach the robot",
            "Nothing answered at this address. Check three things:",
            "Try again", onRetry, address = address,
            steps = if (p.link.home != null) listOf(
                "This phone is on the home Wi-Fi, or your VPN is on.",
                "The robot is switched on.",
                "The robot's address has not changed (look in your router).",
            ) else listOf(
                "This phone has internet.",
                "Your relay is running.",
                "The robot is switched on and online.",
            ),
        )
        H_ConnectProblem.NotARobot -> H_ProblemView(
            H_Icons.Error, "This is not an H Better Bot robot",
            "Something answered at this address, but it is not a robot running H Better Bot.", "Try again", onRetry, address = address,
        )
        H_ConnectProblem.NoPassword -> H_ProblemView(
            H_Icons.Lock, "The robot has no password yet",
            "Open the robot's page on a computer at home and set the password there. Then come back.", "Try again", onRetry,
        )
        H_ConnectProblem.NotOurs -> guide("install-robot.md").let { open ->
            H_ProblemView(
                H_Icons.Update, "This robot doesn't run H Better Bot",
                "This app works with robots that run H Better Bot. It goes on a robot with a USB stick, which the Windows app makes.",
                if (open != null) "How to install it" else null, open ?: {},
            )
        }
        H_ConnectProblem.TooOld -> guide("install-robot.md").let { open ->
            H_ProblemView(
                H_Icons.Update, "Update the robot first",
                "The robot runs H Better Bot ${p.robotVersion.removePrefix("v")}; this app needs $MIN_ROBOT_VERSION or newer. Update it with the Windows app: Set up robot.",
                if (open != null) "How to update" else null, open ?: {},
            )
        }
        H_ConnectProblem.HomeOnly -> guide("away-vpn.md").let { open ->
            H_ProblemView(
                H_Icons.HomeOnly, "The robot only answers at home",
                "This robot only answers on the home network or through your VPN.",
                if (open != null) "Connection help" else null, open ?: {},
            )
        }
        H_ConnectProblem.RelayRefused -> H_ProblemView(
            H_Icons.LinkAway, "Your relay refused this phone",
            "The relay did not accept this phone's key; it may have changed. Paste your relay's current link, or scan the robot's code again at home.",
            "Scan code or paste a link", onScan,
        )
        H_ConnectProblem.RelayNoRobot -> H_ProblemView(
            H_Icons.CloudOff, "The robot is not connected to your relay",
            "The relay works, but the robot is not there. It may be switched off or without internet. At home, look at System > Remote access.",
            "Try again", onRetry,
        )
    }

    // one look for every full-page message: centred, no top bar (the Back button below is the way out, the system back too)
    BackHandler(onBack = onBack)
    FirstRunPage(center = true) {
        Icon(page.icon, null, tint = H_Palette.Text, modifier = Modifier.size(40.dp).align(Alignment.CenterHorizontally))
        Spacer(Modifier.height(16.dp))
        Text(page.title, style = MaterialTheme.typography.headlineSmall, textAlign = TextAlign.Center, modifier = Modifier.fillMaxWidth())
        Spacer(Modifier.height(8.dp))
        page.address?.let {
            Text(it, style = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace), color = H_Palette.Text,
                textAlign = TextAlign.Center, modifier = Modifier.fillMaxWidth())
            Spacer(Modifier.height(8.dp))
        }
        Helper(page.text, align = TextAlign.Center)
        if (page.steps.isNotEmpty()) {
            Spacer(Modifier.height(12.dp))
            Steps(*page.steps.toTypedArray())
        }
        Spacer(Modifier.height(24.dp))
        if (page.button != null) MainButton(page.button, page.action, busy = p.checking, busyText = "Connecting…")
        Spacer(Modifier.height(10.dp))
        QuietButton("Back", onBack)
    }
}

/** A link that can't be used: why, in plain words, and what to do. A code from a newer version asks for the app's update first. */
@Composable
private fun LinkErrorPage(message: String, onScan: () -> Unit, onClose: () -> Unit) {
    val uri = LocalUriHandler.current
    BackHandler(onBack = onClose)
    FirstRunPage(center = true) {
        Icon(H_Icons.Error, null, tint = H_Palette.Text, modifier = Modifier.size(40.dp).align(Alignment.CenterHorizontally))
        Spacer(Modifier.height(16.dp))
        val newer = message == H_ConnectLink.NEWER
        Text(if (newer) "Update this app first" else "This code can't be used", style = MaterialTheme.typography.headlineSmall, textAlign = TextAlign.Center, modifier = Modifier.fillMaxWidth())
        Spacer(Modifier.height(8.dp))
        Helper(message, align = TextAlign.Center)
        Spacer(Modifier.height(24.dp))
        val update = if (newer) repoUrl("releases/latest") else null
        if (update != null) {
            MainButton("Get the update", { uri.openUri(update) })
            Spacer(Modifier.height(10.dp))
            QuietButton("Scan again", onScan)
        } else {
            MainButton("Scan again", onScan)
        }
        Spacer(Modifier.height(10.dp))
        QuietButton("Back", onClose)
    }
}
