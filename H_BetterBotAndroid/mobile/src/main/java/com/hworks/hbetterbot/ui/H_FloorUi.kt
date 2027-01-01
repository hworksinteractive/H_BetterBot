package com.hworks.hbetterbot.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.unit.dp

/** The robot's floor materials (groundMaterial) and how the app shows them. */
internal val FloorChoices = listOf(
    "wood_floor_h" to "Planks, left to right",
    "wood_floor_v" to "Planks, top to bottom",
    "ceramic" to "Tile",
    "tatami" to "Tatami",
)

/** Pick a room's floor; the robot then lays its cleaning lines along the planks (area cleans in the room too). */
@Composable
internal fun FloorDialog(roomName: String, current: String, onDismiss: () -> Unit, onPick: (String) -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        confirmButton = {},
        dismissButton = { SmallButton("Cancel", onDismiss) },
        title = { Text("Floor of $roomName", style = MaterialTheme.typography.titleLarge) },
        containerColor = H_Palette.Surface,
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    "Planks show which way they run on this map; the robot uses this when it plans its lines.",
                    style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted,
                )
                FloorChoices.forEach { (value, label) ->
                    val on = value == current
                    Surface(
                        shape = RoundedCornerShape(14.dp),
                        color = if (on) H_Palette.AccentDim else H_Palette.Background,
                        modifier = Modifier.fillMaxWidth()
                            .border(1.dp, if (on) H_Palette.Accent else H_Palette.Outline, RoundedCornerShape(14.dp))
                            .clickable(enabled = !on) { onPick(value) },
                    ) {
                        Row(Modifier.padding(10.dp), verticalAlignment = Alignment.CenterVertically) {
                            Canvas(Modifier.size(36.dp)) { clipRect { floorSwatch(value) } }
                            Spacer(Modifier.width(12.dp))
                            Text(label, style = MaterialTheme.typography.bodyMedium, color = H_Palette.Text, modifier = Modifier.weight(1f))
                            // the state in white words, its color in the dot
                            if (on) {
                                StatusDot(H_Palette.Accent)
                                Spacer(Modifier.width(6.dp))
                                Text("Now", style = MaterialTheme.typography.labelSmall, color = H_Palette.Text)
                            }
                        }
                    }
                }
            }
        },
    )
}

/** A small picture of the floor, the same pattern the map draws. */
private fun DrawScope.floorSwatch(value: String) {
    val c = Color.White.copy(alpha = 0.75f)
    val w = 1.5.dp.toPx()
    val s = size.width
    fun line(ax: Float, ay: Float, bx: Float, by: Float) = drawLine(c, Offset(ax, ay), Offset(bx, by), strokeWidth = w)
    drawRect(H_Palette.SurfaceHigh)
    when (value) {
        "wood_floor_h", "wood_floor_v" -> {
            val across = value == "wood_floor_h"
            for (row in 0..3) {
                val a = row * s / 4
                if (across) line(0f, a, s, a) else line(a, 0f, a, s)
                val j = if (row % 2 == 0) s / 3 else s * 2 / 3
                if (across) line(j, a, j, a + s / 4) else line(a, j, a + s / 4, j)
            }
        }
        "ceramic" -> {
            for (k in -2..2) {
                val o = k * s / 2
                line(o, 0f, o + s, s)
                line(o, s, o + s, 0f)
            }
        }
        "tatami" -> {
            line(s / 2, 0f, s / 2, s)
            line(0f, s / 2, s / 2, s / 2)
            drawRect(c, style = androidx.compose.ui.graphics.drawscope.Stroke(w))
        }
    }
}
