package dev.gcode.mobile

import android.graphics.BitmapFactory
import androidx.compose.runtime.*
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import hostkit.Client
import kotlinx.coroutines.*
import org.json.JSONObject

internal val LocalBrowser = compositionLocalOf<RemoteBrowser?> { null }

// Owned by one paired client and one conversation. No saved state across connections.
internal class RemoteBrowser(private val host: Client, val session: String, private val scope: CoroutineScope) {
    var visible by mutableStateOf(false)
        private set
    var tabs by mutableStateOf(emptyList<BrowserTab>())
        private set
    var recent by mutableStateOf(emptyList<BrowserTab>())
        private set
    var problem by mutableStateOf("")
    var streamID by mutableIntStateOf(0)
        private set
    private var selected by mutableStateOf("")
    private var agentFirst = false
    private var active by mutableStateOf(false)
    private var operation: Job? = null
    private var pendingScroll: JSONObject? = null
    private var scrolling by mutableStateOf(false)
    private var busy by mutableStateOf(false)
    var opening by mutableStateOf(false)
        private set
    private val frames = BrowserFrames<ImageBitmap>()
    var failure by mutableStateOf("")
        private set
    val inputs = BrowserInputs()
    val current get() = tabs.find { it.id == selected }
    val interacting get() = busy || scrolling || inputs.pending != null

    fun picture(preview: Boolean): ImageBitmap? {
        if (!active || preview == visible) return null
        val page = if (preview) tabs.agentPage() else current
        return if (page != null && page.ready) frames.image(page.key) else null
    }

    fun show(agent: Boolean = false) {
        if (visible) return
        agentFirst = agent
        selected = ""
        tabs = emptyList()
        visible = true
        refresh()
    }

    fun dismiss() {
        visible = false
        stopInput()
        tabs = emptyList()
        inputs.clear()
    }

    fun resume() { active = true }
    fun pause() {
        active = false
        stopInput()
    }

    private fun clearFrame() {
        if (scrolling) {
            operation?.cancel()
            scrolling = false
        }
        frames.clear()
        pendingScroll = null
    }

    private fun stopInput() {
        operation?.cancel()
        operation = null
        busy = false
        opening = false
        scrolling = false
        streamID++
        clearFrame()
    }

    fun refresh() {
        stopInput()
        problem = ""
        failure = ""
    }

    private fun revoke() {
        clearFrame()
        inputs.clear()
        tabs = emptyList()
        selected = ""
        recent = emptyList()
        problem = ""
        failure = browserPermissionDenied
    }

    private fun update(pages: List<BrowserTab>, preview: Boolean): BrowserTab? {
        val pending = inputs.pending
        inputs.reconcile(pages)
        if (pending != null && inputs.pending == null) problem = "原标签页已变化，请重新输入网址"
        tabs = pages
        if (!preview && current == null) {
            val initial = if (agentFirst) pages.agentPage() ?: pages.singleOrNull { it.automated }
                          else pages.find { it.active } ?: pages.firstOrNull()
            selected = initial?.id.orEmpty()
        }
        val page = if (preview) pages.agentPage() else current
        if (page == null || !page.ready || frames.image(page.key) == null) clearFrame()
        if (!preview && page != null) recent = recent.noteVisit(page)
        return page
    }

    private suspend fun readTabs() = withContext(Dispatchers.IO) { browserTabs(host.browserTabs(session)) }

    private suspend fun readFrame(request: FrameRequest) = withContext(Dispatchers.IO) {
        ensureActive()
        val response = host.browserFrame(session, request.key.id, request.previous)
        ensureActive()
        PageFrame(request, response.tag, response.data) { bytes ->
            requireNotNull(BitmapFactory.decodeByteArray(bytes, 0, bytes.size)).asImageBitmap()
        }
    }

    suspend fun stream(preview: Boolean, version: Int) {
        try {
            poll(preview, version)
        } finally {
            if (version == streamID && preview != visible) clearFrame()
        }
    }

    private suspend fun poll(preview: Boolean, version: Int) {
        fun live() = version == streamID && preview != visible && active
        var page: BrowserTab? = null
        var retrying = false
        while (currentCoroutineContext().isActive && live()) {
            try {
                val target = page
                var frameError: Exception? = null
                val next = if (target != null && target.ready) try {
                    readFrame(frames.request(target.key))
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    if (!live()) return
                    if (e.message?.contains(browserPermissionDenied) == true) throw e
                    clearFrame()
                    frameError = e
                    null
                } else null
                if (!live()) return
                val rows = readTabs()
                if (!live()) return
                val latest = update(rows, preview)
                failure = ""
                if (!preview) inputs.takePending()?.let { address ->
                    val tab = rows.firstOrNull { it.key == address.target }
                    opening = true
                    perform(tab, done = { success ->
                        opening = false
                        if (success) inputs.clearAddress()
                    }) {
                        host.browserOpen(session, address.target?.id.orEmpty(), address.url)
                    }
                    return
                }
                if (latest != null && latest.ready && latest.key == target?.key) {
                    if (frameError != null) throw frameError
                    if (next != null && !frames.accept(next)) {
                        clearFrame()
                        check(!retrying)
                        retrying = true
                        continue
                    }
                }
                retrying = false
                page = latest
                if (latest != null && latest.ready && (target == null || frames.image(latest.key) == null)) continue
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (!live()) return
                clearFrame()
                page = null
                retrying = false
                failure = browserMessage(e.message, "无法获取网页，请检查电脑连接和浏览器权限")
                if (failure == browserPermissionDenied) revoke()
            }
            delay(when {
                failure.isNotEmpty() -> 1800L
                preview -> 600L
                page == null -> 850L
                scrolling -> 32L
                else -> 150L
            })
        }
    }

    fun forget(url: String) { recent = recent.filterNot { it.url == url } }

    fun open(address: String, target: PageKey? = null) {
        val url = browserAddress(address) ?: run { problem = "请输入有效的 HTTP 或 HTTPS 网址"; return }
        if (busy || scrolling || visible && failure == browserPermissionDenied) return
        if (!visible) show() else refresh()
        inputs.queue(BrowserAddress(url, target))
    }

    fun navigate(page: BrowserTab, action: String) {
        perform(page) { host.browserNavigate(session, page.id, action) }
    }

    private fun hasFrame(page: BrowserTab) = current?.key == page.key && picture(false) != null

    fun canInput(page: BrowserTab) = !interacting && !frames.scroll.waiting && hasFrame(page)

    fun input(page: BrowserTab, input: JSONObject, done: (Boolean) -> Unit = {}) {
        if (!canInput(page)) return done(false)
        perform(page, input = true, done = done) { host.browserInput(session, page.id, page.encodeInput(input)) }
    }

    fun scroll(page: BrowserTab, event: JSONObject) {
        if (busy || !hasFrame(page)) return
        val pending = pendingScroll
        if (pending == null) pendingScroll = event
        else for (axis in listOf("dx", "dy")) pending.put(axis, pending.getDouble(axis) + event.getDouble(axis))
        if (scrolling) return
        scrolling = true
        problem = ""
        operation = scope.launch {
            try {
                while (pendingScroll != null) {
                    delay(32)
                    if (!hasFrame(page)) return@launch
                    val delta = pendingScroll ?: break
                    pendingScroll = null
                    if (delta.getDouble("dx") == 0.0 && delta.getDouble("dy") == 0.0) continue
                    val result = withContext(Dispatchers.IO) {
                        ensureActive()
                        browserResult(host.browserInput(session, page.id, page.encodeInput(delta)))
                    }
                    if (!hasFrame(page)) return@launch
                    if (result == null || !result.ready || result.key != page.key) {
                        inputs.drafts.remove(page.key)
                        clearFrame()
                        streamID++
                        break
                    }
                    frames.scroll.acknowledge()
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (isActive) {
                    problem = browserMessage(e.message, "滚动失败，请等待页面更新")
                    if (problem == browserPermissionDenied) revoke() else clearFrame()
                    streamID++
                }
            } finally {
                if (isActive) {
                    pendingScroll = null
                    scrolling = false
                }
            }
        }
    }

    private fun perform(page: BrowserTab?, input: Boolean = false, done: (Boolean) -> Unit = {}, run: () -> String) {
        if (!visible || !active || interacting || (page != null && tabs.none { it.key == page.key })) return done(false)
        busy = true
        problem = ""
        streamID++
        if (!input) clearFrame()
        operation = scope.launch {
            try {
                val result = withContext(Dispatchers.IO) {
                    ensureActive()
                    browserResult(run())
                }
                ensureActive()
                if (result == null) {
                    require(!input && page != null)
                    tabs = tabs.filterNot { it.id == page.id }
                    if (selected == page.id) selected = ""
                } else {
                    require(page == null || result.id == page.id)
                    agentFirst = false
                    tabs = if (tabs.any { it.id == result.id }) tabs.map { if (it.id == result.id) result else it } else tabs + result
                    selected = result.id
                    if (!result.ready || frames.image(result.key) == null) clearFrame()
                    recent = recent.noteVisit(result)
                }
                inputs.reconcile(tabs)
                done(true)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (!isActive) return@launch
                clearFrame()
                problem = browserMessage(e.message, if (input) "输入未确认，请核对页面后重试" else "操作失败，请检查电脑连接和浏览器权限")
                if (problem == browserPermissionDenied) revoke()
                done(false)
            } finally {
                if (isActive) {
                    busy = false
                    streamID++
                }
            }
        }
    }

    fun stopStream(preview: Boolean) {
        if (preview == visible) return
        streamID++
        clearFrame()
    }

    val polling get() = active && !busy
}

@Composable
internal fun BrowserStream(browser: RemoteBrowser, preview: Boolean, content: @Composable (ImageBitmap?, String) -> Unit) {
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val version = browser.streamID
    DisposableEffect(browser, preview) {
        onDispose { browser.stopStream(preview) }
    }
    if (browser.polling) LaunchedEffect(browser, lifecycle, preview, version) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            browser.stream(preview, version)
        }
    }
    content(browser.picture(preview), browser.failure)
}
