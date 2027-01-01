package com.hworks.hbetterbot.ui

import android.content.ActivityNotFoundException
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import com.hworks.hbetterbot.H_AppViewModel
import com.hworks.hbetterbot.BuildConfig
import com.hworks.hbetterbot.H_UpdateFailure
import com.hworks.hbetterbot.H_UpdateState
import com.hworks.hbetterbot.update.H_AppRelease
import com.hworks.hbetterbot.update.H_Updates
import java.time.OffsetDateTime
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlin.math.roundToInt
import kotlinx.coroutines.launch

/** "25 MB": what a phone user expects, decimal megabytes. */
private fun megabytes(bytes: Long) = "${(bytes / 1_000_000.0).roundToInt().coerceAtLeast(1)} MB"

private val mdLink = Regex("\\[([^]]+)]\\([^)]+\\)")

/**
 * GitHub's markdown notes as plain lines: only what is new (the files listed under "Downloads" are left out), headings
 * and emphasis marks dropped, links as their words, list items as bullets.
 */
internal fun plainNotes(md: String): List<String> = md.lines()
    .takeWhile { !it.trim().equals("## Downloads", ignoreCase = true) }
    .map { mdLink.replace(it.trim().trimStart('#').trim(), "$1").replace("**", "").replace("__", "").replace("`", "") }
    .map { if (it.startsWith("- ") || it.startsWith("* ")) "• " + it.substring(2) else it }
    .filter { it.isNotBlank() }

private fun releaseLine(r: H_AppRelease): String {
    val pattern = DateTimeFormatter.ofPattern(if (H_TimeStyle.dayFirst) "d MMMM" else "MMMM d", Locale.ENGLISH)
    val date = runCatching { OffsetDateTime.parse(r.published).format(pattern) }.getOrNull()
    return listOfNotNull(date?.let { "Released $it" }, r.apkSize.takeIf { it > 0 }?.let(::megabytes)).joinToString(" · ")
}

/**
 * The one update sheet: What's new -> (mobile data?) -> One switch first -> Downloading -> Checking -> Android's own
 * prompt. Its content changes in place; pulling it down never stops a download (the Home card shows it then).
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun UpdateSheet(vm: H_AppViewModel) {
    val open by vm.updateSheet.collectAsState()
    val state by vm.updateState.collectAsState()
    val release by vm.update.collectAsState()
    if (!open) return
    val context = LocalContext.current
    val uri = LocalUriHandler.current
    val install = {
        vm.downloadedApk?.let { apk ->
            try {
                context.startActivity(H_Updates.installIntent(context, apk))
            } catch (e: ActivityNotFoundException) {
                // no installer to hand it to: the sheet keeps "Ready to install" with its button
            }
        }
    }
    // Android's prompt comes up by itself once the download passed the check
    LaunchedEffect(state) { if (state == H_UpdateState.Ready) install() }
    // back from Android's "Install unknown apps" switch
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.installSwitchChecked() }

    ModalBottomSheet(
        onDismissRequest = vm::closeUpdateSheet,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = H_Palette.Surface,
        sheetMaxWidth = 640.dp,
    ) {
        Column(Modifier.fillMaxWidth().navigationBarsPadding().padding(start = 24.dp, end = 24.dp, bottom = 24.dp)) {
            val r = release
            when (val s = state) {
                H_UpdateState.Notes -> if (r != null) {
                    Title("What's new in ${r.version}")
                    Helper(releaseLine(r))
                    Spacer(Modifier.height(12.dp))
                    val lines = plainNotes(r.notes)
                    lines.take(12).forEach { Text(it, style = MaterialTheme.typography.bodyMedium) }
                    if (lines.size > 12 || lines.isEmpty()) {
                        LinkButton("Read all of it on GitHub", { uri.openUri(r.pageUrl) }, alignStart = true)
                    }
                    Spacer(Modifier.height(20.dp))
                    MainButton("Update now", { vm.startUpdate() })
                    Spacer(Modifier.height(10.dp))
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                        SmallButton("Later", vm::updateLater)
                        SmallButton("Skip this version", vm::skipUpdate)
                    }
                }

                H_UpdateState.MobileData -> {
                    Title("You are on mobile data")
                    Helper("The update is about ${megabytes(r?.apkSize ?: 0)}.")
                    Spacer(Modifier.height(20.dp))
                    MainButton("Download anyway", { vm.startUpdate(anyway = true) })
                    Spacer(Modifier.height(10.dp))
                    QuietButton("Wait for Wi-Fi", vm::closeUpdateSheet)
                }

                is H_UpdateState.Allow -> {
                    if (s.stillOff) {
                        NoticeRow(
                            "The switch is still off. Without it Android does not let the app install its update.",
                            H_Icons.Alert, H_Palette.Amber,
                        )
                        Spacer(Modifier.height(16.dp))
                    }
                    Title("One switch first")
                    Text("Android lets an app install an update only when you allow it.", style = MaterialTheme.typography.bodyMedium)
                    Spacer(Modifier.height(12.dp))
                    Steps("Tap \"Open the setting\".", "Switch on \"Allow from this source\".", "Come back with the back button.", color = H_Palette.Text)
                    Spacer(Modifier.height(12.dp))
                    Helper("The app uses this only for its own updates. Android still asks you before every install.")
                    if (s.stillOff) {
                        Spacer(Modifier.height(4.dp))
                        Helper("Or let the Windows app update this phone: Phones > Update.")
                    }
                    Spacer(Modifier.height(20.dp))
                    MainButton("Open the setting", { context.startActivity(H_Updates.allowInstallsIntent(context)) })
                    Spacer(Modifier.height(10.dp))
                    QuietButton("Not now", vm::closeUpdateSheet)
                }

                is H_UpdateState.Downloading -> {
                    Title("Downloading ${r?.version.orEmpty()}")
                    LinearProgressIndicator(
                        progress = { s.progress },
                        modifier = Modifier.fillMaxWidth(),
                        color = H_Palette.Accent,
                        trackColor = H_Palette.SurfaceHigh,
                    )
                    Spacer(Modifier.height(8.dp))
                    val size = r?.apkSize ?: 0
                    Row(Modifier.fillMaxWidth()) {
                        Helper(if (size > 0) "${megabytes((size * s.progress).toLong())} of ${megabytes(size)}" else "", Modifier.weight(1f))
                        Text("${(s.progress * 100).roundToInt()}%", style = MaterialTheme.typography.bodyMedium)
                    }
                    Spacer(Modifier.height(10.dp))
                    QuietButton("Cancel", vm::cancelDownload)
                }

                H_UpdateState.Checking -> {
                    Title("Checking the download…")
                    LinearProgressIndicator(Modifier.fillMaxWidth(), color = H_Palette.Accent, trackColor = H_Palette.SurfaceHigh)
                }

                H_UpdateState.Ready -> {
                    Title("Ready to install")
                    Helper("Android asks you to confirm.")
                    Spacer(Modifier.height(20.dp))
                    MainButton("Install", { install() })
                    Spacer(Modifier.height(10.dp))
                    QuietButton("Later", vm::closeUpdateSheet)
                }

                is H_UpdateState.Failed -> when (s.why) {
                    H_UpdateFailure.Checksum -> {
                        Title("The download did not pass our check", problem = true)
                        Helper(
                            "It was deleted and nothing was changed. This can happen when a download is cut off." +
                                if (s.again) " If it keeps failing, please tell us." else "",
                        )
                        Spacer(Modifier.height(20.dp))
                        MainButton("Download again", { vm.startUpdate(anyway = true) })
                        if (s.again) repoUrl("issues")?.let { url ->
                            Spacer(Modifier.height(12.dp))
                            QuietButton("Report a problem", { uri.openUri(url) })
                        }
                        Spacer(Modifier.height(10.dp))
                        QuietButton("Later", vm::closeUpdateSheet)
                    }
                    H_UpdateFailure.Connection -> {
                        Title("The download stopped", problem = true)
                        Helper("Check this phone's internet and try again.")
                        Spacer(Modifier.height(20.dp))
                        MainButton("Try again", { vm.startUpdate(anyway = true) })
                        Spacer(Modifier.height(10.dp))
                        QuietButton("Later", vm::closeUpdateSheet)
                    }
                    H_UpdateFailure.NoSpace -> {
                        Title("Not enough free space", problem = true)
                        Helper("The update needs about ${megabytes(r?.apkSize ?: 0)} on this phone.")
                        Spacer(Modifier.height(20.dp))
                        MainButton("OK", vm::closeUpdateSheet)
                    }
                }

                is H_UpdateState.Updated -> {
                    Title("Updated to ${s.version}")
                    // installed by hand there are no notes (the app saves them only when it downloads the update itself)
                    val lines = plainNotes(s.notes).take(12)
                    if (lines.isEmpty()) Helper("Everything you set up is kept.")
                    lines.forEach { Text(it, style = MaterialTheme.typography.bodyMedium) }
                    Spacer(Modifier.height(20.dp))
                    MainButton("OK", vm::closeUpdateSheet)
                }
            }
        }
    }
}

/** The sheet's title; a [problem] carries the red triangle in front, the words stay white. */
@Composable
private fun Title(text: String, problem: Boolean = false) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        if (problem) {
            Icon(H_Icons.Alert, null, tint = H_Palette.Danger, modifier = Modifier.size(24.dp))
            Spacer(Modifier.width(10.dp))
        }
        Text(text, style = MaterialTheme.typography.titleLarge)
    }
    Spacer(Modifier.height(6.dp))
}

/**
 * The notice on Home, under the status card: a newer version (until Later or Skip), a download that goes on with the
 * sheet closed, or a checked download waiting for Android's prompt. Nothing when there is nothing to say.
 */
@Composable
fun UpdateCard(vm: H_AppViewModel) {
    val release by vm.update.collectAsState()
    val state by vm.updateState.collectAsState()
    val r = release ?: return
    val s = state
    if (!updateNoticeShown(vm)) return

    Surface(Modifier.fillMaxWidth(), shape = MaterialTheme.shapes.large, color = H_Palette.Surface) {
        Column(Modifier.padding(16.dp)) {
            Row(verticalAlignment = Alignment.Top) {
                Icon(H_Icons.Update, null, tint = H_Palette.Text, modifier = Modifier.size(24.dp))
                Spacer(Modifier.width(12.dp))
                Column(Modifier.weight(1f)) {
                    when (s) {
                        is H_UpdateState.Downloading -> Text("Downloading the update… ${(s.progress * 100).roundToInt()}%", style = MaterialTheme.typography.titleMedium)
                        H_UpdateState.Ready -> Text("Version ${r.version} is ready to install.", style = MaterialTheme.typography.titleMedium)
                        else -> {
                            Text("Version ${r.version} is available", style = MaterialTheme.typography.titleMedium)
                            Text("You have ${BuildConfig.VERSION_NAME}.", style = MaterialTheme.typography.bodyMedium, color = H_Palette.Muted)
                        }
                    }
                }
            }
            Spacer(Modifier.height(8.dp))
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                when (s) {
                    is H_UpdateState.Downloading -> {
                        Spacer(Modifier.weight(1f))
                        SmallButton("Cancel", vm::cancelDownload)
                    }
                    H_UpdateState.Ready -> {
                        Spacer(Modifier.weight(1f))
                        SmallButton("Install", vm::openUpdate)
                    }
                    else -> {
                        SmallButton("Later", vm::updateLater)
                        Spacer(Modifier.weight(1f))
                        SmallButton("What's new", vm::openUpdate)
                    }
                }
            }
        }
    }
}

/** Whether Home has an update notice to show. Home leaves the card's list item out otherwise, so no empty gap is left. */
@Composable
fun updateNoticeShown(vm: H_AppViewModel): Boolean {
    val release by vm.update.collectAsState()
    val state by vm.updateState.collectAsState()
    val sheet by vm.updateSheet.collectAsState()
    val skipped by vm.skippedVersion.collectAsState()
    val laterUntil by vm.updateLaterUntil.collectAsState()
    val r = release ?: return false
    if (sheet) return false
    val s = state
    val notice = r.version != skipped && System.currentTimeMillis() > laterUntil
    return s is H_UpdateState.Downloading || s == H_UpdateState.Ready || notice
}

/** Settings > Updates: this app's version and where it stands, the daily check switch, Check now. */
@Composable
fun UpdatesSection(vm: H_AppViewModel) {
    val release by vm.update.collectAsState()
    val state by vm.updateState.collectAsState()
    val skipped by vm.skippedVersion.collectAsState()
    val check by vm.updateCheck.collectAsState()
    val checked by vm.updateChecked.collectAsState()
    var on by remember { mutableStateOf(vm.store.checkUpdates) }
    val scope = rememberCoroutineScope()
    Section("Updates") {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("This app ${BuildConfig.VERSION_NAME}", style = MaterialTheme.typography.bodyLarge, modifier = Modifier.weight(1f))
            val r = release
            val s = state
            Text(
                when {
                    s is H_UpdateState.Downloading -> "Downloading… ${(s.progress * 100).roundToInt()}%"
                    r == null -> if (vm.updatesEnabled && on && checked) "Up to date" else ""
                    r.version == skipped -> "${r.version} is available (skipped)"
                    else -> "${r.version} is available"
                },
                style = MaterialTheme.typography.labelLarge,
                color = if (r != null && r.version != skipped) H_Palette.Text else H_Palette.Muted,
            )
        }
        if (!vm.updatesEnabled) {
            Helper("This build does not check for updates.")
        } else {
            Spacer(Modifier.height(8.dp))
            SwitchRow("Check for updates", "Once a day the app asks GitHub for the newest version. Nothing about you or the robot is sent.", on) {
                on = it; vm.setCheckUpdates(it)
            }
            check?.let {
                Spacer(Modifier.height(6.dp))
                Helper(it)
            }
            Spacer(Modifier.height(8.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                SmallButton("Check now", {
                    // found one: its sheet opens right here, unless the user has left Settings meanwhile
                    scope.launch {
                        vm.checkForUpdate(byHand = true)?.join()
                        if (vm.update.value != null && vm.updateCheck.value == null) vm.openUpdate()
                    }
                })
                Spacer(Modifier.weight(1f))
                if (release != null) SmallButton("What's new", vm::openUpdate)
            }
        }
    }
}
