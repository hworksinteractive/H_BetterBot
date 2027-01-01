package com.hworks.hbetterbot.data

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * What the app remembers. Plain settings go to SharedPreferences; the password and the session token are
 * encrypted with an AES key that lives in the Android Keystore and never leaves it.
 */
class H_Store(context: Context) {
    private val prefs = context.getSharedPreferences("hbetterbot", Context.MODE_PRIVATE)

    var baseUrl: String?
        get() = prefs.getString(KEY_URL, null)
        set(v) = prefs.edit().putString(KEY_URL, v).apply()

    var rememberPassword: Boolean
        get() = prefs.getBoolean(KEY_REMEMBER, true)
        set(v) = prefs.edit().putBoolean(KEY_REMEMBER, v).apply()

    var vacuumOffWhileDriving: Boolean
        get() = prefs.getBoolean(KEY_QUIET, true)
        set(v) = prefs.edit().putBoolean(KEY_QUIET, v).apply()

    /** A folder the user picked for pictures of the camera (a document tree URI); null = Pictures/H Better Bot. */
    var picturesFolder: String?
        get() = prefs.getString(KEY_PICTURES, null)
        set(v) = prefs.edit().putString(KEY_PICTURES, v).apply()

    /** The same for videos; null = Movies/H Better Bot. */
    var videosFolder: String?
        get() = prefs.getString(KEY_VIDEOS, null)
        set(v) = prefs.edit().putString(KEY_VIDEOS, v).apply()

    var password: String?
        get() = decrypt(prefs.getString(KEY_PASSWORD, null))
        set(v) = prefs.edit().putString(KEY_PASSWORD, v?.let(::encrypt)).apply()

    var token: String?
        get() = decrypt(prefs.getString(KEY_TOKEN, null))
        set(v) = prefs.edit().putString(KEY_TOKEN, v?.let(::encrypt)).apply()

    /** The robot's name from its connect code, shown in the app's title. */
    var robotName: String?
        get() = prefs.getString(KEY_NAME, null)
        set(v) = prefs.edit().putString(KEY_NAME, v).apply()

    /**
     * The id of the robot this phone signed in to (its status shows it; public, so not encrypted). A different robot at
     * the home address gets neither the token nor the password. Null = not signed in yet.
     */
    var robotId: String?
        get() = prefs.getString(KEY_ROBOT_ID, null)
        set(v) = prefs.edit().putString(KEY_ROBOT_ID, v).apply()

    /** The user's own relay (from the robot's connect code); null = home Wi-Fi or VPN only. */
    var relayUrl: String?
        get() = prefs.getString(KEY_RELAY, null)
        set(v) = prefs.edit().putString(KEY_RELAY, v).apply()

    /** The relay's key, encrypted like the password. */
    var relayKey: String?
        get() = decrypt(prefs.getString(KEY_RELAY_KEY, null))
        set(v) = prefs.edit().putString(KEY_RELAY_KEY, v?.let(::encrypt)).apply()

    /** "auto" (home Wi-Fi when the robot answers there, else the relay), "home" or "away". */
    var connection: String
        get() = prefs.getString(KEY_CONNECTION, "auto") ?: "auto"
        set(v) = prefs.edit().putString(KEY_CONNECTION, v).apply()

    // ---- the app's own updates ----

    /** "Check for updates" in Settings: once a day the app asks GitHub for the newest version. */
    var checkUpdates: Boolean
        get() = prefs.getBoolean(KEY_CHECK_UPDATES, true)
        set(v) = prefs.edit().putBoolean(KEY_CHECK_UPDATES, v).apply()

    /** When GitHub was last asked (wall clock, ms). */
    var lastUpdateCheck: Long
        get() = prefs.getLong(KEY_LAST_CHECK, 0)
        set(v) = prefs.edit().putLong(KEY_LAST_CHECK, v).apply()

    /** The newer version that check found; the app looks again at its next start instead of a day later. */
    var foundVersion: String?
        get() = prefs.getString(KEY_FOUND, null)
        set(v) = prefs.edit().putString(KEY_FOUND, v).apply()

    /** "Skip this version": no card and no dot for it, until a newer one comes. */
    var skippedVersion: String?
        get() = prefs.getString(KEY_SKIPPED, null)
        set(v) = prefs.edit().putString(KEY_SKIPPED, v).apply()

    /** "Later": the Home card stays hidden until then (wall clock, ms). */
    var updateLaterUntil: Long
        get() = prefs.getLong(KEY_LATER, 0)
        set(v) = prefs.edit().putLong(KEY_LATER, v).apply()

    /** The version that ran last time, so the first start after an update can say "Updated to x". */
    var lastRunVersion: String?
        get() = prefs.getString(KEY_LAST_RUN, null)
        set(v) = prefs.edit().putString(KEY_LAST_RUN, v).apply()

    /** The notes of the version that was downloaded, shown once after it is installed. */
    var downloadedNotes: String?
        get() = prefs.getString(KEY_NOTES, null)
        set(v) = prefs.edit().putString(KEY_NOTES, v).apply()
    var downloadedVersion: String?
        get() = prefs.getString(KEY_NOTES_VERSION, null)
        set(v) = prefs.edit().putString(KEY_NOTES_VERSION, v).apply()

    private fun key(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (ks.getKey(ALIAS, null) as? SecretKey)?.let { return it }
        val gen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        gen.init(
            KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build()
        )
        return gen.generateKey()
    }

    private fun encrypt(plain: String): String? = runCatching {
        val cipher = Cipher.getInstance(TRANSFORM).apply { init(Cipher.ENCRYPT_MODE, key()) }
        val sealed = cipher.iv + cipher.doFinal(plain.toByteArray(Charsets.UTF_8))
        Base64.encodeToString(sealed, Base64.NO_WRAP)
    }.getOrNull()

    // A key wiped by the system (e.g. after a backup restore to another phone) just means signing in again.
    private fun decrypt(stored: String?): String? = stored?.let {
        runCatching {
            val raw = Base64.decode(it, Base64.NO_WRAP)
            val cipher = Cipher.getInstance(TRANSFORM)
            cipher.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, raw, 0, 12))
            String(cipher.doFinal(raw, 12, raw.size - 12), Charsets.UTF_8)
        }.getOrNull()
    }

    private companion object {
        const val ALIAS = "hbetterbot_secret"
        const val TRANSFORM = "AES/GCM/NoPadding"
        const val KEY_URL = "base_url"
        const val KEY_REMEMBER = "remember_password"
        const val KEY_QUIET = "vacuum_off_while_driving"
        const val KEY_PASSWORD = "password_enc"
        const val KEY_TOKEN = "token_enc"
        const val KEY_NAME = "robot_name"
        const val KEY_ROBOT_ID = "robot_id"
        const val KEY_RELAY = "relay_url"
        const val KEY_RELAY_KEY = "relay_key_enc"
        const val KEY_CONNECTION = "connection"
        const val KEY_CHECK_UPDATES = "check_updates"
        const val KEY_LAST_CHECK = "last_update_check"
        const val KEY_FOUND = "found_version"
        const val KEY_SKIPPED = "skipped_version"
        const val KEY_LATER = "update_later_until"
        const val KEY_LAST_RUN = "last_run_version"
        const val KEY_NOTES = "downloaded_notes"
        const val KEY_NOTES_VERSION = "downloaded_version"
        const val KEY_PICTURES = "pictures_folder"
        const val KEY_VIDEOS = "videos_folder"
    }
}
