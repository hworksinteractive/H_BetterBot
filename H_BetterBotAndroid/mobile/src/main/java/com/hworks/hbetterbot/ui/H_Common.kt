package com.hworks.hbetterbot.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchColors
import androidx.compose.material3.SwitchDefaults
import androidx.compose.ui.semantics.Role
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.TextButton
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.style.TextAlign
import com.hworks.hbetterbot.BuildConfig
import com.hworks.hbetterbot.R
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.runtime.getValue
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.TextFieldColors
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.hworks.hbetterbot.net.H_RobotState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Slider
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextIndent
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.em

/**
 * What the robot is doing, in plain words, with the color the app uses for it everywhere. [short] = the
 * top bar's pill; [pulse] = the dot breathes slowly; [problem] = a warning triangle instead of a dot.
 */
data class H_StateLook(val label: String, val color: Color, val short: String = label, val pulse: Boolean = false, val problem: Boolean = false)

/**
 * [offline] = the robot can't be reached right now, which wins over the last state the app saw. [driving] = a drive
 * session is on: the robot itself then reports idle, so the app says what is really going on (a problem still wins).
 */
fun H_RobotState?.look(offline: Boolean = false, driving: Boolean = false): H_StateLook = when {
    offline -> H_StateLook("Offline", H_Palette.Amber)
    this == null -> H_StateLook("Connecting…", H_Palette.Muted)
    driving && state != "error" -> H_StateLook("Driving", H_Palette.Accent, pulse = true)
    state == "error" -> H_StateLook("Needs attention", H_Palette.Danger, problem = true)
    state == "cleaning" -> H_StateLook("Cleaning", H_Palette.Accent, pulse = true)
    state == "returning" -> H_StateLook("Returning to dock", H_Palette.Calm, short = "Returning")
    needsAHand -> H_StateLook(if (state == "paused") "Paused" else "Idle", H_Palette.Danger, problem = true)
    state == "paused" -> H_StateLook("Paused", H_Palette.Amber)
    state == "docked" -> if (charging) H_StateLook("Charging", H_Palette.Calm) else H_StateLook("Docked", H_Palette.Calm)
    else -> H_StateLook("Idle", H_Palette.Muted)
}

/** The mark in front of a state's words: its dot ([size] dp), or the warning triangle for a problem. */
@Composable
fun StateMark(look: H_StateLook, size: Int = 8) {
    if (look.problem) {
        Icon(H_Icons.Alert, null, tint = look.color, modifier = Modifier.size((size + 6).dp))
    } else if (look.pulse) {
        val alpha by rememberInfiniteTransition(label = "state").animateFloat(1f, 0.35f, infiniteRepeatable(tween(1400), RepeatMode.Reverse), label = "pulse")
        StatusDot(look.color.copy(alpha = alpha), size = size)
    } else {
        StatusDot(look.color, size = size)
    }
}

@Composable
fun BatteryBadge(state: H_RobotState?, modifier: Modifier = Modifier, offline: Boolean = false) {
    val level = state?.battery ?: -1
    val icon = when {
        level < 0 -> H_Icons.BatteryUnknown
        state?.charging == true -> H_Icons.BatteryCharging
        level >= 95 -> H_Icons.Battery3
        level >= 65 -> H_Icons.Battery3
        level >= 35 -> H_Icons.Battery2
        level >= 12 -> H_Icons.Battery1
        else -> H_Icons.Battery0
    }
    // a warning is an amber icon beside white words; a level the robot can't confirm right now (offline) is grey
    val words = if (level < 0 || offline) H_Palette.Muted else H_Palette.Text
    val tint = when {
        level < 0 || offline -> H_Palette.Muted
        level < 15 && state?.charging != true -> H_Palette.Amber
        state?.charging == true -> H_Palette.Calm
        else -> H_Palette.Text
    }
    Row(modifier, verticalAlignment = Alignment.CenterVertically) {
        Icon(icon, null, tint = tint, modifier = Modifier.size(18.dp))
        Spacer(Modifier.width(2.dp))
        Text(if (level < 0) "--" else "$level%", style = MaterialTheme.typography.labelMedium, color = words)
    }
}

@Composable
fun StatusDot(color: Color, modifier: Modifier = Modifier, size: Int = 8) {
    Box(modifier.size(size.dp).clip(CircleShape).background(color))
}

@Composable
fun Section(title: String, modifier: Modifier = Modifier, trailing: @Composable (() -> Unit)? = null, content: @Composable () -> Unit) {
    Surface(modifier.fillMaxWidth(), shape = MaterialTheme.shapes.large, color = H_Palette.Surface) {
        Column(Modifier.padding(start = 16.dp, end = 16.dp, bottom = 16.dp)) {
            // 48 dp tall: a trailing icon button gets its whole touch area, and the title stays where 16 dp of padding
            // put it before
            Row(Modifier.heightIn(min = 48.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(
                    title.uppercase(),
                    style = MaterialTheme.typography.labelSmall,
                    color = H_Palette.Muted,
                    modifier = Modifier.weight(1f),
                )
                trailing?.invoke()
            }
            content()
        }
    }
}

/** A tonal action with an icon above its label - the grid buttons on Home. */
@Composable
fun ActionTile(
    label: String,
    icon: ImageVector,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    busy: Boolean = false,
    accent: Color = H_Palette.Accent,
) {
    FilledTonalButton(
        onClick = onClick,
        enabled = enabled && !busy,
        modifier = modifier.height(76.dp),
        shape = RoundedCornerShape(18.dp),
        contentPadding = PaddingValues(horizontal = 6.dp, vertical = 8.dp),
        colors = androidx.compose.material3.ButtonDefaults.filledTonalButtonColors(
            containerColor = H_Palette.SurfaceHigh,
            contentColor = accent,
            disabledContainerColor = H_Palette.SurfaceHigh.copy(alpha = 0.5f),
            disabledContentColor = H_Palette.Muted.copy(alpha = 0.5f),
        ),
    ) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
            if (busy) CircularProgressIndicator(Modifier.size(22.dp), strokeWidth = 2.dp, color = accent)
            else Icon(icon, null, modifier = Modifier.size(24.dp))
            Spacer(Modifier.height(4.dp))
            Text(label, style = MaterialTheme.typography.labelMedium, color = if (enabled && !busy) H_Palette.Text else H_Palette.Muted.copy(alpha = 0.6f), maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}

fun formatDuration(ms: Long): String {
    val total = (ms / 1000).coerceAtLeast(0)
    val h = total / 3600
    val m = (total % 3600) / 60
    val s = total % 60
    return if (h > 0) "%d:%02d:%02d".format(h, m, s) else "%d:%02d".format(m, s)
}

/** The brand mark (the launcher's rounded square): Welcome, Sign in and the loading screen only. */
@Composable
fun BrandMark(size: Int, modifier: Modifier = Modifier) {
    Image(painterResource(R.drawable.ic_brand), null, modifier.size(size.dp))
}

/**
 * The one red button of a screen. Its label is 16 sp semibold: white on the brand red needs the size to read well.
 * [light] = the white one with dark words, for what pauses or stops something (red starts something).
 */
@Composable
fun MainButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    busy: Boolean = false,
    busyText: String? = null,
    icon: ImageVector? = null,
    light: Boolean = false,
) {
    val fill = if (light) H_Palette.Text else H_Palette.Accent
    val words = if (light) H_Palette.Background else Color.White
    Button(
        onClick = onClick,
        enabled = enabled && !busy,
        modifier = modifier.fillMaxWidth().heightIn(min = 52.dp),
        shape = RoundedCornerShape(18.dp),
        colors = ButtonDefaults.buttonColors(
            containerColor = fill,
            contentColor = words,
            disabledContainerColor = if (busy) fill else H_Palette.SurfaceHigh,
            disabledContentColor = if (busy) words else H_Palette.Muted,
        ),
    ) {
        if (busy) {
            CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp, color = words, trackColor = words.copy(alpha = 0.25f))
            if (busyText != null) {
                Spacer(Modifier.width(10.dp))
                Text(busyText, style = MaterialTheme.typography.titleMedium, textAlign = TextAlign.Center)
            }
        } else {
            if (icon != null) {
                Icon(icon, null, Modifier.size(20.dp))
                Spacer(Modifier.width(8.dp))
            }
            Text(text, style = MaterialTheme.typography.titleMedium, textAlign = TextAlign.Center)
        }
    }
}

/** A second choice beside the red button: outlined, white words. */
@Composable
fun QuietButton(text: String, onClick: () -> Unit, modifier: Modifier = Modifier, icon: ImageVector? = null, enabled: Boolean = true) {
    OutlinedButton(
        onClick = onClick,
        enabled = enabled,
        modifier = modifier.fillMaxWidth().heightIn(min = 52.dp),
        shape = RoundedCornerShape(18.dp),
        colors = ButtonDefaults.outlinedButtonColors(contentColor = H_Palette.Text),
        border = androidx.compose.foundation.BorderStroke(1.dp, H_Palette.Outline),
    ) {
        if (icon != null) {
            Icon(icon, null, Modifier.size(20.dp))
            Spacer(Modifier.width(8.dp))
        }
        Text(text, style = MaterialTheme.typography.titleMedium, textAlign = TextAlign.Center)
    }
}

/**
 * A small button inside a card, a notice or a dialog, 40 dp high and 48 dp to the finger. Framed; [fill] makes it the
 * main one of its place (red), or the white one that stops something. [inner]: its side padding, less in a tight row.
 */
@Composable
fun SmallButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    fill: Color? = null,
    icon: ImageVector? = null,
    inner: Dp = 14.dp,
) {
    Button(
        onClick = onClick, enabled = enabled,
        modifier = modifier.height(40.dp),
        shape = RoundedCornerShape(12.dp),
        contentPadding = PaddingValues(horizontal = inner),
        border = if (fill == null) BorderStroke(1.dp, H_Palette.Outline) else null,
        colors = ButtonDefaults.buttonColors(
            containerColor = fill ?: Color.Transparent,
            contentColor = if (fill == H_Palette.Text) H_Palette.Background else H_Palette.Text,
            disabledContainerColor = if (fill == null) Color.Transparent else H_Palette.SurfaceHigh,
            disabledContentColor = H_Palette.Muted.copy(alpha = 0.6f),
        ),
    ) {
        if (icon != null) {
            Icon(icon, null, Modifier.size(18.dp))
            Spacer(Modifier.width(6.dp))
        }
        Text(text, style = MaterialTheme.typography.labelLarge, maxLines = 1)
    }
}

/** Underlined words that open a guide or a page, 48 dp high to the finger. [alignStart]: they start on the edge of the text above. */
@Composable
fun LinkButton(text: String, onClick: () -> Unit, modifier: Modifier = Modifier, alignStart: Boolean = false) {
    TextButton(
        onClick = onClick,
        modifier = modifier.then(if (alignStart) Modifier.offset(x = (-12).dp) else Modifier).heightIn(min = 48.dp),
        colors = ButtonDefaults.textButtonColors(contentColor = H_Palette.Text),
    ) {
        Text(text, style = MaterialTheme.typography.labelLarge.copy(textDecoration = TextDecoration.Underline))
    }
}

/**
 * What the user should know, a warning or a problem: always the same grey box, as on the robot's page. Only the icon has
 * the [color]; a sentence in amber or red is too faint on the dark cards. With [detail], [text] is its headline.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun NoticeRow(
    text: String,
    icon: ImageVector,
    color: Color,
    modifier: Modifier = Modifier,
    detail: String? = null,
    actions: (@Composable () -> Unit)? = null,
) {
    Row(
        modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(H_Palette.SurfaceHigh)
            .padding(start = 12.dp, end = 12.dp, top = 12.dp, bottom = if (actions == null) 12.dp else 8.dp),
        verticalAlignment = Alignment.Top,
    ) {
        Icon(icon, null, tint = color, modifier = Modifier.size(20.dp))
        Spacer(Modifier.width(12.dp))
        Column {
            Text(text, style = if (detail == null) MaterialTheme.typography.bodyMedium else MaterialTheme.typography.labelLarge, color = H_Palette.Text)
            if (detail != null) Text(detail, style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted, modifier = Modifier.padding(top = 2.dp))
            if (actions != null) FlowRow(Modifier.padding(top = 4.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) { actions() }
        }
    }
}

/** A question over the screen: what happens, then a framed way out and the red answer. [busy]: it can't be left meanwhile. */
@Composable
fun AskDialog(
    title: String,
    confirm: String,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
    enabled: Boolean = true,
    busy: Boolean = false,
    cancel: String = "Cancel",
    content: @Composable () -> Unit,
) {
    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        title = { Text(title, style = MaterialTheme.typography.titleLarge) },
        text = content,
        confirmButton = { SmallButton(confirm, onConfirm, enabled = enabled && !busy, fill = H_Palette.Accent) },
        dismissButton = { SmallButton(cancel, onDismiss, enabled = !busy) },
        containerColor = H_Palette.Surface,
    )
}

/** One of a few choices beside each other. [locked]: it shows which one is set, but takes no taps. */
@Composable
fun ChoiceBox(label: String, on: Boolean, onClick: () -> Unit, spoken: String = label, enabled: Boolean = true, locked: Boolean = false) {
    val shape = RoundedCornerShape(10.dp)
    Box(
        Modifier
            .clip(shape)
            .background(if (on) H_Palette.AccentDim else Color.Transparent)
            .border(1.dp, if (on && locked) H_Palette.AccentDim else if (on) H_Palette.Accent else H_Palette.Outline, shape)
            .clickable(enabled = enabled && !locked, role = Role.RadioButton, onClick = onClick)
            .semantics { selected = on; contentDescription = spoken }
            .defaultMinSize(minWidth = 48.dp, minHeight = 36.dp)
            .padding(horizontal = 12.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(label, style = MaterialTheme.typography.labelMedium, color = if (on) H_Palette.Text else H_Palette.Muted.copy(alpha = if (locked) 0.7f else 1f))
    }
}

/** The robot page's slider: a thin line and a round white knob. [locked]: a lock on the knob, the calmer colors of a locked switch. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ValueSlider(
    name: String,
    value: Float,
    range: ClosedFloatingPointRange<Float>,
    onChange: (Float) -> Unit,
    onDone: (() -> Unit)? = null,
    steps: Int = 0,
    enabled: Boolean = true,
    locked: Boolean = false,
) {
    Slider(
        value = value, onValueChange = onChange, onValueChangeFinished = onDone, valueRange = range, steps = steps,
        enabled = enabled && !locked,
        modifier = Modifier.semantics { contentDescription = name },
        thumb = {
            Box(Modifier.size(20.dp).background(if (locked) LockedThumb else Color.White, CircleShape), contentAlignment = Alignment.Center) {
                if (locked) Icon(H_Icons.Lock, null, tint = H_Palette.Surface, modifier = Modifier.size(14.dp))
            }
        },
        track = { slider ->
            val filled = (slider.value - range.start) / (range.endInclusive - range.start)
            Box(Modifier.fillMaxWidth().height(4.dp).clip(CircleShape).background(H_Palette.Outline)) {
                Box(Modifier.fillMaxWidth(filled.coerceIn(0f, 1f)).fillMaxHeight().background(if (locked) LockedAccent else H_Palette.Accent))
            }
        },
    )
}

/** Things to do or to check, numbered; a long one goes on under its own words, not under its number. */
@Composable
fun Steps(vararg steps: String, color: Color = H_Palette.Muted) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        steps.forEachIndexed { i, step ->
            Text(
                "${i + 1}. $step", color = color,
                style = MaterialTheme.typography.bodyMedium.copy(textIndent = TextIndent(restLine = 1.15.em)),
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}

/**
 * The frame of every first-run screen: one centered column at most 440 dp wide, 24 dp side margins, scrolling when the
 * keyboard is up. [onBack] adds the back arrow and the title row; Android's back does the same.
 */
@Composable
fun FirstRunPage(
    title: String? = null,
    onBack: (() -> Unit)? = null,
    center: Boolean = false,
    content: @Composable ColumnScope.() -> Unit,
) {
    if (onBack != null) BackHandler(onBack = onBack)
    Column(Modifier.fillMaxSize().systemBarsPadding().imePadding()) {
        if (onBack != null || title != null) {
            Row(Modifier.fillMaxWidth().height(56.dp).padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                if (onBack != null) {
                    IconButton(onClick = onBack) { Icon(H_Icons.Back, "Back") }
                } else {
                    Spacer(Modifier.width(16.dp))
                }
                if (title != null) Text(title, style = MaterialTheme.typography.titleLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        Column(
            Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 24.dp, vertical = 16.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = if (center) Arrangement.Center else Arrangement.Top,
        ) {
            Column(Modifier.widthIn(max = 440.dp).fillMaxWidth(), content = content)
        }
    }
}

/**
 * The colors of every text field: the brand red only as the line (outline and cursor), never as small words, so the
 * label stays white / grey; a problem keeps the Danger outline and says itself in [FieldNote].
 */
@Composable
fun fieldColors(): TextFieldColors = OutlinedTextFieldDefaults.colors(
    focusedLabelColor = H_Palette.Text,
    unfocusedLabelColor = H_Palette.Muted,
    errorLabelColor = H_Palette.Text,
    errorSupportingTextColor = H_Palette.Text,
    errorLeadingIconColor = H_Palette.Muted,
    errorTrailingIconColor = H_Palette.Muted,
    errorCursorColor = H_Palette.Text,
)

/** The line under a text field: grey help, or a problem as white words after a Danger triangle (design: color in the icon). */
@Composable
fun FieldNote(text: String, problem: Boolean) {
    if (problem) {
        Row(verticalAlignment = Alignment.Top) {
            Icon(H_Icons.Alert, null, tint = H_Palette.Danger, modifier = Modifier.padding(top = 1.dp).size(14.dp))
            Spacer(Modifier.width(6.dp))
            Text(text, color = H_Palette.Text)
        }
    } else {
        Text(text)
    }
}

/** A page of the project's repository, or null while no repository is set for this build (the links are hidden then). */
fun repoUrl(path: String = ""): String? =
    BuildConfig.UPDATE_REPO.takeIf { it.isNotBlank() }?.let { "https://github.com/$it" + (if (path.isEmpty()) "" else "/$path") }

/** A guide in the repository's Documentation folder. */
fun guideUrl(page: String): String? = repoUrl("blob/main/Documentation/$page")

/**
 * A setting that is on or off: a title, one grey line under it, the switch on the right. The whole row is the switch,
 * so a tap on the words works too and a screen reader reads one control.
 */
@Composable
fun SwitchRow(title: String, detail: String, checked: Boolean, modifier: Modifier = Modifier, onChange: (Boolean) -> Unit) {
    Row(
        modifier.fillMaxWidth().heightIn(min = 56.dp).toggleable(value = checked, role = Role.Switch, onValueChange = onChange),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f).padding(end = 12.dp)) {
            Text(title, style = MaterialTheme.typography.bodyLarge)
            Text(detail, style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
        }
        Switch(checked = checked, onCheckedChange = null, colors = switchColors())
    }
}

/** Light thumb on a grey track when off (Material's own dark one can hardly be seen here); a locked switch keeps its color, only calmer. */
@Composable
internal fun switchColors(): SwitchColors = SwitchDefaults.colors(
    uncheckedThumbColor = H_Palette.Text,
    uncheckedTrackColor = H_Palette.Outline,
    uncheckedBorderColor = H_Palette.Outline,
    disabledCheckedTrackColor = LockedAccent,
    disabledCheckedThumbColor = LockedThumb,
    disabledCheckedIconColor = H_Palette.Surface,
    disabledUncheckedTrackColor = H_Palette.Outline,
    disabledUncheckedBorderColor = H_Palette.Outline,
    disabledUncheckedThumbColor = LockedThumb,
    disabledUncheckedIconColor = H_Palette.Surface,
)

/** The thumb and the red of a control that is locked. */
internal val LockedThumb = H_Palette.Text.copy(alpha = 0.75f).compositeOver(H_Palette.Surface)
internal val LockedAccent = H_Palette.Accent.copy(alpha = 0.55f).compositeOver(H_Palette.Surface)

/** The corners of every text field, as round as the buttons beside it. */
val FieldShape = RoundedCornerShape(14.dp)

/** Centered helper text under a title. */
@Composable
fun Helper(text: String, modifier: Modifier = Modifier, align: TextAlign = TextAlign.Start) {
    Text(text, style = MaterialTheme.typography.bodyMedium, color = H_Palette.Muted, textAlign = align, modifier = modifier.fillMaxWidth())
}

