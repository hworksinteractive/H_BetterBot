package com.hworks.hbetterbot.ui

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/** The palette: red, charcoal (not pure black) and white, the same as the web page. */
object H_Palette {
    val Background = Color(0xFF121212)
    val Surface = Color(0xFF1E1E1E)
    val SurfaceHigh = Color(0xFF2A2A2A)
    val Outline = Color(0xFF3A3A3A)
    val Accent = Color(0xFFE53935)
    val AccentDim = Color(0xFF5B1D20)
    /** Calm, all-is-well states (charging, docked, station tiles). */
    val Calm = Color(0xFFECECEC)
    /** Warnings only (offline, paused): the one extra color, so they stand out. */
    val Amber = Color(0xFFF2B24C)
    val Danger = Color(0xFFFF5252)
    val Text = Color(0xFFF5F5F5)
    val Muted = Color(0xFFA3A3A3)

    /** Room fills: greys the plank / tile texture is drawn over; the selected room turns red. */
    val Rooms = listOf(Color(0xFF707070), Color(0xFF5C5C5C), Color(0xFF828282), Color(0xFF4E4E4E), Color(0xFF909090))
    /** Places the robot keeps out of: light grey with stripes on the map, never red (red = what will be cleaned). */
    val NoGo = Color(0xFFE6E6E6)
    val NoMop = Color(0xFFB8B8B8)
    val Carpet = Color(0xFF9A8F86)
}

private val colors = darkColorScheme(
    primary = H_Palette.Accent,
    onPrimary = Color.White,
    primaryContainer = H_Palette.AccentDim,
    onPrimaryContainer = Color(0xFFFFDAD8),
    secondary = H_Palette.Calm,
    onSecondary = Color(0xFF121212),
    secondaryContainer = H_Palette.SurfaceHigh,
    onSecondaryContainer = H_Palette.Text,
    tertiary = H_Palette.Amber,
    background = H_Palette.Background,
    onBackground = H_Palette.Text,
    surface = H_Palette.Surface,
    onSurface = H_Palette.Text,
    surfaceVariant = H_Palette.SurfaceHigh,
    onSurfaceVariant = H_Palette.Muted,
    surfaceContainerLowest = H_Palette.Background,
    surfaceContainerLow = H_Palette.Surface,
    surfaceContainer = H_Palette.Surface,
    surfaceContainerHigh = H_Palette.SurfaceHigh,
    surfaceContainerHighest = Color(0xFF333333),
    outline = H_Palette.Outline,
    outlineVariant = Color(0xFF2A2A2A),
    error = H_Palette.Danger,
    onError = Color.White,
    errorContainer = Color(0xFF4A1416),
    onErrorContainer = Color(0xFFFFDAD9),
)

private val type = Typography(
    headlineSmall = TextStyle(fontSize = 24.sp, fontWeight = FontWeight.SemiBold, letterSpacing = 0.sp),
    titleLarge = TextStyle(fontSize = 20.sp, fontWeight = FontWeight.SemiBold),
    titleMedium = TextStyle(fontSize = 16.sp, fontWeight = FontWeight.SemiBold),
    titleSmall = TextStyle(fontSize = 14.sp, fontWeight = FontWeight.SemiBold),
    bodyLarge = TextStyle(fontSize = 16.sp),
    bodyMedium = TextStyle(fontSize = 14.sp),
    bodySmall = TextStyle(fontSize = 12.sp),
    labelLarge = TextStyle(fontSize = 14.sp, fontWeight = FontWeight.SemiBold),
    labelMedium = TextStyle(fontSize = 12.sp, fontWeight = FontWeight.Medium),
    labelSmall = TextStyle(fontSize = 11.sp, fontWeight = FontWeight.SemiBold, letterSpacing = 0.6.sp),
)

private val shapes = Shapes(
    small = RoundedCornerShape(10.dp),
    medium = RoundedCornerShape(16.dp),
    large = RoundedCornerShape(22.dp),
)

@Composable
fun HBetterBotTheme(content: @Composable () -> Unit) {
    MaterialTheme(colorScheme = colors, typography = type, shapes = shapes, content = content)
}
