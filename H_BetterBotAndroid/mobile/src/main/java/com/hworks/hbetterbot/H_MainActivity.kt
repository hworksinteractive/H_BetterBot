package com.hworks.hbetterbot

import android.content.Intent
import android.graphics.Color
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.Surface
import androidx.compose.ui.Modifier
import com.hworks.hbetterbot.net.H_ConnectLink
import com.hworks.hbetterbot.ui.AppRoot
import com.hworks.hbetterbot.ui.HBetterBotTheme
import com.hworks.hbetterbot.ui.H_Palette
import com.hworks.hbetterbot.update.H_Updates

class H_MainActivity : ComponentActivity() {
    private val vm: H_AppViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // Debug builds only: start on a test robot (adb shell am start ... --es home_url ...) and a stand-in for
        // GitHub releases (--es update_api http://...), before the view model reads them.
        if (BuildConfig.DEBUG) {
            intent.getStringExtra("home_url")?.let { com.hworks.hbetterbot.data.H_Store(this).baseUrl = it }
            intent.getStringExtra("update_api")?.let { H_Updates.debugSource = "test/H_BetterBot" to it }
        }
        if (savedInstanceState == null) offerLink(intent)
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(Color.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.dark(Color.TRANSPARENT),
        )
        setContent {
            HBetterBotTheme {
                Surface(Modifier.fillMaxSize(), color = H_Palette.Background) {
                    AppRoot(vm)
                }
            }
        }
    }

    // The app was open already when a code's link was opened (launchMode singleTop).
    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        offerLink(intent)
    }

    // An hbetterbot://connect link from the camera app or a browser: shown for confirmation, never applied directly.
    // Debug builds also take --es debug_link <any link text>, the way Paste a link does (the phone test can't fill the clipboard).
    private fun offerLink(intent: Intent?) {
        val data = intent?.data
        if (data != null && data.scheme == H_ConnectLink.SCHEME) vm.offerConnectLink(data.toString())
        else if (BuildConfig.DEBUG) intent?.getStringExtra("debug_link")?.let { vm.offerConnectLink(it) }
    }

    // Screen off, home button, another app on top: driving and the camera stop here, every time.
    override fun onStop() {
        super.onStop()
        vm.onBackground()
    }
}
