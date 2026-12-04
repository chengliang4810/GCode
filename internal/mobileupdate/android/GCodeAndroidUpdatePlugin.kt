package dev.mygo

import android.content.ContentProvider
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.database.Cursor
import android.database.MatrixCursor
import android.net.Uri
import android.os.Build
import android.os.ParcelFileDescriptor
import android.provider.OpenableColumns
import android.provider.Settings
import org.json.JSONObject
import java.io.File
import java.io.FileNotFoundException
import java.util.concurrent.Executors

private const val APK = "update.apk"
private const val APK_TYPE = "application/vnd.android.package-archive"
private val temporaryAPK = Regex("download-[0-9]+\\.apk")

private fun directory(context: Context) = File(context.cacheDir, "gcode-update")
private fun authority(context: Context) = context.packageName + ".gcode-updates"

class GCodeAndroidUpdatePlugin : MyGoPlugin {
    private val worker = Executors.newSingleThreadExecutor()

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        val context = PluginHost.context
        val dir = directory(context)
        when (method) {
            "directory" -> {
                if (dir.isDirectory || dir.mkdirs()) reply.success(dir.absolutePath)
                else reply.failure(PluginFailure("UpdateStorage"))
            }
            "verify" -> {
                val file = args.optString("file")
                if (!temporaryAPK.matches(file)) {
                    reply.failure(PluginFailure("InvalidAPK"))
                    return
                }
                worker.execute {
                    if (valid(context, File(dir, file), args.optString("version"))) reply.success(null)
                    else reply.failure(PluginFailure("InvalidAPK"))
                }
            }
            "install" -> {
                val activity = PluginHost.activity
                if (activity == null || activity.isFinishing || !activity.hasWindowFocus()) {
                    reply.failure(PluginFailure("InstallerUnavailable"))
                    return
                }
                worker.execute {
                    val verified = valid(context, File(dir, APK), args.optString("version"))
                    activity.runOnUiThread {
                        if (verified && PluginHost.activity === activity && !activity.isFinishing) {
                            requestInstall(context, reply)
                        } else {
                            reply.failure(PluginFailure(if (verified) "InstallerUnavailable" else "InvalidAPK"))
                        }
                    }
                }
            }
            else -> reply.failure(PluginFailure("NoMethod"))
        }
    }

    private fun requestInstall(context: Context, reply: PluginReply) {
        try {
            if (Build.VERSION.SDK_INT >= 26 && !context.packageManager.canRequestPackageInstalls()) {
                val intent = Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:" + context.packageName))
                PluginHost.startForResult(intent) { _, _ ->
                    if (context.packageManager.canRequestPackageInstalls()) launchInstaller(context, reply)
                    else reply.failure(PluginFailure("InstallPermission"))
                }
            } else {
                launchInstaller(context, reply)
            }
        } catch (_: Exception) {
            reply.failure(PluginFailure("InstallerUnavailable"))
        }
    }

    private fun launchInstaller(context: Context, reply: PluginReply) {
        val activity = PluginHost.activity
        if (activity == null || activity.isFinishing) {
            reply.failure(PluginFailure("InstallerUnavailable"))
            return
        }
        val uri = Uri.Builder().scheme("content").authority(authority(context)).appendPath(APK).build()
        try {
            activity.startActivity(Intent(Intent.ACTION_VIEW)
                .setDataAndType(uri, APK_TYPE)
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION))
            reply.success(null)
        } catch (_: Exception) {
            reply.failure(PluginFailure("InstallerUnavailable"))
        }
    }

    @Suppress("DEPRECATION")
    private fun valid(context: Context, apk: File, version: String): Boolean = runCatching {
        if (!apk.isFile || version.isEmpty()) return false
        val pm = context.packageManager
        val flags = if (Build.VERSION.SDK_INT >= 28) PackageManager.GET_SIGNING_CERTIFICATES else PackageManager.GET_SIGNATURES
        val installed = pm.getPackageInfo(context.packageName, flags)
        val update = pm.getPackageArchiveInfo(apk.absolutePath, flags) ?: return false
        if (update.packageName != installed.packageName ||
            update.versionName != version || update.versionName == installed.versionName) return false
        val newCode = if (Build.VERSION.SDK_INT >= 28) update.longVersionCode else update.versionCode.toLong()
        val currentCode = if (Build.VERSION.SDK_INT >= 28) installed.longVersionCode else installed.versionCode.toLong()
        val signer = if (Build.VERSION.SDK_INT >= 28) installed.signingInfo?.apkContentsSigners else installed.signatures
        val updateSigner = if (Build.VERSION.SDK_INT >= 28) update.signingInfo?.apkContentsSigners else update.signatures
        newCode >= currentCode && !signer.isNullOrEmpty() && signer.toSet() == updateSigner?.toSet()
    }.getOrDefault(false)
}

// Grants the Android installer read access only to the verified staged APK.
class GCodeUpdateProvider : ContentProvider() {
    override fun onCreate() = true

    private fun file(uri: Uri): File {
        val owner = context ?: throw FileNotFoundException()
        if (uri.authority != authority(owner) || uri.path != "/$APK") throw FileNotFoundException()
        return File(directory(owner), APK)
    }

    override fun openFile(uri: Uri, mode: String): ParcelFileDescriptor {
        if (mode != "r") throw FileNotFoundException()
        return ParcelFileDescriptor.open(file(uri), ParcelFileDescriptor.MODE_READ_ONLY)
    }

    override fun getType(uri: Uri) = if (uri.path == "/$APK") APK_TYPE else null

    override fun query(uri: Uri, projection: Array<out String>?, selection: String?,
                       selectionArgs: Array<out String>?, sortOrder: String?): Cursor {
        val apk = file(uri)
        val columns = projection ?: arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE)
        return MatrixCursor(columns).apply {
            if (apk.isFile) addRow(columns.map {
                when (it) {
                    OpenableColumns.DISPLAY_NAME -> APK
                    OpenableColumns.SIZE -> apk.length()
                    else -> null
                }
            })
        }
    }

    override fun insert(uri: Uri, values: ContentValues?): Uri? = throw UnsupportedOperationException()
    override fun update(uri: Uri, values: ContentValues?, selection: String?, selectionArgs: Array<out String>?): Int =
        throw UnsupportedOperationException()
    override fun delete(uri: Uri, selection: String?, selectionArgs: Array<out String>?): Int = throw UnsupportedOperationException()
}
