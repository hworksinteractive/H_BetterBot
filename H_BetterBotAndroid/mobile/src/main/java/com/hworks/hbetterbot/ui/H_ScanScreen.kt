package com.hworks.hbetterbot.ui

import android.Manifest
import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.provider.Settings
import android.view.HapticFeedbackConstants
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.google.zxing.BarcodeFormat
import com.google.zxing.ResultPoint
import com.hworks.hbetterbot.net.H_ConnectLink
import com.hworks.hbetterbot.net.H_RelayLink
import com.journeyapps.barcodescanner.BarcodeCallback
import com.journeyapps.barcodescanner.BarcodeResult
import com.journeyapps.barcodescanner.BarcodeView
import com.journeyapps.barcodescanner.DefaultDecoderFactory
import kotlinx.coroutines.delay

private const val FRAME_DP = 260

/** Where the camera permission stands for the scanner. */
private enum class H_CameraAccess { Granted, NotAsked, Refused }

/**
 * Scan code: the camera reads the robot's QR code (System > Connect a phone or computer). [onCode] gets the text of a
 * code that is meant to be ours; reading and checking it is the view model's job. Other codes keep the scanner open.
 */
@Composable
fun ScanScreen(onCode: (String) -> Unit, onClose: () -> Unit, onType: (() -> Unit)? = null) {
    val context = LocalContext.current
    val view = LocalView.current
    val clipboard = LocalClipboardManager.current
    var access by remember { mutableStateOf(cameraAccess(context)) }
    var askedOnce by rememberSaveable { mutableStateOf(false) }
    var note by remember { mutableStateOf<String?>(null) }
    val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        askedOnce = true
        access = if (granted) H_CameraAccess.Granted else H_CameraAccess.Refused
    }
    // back from Android's settings with the camera allowed
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
        if (cameraAccess(context) == H_CameraAccess.Granted) access = H_CameraAccess.Granted
    }
    LaunchedEffect(note) {
        if (note != null) {
            delay(3000)
            note = null
        }
    }
    BackHandler(onBack = onClose)

    val take: (String) -> Unit = { text ->
        view.performHapticFeedback(if (Build.VERSION.SDK_INT >= 30) HapticFeedbackConstants.CONFIRM else HapticFeedbackConstants.VIRTUAL_KEY)
        onCode(text)
    }
    // the clipboard is read only on this tap
    val paste: () -> Unit = {
        val text = clipboard.getText()?.text.orEmpty()
        if (H_ConnectLink.looksLikeOurs(text) || H_RelayLink.looksLikeOne(text)) take(text)
        else if (H_RelayLink.missingKey(text)) note = "This link has no key. Copy the whole link where you made it: it ends in ?key= and a long code."
        else note = "There is no H Better Bot link in the clipboard. Copy the link on the robot's page, or your relay's link, first."
    }

    when (access) {
        H_CameraAccess.Granted -> Box(Modifier.fillMaxSize().background(Color.Black)) {
            var torch by remember { mutableStateOf(false) }
            CameraFrame(
                torch = torch,
                onText = { text ->
                    if (H_ConnectLink.looksLikeOurs(text) || H_RelayLink.looksLikeOne(text)) take(text) else if (note == null) note = H_ConnectLink.NOT_OURS
                },
            )
            Row(
                Modifier.fillMaxWidth().statusBarsPadding().padding(horizontal = 4.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                IconButton(onClick = onClose) { Icon(H_Icons.Close, "Close", tint = Color.White) }
                Text("Scan code", style = MaterialTheme.typography.titleLarge, color = Color.White, textAlign = TextAlign.Center, modifier = Modifier.weight(1f))
                IconButton(onClick = { torch = !torch }) {
                    Icon(if (torch) H_Icons.LightOn else H_Icons.LightOff, if (torch) "Torch off" else "Torch on", tint = Color.White)
                }
            }
            Column(
                Modifier.align(Alignment.BottomCenter).fillMaxWidth()
                    .background(Brush.verticalGradient(listOf(Color.Transparent, Color.Black.copy(alpha = 0.85f))))
                    .navigationBarsPadding().padding(horizontal = 24.dp, vertical = 20.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                note?.let {
                    NoticeRow(it, H_Icons.Info, H_Palette.Amber, Modifier.widthIn(max = 440.dp))
                    Spacer(Modifier.height(12.dp))
                }
                Text(
                    "Point the camera at the code on the robot's page: System > Connect a phone or computer.",
                    style = MaterialTheme.typography.bodyMedium, color = Color.White, textAlign = TextAlign.Center,
                    modifier = Modifier.widthIn(max = 440.dp),
                )
                Spacer(Modifier.height(8.dp))
                SmallButton("Paste a link", paste)
            }
        }

        H_CameraAccess.NotAsked -> FirstRunPage(title = "Scan code", onBack = onClose, center = true) {
            Icon(H_Icons.Photo, null, tint = H_Palette.Text, modifier = Modifier.size(40.dp).align(Alignment.CenterHorizontally))
            Spacer(Modifier.height(16.dp))
            Text("The scanner needs the camera.", style = MaterialTheme.typography.headlineSmall, textAlign = TextAlign.Center, modifier = Modifier.fillMaxWidth())
            Spacer(Modifier.height(8.dp))
            Helper("It is used only to read the code. Nothing is recorded.", align = TextAlign.Center)
            Spacer(Modifier.height(24.dp))
            MainButton("Continue", { ask.launch(Manifest.permission.CAMERA) })
            Spacer(Modifier.height(10.dp))
            QuietButton("Not now", onClose)
        }

        H_CameraAccess.Refused -> FirstRunPage(title = "Scan code", onBack = onClose, center = true) {
            Icon(H_Icons.PhotoOff, null, tint = H_Palette.Text, modifier = Modifier.size(40.dp).align(Alignment.CenterHorizontally))
            Spacer(Modifier.height(16.dp))
            Text("The scanner can't use the camera.", style = MaterialTheme.typography.headlineSmall, textAlign = TextAlign.Center, modifier = Modifier.fillMaxWidth())
            Spacer(Modifier.height(8.dp))
            Helper("Allow the camera, or paste the link from the robot's page instead.", align = TextAlign.Center)
            note?.let {
                Spacer(Modifier.height(12.dp))
                NoticeRow(it, H_Icons.Info, H_Palette.Amber)
            }
            Spacer(Modifier.height(24.dp))
            MainButton("Allow the camera", {
                val activity = context.findActivity()
                // after "Don't ask again" Android no longer shows its prompt: the app's own settings page is the way
                if (askedOnce && activity != null && !activity.shouldShowRequestPermissionRationale(Manifest.permission.CAMERA)) {
                    context.startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", context.packageName, null)))
                } else {
                    ask.launch(Manifest.permission.CAMERA)
                }
            })
            Spacer(Modifier.height(12.dp))
            QuietButton("Paste a link", paste)
            if (onType != null) {
                Spacer(Modifier.height(10.dp))
                QuietButton("Type the address", onType)
            }
        }
    }
}

/**
 * The camera picture with the rounded frame in the middle and the rest dimmed 40%. Only the frame's area is decoded
 * (the view's framing size matches the drawn frame). The camera runs only while the screen is resumed.
 */
@Composable
private fun CameraFrame(torch: Boolean, onText: (String) -> Unit) {
    val context = LocalContext.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val framePx = with(LocalDensity.current) { FRAME_DP.dp.roundToPx() }
    val barcode = remember {
        BarcodeView(context).apply {
            decoderFactory = DefaultDecoderFactory(listOf(BarcodeFormat.QR_CODE))
            framingRectSize = com.journeyapps.barcodescanner.Size(framePx, framePx)
        }
    }
    val latest by rememberUpdatedState(onText)
    DisposableEffect(lifecycle) {
        barcode.decodeContinuous(object : BarcodeCallback {
            override fun barcodeResult(result: BarcodeResult) {
                result.text?.let { latest(it) }
            }

            override fun possibleResultPoints(resultPoints: MutableList<ResultPoint>) {}
        })
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_RESUME -> barcode.resume()
                Lifecycle.Event.ON_PAUSE -> barcode.pause()
                else -> {}
            }
        }
        lifecycle.addObserver(observer) // also replays ON_RESUME when the screen is already resumed
        onDispose {
            lifecycle.removeObserver(observer)
            barcode.pause()
        }
    }
    LaunchedEffect(torch) { barcode.setTorch(torch) }

    AndroidView(factory = { barcode }, modifier = Modifier.fillMaxSize())
    Canvas(Modifier.fillMaxSize().graphicsLayer(compositingStrategy = CompositingStrategy.Offscreen)) {
        val side = framePx.toFloat()
        val topLeft = Offset((size.width - side) / 2, (size.height - side) / 2)
        val corner = CornerRadius(28.dp.toPx())
        drawRect(Color.Black.copy(alpha = 0.4f))
        drawRoundRect(Color.Transparent, topLeft, Size(side, side), corner, blendMode = BlendMode.Clear)
        drawRoundRect(Color.White, topLeft, Size(side, side), corner, style = Stroke(width = 3.dp.toPx()))
    }
}

private fun cameraAccess(context: Context): H_CameraAccess =
    if (ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) H_CameraAccess.Granted
    else H_CameraAccess.NotAsked

private tailrec fun Context.findActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivity()
    else -> null
}
