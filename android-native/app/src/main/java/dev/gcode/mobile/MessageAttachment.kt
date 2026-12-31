package dev.gcode.mobile

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import hostkit.Client
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import org.json.JSONObject

internal data class MessagePicture(val ref: String, val width: Int, val height: Int)

internal fun JSONObject.messagePicture(): MessagePicture? {
    if (optString("Role") != "attachment") return null
    val image = optJSONObject("Picture") ?: return null
    val ref = image.optString("Ref")
    val width = image.optInt("Width")
    val height = image.optInt("Height")
    if (ref.isBlank() || width <= 0 || height <= 0) return null
    return MessagePicture(ref, width, height)
}

@Composable
internal fun MessageAttachment(message: JSONObject, preview: (String) -> Unit) {
    val picture = message.messagePicture()
    val title = message.optString("Text").ifBlank { if (picture == null) "附件" else "图片" }
    val action = if (picture == null) Modifier else Modifier
        .heightIn(min = Theme.Spacing.action)
        .clickable(role = Role.Button, onClickLabel = "查看图片") { preview(picture.ref) }
    Row(
        Modifier.fillMaxWidth().then(action).padding(vertical = Theme.Spacing.compact),
        horizontalArrangement = Arrangement.spacedBy(Theme.Spacing.inline),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Sym(if (picture == null) "paperclip" else "photo", tint = Theme.Text.detail)
        Column(Modifier.weight(1f)) {
            T(title, IosFont.subheadline, Theme.Text.primary, maxLines = 2)
            if (picture != null) {
                T("${picture.width} × ${picture.height}", IosFont.caption, Theme.Text.detail)
            }
        }
        if (picture != null) Disclosure()
    }
}

// 横屏或流式更新可能把来源行移出 LazyColumn 的可见区域。
@Composable
internal fun rememberPicturePreview(host: Client, session: String, rows: List<JSONObject>): (String) -> Unit {
    var selected by remember(host, session) { mutableStateOf<String?>(null) }
    selected?.let { ref ->
        val current = rows.firstOrNull { it.messagePicture()?.ref == ref }
        if (current == null) {
            SideEffect { selected = null }
        } else {
            val close = { selected = null }
            FullScreenCover(true, close, inPage = true) {
                PicturePreview(host, current.optString("Text").ifBlank { "图片" }, ref, close)
            }
        }
    }
    return { selected = it }
}

@Composable
private fun PicturePreview(host: Client, title: String, ref: String, close: () -> Unit) {
    var attempt by remember { mutableIntStateOf(0) }
    Column(Modifier.fillMaxSize().background(Theme.Surface.background).safeDrawingPadding()) {
        NavBar(title = { NavTitle(title) }, leading = { FloatingAction("xmark", "关闭图片", close) })
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
            key(host, ref, attempt) {
                var photo by remember { mutableStateOf<Bitmap?>(null) }
                var failed by remember { mutableStateOf(false) }
                val request = remember { host.prepareResource(ref) }
                DisposableEffect(request) {
                    onDispose { request.cancel() }
                }
                LaunchedEffect(request) {
                    try {
                        photo = withContext(Dispatchers.IO) {
                            val bytes = request.load()
                            ensureActive()
                            decodePicture(bytes)
                        }
                    } catch (e: CancellationException) {
                        throw e
                    } catch (_: Exception) {
                        failed = true
                    }
                }
                val bitmap = photo
                when {
                    bitmap != null -> ImageViewer(bitmap, title, close)
                    failed -> ContentUnavailable(
                        "图片加载失败", modifier = Modifier.verticalScroll(rememberScrollState()),
                    ) {
                        BorderedButton("重试", Modifier.heightIn(min = Theme.Spacing.action)) { attempt++ }
                    }
                    else -> Spinner(Modifier.semantics { contentDescription = "正在加载图片" })
                }
            }
        }
    }
}
