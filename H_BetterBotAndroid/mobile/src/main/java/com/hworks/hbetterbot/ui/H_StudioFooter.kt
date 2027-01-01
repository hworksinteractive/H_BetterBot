package com.hworks.hbetterbot.ui

import androidx.annotation.DrawableRes
import androidx.compose.foundation.Image
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.hworks.hbetterbot.BuildConfig
import com.hworks.hbetterbot.R

private const val DISCORD = "https://hworksinteractive.com/discordinvite"
private const val SUPPORT = "support@hworksinteractive.com"

/** The studio's sign at the end of Settings, with the three ways to reach us. [say] shows a line when nothing can open one. */
@Composable
fun StudioFooter(say: (String) -> Unit) {
    val uri = LocalUriHandler.current
    val open = { url: String, otherwise: String ->
        try {
            uri.openUri(url)
        } catch (e: IllegalArgumentException) { // no browser or no mail app on this phone
            say(otherwise)
        }
    }
    Column(Modifier.fillMaxWidth().padding(top = 8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        HorizontalDivider(color = H_Palette.Outline)
        Spacer(Modifier.height(28.dp))
        Image(
            painterResource(R.drawable.studio_footer), "H Software, brand of H Works Interactive",
            Modifier.widthIn(max = 260.dp).fillMaxWidth(), contentScale = ContentScale.FillWidth,
        )
        Spacer(Modifier.height(24.dp))
        Text("Need help or have a suggestion?", style = MaterialTheme.typography.titleMedium, textAlign = TextAlign.Center)
        Spacer(Modifier.height(8.dp))
        Row {
            FooterLink(R.drawable.discord, "Discord") { open(DISCORD, "No browser to open it. Our Discord: $DISCORD") }
            repoUrl()?.let { url -> FooterLink(R.drawable.github, "GitHub") { open(url, "No browser to open it: $url") } }
            FooterLink(R.drawable.email, "Email") {
                open("mailto:$SUPPORT?subject=H%20Better%20Bot%20${BuildConfig.VERSION_NAME}", "No mail app on this phone. Write to $SUPPORT")
            }
        }
    }
}

@Composable
private fun FooterLink(@DrawableRes mark: Int, name: String, onClick: () -> Unit) {
    Column(
        Modifier.clip(RoundedCornerShape(16.dp)).clickable(role = Role.Button, onClick = onClick).widthIn(min = 84.dp).padding(vertical = 10.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Icon(painterResource(mark), null, Modifier.size(34.dp), tint = H_Palette.Text)
        Spacer(Modifier.height(4.dp))
        Text(name, style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted)
    }
}
