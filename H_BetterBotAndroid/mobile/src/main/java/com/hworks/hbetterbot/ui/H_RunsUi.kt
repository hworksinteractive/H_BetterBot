package com.hworks.hbetterbot.ui

import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.hworks.hbetterbot.net.H_CleanMode
import com.hworks.hbetterbot.net.H_RunDto
import com.hworks.hbetterbot.net.H_TrackDto
import com.hworks.hbetterbot.net.H_WaterInfo
import kotlinx.coroutines.launch
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

/**
 * The phone's own clock and date order. H_AppRoot sets them from Android's settings on every resume; here they
 * stay plain values, so the words below run in unit tests too. The names stay English like the rest of the app.
 */
internal object H_TimeStyle {
    @Volatile var is24h = true
    /** true = "Mon 28 Dec", false = "Mon, Dec 28" (the phone's date order). */
    @Volatile var dayFirst = true
}

private fun local(ms: Long) = Instant.ofEpochMilli(ms).atZone(ZoneId.systemDefault())

internal fun clock(ms: Long): String =
    DateTimeFormatter.ofPattern(if (H_TimeStyle.is24h) "HH:mm" else "h:mm a", Locale.ENGLISH).format(local(ms))

internal fun dayDate(ms: Long): String =
    DateTimeFormatter.ofPattern(if (H_TimeStyle.dayFirst) "EEE d MMM" else "EEE, MMM d", Locale.ENGLISH).format(local(ms))

/** A day's name for a header: "Today", "Yesterday", else "Mon 28 Dec" ([now] says which day is today). */
internal fun dayText(ms: Long, now: Long): String {
    val day = local(ms).toLocalDate()
    val today = local(now).toLocalDate()
    return when (day) {
        today -> "Today"
        today.minusDays(1) -> "Yesterday"
        else -> dayDate(ms)
    }
}

internal fun duration(seconds: Int): String = when {
    seconds < 60 -> "$seconds\u00A0s"
    seconds < 3600 -> "${seconds / 60}\u00A0min"
    else -> "${seconds / 3600}\u00A0h ${seconds % 3600 / 60}\u00A0min"
}

/** "about 41 m²", "about 6.3 m²": one way everywhere (Home's line, the run chip, the history). */
internal fun areaText(m2: Double): String = "about " + (if (m2 >= 10) "%.0f" else "%.1f").format(Locale.US, m2) + "\u00A0m²"

/** "34 min · about 41 m²" under a run in the history and on the run chip. */
private fun runFacts(run: H_RunDto): String = duration(run.seconds) + if (run.areaM2 > 0) " · ${areaText(run.areaM2)}" else ""

/** The words of the cleaning mode's choices: the same on Home's card, in its help, in the summary line and in the history. */
internal val ModeTypes = listOf("sweep" to "Vacuum", "mop" to "Mop", "sweep_mop" to "Vac and mop", "first_sweep_then_mop" to "Vac then mop")
internal val SuctionLevels = listOf(1 to "Quiet", 2 to "Standard", 3 to "Strong", 4 to "Max")
internal fun passesLabel(passes: Int): String = when (passes) { 1 -> "Once"; 2 -> "Twice"; else -> "$passes passes" }

/** The choices' icons, level = count: drops of water, streams of suction, loops for the passes. */
internal fun modeTypeIcon(type: String): ImageVector = when (type) {
    "mop" -> H_Icons.ModeMop
    "sweep_mop" -> H_Icons.ModeVacAndMop
    "first_sweep_then_mop" -> H_Icons.ModeVacThenMop
    else -> H_Icons.ModeVacuum
}

internal fun suctionIcon(level: Int): ImageVector = when (level) {
    1 -> H_Icons.Suction1
    2 -> H_Icons.Suction2
    3 -> H_Icons.Suction3
    else -> H_Icons.Suction4
}

/** [custom] = the robot's Custom level once the extra levels are in, else null. */
internal fun waterIcon(level: Int, custom: Int?): ImageVector = when {
    level == custom -> H_Icons.WaterCustom
    level <= 1 -> H_Icons.Water1
    level == 2 -> H_Icons.Water2
    level == 3 -> H_Icons.Water3
    level == 4 -> H_Icons.Water4
    else -> H_Icons.Water5
}

internal fun passesIcon(passes: Int): ImageVector = when (passes) {
    1 -> H_Icons.Passes1
    2 -> H_Icons.Passes2
    3 -> H_Icons.Passes3
    4 -> H_Icons.Passes4
    else -> H_Icons.Passes5
}

/**
 * A cleaning mode in words: "Vac and mop · Medium" in the history; [full] = Home's line under the main button,
 * "Vac and mop · Standard · Medium water · Once". [water] names the robot's own levels when known.
 */
internal fun modeText(m: H_CleanMode?, water: H_WaterInfo? = null, full: Boolean = false): String {
    if (m == null) return ""
    val parts = mutableListOf(ModeTypes.firstOrNull { it.first == m.type }?.second ?: m.type)
    if (full) parts += SuctionLevels.firstOrNull { it.first == m.fanLevel }?.second ?: "Suction ${m.fanLevel}"
    if (m.usesWater) {
        val level = waterChoices(water).firstOrNull { it.first == m.waterLevel }?.second
            ?: listOf("", "Low", "Medium", "High", "Very high", "Custom").getOrElse(m.waterLevel) { "Level ${m.waterLevel}" }
        parts += if (full) "$level water" else level
    }
    if (full) parts += passesLabel(m.passes)
    return parts.joinToString("\u00A0· ")
}

/** Home's line for a docked robot: "Last clean today 09:12 · 34 min · about 41 m²" ([now] tells today from yesterday). */
internal fun lastCleanText(run: H_RunDto, now: Long): String {
    val whenText = when (val day = dayText(run.started, now)) { "Today" -> "today"; "Yesterday" -> "yesterday"; else -> day }
    val parts = mutableListOf("Last clean $whenText ${clock(run.started)}")
    if (run.seconds >= 60) parts += duration(run.seconds)
    if (run.areaM2 > 0) parts += areaText(run.areaM2)
    // a part never breaks inside (no "m²" alone on a line at large text): only between the parts
    return parts.joinToString("\u00A0· ") { it.replace(' ', '\u00A0') }
}

/** What the path on the map is: a run picked from the history, the run going on now, or the last one (null = no chip). */
internal fun runChipText(shown: H_RunDto?, live: H_TrackDto, atDock: Boolean): String? = when {
    shown != null -> "Run ${clock(shown.started)} · ${runFacts(shown)}"
    live.running && live.size > 0 && atDock -> "At the dock mid-run · ${duration(live.seconds)}"
    // no cleaning stroke yet = RC, a Dock trip, or a job still driving out to its work
    live.running && live.size > 0 && live.actions.orEmpty().none { it in CleaningActions } -> "On the way · ${duration(live.seconds)}"
    live.running && live.size > 0 -> "Cleaning now · ${duration(live.seconds)}"
    live.size > 0 && live.started > 0 -> "Last run ${clock(live.started)} · ${duration(live.seconds)}"
    else -> null
}

@Composable
internal fun RunChip(shown: H_RunDto?, live: H_TrackDto, atDock: Boolean, onClose: () -> Unit) {
    val text = runChipText(shown, live, atDock) ?: return
    Surface(shape = RoundedCornerShape(50), color = H_Palette.Surface.copy(alpha = 0.92f)) {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(start = 12.dp, end = if (shown != null) 0.dp else 12.dp)) {
            if (live.running && shown == null) { StatusDot(H_Palette.Accent); Spacer(Modifier.width(6.dp)) }
            Text(text, style = MaterialTheme.typography.labelMedium, color = H_Palette.Text, maxLines = 1, overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(vertical = 8.dp))
            // a 48 dp close: the chip is as tall as the mode switch above it while a past run is shown
            if (shown != null) IconButton(onClick = onClose) { Icon(H_Icons.Close, "Back to the live map", tint = H_Palette.Muted, modifier = Modifier.size(18.dp)) }
        }
    }
}

/**
 * The robot's saved runs as a bottom sheet, newest first under day headers ("Today", "Yesterday", "Mon 28 Dec").
 * Tapping a run closes the sheet, then [onPick] shows its path. [failed] = the list could not be read and none is shown.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun RunsSheet(runs: List<H_RunDto>?, failed: Boolean, onRetry: () -> Unit, onPick: (H_RunDto) -> Unit, onDismiss: () -> Unit) {
    val sheet = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val scope = rememberCoroutineScope()
    val now = System.currentTimeMillis()
    ModalBottomSheet(onDismissRequest = onDismiss, sheetState = sheet, containerColor = H_Palette.Surface, sheetMaxWidth = 640.dp) {
        Column(Modifier.fillMaxWidth().navigationBarsPadding().padding(start = 20.dp, end = 20.dp, bottom = 20.dp)) {
            Text("Cleaning history", style = MaterialTheme.typography.titleLarge, color = H_Palette.Text)
            Spacer(Modifier.height(8.dp))
            when {
                runs == null && failed -> {
                    Text("Couldn't load the history.", style = MaterialTheme.typography.bodyMedium, color = H_Palette.Muted, modifier = Modifier.padding(top = 8.dp))
                    SmallButton("Try again", onRetry, Modifier.padding(top = 8.dp))
                }
                runs == null -> RunsLoading()
                runs.isEmpty() -> Text(
                    "No runs saved yet. The robot keeps the last 100, each with the path it drove.",
                    style = MaterialTheme.typography.bodyMedium, color = H_Palette.Muted, modifier = Modifier.padding(vertical = 12.dp),
                )
                else -> LazyColumn(Modifier.heightIn(max = 520.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    var lastDay = ""
                    runs.forEach { run ->
                        val day = dayText(run.started, now)
                        if (day != lastDay) {
                            lastDay = day
                            item(key = "day-${run.id}") {
                                Text(day, style = MaterialTheme.typography.labelLarge, color = H_Palette.Muted, modifier = Modifier.padding(top = 10.dp, bottom = 2.dp))
                            }
                        }
                        item(key = run.id) {
                            RunRow(run) { scope.launch { sheet.hide() }.invokeOnCompletion { onPick(run) } }
                        }
                    }
                }
            }
        }
    }
}

/** Three grey rows pulsing where the runs will be: the same shape as a run, no spinner. */
@Composable
private fun RunsLoading() {
    val pulse = rememberInfiniteTransition(label = "runs loading")
    val a by pulse.animateFloat(0.35f, 0.8f, infiniteRepeatable(tween(800), RepeatMode.Reverse), label = "alpha")
    Column(Modifier.padding(vertical = 8.dp).semantics { contentDescription = "Loading the history" }, verticalArrangement = Arrangement.spacedBy(6.dp)) {
        repeat(3) {
            Box(Modifier.fillMaxWidth().height(58.dp).alpha(a).background(H_Palette.Background, RoundedCornerShape(14.dp)))
        }
    }
}

@Composable
private fun RunRow(run: H_RunDto, onClick: () -> Unit) {
    Surface(shape = RoundedCornerShape(14.dp), color = H_Palette.Background, modifier = Modifier.fillMaxWidth().clickable(onClick = onClick)) {
        Column(Modifier.padding(horizontal = 14.dp, vertical = 10.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(modeText(run.mode).ifBlank { "Cleaning run" }, style = MaterialTheme.typography.titleSmall, color = H_Palette.Text, modifier = Modifier.weight(1f))
                Text(clock(run.started), style = MaterialTheme.typography.labelMedium, color = H_Palette.Muted)
            }
            Text(runFacts(run), style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
        }
    }
}
