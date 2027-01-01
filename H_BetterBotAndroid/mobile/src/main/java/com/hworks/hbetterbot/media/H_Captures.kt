package com.hworks.hbetterbot.media

import android.Manifest
import android.content.ContentValues
import android.content.Context
import android.content.pm.PackageManager
import android.media.MediaScannerConnection
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.os.ParcelFileDescriptor
import android.provider.DocumentsContract
import android.provider.MediaStore
import com.hworks.hbetterbot.data.H_Store
import java.io.File
import java.io.FileNotFoundException
import java.io.IOException
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/**
 * Where pictures and videos of the robot's camera go. By default an "H Better Bot" folder in the phone's Pictures and
 * Movies, where the gallery finds them; the user can pick another folder for each in Settings.
 */
class H_Captures(private val context: Context, private val store: H_Store) {

    enum class Kind(val mime: String, val ext: String, val publicDir: String) {
        Picture("image/jpeg", "jpg", Environment.DIRECTORY_PICTURES),
        Video("video/mp4", "mp4", Environment.DIRECTORY_MOVIES),
    }

    /** A new file being written. [label] is the folder as the user sees it; [fellBack]: the picked folder failed. */
    class Target internal constructor(
        val kind: Kind, val label: String, val fellBack: Boolean,
        internal val uri: Uri?, internal val file: File?, internal val pending: Boolean,
    )

    fun picked(kind: Kind): String? = if (kind == Kind.Picture) store.picturesFolder else store.videosFolder

    /** The folder as Settings shows it: "Pictures/H Better Bot", or the picked folder's path on the phone. */
    fun folderLabel(kind: Kind): String = picked(kind)?.let { treeLabel(Uri.parse(it)) } ?: defaultLabel(kind)

    private fun defaultLabel(kind: Kind) = "${kind.publicDir}/$FOLDER"

    /** Android 8 and 9 need the storage permission to write into Pictures or Movies (not into a picked folder). */
    fun needsPermission(kind: Kind): Boolean = Build.VERSION.SDK_INT < 29 && picked(kind) == null &&
        context.checkSelfPermission(Manifest.permission.WRITE_EXTERNAL_STORAGE) != PackageManager.PERMISSION_GRANTED

    /** Remembers a picked folder (null = back to the default) and keeps the right to write there across restarts. */
    fun setFolder(kind: Kind, tree: Uri?) {
        val flags = android.content.Intent.FLAG_GRANT_READ_URI_PERMISSION or android.content.Intent.FLAG_GRANT_WRITE_URI_PERMISSION
        val old = picked(kind)
        if (tree != null) context.contentResolver.takePersistableUriPermission(tree, flags)
        if (kind == Kind.Picture) store.picturesFolder = tree?.toString() else store.videosFolder = tree?.toString()
        // the other kind may still use the old folder; give it up only when nothing does
        if (old != null && old != tree?.toString() && old != picked(Kind.Picture) && old != picked(Kind.Video)) {
            runCatching { context.contentResolver.releasePersistableUriPermission(Uri.parse(old), flags) }
        }
    }

    /** Saves one camera picture as the robot sent it. Blocking: call it off the main thread. */
    fun savePicture(jpeg: ByteArray): Target {
        val target = create(Kind.Picture)
        try {
            open(target).use { pfd -> ParcelFileDescriptor.AutoCloseOutputStream(pfd).use { it.write(jpeg) } }
        } catch (e: Exception) {
            discard(target)
            throw e
        }
        finish(target)
        return target
    }

    /** A new empty file named after the time, in the picked folder or the default one. */
    fun create(kind: Kind): Target {
        val name = "H Better Bot " + SimpleDateFormat("yyyy-MM-dd HH.mm.ss", Locale.US).format(Date()) + "." + kind.ext
        val tree = picked(kind)?.let(Uri::parse)
        if (tree != null) {
            val doc = try {
                DocumentsContract.createDocument(
                    context.contentResolver,
                    DocumentsContract.buildDocumentUriUsingTree(tree, DocumentsContract.getTreeDocumentId(tree)),
                    kind.mime, name,
                )
            } catch (e: Exception) {
                null // the folder was deleted or its permission taken back: the default folder takes it
            }
            if (doc != null) return Target(kind, treeLabel(tree), false, doc, null, false)
        }
        val fellBack = tree != null
        if (Build.VERSION.SDK_INT >= 29) {
            val values = ContentValues().apply {
                put(MediaStore.MediaColumns.DISPLAY_NAME, name)
                put(MediaStore.MediaColumns.MIME_TYPE, kind.mime)
                put(MediaStore.MediaColumns.RELATIVE_PATH, "${kind.publicDir}/$FOLDER")
                put(MediaStore.MediaColumns.IS_PENDING, 1)
            }
            val collection = if (kind == Kind.Picture) MediaStore.Images.Media.EXTERNAL_CONTENT_URI else MediaStore.Video.Media.EXTERNAL_CONTENT_URI
            val uri = context.contentResolver.insert(collection, values) ?: throw IOException("the phone's storage refused a new file")
            return Target(kind, defaultLabel(kind), fellBack, uri, null, true)
        }
        @Suppress("DEPRECATION")
        val dir = File(Environment.getExternalStoragePublicDirectory(kind.publicDir), FOLDER)
        if (!dir.isDirectory && !dir.mkdirs()) throw IOException("can't make the folder ${defaultLabel(kind)}")
        // two in the same second: the second one gets " (2)" (MediaStore and the folder picker do that by themselves)
        var file = File(dir, name)
        var n = 2
        while (file.exists()) file = File(dir, name.substringBeforeLast('.') + " (${n++})." + kind.ext)
        return Target(kind, defaultLabel(kind), fellBack, null, file, false)
    }

    fun open(target: Target): ParcelFileDescriptor = when {
        target.uri != null -> context.contentResolver.openFileDescriptor(target.uri, "rw") ?: throw FileNotFoundException(target.uri.toString())
        else -> ParcelFileDescriptor.open(target.file!!, ParcelFileDescriptor.MODE_READ_WRITE or ParcelFileDescriptor.MODE_CREATE or ParcelFileDescriptor.MODE_TRUNCATE)
    }

    /** Makes a written file visible in the gallery. */
    fun finish(target: Target) {
        if (target.pending && target.uri != null) {
            context.contentResolver.update(target.uri, ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }, null, null)
        }
        target.file?.let { MediaScannerConnection.scanFile(context, arrayOf(it.path), arrayOf(target.kind.mime), null) }
    }

    /** Removes a file that could not be written to the end. */
    fun discard(target: Target) {
        runCatching {
            when {
                target.file != null -> target.file.delete()
                target.pending -> context.contentResolver.delete(target.uri!!, null, null)
                target.uri != null -> DocumentsContract.deleteDocument(context.contentResolver, target.uri)
            }
        }
    }

    /** "primary:DCIM/Robot" -> "DCIM/Robot"; a folder on a card keeps the card's name in front. */
    private fun treeLabel(tree: Uri): String {
        val id = runCatching { DocumentsContract.getTreeDocumentId(tree) }.getOrNull() ?: return tree.toString()
        val volume = id.substringBefore(':')
        val path = id.substringAfter(':', "")
        return when {
            volume == "primary" -> path.ifEmpty { "Phone storage" }
            path.isEmpty() -> volume
            else -> "$volume/$path"
        }
    }

    companion object {
        const val FOLDER = "H Better Bot"
    }
}
