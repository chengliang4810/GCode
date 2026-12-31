package dev.gcode.mobile

import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.Settings
import androidx.compose.foundation.layout.heightIn
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.core.content.FileProvider
import kotlinx.coroutines.*
import org.json.JSONObject
import java.io.File
import java.io.InputStream
import java.net.URL
import javax.net.ssl.HttpsURLConnection

private val versionPattern = Regex("""(\d+)\.(\d+)\.(\d+)(-beta)?""")

internal fun newerVersion(candidate: String, current: String): Boolean {
    fun parts(value: String): List<Int> {
        val groups = requireNotNull(versionPattern.matchEntire(value)).groupValues
        return groups.slice(1..3).map(String::toInt) + if (groups[4].isEmpty()) 1 else 0
    }
    return parts(candidate).zip(parts(current)).firstOrNull { it.first != it.second }
        ?.let { it.first > it.second } ?: false
}

internal data class Update(val version: String, val size: Long, val url: String)

internal fun parseUpdate(json: JSONObject, current: String, repository: String): Update? {
    require(!json.getBoolean("draft") && !json.getBoolean("prerelease"))
    val tag = json.getString("tag_name")
    require(tag.startsWith("v"))
    val version = tag.drop(1)
    if (!newerVersion(version, current)) return null
    val name = "gcode-$version.apk"
    val url = "https://github.com/$repository/releases/download/$tag/$name"
    val assets = json.getJSONArray("assets")
    val asset = (0 until assets.length()).map(assets::getJSONObject).single { it.getString("name") == name }
    require(asset.getString("browser_download_url") == url)
    val size = asset.getLong("size")
    require(size in 1..536870912L)
    return Update(version, size, url)
}

private fun <T> fetch(url: String, read: (InputStream) -> T): T {
    val connection = URL(url).openConnection() as HttpsURLConnection
    try {
        connection.connectTimeout = 15000
        connection.readTimeout = 30000
        connection.useCaches = false
        check(connection.responseCode == 200)
        return connection.inputStream.use(read)
    } finally {
        connection.disconnect()
    }
}

@Suppress("DEPRECATION")
private fun Context.validUpdate(file: File, update: Update): Boolean {
    if (file.length() != update.size) return false
    val flags = PackageManager.GET_SIGNING_CERTIFICATES
    val apk = packageManager.getPackageArchiveInfo(file.path, flags) ?: return false
    val installed = packageManager.getPackageInfo(packageName, flags)
    val signers = installed.signingInfo?.apkContentsSigners?.toSet() ?: return false
    return apk.packageName == packageName && apk.versionName == update.version &&
        apk.longVersionCode > installed.longVersionCode && signers.isNotEmpty() &&
        apk.signingInfo?.apkContentsSigners?.toSet() == signers
}

private suspend fun Context.prepareUpdate(update: Update, progress: (Int) -> Unit): File {
    val dir = File(cacheDir, "updates").apply { mkdirs() }
    val apk = File(dir, "update.apk")
    if (validUpdate(apk, update)) return apk
    apk.delete()
    val part = File.createTempFile("download", ".apk", dir)
    val job = currentCoroutineContext()
    try {
        fetch(update.url) { input ->
            part.outputStream().use { output ->
                val buffer = ByteArray(65536)
                var total = 0L
                while (true) {
                    job.ensureActive()
                    val n = input.read(buffer)
                    if (n < 0) break
                    total += n
                    check(total <= update.size)
                    output.write(buffer, 0, n)
                    progress((100 * total / update.size).toInt())
                }
            }
        }
        job.ensureActive()
        require(validUpdate(part, update))
        check(part.renameTo(apk))
        return apk
    } finally {
        part.delete()
    }
}

@Composable
internal fun AppUpdateSection() {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var update by remember { mutableStateOf<Update?>(null) }
    var busy by remember { mutableStateOf<String?>(null) }
    var message by remember { mutableStateOf<String?>(null) }
    var authorize by remember { mutableStateOf(false) }
    val target = update
    fun runAction() {
        if (busy != null) return
        busy = if (target == null) "正在检查…" else "正在准备安装包…"
        scope.launch {
            try {
                if (target == null) {
                    update = withContext(Dispatchers.IO) {
                        val repo = BuildConfig.REPOSITORY
                        fetch("https://api.github.com/repos/$repo/releases/latest") {
                            parseUpdate(JSONObject(it.bufferedReader().readText()), BuildConfig.VERSION_NAME, repo)
                        }
                    }
                    if (update == null) message = "当前已是最新版本"
                } else {
                    val apk = withContext(Dispatchers.IO) {
                        context.prepareUpdate(target) { busy = "正在下载 $it%" }
                    }
                    if (!context.packageManager.canRequestPackageInstalls()) {
                        authorize = true
                    } else {
                        busy = "正在校验…"
                        require(withContext(Dispatchers.IO) { context.validUpdate(apk, target) })
                        val uri = FileProvider.getUriForFile(context, "${context.packageName}.updates", apk)
                        context.startActivity(Intent(Intent.ACTION_VIEW)
                            .setDataAndType(uri, "application/vnd.android.package-archive")
                            .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION))
                    }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                message = when {
                    target == null -> "无法获取发布信息，请检查网络后重试。"
                    e is IllegalArgumentException -> "安装包版本或签名不匹配，无法覆盖安装。"
                    else -> "无法下载或打开安装包，请检查网络和可用空间后重试。"
                }
            } finally {
                busy = null
            }
        }
    }
    IosSection("关于此应用") {
        IosRow { T("GCode ${BuildConfig.VERSION_NAME}" + if (BuildConfig.DEBUG) "（调试版）" else "") }
        IosRow(Modifier.heightIn(min = 48.dp), onClick = if (busy == null) ::runAction else null, separator = false) {
            T(busy ?: target?.let { "下载并安装 ${it.version}（${it.size / 1048576} MB）" } ?: "检查更新", color = Theme.accent)
        }
    }
    message?.let { IosAlert("版本更新", it, listOf(AlertButton("好") { message = null }), onDismiss = { message = null }) }
    if (authorize) IosAlert("允许安装更新？", "请在系统设置中允许 GCode 安装应用，返回后再次点击安装。", listOf(
        AlertButton("取消", AlertButton.Role.Cancel) { authorize = false },
        AlertButton("打开设置") {
            authorize = false
            try {
                context.startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:${context.packageName}")))
            } catch (_: android.content.ActivityNotFoundException) {
                message = "请在系统设置中手动允许安装未知应用。"
            }
        }
    ), onDismiss = { authorize = false })
}
