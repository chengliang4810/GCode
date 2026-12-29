package dev.gcode.mobile

import android.annotation.SuppressLint
import android.view.ViewGroup.LayoutParams
import android.webkit.RenderProcessGoneDetail
import android.webkit.WebChromeClient
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.layout.*
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import hostkit.Client
import hostkit.Hostkit
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONObject

@Composable
internal fun ConversationVisual(host: Client, message: JSONObject) {
    val ref = message.optString("VisualRef")
    val title = message.optString("Text")
    val dark = LocalDark.current
    var revision by remember(host, ref) { mutableIntStateOf(0) }
    Column(Modifier.fillMaxWidth()) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(title, Modifier.weight(1f), style = IosFont.subheadline.semibold,
                maxLines = 1, overflow = TextOverflow.Ellipsis)
            NavGroupIcon("arrow.clockwise", contentDescription = "重新加载页面") { revision++ }
        }
        key(host, ref, dark, revision) {
            var page by remember { mutableStateOf<String?>(null) }
            var failed by remember { mutableStateOf(false) }
            var height by remember { mutableIntStateOf(message.optInt("VisualHeight", 360).coerceIn(80, 4096)) }
            LaunchedEffect(Unit) {
                try {
                    page = withContext(Dispatchers.IO) { host.visualPage(ref, dark).decodeToString() }
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    failed = true
                }
            }
            Box(Modifier.fillMaxWidth().height(height.dp), contentAlignment = Alignment.Center) {
                val document = page
                when {
                    failed -> Text("页面无法加载", color = Theme.Palette.mutedForeground)
                    document == null -> CircularProgressIndicator()
                    else -> VisualPage(document, title, { height = it }, { failed = true })
                }
            }
        }
    }
}

@SuppressLint("SetJavaScriptEnabled")
@Composable
private fun VisualPage(document: String, title: String, resize: (Int) -> Unit, failed: () -> Unit) {
    AndroidView(
        modifier = Modifier.fillMaxSize(),
        factory = { context ->
            WebView(context).apply {
                // WRAP_CONTENT makes Chromium compute a zero-height percentage viewport.
                layoutParams = LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT)
                contentDescription = title
                isSaveEnabled = false
                settings.apply {
                    allowContentAccess = false
                    allowFileAccess = false
                    blockNetworkLoads = true
                    javaScriptEnabled = true
                    domStorageEnabled = false
                    javaScriptCanOpenWindowsAutomatically = false
                }
                webChromeClient = object : WebChromeClient() {
                    override fun onReceivedTitle(view: WebView, title: String?) {
                        val height = Hostkit.visualHeight(title.orEmpty()).toInt()
                        if (height > 0) resize(height)
                    }
                }
                webViewClient = object : WebViewClient() {
                    override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest) =
                        request.url.toString() !in setOf("about:blank", "about:srcdoc")

                    override fun onRenderProcessGone(view: WebView, detail: RenderProcessGoneDetail): Boolean {
                        failed()
                        return true
                    }
                }
                loadDataWithBaseURL("https://visual.invalid/", document, "text/html", "utf-8", null)
            }
        },
        onRelease = { it.stopLoading(); it.destroy() },
    )
}
