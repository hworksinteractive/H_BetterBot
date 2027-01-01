package com.hworks.hbetterbot.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import com.hworks.hbetterbot.H_AppViewModel
import com.hworks.hbetterbot.net.H_RobotSetting
import kotlin.math.roundToInt

/**
 * The robot's own settings (dust, drying, carpet, volume...), the same card as on the robot's page. While the SwitchBot
 * cloud is on, the robot takes them only from the SwitchBot app: they show how it is set and are locked here.
 */
@Composable
internal fun RobotSettingsCard(vm: H_AppViewModel, online: Boolean) {
    val list by vm.robotSettings.collectAsState()
    LaunchedEffect(online) { if (online) vm.loadRobotSettings() }
    // nothing to show from a robot that has not answered yet; the card above says so already
    if (!online && list.isNullOrEmpty()) return
    Section("Robot settings", trailing = {
        // full 48 dp touch area, nudged right so the icon lines up with the card's other right edges
        IconButton(onClick = { vm.loadRobotSettings() }, enabled = online, modifier = Modifier.offset(x = 12.dp)) {
            Icon(H_Icons.Refresh, "Reload", tint = H_Palette.Muted, modifier = Modifier.size(18.dp))
        }
    }) {
        val items = list
        when {
            // grey shapes while it loads (no "Loading" text), the same few words + Try again as Home's cards when it fails
            items == null -> Column(verticalArrangement = Arrangement.spacedBy(16.dp), modifier = Modifier.padding(vertical = 8.dp)) {
                repeat(3) { Placeholder(null, 20.dp) }
            }
            items.isEmpty() -> Column {
                Text("Couldn't load the robot's settings.", style = MaterialTheme.typography.bodyMedium, color = H_Palette.Muted)
                SmallButton("Try again", { vm.loadRobotSettings() }, Modifier.padding(top = 8.dp))
            }
            else -> Column {
                // first, so it is read before any of them is tried
                Text(
                    if (items.any { it.locked }) {
                        "Locked while the SwitchBot cloud is on: change them in the SwitchBot app. To change them here, turn the cloud " +
                            "off on the robot's page at home: System > SwitchBot cloud."
                    } else {
                        "The SwitchBot cloud is off, so you change them here."
                    },
                    style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted, modifier = Modifier.padding(bottom = 8.dp),
                )
                items.forEachIndexed { i, setting ->
                    if (i > 0) HorizontalDivider(color = H_Palette.Outline)
                    val change = { v: Int -> if (v != setting.number) vm.changeRobotSetting(setting, v) }
                    when (setting.kind) {
                        "toggle" -> ToggleSetting(setting, online) { change(if (it) 1 else 0) }
                        "choice" -> ChoiceSetting(setting, online) { change(it) }
                        "number" -> NumberSetting(setting, online) { change(it) }
                    }
                }
            }
        }
    }
}

// The whole row is the switch. Locked it keeps its color, only calmer, and has a lock on its thumb: a grey switch reads
// as "off" or "broken".
@Composable
private fun ToggleSetting(setting: H_RobotSetting, online: Boolean, onChange: (Boolean) -> Unit) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = 52.dp)
            .toggleable(value = setting.on, enabled = online && !setting.locked, role = Role.Switch, onValueChange = onChange),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(sentenceCase(setting.name), style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f).padding(end = 12.dp))
        Switch(
            checked = setting.on, onCheckedChange = null, enabled = online && !setting.locked,
            thumbContent = if (setting.locked) {
                { Icon(H_Icons.Lock, null, modifier = Modifier.size(14.dp)) }
            } else null,
            colors = switchColors(),
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ChoiceSetting(setting: H_RobotSetting, online: Boolean, onChange: (Int) -> Unit) {
    val name = sentenceCase(setting.name)
    FlowRow(
        Modifier.fillMaxWidth().heightIn(min = 52.dp).padding(vertical = 8.dp),
        horizontalArrangement = Arrangement.SpaceBetween, verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Text(name, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.align(Alignment.CenterVertically).padding(end = 12.dp))
        FlowRow(
            Modifier.align(Alignment.CenterVertically),
            horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            setting.options.orEmpty().forEach { option ->
                ChoiceBox(option.label, option.value == setting.number, { onChange(option.value) }, "$name: ${option.label}", online, setting.locked)
            }
        }
    }
}

@Composable
private fun NumberSetting(setting: H_RobotSetting, online: Boolean, onChange: (Int) -> Unit) {
    val name = sentenceCase(setting.name)
    // where the thumb is while it is dragged; the robot gets it when it is let go
    var dragged by remember(setting.number) { mutableStateOf(setting.number.toFloat()) }
    Column(Modifier.padding(top = 14.dp)) {
        Row {
            Text(name, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f))
            Text("${dragged.roundToInt()}", style = MaterialTheme.typography.labelMedium)
        }
        ValueSlider(
            name, dragged, 0f..setting.max.coerceAtLeast(1).toFloat(), { dragged = it }, { onChange(dragged.roundToInt()) },
            enabled = online, locked = setting.locked,
        )
    }
}

/** "Auto-Empty Dust" -> "Auto-empty dust": the robot's own names in the app's sentence case; all-caps words like AI stay. */
internal fun sentenceCase(name: String): String = name.split(" ").mapIndexed { i, w ->
    when {
        w.length > 1 && w.none { it.isLowerCase() } -> w
        i == 0 -> w.take(1) + w.drop(1).lowercase()
        else -> w.lowercase()
    }
}.joinToString(" ")
