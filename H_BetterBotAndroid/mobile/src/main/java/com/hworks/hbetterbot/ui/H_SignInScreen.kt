package com.hworks.hbetterbot.ui

import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import android.os.SystemClock
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.hworks.hbetterbot.H_AppViewModel
import com.hworks.hbetterbot.robotTitle
import kotlinx.coroutines.delay
import androidx.compose.foundation.layout.width

/**
 * Sign in to the saved robot: its password, "Remember the password", and "Change" back to the first-run screens.
 * [notice] = why the app sent the user here (the robot restarted, the sign-in ran out).
 */
@Composable
fun SignInScreen(vm: H_AppViewModel, notice: String?) {
    val signingIn by vm.signingIn.collectAsState()
    val error by vm.signInError.collectAsState()
    val otherRobot by vm.otherRobot.collectAsState()
    val name by vm.robotName.collectAsState()
    val home by vm.homeAddress.collectAsState()
    val relay by vm.relayAddress.collectAsState()
    val waitUntil by vm.signInWaitUntil.collectAsState()
    // only in memory (Android keeps saved state outside the app), and not taken along to another robot
    var password by remember(home, relay) { mutableStateOf("") }
    var remember by rememberSaveable { mutableStateOf(vm.store.rememberPassword) }
    var show by rememberSaveable { mutableStateOf(false) }

    // the robot's wait after too many wrong passwords, counted down here; the button stays off until 0:00
    var now by remember { mutableLongStateOf(SystemClock.elapsedRealtime()) }
    LaunchedEffect(waitUntil) {
        while (SystemClock.elapsedRealtime() < waitUntil) {
            now = SystemClock.elapsedRealtime()
            delay(500)
        }
        now = SystemClock.elapsedRealtime()
    }
    val waitLeft = ((waitUntil - now + 999) / 1000).coerceAtLeast(0)
    val submit = { if (!signingIn && waitLeft == 0L) vm.signIn(password, remember) }
    val fieldText = when {
        waitLeft > 0 -> "Too many wrong passwords. Try again in ${formatDuration(waitLeft * 1000)}."
        error != null -> error!!
        else -> "The one you set on the robot's page."
    }

    FirstRunPage(center = true) {
        Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
            BrandMark(64)
            Spacer(Modifier.height(16.dp))
            Text("Sign in to ${robotTitle(name)}", style = MaterialTheme.typography.titleLarge)
        }
        Spacer(Modifier.height(24.dp))
        if (notice != null) {
            NoticeRow(notice, H_Icons.Info, H_Palette.Amber)
            Spacer(Modifier.height(16.dp))
        }
        // a stranger's robot at the home address (another Wi-Fi): the password stays on the phone until the user says
        // this is their own robot, reset or replaced, and signs in again
        if (otherRobot) {
            NoticeRow(
                "A different robot answers at this address, so your password was not sent. On your own Wi-Fi this goes away. " +
                    "Reset or replaced your robot? Tap It's my robot, then sign in.",
                H_Icons.Alert, H_Palette.Amber,
            ) { SmallButton("It's my robot", { vm.trustTheRobotHere() }) }
            Spacer(Modifier.height(16.dp))
        }
        OutlinedTextField(
            value = password,
            onValueChange = { password = it },
            // the title names the robot and the note under the field says which password: one short word fits any text size
            label = { Text("Password", maxLines = 1, overflow = TextOverflow.Ellipsis) },
            supportingText = { FieldNote(fieldText, problem = error != null || waitLeft > 0) },
            isError = error != null || waitLeft > 0,
            colors = fieldColors(),
            shape = FieldShape,
            leadingIcon = { Icon(H_Icons.Lock, null) },
            trailingIcon = {
                IconButton(onClick = { show = !show }) {
                    Icon(if (show) H_Icons.EyeOff else H_Icons.Eye, if (show) "Hide the password" else "Show the password")
                }
            },
            singleLine = true,
            visualTransformation = if (show) VisualTransformation.None else PasswordVisualTransformation(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Go),
            keyboardActions = KeyboardActions(onGo = { submit() }),
            modifier = Modifier.fillMaxWidth(),
        )
        Spacer(Modifier.height(14.dp))
        SwitchRow("Remember the password", "Stored encrypted on this phone, so the app can sign in again by itself.", remember) { remember = it }
        Spacer(Modifier.height(20.dp))
        MainButton("Sign in", submit, enabled = waitLeft == 0L, busy = signingIn)
        Spacer(Modifier.height(16.dp))
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            // set up away from home: no home address yet, the relay's host stands for the robot
            Text(
                home ?: relay?.toHttpUrlOrNull()?.host.orEmpty(),
                style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted, maxLines = 1,
                modifier = Modifier.weight(1f, fill = false),
            )
            Spacer(Modifier.width(12.dp))
            SmallButton("Change", { vm.chooseAnotherRobot(true) })
        }
    }
}
