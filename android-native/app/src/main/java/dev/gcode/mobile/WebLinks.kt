package dev.gcode.mobile

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Toast
import androidx.compose.foundation.gestures.*
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.text.*
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.text.font.FontWeight

internal class WebLinks(private val context: Context, val computer: ((String) -> Unit)?) : UriHandler {
    var menu by mutableStateOf<String?>(null)

    override fun openUri(uri: String) = launch(uri, true)

    fun launch(raw: String, inside: Boolean) {
        val url = webAddress(raw) ?: return
        val intent = Intent(Intent.ACTION_VIEW, Uri.parse(url).normalizeScheme()).apply {
            if (inside) {
                putExtras(Bundle().apply { putBinder("android.support.customtabs.extra.SESSION", null) })
                putExtra("androidx.browser.customtabs.extra.SHARE_STATE", 1)
                putExtra("android.support.customtabs.extra.ENABLE_URLBAR_HIDING", true)
            }
        }
        try {
            context.startActivity(intent)
        } catch (_: Exception) {
            Toast.makeText(context, "无法打开网页", Toast.LENGTH_SHORT).show()
        }
    }
}

@Composable
internal fun WebLinks.Menu() {
    val address = menu ?: return
    val clipboard = androidx.compose.ui.platform.LocalContext.current.getSystemService(android.content.ClipboardManager::class.java)
    IosConfirmationDialog("网页链接", address.take(160), buildList {
        add(AlertButton("用外部浏览器打开") { launch(address, false) })
        computer?.let { open -> add(AlertButton("在电脑上打开") { open(address) }) }
        add(AlertButton("复制链接") { clipboard.setPrimaryClip(android.content.ClipData.newPlainText("网页链接", address)) })
    }) { menu = null }
}

@Composable
internal fun WebText(
    text: AnnotatedString, modifier: Modifier = Modifier, fontSize: TextUnit = TextUnit.Unspecified,
    fontWeight: FontWeight? = null, color: androidx.compose.ui.graphics.Color = androidx.compose.ui.graphics.Color.Unspecified
) {
    val links = LocalUriHandler.current as? WebLinks
    var layout by remember { mutableStateOf<TextLayoutResult?>(null) }
    val gestures = if (links == null || !text.hasLinkAnnotations(0, text.length)) Modifier else
        Modifier.pointerInput(links, text) {
            awaitEachGesture {
                val down = awaitFirstDown(false, PointerEventPass.Initial)
                val result = layout ?: return@awaitEachGesture
                val index = result.getOffsetForPosition(down.position)
                if (index >= text.length || !result.getBoundingBox(index).contains(down.position)) return@awaitEachGesture
                val link = text.getLinkAnnotations(index, index + 1).firstOrNull()?.item as? LinkAnnotation.Url
                    ?: return@awaitEachGesture
                val finished = withTimeoutOrNull(viewConfiguration.longPressTimeoutMillis) {
                    do {
                        val change = awaitPointerEvent(PointerEventPass.Initial).changes.first()
                    } while (change.pressed && !change.isConsumed &&
                        (change.position - down.position).getDistance() < viewConfiguration.touchSlop)
                    true
                }
                if (finished == null) {
                    links.menu = link.url
                    do {
                        val event = awaitPointerEvent(PointerEventPass.Initial)
                        event.changes.forEach { it.consume() }
                    } while (event.changes.any { it.pressed })
                }
            }
        }
    Text(text, modifier.then(gestures), fontSize = fontSize, fontWeight = fontWeight, color = color, onTextLayout = { layout = it })
}

@Composable
internal fun StaticHtml(source: String) {
    // A document preview must never fetch adjacent project files or contact a site.
    val policy = """<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'"><meta name="viewport" content="width=device-width, initial-scale=1">"""
    key(source) {
        AndroidView(factory = { context ->
            WebView(context).apply {
                settings.apply {
                    javaScriptEnabled = false
                    allowContentAccess = false
                    allowFileAccess = false
                    blockNetworkLoads = true
                    setSupportZoom(true)
                    builtInZoomControls = true
                    displayZoomControls = false
                }
                isSaveEnabled = false
                webViewClient = object : WebViewClient() {
                    override fun shouldOverrideUrlLoading(view: WebView, request: android.webkit.WebResourceRequest) = true
                }
                loadDataWithBaseURL("https://preview.invalid/", policy + source, "text/html", "utf-8", null)
            }
        }, modifier = Modifier.fillMaxSize(), onRelease = { it.stopLoading(); it.destroy() })
    }
}
