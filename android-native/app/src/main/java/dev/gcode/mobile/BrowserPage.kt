package dev.gcode.mobile

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import java.net.URI
import org.json.JSONArray
import org.json.JSONObject
import kotlin.math.min

internal const val browserPermissionDenied = "此设备未获浏览器访问权限"
private val browserMessages = listOf(
    "页面已变化，请刷新画面后再操作", "浏览器操作结果未知，请先核对当前页面，避免重复提交",
    "请先取消固定标签页", "此标签页已由用户接管", browserPermissionDenied,
    "宿主没有桌面浏览器", "会话或标签页不存在", "浏览器操作过于频繁"
)

internal fun browserMessage(detail: String?, fallback: String): String =
    browserMessages.firstOrNull { detail?.contains(it) == true } ?: fallback

internal fun webAddress(value: String): String? {
    val url = value.trim()
    val uri = runCatching { URI(url) }.getOrNull() ?: return null
    return url.takeIf {
        (uri.scheme.equals("http", true) || uri.scheme.equals("https", true)) && !uri.host.isNullOrEmpty() &&
            !uri.rawAuthority.endsWith(':') && url.toByteArray().size <= 8192 &&
            uri.rawUserInfo == null && uri.port in -1..65535 && uri.port != 0
    }
}

internal fun browserAddress(value: String): String? {
    val address = value.trim()
    if (address.isBlank() || "://" in address) return webAddress(address)
    val host = runCatching { URI("https://$address").host }.getOrNull() ?: return null
    val scheme = if (host.equals("localhost", true) || host.startsWith("127.") || host == "[::1]") "http" else "https"
    return webAddress("$scheme://$address")
}

internal data class PageKey(val id: String, val revision: ULong)

internal class FrameRequest(val key: PageKey, val previous: String, val acknowledged: Long)

internal class PageFrame<T : Any>(val request: FrameRequest, val tag: String, data: ByteArray?, decode: (ByteArray) -> T) {
    val image = if (data == null || data.isEmpty()) null else decode(data)
}

// 每个 RemoteBrowser 只属于一个连接和会话，且只保留当前页面的一帧。
internal class BrowserFrames<T : Any> {
    private var frame by mutableStateOf<PageFrame<T>?>(null)
    val scroll = BrowserScroll()

    private fun current(key: PageKey) = frame?.takeIf { it.request.key == key }
    fun image(key: PageKey) = current(key)?.image
    fun request(key: PageKey) = FrameRequest(key, current(key)?.tag.orEmpty(), scroll.acknowledged)

    fun accept(next: PageFrame<T>): Boolean {
        val request = next.request
        if (next.image == null) {
            if (request.previous.isEmpty() || next.tag != request.previous || current(request.key)?.tag != next.tag) return false
        } else {
            require(next.tag.isNotBlank())
            frame = next
        }
        scroll.frameReceived(request.acknowledged)
        return true
    }

    fun clear() { frame = null }
}

// hostkit 的终端行只投影了项目，没有所属对话。候选项必须由用户明确选择。
internal fun terminalBrowserSessions(snapshot: JSONObject, terminal: String): List<JSONObject> {
    val row = snapshot.rows("Terminals").singleOrNull { it.optString("ID") == terminal } ?: return emptyList()
    if (row.isNull("Project")) return emptyList()
    val project = row.getString("Project")
    return snapshot.rows("Sessions").filter {
        !it.optBoolean("Archived") && !it.isNull("ID") && it.optString("ID").isNotBlank() &&
            !it.isNull("Project") && it.getString("Project") == project
    }
}

internal data class BrowserAddress(val url: String, val target: PageKey? = null)

internal class BrowserInputs {
    val drafts = mutableStateMapOf<PageKey, String>()
    var editor by mutableStateOf<BrowserAddress?>(null)
    var pending by mutableStateOf<BrowserAddress?>(null)
        private set
    var attempted by mutableStateOf<BrowserAddress?>(null)
        private set

    fun queue(address: BrowserAddress) {
        pending = address
        attempted = null
    }

    // 调用 hostkit 前先消费。即便请求被取消或结果未知，也只能由用户再次打开。
    fun takePending(): BrowserAddress? {
        val address = pending ?: return null
        pending = null
        attempted = address
        return address
    }

    fun clearAddress() {
        pending = null
        attempted = null
    }

    fun reconcile(pages: List<BrowserTab>) {
        for (key in drafts.keys.toList()) {
            if (pages.none { it.key == key && it.ready }) drafts.remove(key)
        }
        fun stale(address: BrowserAddress?) = address?.target?.let { key -> pages.none { it.key == key } } == true
        if (stale(editor)) editor = null
        if (stale(pending)) pending = null
        if (stale(attempted)) attempted = null
    }

    fun clear() {
        drafts.clear()
        editor = null
        clearAddress()
    }
}

internal class BrowserScroll {
    var acknowledged = 0L
        private set
    var waiting by mutableStateOf(false)
        private set

    fun acknowledge() {
        acknowledged++
        waiting = true
    }

    fun frameReceived(startedAfter: Long) {
        if (startedAfter == acknowledged) waiting = false
    }
}

internal data class BrowserTab(
    val id: String, val revision: ULong, val url: String, val title: String, val loading: Boolean,
    val back: Boolean, val forward: Boolean, val active: Boolean,
    val automated: Boolean, val paused: Boolean, val pinned: Boolean, val error: String
) {
    constructor(j: JSONObject) : this(
        j.getString("id").also { require(it.isNotBlank()) }, j.getString("revision").toULong(),
        j.optString("url"), j.optString("title"),
        j.optBoolean("loading"), j.optBoolean("canGoBack"), j.optBoolean("canGoForward"),
        j.optBoolean("active"), j.optBoolean("automated"), j.optBoolean("paused"),
        j.optBoolean("pinned"), j.optString("error")
    )

    val label get() = title.ifBlank { url.ifBlank { "未命名页面" } }
    val needsControl get() = automated && !paused
    val key get() = PageKey(id, revision)
    val ready get() = revision != 0uL && !loading && error.isEmpty()

    fun encodeInput(input: JSONObject): String {
        require(ready && !input.has("revision") && input.has("kind"))
        return """{"revision":$revision,""" + input.toString().drop(1)
    }
}

// Android 的 JSONObject 会把超过 Long.MAX_VALUE 的数字转成 Double。
private val revisionNumber = Regex("""("revision"\s*:\s*)([0-9]+)(?=\s*[,}])""")
private fun preserveRevision(raw: String) = revisionNumber.replace(raw) { match ->
    match.groupValues[1] + "\"" + match.groupValues[2] + "\""
}

internal fun browserResult(raw: String): BrowserTab? {
    val json = JSONObject(preserveRevision(raw))
    return if (json.length() == 0) null else BrowserTab(json)
}

internal fun browserTabs(raw: String): List<BrowserTab> {
    val tabs = JSONArray(preserveRevision(raw))
    return List(tabs.length()) { BrowserTab(tabs.getJSONObject(it)) }
}

internal fun List<BrowserTab>.noteVisit(page: BrowserTab): List<BrowserTab> {
    if (page.automated || !page.ready || firstOrNull() == page || webAddress(page.url) == null) return this
    return (listOf(page) + filterNot { it.url == page.url }).take(300)
}

internal fun List<BrowserTab>.suggestions(query: String, current: String): List<BrowserTab> {
    fun bare(s: String) = s.lowercase().substringAfter("://").removePrefix("www.").removeSuffix("/")
    val term = bare(query.trim())
    val candidates = filter { it.url != current }
    if (term.isEmpty() || query == current) return candidates.take(8)
    val (first, rest) = candidates.partition { bare(it.url).startsWith(term) }
    return (first + rest.filter { bare(it.url).contains(term) || it.title.contains(query.trim(), true) }).take(8)
}

internal fun browserActivity(messages: List<JSONObject>): String? {
    for (row in messages.asReversed()) {
        if (row.optString("Role") == "user") break
        row.optJSONArray("Activity")?.let { steps ->
            for (n in steps.length() - 1 downTo 0) {
                val step = steps.getJSONObject(n)
                if (step.optBoolean("Browser") && step.optString("Status") == "running") return step.getString("ID")
            }
        }
        if (row.optBoolean("Browser") && row.optString("Status") == "running") return row.getString("ID")
    }
    return null
}

internal fun List<BrowserTab>.agentPage() = singleOrNull { it.needsControl }
    ?: firstOrNull { it.needsControl && it.active }

internal data class PageRect(val left: Float, val top: Float, val width: Float, val height: Float) {
    fun pointer(x: Float, y: Float, dx: Float = 0f, dy: Float = 0f): JSONObject? {
        if (width <= 0 || height <= 0 || x !in left..left + width || y !in top..top + height) return null
        val scroll = dx != 0f || dy != 0f
        return JSONObject().put("kind", if (scroll) "scroll" else "click")
            .put("x", ((x - left) / width).coerceIn(0f, 1f).toDouble())
            .put("y", ((y - top) / height).coerceIn(0f, 1f).toDouble())
            .apply {
                if (scroll) put("dx", (-dx / width).toDouble()).put("dy", (-dy / height).toDouble())
            }
    }

    companion object {
        fun fit(w: Int, h: Int, pageW: Int, pageH: Int, zoom: Float, px: Float, py: Float): PageRect {
            val scale = min(w.toFloat() / pageW, h.toFloat() / pageH) * zoom
            val width = pageW * scale
            val height = pageH * scale
            fun start(space: Float, pan: Float) = if (space >= 0) space / 2 else (space / 2 + pan).coerceIn(space, 0f)
            return PageRect(start(w - width, px), start(h - height, py), width, height)
        }
    }
}
