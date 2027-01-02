package com.hworks.hbetterbot.ui

import android.Manifest
import android.content.pm.PackageManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.hworks.hbetterbot.H_AppViewModel
import com.hworks.hbetterbot.media.H_Captures
import com.hworks.hbetterbot.net.H_CameraStats
import com.hworks.hbetterbot.net.H_CameraStatus
import com.hworks.hbetterbot.net.H_Direction
import com.hworks.hbetterbot.net.H_DriveState
import com.hworks.hbetterbot.net.H_DriveStop
import com.hworks.hbetterbot.net.H_TalkState
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

@Composable
fun DriveScreen(vm: H_AppViewModel, padding: PaddingValues) {
    val state by vm.drive.state.collectAsState()
    val stats by vm.camera.stats.collectAsState()
    val frame by vm.camera.frame.collectAsState()
    val wanted by vm.cameraWanted.collectAsState()
    val robot by vm.robot.collectAsState()
    val link by vm.link.collectAsState()
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val focused = LocalWindowInfo.current.isWindowFocused
    val view = LocalView.current
    val online = link == null && robot != null
    // A stop from before this visit (the robot refused, someone else drove) is not shown again: the screen starts
    // clean each time it is opened, and the reason stays in Settings > Diagnostics.
    val entry = remember { vm.drive.state.value }
    val drive = if (state === entry && state is H_DriveState.Disarmed) H_DriveState.Disarmed() else state

    // The camera runs only while this screen is open and the camera is wanted.
    LaunchedEffect(lifecycle, wanted) {
        if (!wanted) return@LaunchedEffect
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            vm.camera.start()
            try { awaitCancellation() } finally { vm.camera.stop("left the RC screen") }
        }
    }
    // Talk: Android's question for the microphone takes the window's focus like any other app would. That one only lets go
    // of the arrows, as long as the app stays on screen behind it.
    var askingMicrophone by remember { mutableStateOf(false) }
    val microphone = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        askingMicrophone = false
        if (!granted) vm.say("Allow the microphone for H Better Bot in Android's settings to talk through the robot.")
        else if (vm.drive.isArmed) vm.talk.start()
        else vm.say("The controls are off now. Tap Arm controls, then Talk.")
    }
    val talk = {
        if (vm.talk.state.value !is H_TalkState.Off) {
            vm.talk.stop()
        } else if (ContextCompat.checkSelfPermission(view.context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED) {
            vm.talk.start()
        } else {
            askingMicrophone = true
            microphone.launch(Manifest.permission.RECORD_AUDIO)
        }
    }
    // Losing focus (a call, the notification shade, another app on top) ends driving at once.
    LaunchedEffect(focused) {
        if (!focused) {
            if (askingMicrophone) H_Direction.entries.forEach(vm.drive::release)
            else vm.drive.disarm("The app lost focus", H_DriveStop.LeftApp)
        }
    }
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) { vm.drive.disarm("The app went to the background", H_DriveStop.LeftApp) }
    DisposableEffect(Unit) {
        onDispose { vm.drive.disarm("Left the RC screen", H_DriveStop.None) }
    }
    // Proof the UI thread is alive (see H_DriveSession.uiAlive): if this stops, a held direction is dropped.
    val sessionUp = drive !is H_DriveState.Disarmed
    LaunchedEffect(sessionUp) {
        while (sessionUp) {
            vm.drive.uiAlive()
            delay(100)
        }
    }
    val armedOrWatching = drive !is H_DriveState.Disarmed || stats.status == H_CameraStatus.Live
    DisposableEffect(armedOrWatching) {
        view.keepScreenOn = armedOrWatching
        onDispose { view.keepScreenOn = false }
    }

    // Pictures and videos of the camera. Android 8 and 9 ask for storage once before the first one goes into
    // Pictures / Movies; the action the user tapped runs when it is allowed.
    val recording by vm.recording.collectAsState()
    var afterStorage by remember { mutableStateOf<(() -> Unit)?>(null) }
    val storage = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted) afterStorage?.invoke() else vm.say("Allow storage to save pictures and videos, or pick a folder in Settings.")
        afterStorage = null
    }
    val withStorage: (H_Captures.Kind, () -> Unit) -> Unit = { kind, action ->
        if (vm.captures.needsPermission(kind)) {
            afterStorage = action
            storage.launch(Manifest.permission.WRITE_EXTERNAL_STORAGE)
        } else {
            action()
        }
    }
    val capture = H_CameraCapture(
        recording,
        onPicture = { withStorage(H_Captures.Kind.Picture) { vm.takePicture() } },
        onRecord = { if (recording != null) vm.stopRecording() else withStorage(H_Captures.Kind.Video) { vm.startRecording() } },
    )

    BoxWithConstraints(
        Modifier
            .fillMaxSize()
            .padding(top = padding.calculateTopPadding(), bottom = padding.calculateBottomPadding())
    ) {
        val wide = maxWidth > maxHeight
        // what two lines over the button and two in the tiles take more when the phone's text is larger
        val largerText = with(LocalDensity.current) { 24.sp.toDp() } * 2 - 48.dp + with(tileText()) { TILE_LINE.toDp() } * 2 - 26.dp
        if (wide) {
            // 16 dp from the edges like every tab, 12 dp between the camera and the panel
            Row(Modifier.fillMaxSize().padding(16.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                CameraPanel(stats, frame, wanted, online, vm::setCameraWanted, { vm.camera.start() }, capture, Modifier.weight(1f).fillMaxHeight())
                BoxWithConstraints(Modifier.width(330.dp).fillMaxHeight()) {
                    // everything in the panel except the pad takes 196 dp
                    val pad = (maxHeight - 196.dp - largerText).coerceIn(140.dp, 240.dp)
                    val dockTile = tileWidth(maxWidth - 24.dp)
                    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState())) {
                        ControlPanel(vm, drive, online, pad, wide = true, dockTile, talk)
                    }
                }
            }
        } else {
            // On a short phone the pad shrinks first, then the picture, so everything down to Dock shows without
            // scrolling; a very short one has no room for Dock under the pad. Besides the two, the screen takes 304 dp,
            // 50 of them for Dock.
            val short = maxHeight < 654.dp
            val others = (if (short) 254.dp else 304.dp) + largerText
            val camera = minOf((maxWidth - 32.dp) * 0.75f, maxHeight - others - 150.dp).coerceAtLeast(150.dp)
            val pad = (maxHeight - camera - others).coerceIn(150.dp, 240.dp)
            val dockTile = if (short) tileWidth(maxWidth - 60.dp) else null
            Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp)) {
                CameraPanel(stats, frame, wanted, online, vm::setCameraWanted, { vm.camera.start() }, capture, Modifier.fillMaxWidth().height(camera))
                Spacer(Modifier.height(12.dp))
                ControlPanel(vm, drive, online, pad, wide = false, dockTile, talk)
            }
        }
    }
}

/** How wide one of four tiles in a row is. */
private fun tileWidth(row: Dp) = (row - 24.dp) / 4

/** A robot sentence as the app shows it: a capital first, a full stop last. */
private fun sentence(text: String): String {
    val t = text.trim().replaceFirstChar { it.uppercase() }
    return if (t.endsWith(".") || t.endsWith("?")) t else "$t."
}

@Composable
private fun CameraPanel(
    stats: H_CameraStats,
    frame: androidx.compose.ui.graphics.ImageBitmap?,
    wanted: Boolean,
    online: Boolean,
    setWanted: (Boolean) -> Unit,
    retry: () -> Unit,
    capture: H_CameraCapture,
    modifier: Modifier,
) {
    val live = stats.status == H_CameraStatus.Live || stats.status == H_CameraStatus.Reconnecting
    // a short white flash over the picture says a picture was taken
    val flash = remember { Animatable(0f) }
    val scope = rememberCoroutineScope()
    // inside the picture the buttons are framed: the red button of this screen is Arm controls
    val outlined: @Composable (String, () -> Unit) -> Unit = { label, onClick ->
        SmallButton(label, onClick)
    }
    Box(modifier.clip(RoundedCornerShape(20.dp)).background(Color.Black)) {
        if (frame != null && live) {
            Image(frame, "Robot camera", Modifier.fillMaxSize(), contentScale = ContentScale.Fit)
            if (flash.value > 0f) Box(Modifier.fillMaxSize().background(Color.White.copy(alpha = flash.value)))
            // picture and video, bottom right over the picture, only while it is there
            Row(Modifier.align(Alignment.BottomEnd).padding(10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OverlayButton(H_Icons.Photo, "Take a picture", Color.White) {
                    scope.launch {
                        flash.snapTo(0.6f)
                        flash.animateTo(0f, tween(300))
                    }
                    capture.onPicture()
                }
                if (capture.recording != null) OverlayButton(H_Icons.RunStop, "Stop recording", Color.White, capture.onRecord)
                else OverlayButton(H_Icons.Record, "Record a video", H_Palette.Danger, capture.onRecord)
            }
        }
        // Center message when there is no picture.
        if (frame == null || !live) {
            Column(Modifier.align(Alignment.Center).padding(24.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                val message: @Composable (String) -> Unit = { Text(it, color = H_Palette.Text, textAlign = TextAlign.Center) }
                val detail: @Composable (String) -> Unit = {
                    Spacer(Modifier.height(6.dp))
                    Text(it, color = H_Palette.Muted, style = MaterialTheme.typography.bodySmall, textAlign = TextAlign.Center)
                }
                when {
                    stats.status == H_CameraStatus.Off && !wanted -> {
                        Icon(H_Icons.CameraOff, null, tint = H_Palette.Muted, modifier = Modifier.size(40.dp))
                        Spacer(Modifier.height(8.dp))
                        Text("Camera off", color = H_Palette.Muted)
                        Spacer(Modifier.height(8.dp))
                        outlined("Turn on") { setWanted(true) }
                    }
                    !online && !live -> {
                        Icon(H_Icons.CloudOff, null, tint = H_Palette.Muted, modifier = Modifier.size(40.dp))
                        Spacer(Modifier.height(8.dp))
                        message("Can't reach the robot.")
                    }
                    stats.status == H_CameraStatus.Connecting || stats.status == H_CameraStatus.Reconnecting || stats.status == H_CameraStatus.Off -> {
                        CircularProgressIndicator(Modifier.size(32.dp), strokeWidth = 3.dp, color = Color.White)
                        Spacer(Modifier.height(10.dp))
                        Text(if (stats.status == H_CameraStatus.Reconnecting) "Reconnecting…" else "Opening the camera…", color = H_Palette.Muted)
                    }
                    stats.status == H_CameraStatus.Refused -> {
                        Icon(H_Icons.CameraOff, null, tint = H_Palette.Muted, modifier = Modifier.size(40.dp))
                        Spacer(Modifier.height(8.dp))
                        // only the robot's "Camera from away" switch gets these words; its other refusals are shown as they are
                        if (stats.message?.startsWith("the camera is off for access from outside the home", ignoreCase = true) == true) {
                            message("The camera is switched off for access from outside the home.")
                            detail("Switch on Camera from away on the robot's page at home: System > Remote access.")
                        } else {
                            message(sentence(stats.message ?: "The robot doesn't allow the camera from here"))
                        }
                    }
                    stats.status == H_CameraStatus.Busy -> {
                        Icon(H_Icons.CameraOff, null, tint = H_Palette.Muted, modifier = Modifier.size(40.dp))
                        Spacer(Modifier.height(8.dp))
                        message("The camera is in use on another device. Only one device can watch at a time.")
                        Spacer(Modifier.height(12.dp))
                        outlined("Try again", retry)
                    }
                    stats.status == H_CameraStatus.Failed -> {
                        message("The camera stopped.")
                        stats.message?.let { detail(sentence(it)) }
                        Spacer(Modifier.height(12.dp))
                        outlined("Try again", retry)
                    }
                }
            }
        }
        // Top bar over the picture: the live badge on the left, the camera switch on the right.
        Row(Modifier.fillMaxWidth().padding(10.dp), verticalAlignment = Alignment.CenterVertically) {
            if (live) LiveBadge(stats, capture.recording)
            Spacer(Modifier.weight(1f))
            OverlayButton(if (wanted) H_Icons.CameraOn else H_Icons.CameraOff, if (wanted) "Turn camera off" else "Turn camera on", Color.White) {
                setWanted(!wanted)
            }
        }
    }
}

/** What the camera's picture and video buttons need: the recording going on (null = none) and the two taps. */
private class H_CameraCapture(val recording: H_AppViewModel.H_Recording?, val onPicture: () -> Unit, val onRecord: () -> Unit)

/** A round button over the camera picture: a dark disc so it reads on any picture. */
@Composable
private fun OverlayButton(icon: ImageVector, description: String, tint: Color, onClick: () -> Unit) {
    Surface(shape = CircleShape, color = Color.Black.copy(alpha = 0.45f)) {
        IconButton(onClick = onClick) {
            Icon(icon, description, tint = tint)
        }
    }
}

/** "● LIVE 0:09": the frame rate and the drops are in Settings > Diagnostics. */
@Composable
private fun LiveBadge(stats: H_CameraStats, recording: H_AppViewModel.H_Recording?) {
    // Ticks once a second so the session clock moves even between stats updates.
    var now by remember { mutableLongStateOf(System.nanoTime() / 1_000_000) }
    LaunchedEffect(Unit) { while (true) { delay(1000); now = System.nanoTime() / 1_000_000 } }
    val reconnecting = stats.status == H_CameraStatus.Reconnecting
    Surface(shape = RoundedCornerShape(10.dp), color = Color.Black.copy(alpha = 0.55f)) {
        Row(Modifier.padding(horizontal = 10.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
            StatusDot(if (reconnecting) H_Palette.Amber else H_Palette.Danger)
            Spacer(Modifier.width(6.dp))
            // while a video is written the badge says so, with the video's own clock
            Text(if (reconnecting) "RECONNECTING" else if (recording != null) "REC" else "LIVE", style = MaterialTheme.typography.labelSmall, color = Color.White)
            if (!reconnecting) {
                val since = recording?.startedAt ?: stats.sessionStartMs
                Text("  " + formatDuration(now - since), style = MaterialTheme.typography.labelSmall, color = Color.White.copy(alpha = 0.85f))
            }
        }
    }
}

/** [dockTile]: the width of Dock as a tile beside the button, where there is no height for it; null = its own row under the pad. */
@Composable
private fun ControlPanel(vm: H_AppViewModel, drive: H_DriveState, online: Boolean, padSize: Dp, wide: Boolean, dockTile: Dp?, onTalk: () -> Unit) {
    var quiet by remember { mutableStateOf(vm.store.vacuumOffWhileDriving) }
    val robot by vm.robot.collectAsState()
    val busy by vm.busy.collectAsState()
    val armed = drive as? H_DriveState.Armed
    val idle = drive is H_DriveState.Disarmed
    val state = robot?.state
    // Dock follows Home's rule
    val docking = "robot/dock" in busy
    val canDock = online && state != "docked" && state != "returning" && !docking
    val lowBattery = robot?.let { it.battery in 0 until 15 && !it.charging } == true
    // the robot refuses a start on the dock under 20% (driving off would cut the charge short): said before the tap
    val chargeAt = robot?.takeIf { online && it.docked && it.battery in 0 until 20 }?.battery
    val canStart = online && chargeAt == null && !docking
    // the question about the sensors stands where the pad is, so nothing can be held while it is read (a dialog of its
    // own would also take the window's focus, which ends driving)
    var asking by remember(armed == null) { mutableStateOf(false) }
    val canBypass = robot?.canBypass == true
    val talk by vm.talk.state.collectAsState()
    val talking = talk !is H_TalkState.Off
    val tiles = listOfNotNull(
        H_DriveTile(if (armed?.light == true) H_Icons.LightOn else H_Icons.LightOff, "Headlight", "Headlight",
            on = armed?.light == true, onColor = H_Palette.Amber, enabled = armed != null,
            locked = if (armed == null) "locked until you arm the controls" else null) { vm.drive.setLight(armed?.light != true) },
        // "Vacuum off while driving": set before a drive, locked during one, and it still shows clearly which it is
        H_DriveTile(if (quiet) H_Icons.VacuumOff else H_Icons.ModeVacuum, if (quiet) "Vacuum off" else "Vacuum on",
            if (quiet) "Vacuum off while driving" else "Vacuum on while driving", on = quiet, onColor = null, enabled = idle && online,
            locked = if (!idle) "locked while the controls are armed" else null) {
            quiet = !quiet
            vm.setVacuumOffWhileDriving(quiet)
        },
        if (!canBypass) null else H_DriveTile(if (armed?.bypass == true) H_Icons.ShieldOff else H_Icons.ShieldCheck, "Bypass sensors", "Bypass sensors",
            on = armed?.bypass == true, onColor = H_Palette.Amber, enabled = armed != null,
            locked = if (armed == null) "locked until you arm the controls" else null) {
            if (armed?.bypass == true) {
                vm.drive.setBypass(false)
            } else {
                H_Direction.entries.forEach(vm.drive::release)
                asking = !asking
            }
        },
        if (robot?.canTalk != true) null else H_DriveTile(if (talking) H_Icons.MicOn else H_Icons.MicOff, "Talk", "Talk through the robot",
            on = talking, onColor = H_Palette.Amber, enabled = armed != null,
            locked = if (armed == null) "locked until you arm the controls" else null, onClick = onTalk),
    )
    val gap = if (wide) 6.dp else 8.dp
    Surface(Modifier.fillMaxWidth(), shape = MaterialTheme.shapes.large, color = H_Palette.Surface) {
        Column(Modifier.padding(if (wide) 12.dp else 14.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            if ((drive as? H_DriveState.Disarmed)?.cause == H_DriveStop.AwayOff) {
                // driving switched off on the robot for callers from outside the home: nothing here can drive
                Column(Modifier.fillMaxWidth().padding(vertical = 24.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    Text("Driving is switched off for access from outside the home.", color = H_Palette.Text,
                        style = MaterialTheme.typography.bodyLarge, textAlign = TextAlign.Center)
                    Spacer(Modifier.height(6.dp))
                    Text("Switch on Driving from away on the robot's page at home: System > Remote access.", color = H_Palette.Muted,
                        style = MaterialTheme.typography.bodyMedium, textAlign = TextAlign.Center)
                }
            } else {
                DriveStatusLine(drive, docked = robot?.docked == true, online = online, chargeAt = chargeAt, lowBattery = lowBattery, heard = talk == H_TalkState.On)
                Spacer(Modifier.height(gap))
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    MainButton(drive, canStart, onStart = { vm.drive.arm(quiet) }, onStop = { vm.drive.disarm(null) }, modifier = Modifier.weight(1f))
                    if (dockTile != null) DriveTile(H_DriveTile(H_Icons.RobotToDock, "Dock", DOCK_SPOKEN, on = false, onColor = null, enabled = canDock, onClick = vm::dock),
                        Modifier.width(dockTile).height(52.dp))
                }
                Spacer(Modifier.height(gap))
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    val height = 36.dp + with(tileText()) { TILE_LINE.toDp() } * 2 // Android grows 26 sp less than twice 13 sp
                    tiles.forEach { DriveTile(it, Modifier.weight(1f).height(height)) }
                }
                Spacer(Modifier.height(if (wide) 8.dp else 12.dp))
                if (asking) {
                    BypassQuestion(onNo = { asking = false }, onYes = { asking = false; vm.drive.setBypass(true) })
                    return@Column
                }
                DrivePad(
                    size = padSize,
                    enabled = armed != null,
                    active = armed?.direction,
                    onPress = vm.drive::press,
                    onRelease = vm.drive::release,
                )
                if (dockTile == null) {
                    Spacer(Modifier.height(10.dp))
                    SmallButton("Dock", vm::dock, Modifier.fillMaxWidth().semantics { contentDescription = DOCK_SPOKEN }, enabled = canDock, icon = H_Icons.RobotToDock)
                }
            }
        }
    }
}

private const val DOCK_SPOKEN = "Send the robot to its dock"
private val TILE_LINE = 13.sp

/** The phone's text size, but at most a tenth larger than normal: a tile's name has to fit a quarter of the screen. */
@Composable
private fun tileText() = LocalDensity.current.let { Density(it.density, it.fontScale.coerceAtMost(1.1f)) }

/** What Bypass sensors does and when not to use it, asked every time it goes on. */
@Composable
private fun BypassQuestion(onNo: () -> Unit, onYes: () -> Unit) {
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Icon(H_Icons.Alert, null, tint = H_Palette.Amber, modifier = Modifier.size(18.dp))
            Spacer(Modifier.width(8.dp))
            Text("Bypass the sensors?", style = MaterialTheme.typography.titleMedium, color = H_Palette.Text)
        }
        listOf(
            "Use this only when you can see that the robot is free, but it thinks it is stuck or stops at something that isn't there.",
            "While you hold an arrow it then drives on, whatever its edge and bumper sensors say. It can fall down stairs, push things over " +
                "and get damaged. Never use it to force the robot past a real obstacle, or near stairs, children or pets. You use it at your own risk.",
            "It goes off by itself when you disarm the controls.",
        ).forEach { Text(it, style = MaterialTheme.typography.bodyMedium, color = H_Palette.Muted) }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End)) {
            SmallButton("Cancel", onNo)
            SmallButton("Bypass sensors", onYes, fill = H_Palette.Accent)
        }
    }
}

/**
 * One of the tiles under the button: Headlight, Vacuum off, Bypass sensors, Talk. [onColor] tints a tile that is on (the light glows
 * amber); null = a choice that is picked, drawn with the same fill as the picked choices elsewhere in the app.
 * [locked]: why driving keeps it from being switched now (a lock in its corner, said with its name); null = not locked.
 */
private class H_DriveTile(
    val icon: ImageVector, val label: String, val description: String, val on: Boolean, val onColor: Color?, val enabled: Boolean,
    val locked: String? = null, val onClick: () -> Unit,
) {
    val fill get() = if (!on) H_Palette.SurfaceHigh else onColor?.copy(alpha = 0.2f) ?: H_Palette.AccentDim
    val edge get() = if (!on) H_Palette.Outline else onColor ?: H_Palette.AccentDim
    val tint get() = if (on) onColor ?: H_Palette.Text else H_Palette.Text
    /** What a screen reader says for the tile: its name, and why it is locked when it is. */
    val spoken get() = if (locked != null) "$description, $locked" else description
}

@Composable
private fun DriveTile(tile: H_DriveTile, modifier: Modifier) {
    val container by animateColorAsState(tile.fill, label = tile.label)
    Surface(
        onClick = tile.onClick,
        enabled = tile.enabled,
        shape = RoundedCornerShape(14.dp),
        color = container,
        border = BorderStroke(1.dp, tile.edge),
        modifier = modifier.alpha(if (tile.enabled) 1f else 0.5f),
    ) {
        Box {
            // the icons of a row stand at one height, whether a label takes one line or two
            Column(Modifier.fillMaxSize().padding(start = 6.dp, end = 6.dp, top = 9.dp, bottom = 5.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                Icon(tile.icon, tile.spoken, tint = tile.tint, modifier = Modifier.size(20.dp))
                Box(Modifier.weight(1f), contentAlignment = Alignment.Center) {
                    // two words may take two lines here ("Bypass sensors"); one word is never broken in the middle
                    CompositionLocalProvider(LocalDensity provides tileText()) {
                        Text(tile.label, style = MaterialTheme.typography.labelSmall, lineHeight = TILE_LINE, letterSpacing = 0.sp, color = H_Palette.Text, textAlign = TextAlign.Center,
                            maxLines = if (' ' in tile.label) 2 else 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
            if (tile.locked != null) Icon(H_Icons.Lock, null, tint = H_Palette.Text, modifier = Modifier.align(Alignment.TopEnd).padding(6.dp).size(12.dp))
        }
    }
}

/**
 * Two lines that say what driving is doing, centered, so the panel never jumps. Grey while idle; white with an amber
 * sign when it stopped for a reason. [chargeAt]: the battery while it is on the dock under 20%, when Arm controls is
 * off; that is what the line explains then.
 */
@Composable
private fun DriveStatusLine(drive: H_DriveState, docked: Boolean, online: Boolean, chargeAt: Int?, lowBattery: Boolean, heard: Boolean) {
    val stop = (drive as? H_DriveState.Disarmed)?.cause.takeIf { chargeAt == null || drive !is H_DriveState.Disarmed } ?: H_DriveStop.None
    val goOn = "Tap Arm controls to go on."
    // while the robot can't be reached Arm controls is off, so no line asks for the tap
    val waits = "You can drive again when it answers."
    // the low battery takes the second line when nothing more urgent is there, so the pad never moves for it
    val low = "The battery is low. Tap Dock soon."
    val bypassed = "Its sensors are bypassed."
    val voice = "The robot plays what you say."
    val bypassedVoice = "Sensors bypassed, your voice is on."
    val inSight = "Keep the robot in sight while driving."
    val (first, second) = when (drive) {
        is H_DriveState.Disarmed -> if (!online) {
            (if (stop == H_DriveStop.Offline) "Stopped: can't reach the robot." else "Driving waits for the robot.") to waits
        } else if (chargeAt != null) {
            "Charging: the battery is at $chargeAt%." to "Driving off the dock starts from 20%."
        } else when (stop) {
            // starting on the dock makes the robot back off it first (the vendor's exit, about 50 cm): said before the tap
            H_DriveStop.None, H_DriveStop.AwayOff -> "Tap Arm controls." to when {
                lowBattery -> low
                docked -> "It first backs about 50\u00A0cm off its dock."
                else -> inSight
            }
            H_DriveStop.Dropped -> "Stopped: the connection dropped." to goOn
            H_DriveStop.LeftApp -> "Stopped: you left the app." to goOn
            H_DriveStop.AddressChanged -> "Stopped: the connection changed." to goOn
            H_DriveStop.InUse -> "Someone else is driving." to "Only one device can drive at a time."
            H_DriveStop.Offline -> "Stopped: can't reach the robot." to goOn
            H_DriveStop.Other -> sentence(drive.reason ?: "Stopped") to goOn
        }
        is H_DriveState.Arming -> (if (drive.reconnecting) "Reconnecting…" else "Getting ready…") to (if (lowBattery) low else "")
        is H_DriveState.Armed -> (when (drive.direction) {
            null -> "Ready. Hold an arrow to move."
            H_Direction.Forward -> "Driving forward"
            H_Direction.Left -> "Turning left"
            H_Direction.Right -> "Turning right"
        }) to when {
            drive.bypass -> if (heard) bypassedVoice else bypassed
            lowBattery -> low
            heard -> voice
            else -> inSight
        }
    }
    val stopped = stop != H_DriveStop.None && stop != H_DriveStop.AwayOff
    val color by animateColorAsState(if (drive is H_DriveState.Disarmed && !stopped) H_Palette.Muted else H_Palette.Text, label = "drive")
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.Center, verticalAlignment = Alignment.CenterVertically) {
        val sign = if (stopped) H_Icons.Alert else when (second) {
            low -> H_Icons.BatteryAlert
            bypassed, bypassedVoice -> H_Icons.ShieldOff
            voice -> H_Icons.MicOn
            else -> null
        }
        if (sign != null) {
            Icon(sign, null, tint = H_Palette.Amber, modifier = Modifier.size(18.dp))
            Spacer(Modifier.width(8.dp))
        }
        Text(
            if (second.isEmpty()) first else "$first\n$second", color = color, style = MaterialTheme.typography.bodyLarge,
            textAlign = TextAlign.Center, minLines = 2, maxLines = 3, overflow = TextOverflow.Ellipsis,
        )
    }
}

/**
 * Arm controls (red) / Disarm controls, the robot page's words: while armed, a white fill with dark words, so it stands out without a
 * second red next to the brand red.
 */
@Composable
private fun MainButton(drive: H_DriveState, canStart: Boolean, onStart: () -> Unit, onStop: () -> Unit, modifier: Modifier) {
    val shape = RoundedCornerShape(16.dp)
    val inner = PaddingValues(horizontal = 12.dp)
    val white = ButtonDefaults.buttonColors(containerColor = Color.White, contentColor = H_Palette.Background)
    when {
        drive is H_DriveState.Armed || (drive is H_DriveState.Arming && drive.reconnecting) ->
            Button(onClick = onStop, modifier = modifier.height(52.dp), shape = shape, colors = white, contentPadding = inner) {
                if (drive is H_DriveState.Arming) {
                    // a faint full ring under the arc: at the start of its turn the arc alone is a dot that reads as a glitch
                    CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp, color = H_Palette.Background, trackColor = H_Palette.Background.copy(alpha = 0.2f))
                } else {
                    Icon(H_Icons.Lock, null, Modifier.size(20.dp))
                }
                Spacer(Modifier.width(8.dp))
                Text("Disarm controls", maxLines = 1)
            }
        drive is H_DriveState.Arming -> Button(onClick = onStop, modifier = modifier.height(52.dp), shape = shape, contentPadding = inner) {
            CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.onPrimary, trackColor = MaterialTheme.colorScheme.onPrimary.copy(alpha = 0.25f))
            Spacer(Modifier.width(10.dp))
            Text("Cancel", maxLines = 1)
        }
        else -> Button(onClick = onStart, enabled = canStart, modifier = modifier.height(52.dp), shape = shape, contentPadding = inner) {
            val again = (drive as? H_DriveState.Disarmed)?.cause == H_DriveStop.InUse
            Icon(if (again) H_Icons.Refresh else H_Icons.Unlock, null, Modifier.size(20.dp))
            Spacer(Modifier.width(8.dp))
            Text(if (again) "Try again" else "Arm controls", maxLines = 1)
        }
    }
}

/**
 * The round pad: forward on top, turn left / right on the sides. No reverse (the robot has none). The ring and the centre dot are red while driving is on, grey otherwise.
 */
@Composable
private fun DrivePad(
    size: Dp,
    enabled: Boolean,
    active: H_Direction?,
    onPress: (H_Direction) -> Unit,
    onRelease: (H_Direction) -> Unit,
) {
    Box(
        Modifier
            .size(size)
            .clip(CircleShape)
            .background(H_Palette.SurfaceHigh)
            .border(1.dp, if (enabled) H_Palette.Accent else H_Palette.Outline, CircleShape),
        contentAlignment = Alignment.Center,
    ) {
        // Sizes are for a 240 dp pad and scale with it.
        val k = size / 240.dp
        val button = 72.dp * k
        val inset = 10.dp * k
        HoldButton(H_Direction.Forward, H_Icons.Forward, "Forward", button, enabled, active, onPress, onRelease, Modifier.align(Alignment.TopCenter).offset(y = inset))
        HoldButton(H_Direction.Left, H_Icons.TurnLeft, "Turn left", button, enabled, active, onPress, onRelease, Modifier.align(Alignment.CenterStart).offset(x = inset))
        HoldButton(H_Direction.Right, H_Icons.TurnRight, "Turn right", button, enabled, active, onPress, onRelease, Modifier.align(Alignment.CenterEnd).offset(x = -inset))
        // Hub: lights up while a command is going out.
        Box(
            Modifier.size(52.dp * k).clip(CircleShape).background(if (active != null) H_Palette.Accent.copy(alpha = 0.25f) else H_Palette.Surface)
                .border(1.dp, H_Palette.Outline, CircleShape),
            contentAlignment = Alignment.Center,
        ) {
            StatusDot(if (enabled) H_Palette.Accent else H_Palette.Muted, size = 12)
        }
    }
}

@Composable
private fun HoldButton(
    direction: H_Direction,
    icon: ImageVector,
    label: String,
    size: Dp,
    enabled: Boolean,
    active: H_Direction?,
    onPress: (H_Direction) -> Unit,
    onRelease: (H_Direction) -> Unit,
    modifier: Modifier,
) {
    val haptics = LocalHapticFeedback.current
    var pressed by remember { mutableStateOf(false) }
    val lit = active == direction
    val background by animateColorAsState(
        when {
            lit -> H_Palette.Accent
            pressed -> H_Palette.AccentDim
            enabled -> H_Palette.Surface
            else -> H_Palette.Surface.copy(alpha = 0.5f)
        },
        label = "hold",
    )
    Column(modifier, horizontalAlignment = Alignment.CenterHorizontally) {
        Box(
            Modifier
                .size(size)
                .clip(CircleShape)
                .background(background)
                .pointerInput(enabled, direction) {
                    // Hold to move: the press sends the direction, lifting the finger (or the gesture being
                    // cancelled for any reason) sends the release. Nothing latches.
                    awaitEachGesture {
                        awaitFirstDown(requireUnconsumed = false)
                        if (!enabled) return@awaitEachGesture
                        pressed = true
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        onPress(direction)
                        try {
                            do {
                                val event = awaitPointerEvent()
                                event.changes.forEach { it.consume() }
                            } while (event.changes.any { it.pressed })
                        } finally {
                            pressed = false
                            onRelease(direction)
                        }
                    }
                },
            contentAlignment = Alignment.Center,
        ) {
            Icon(icon, label, tint = if (lit) Color.White else if (enabled) H_Palette.Text else H_Palette.Muted.copy(alpha = 0.4f), modifier = Modifier.size(size * 0.53f))
        }
    }
}
