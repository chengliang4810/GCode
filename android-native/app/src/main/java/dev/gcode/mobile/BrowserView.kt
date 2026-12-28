package dev.gcode.mobile

import androidx.compose.foundation.*
import androidx.compose.foundation.gestures.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.*
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import hostkit.Client
import org.json.JSONObject
import kotlin.math.roundToInt

@Composable
private fun BrowserCanvas(image: ImageBitmap, page: BrowserTab, browser: RemoteBrowser) {
    var zoom by remember { mutableFloatStateOf(1f) }
    var pan by remember { mutableStateOf(Offset.Zero) }
    fun bounds(w: Int, h: Int) = PageRect.fit(w, h, image.width, image.height, zoom, pan.x, pan.y)
    val interactive = browser.canInput(page)
    Canvas(Modifier.fillMaxSize().clipToBounds().semantics { contentDescription = "电脑网页" }.pointerInput(page.key, browser, interactive) {
        if (!interactive) return@pointerInput
        detectTapGestures(
            onTap = { point ->
                bounds(size.width, size.height).pointer(point.x, point.y)?.let { browser.input(page, it) }
            },
            onDoubleTap = { point ->
                val old = bounds(size.width, size.height)
                if (old.pointer(point.x, point.y) != null) {
                    zoom = if (zoom > 1f) 1f else 2.5f
                    pan = (Offset(size.width / 2f, size.height / 2f) - point) * (zoom - 1f)
                    val rect = bounds(size.width, size.height)
                    pan = Offset(rect.left + rect.width / 2, rect.top + rect.height / 2) - Offset(size.width / 2f, size.height / 2f)
                }
            }
        )
    }.pointerInput(page.key, browser) {
        awaitEachGesture {
            val start = awaitFirstDown(requireUnconsumed = false)
            val initial = bounds(size.width, size.height)
            var moved = false
            var multi = false
            var previous = start.position
            // 仅在按下时判断是否可开始滚动，等待新画面时仍要处理本次拖动的后续位移。
            val inside = browser.canInput(page) && initial.pointer(previous.x, previous.y) != null
            do {
                val event = awaitPointerEvent()
                val count = event.changes.count { it.pressed }
                if (count > 1) {
                    multi = true
                    val focus = event.calculateCentroid(useCurrent = false)
                    if (focus != Offset.Unspecified) {
                        val old = bounds(size.width, size.height)
                        val next = (zoom * event.calculateZoom()).coerceIn(1f, 6f)
                        val ratio = next / zoom
                        val center = Offset(old.left + old.width / 2, old.top + old.height / 2)
                        val origin = Offset(size.width / 2f, size.height / 2f)
                        pan = focus + (center - focus) * ratio + event.calculatePan() - origin
                        zoom = next
                        val rect = bounds(size.width, size.height)
                        pan = Offset(rect.left + rect.width / 2, rect.top + rect.height / 2) - origin
                    }
                } else if (!multi && inside) {
                    val point = event.changes.first().position
                    if ((point - start.position).getDistance() > viewConfiguration.touchSlop) moved = true
                    if (moved) {
                        val delta = point - previous
                        if (delta != Offset.Zero) initial.pointer(start.position.x, start.position.y, delta.x, delta.y)
                            ?.let { browser.scroll(page, it) }
                        previous = point
                    }
                }
                if (multi || moved) event.changes.forEach { it.consume() }
            } while (count > 0)
        }
    }) {
        val rect = bounds(size.width.toInt(), size.height.toInt())
        drawImage(image, dstOffset = IntOffset(rect.left.roundToInt(), rect.top.roundToInt()),
            dstSize = IntSize(rect.width.roundToInt(), rect.height.roundToInt()))
    }
}

@Composable
internal fun TerminalBrowserLinks(host: Client, snapshot: JSONObject, terminal: String, content: @Composable () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var choosing by remember(host, terminal) { mutableStateOf<String?>(null) }
    var selected by remember(host, terminal) { mutableStateOf<RemoteBrowser?>(null) }
    val browser = selected
    val choices = if (choosing == null && browser == null) emptyList()
        else remember(snapshot, terminal) { terminalBrowserSessions(snapshot, terminal) }
    val links = remember(context, browser, host, terminal) {
        WebLinks(context) { url -> if (browser == null) choosing = url else browser.open(url) }
    }
    CompositionLocalProvider(LocalUriHandler provides links, LocalBrowser provides browser) {
        content()
        if (browser != null) {
            if (browser.visible && choices.any { it.getString("ID") == browser.session }) BrowserCover(browser)
            else SideEffect {
                if (browser.visible) browser.dismiss()
                selected = null
            }
        }
        links.Menu()
    }
    choosing?.let { url ->
        IosSheet(onDismiss = { choosing = null }) {
            NavBar(title = { NavTitle("选择电脑上的对话") }, leading = {
                NavCircleButton("xmark", "取消选择", onClick = { choosing = null })
            })
            if (choices.isEmpty()) Text("此项目暂无可选对话", Modifier.padding(Theme.Spacing.gutter))
            LazyColumn {
                items(choices, key = { it.getString("ID") }) { row ->
                    val id = row.getString("ID")
                    IosRow(onClick = {
                        choosing = null
                        selected = RemoteBrowser(host, id, scope).also { it.open(url) }
                    }) {
                        Column {
                            Text(row.optString("Title").ifBlank { "未命名对话" }, maxLines = 2, overflow = TextOverflow.Ellipsis)
                            Text(id, style = IosFont.caption, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                    }
                }
            }
        }
    }
}

@Composable
internal fun BrowserPip(browser: RemoteBrowser, hide: () -> Unit) {
    BrowserStream(browser, preview = true) { image, failure ->
        if (image != null || failure.isNotEmpty()) {
            Surface(Modifier.width(164.dp).padding(6.dp), shape = RoundedCornerShape(Theme.Radius.chip),
                shadowElevation = 5.dp) {
                Box(Modifier.aspectRatio(1.6f).clickable { browser.show(agent = true) }) {
                    if (image != null) Image(image, "查看智能体页面", Modifier.fillMaxSize())
                    else Text("页面连接中断", Modifier.align(Alignment.Center), style = IosFont.footnote)
                    Box(Modifier.align(Alignment.TopEnd)) { NavCircleButton("xmark", "隐藏网页预览", onClick = hide) }
                }
            }
        }
    }
}

@Composable
internal fun BrowserCover(browser: RemoteBrowser) {
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    DisposableEffect(browser, lifecycle) {
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_RESUME -> browser.resume()
                Lifecycle.Event.ON_PAUSE -> browser.pause()
                else -> Unit
            }
        }
        lifecycle.addObserver(observer)
        onDispose {
            lifecycle.removeObserver(observer)
            browser.pause()
        }
    }
    FullScreenCover(browser.visible, browser::dismiss) {
        Surface(Modifier.fillMaxSize()) {
            Column(Modifier.safeDrawingPadding().imePadding()) {
                val page = browser.current
                val inputs = browser.inputs
                val denied = browser.failure == browserPermissionDenied
                var keyboard by remember { mutableStateOf(false) }
                val links = LocalUriHandler.current as? WebLinks
                if (denied) SideEffect { links?.menu = null; keyboard = false }
                NavBar(title = { NavTitle(page?.label ?: "电脑浏览器") }, principal = true,
                    leading = { NavCircleButton("xmark", "关闭浏览器", onClick = browser::dismiss) },
                    trailing = {
                        NavButtonGroup {
                            if (page != null && webAddress(page.url) != null) {
                                NavGroupIcon("ellipsis", contentDescription = "网页操作") { links?.menu = page.url }
                            }
                            NavGroupIcon("plus", enabled = !denied && !browser.interacting, contentDescription = "新建网页") {
                                inputs.editor = BrowserAddress("")
                            }
                        }
                    })
                if (browser.tabs.isNotEmpty()) {
                    val list = rememberLazyListState()
                    LaunchedEffect(page?.id) {
                        val index = browser.tabs.indexOfFirst { it.id == page?.id }
                        if (index >= 0) list.scrollToItem(index)
                    }
                    LazyRow(state = list, contentPadding = PaddingValues(horizontal = 8.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        items(browser.tabs, key = { it.id }) { tab ->
                            Surface(shape = RoundedCornerShape(Theme.Radius.chip),
                                color = if (tab.id == page?.id) MaterialTheme.colorScheme.secondaryContainer else Theme.Palette.muted) {
                                Row(verticalAlignment = Alignment.CenterVertically) {
                                    Row(Modifier.clickable(enabled = !browser.interacting) { browser.navigate(tab, "select") }.padding(10.dp),
                                        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                        if (tab.loading) ActivityIndicator(14.dp, Theme.accent)
                                        else Sym(if (tab.automated) "sparkles" else "globe", 14.dp)
                                        Text(tab.label, Modifier.widthIn(max = 132.dp), maxLines = 1, overflow = TextOverflow.Ellipsis, style = IosFont.footnote)
                                    }
                                    if (!tab.pinned) IconButton(enabled = !browser.interacting, onClick = { browser.navigate(tab, "close") }) {
                                        Sym("xmark", 14.dp, contentDescription = "关闭 " + tab.label)
                                    }
                                }
                            }
                        }
                    }
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    IconButton(enabled = !browser.interacting && page?.back == true, onClick = { page?.let { browser.navigate(it, "back") } }) {
                        Sym("chevron.left", contentDescription = "后退")
                    }
                    IconButton(enabled = !browser.interacting && page?.forward == true, onClick = { page?.let { browser.navigate(it, "forward") } }) {
                        Sym("chevron.right", contentDescription = "前进")
                    }
                    Text(page?.url.orEmpty().ifBlank { "输入网址" }, Modifier.weight(1f).clickable(enabled = !denied && !browser.interacting) {
                        inputs.editor = BrowserAddress(page?.url.orEmpty(), page?.key)
                    }.padding(vertical = 12.dp), style = IosFont.callout, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    if (page != null) {
                        IconButton(enabled = !browser.interacting, onClick = { browser.navigate(page, if (page.loading) "stop" else "reload") }) {
                            Sym(if (page.loading) "stop.fill" else "arrow.clockwise", contentDescription = if (page.loading) "停止" else "刷新")
                        }
                        IconButton(enabled = keyboard || browser.picture(false) != null, onClick = { keyboard = !keyboard }) {
                            Sym("keyboard", contentDescription = "网页输入")
                        }
                    }
                }
                BrowserVisit(browser)
                inputs.editor?.let { address ->
                    AddressSheet(browser, address) { inputs.editor = null }
                }
                BrowserStream(browser, preview = false) { image, failure ->
                    val problem = browser.problem.ifEmpty { failure }.ifEmpty {
                        if (page?.error.isNullOrBlank()) "" else "网页加载失败，请检查网址后重试"
                    }
                    Box(Modifier.fillMaxWidth().weight(1f), contentAlignment = Alignment.Center) {
                        if (page != null && image != null) key(page.key, image.width, image.height) {
                            BrowserCanvas(image, page, browser)
                        } else if (problem.isEmpty()) {
                            if (page == null && browser.tabs.isNotEmpty()) Text("请选择标签页", style = IosFont.callout)
                            else if (page == null && !browser.interacting) TextButton(onClick = { inputs.editor = BrowserAddress("") }) { IosLabel("打开网址", "globe") }
                            else ActivityIndicator(24.dp, Theme.accent)
                        }
                        if (page?.loading == true || browser.interacting) LinearProgressIndicator(Modifier.align(Alignment.TopCenter).fillMaxWidth())
                        if (problem.isNotBlank()) Surface(Modifier.align(Alignment.TopCenter), color = Theme.Palette.card) {
                            Row(Modifier.padding(horizontal = 10.dp), verticalAlignment = Alignment.CenterVertically) {
                                Text(problem, Modifier.weight(1f), maxLines = 3, overflow = TextOverflow.Ellipsis, style = IosFont.footnote)
                                if (page != null && page.error.isNotBlank() && failure.isBlank() && browser.problem.isBlank()) {
                                    TextButton(onClick = { browser.navigate(page, "reload") }) { Text("重试") }
                                } else TextButton(onClick = browser::refresh) { Text("刷新画面") }
                            }
                        }
                    }
                }
                if (page?.automated == true) Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text(if (page.paused) "手动控制中" else "智能体页面", Modifier.weight(1f), style = IosFont.footnote)
                    TextButton(enabled = !browser.interacting, onClick = { browser.navigate(page, if (page.paused) "release" else "takeover") }) {
                        Text(if (page.paused) "交还智能体" else "接管")
                    }
                }
                if (keyboard && page != null) key(page.key) {
                    BrowserKeyboard(browser, page, browser.canInput(page))
                }
            }
        }
    }
}

@Composable
private fun BrowserVisit(browser: RemoteBrowser) {
    val inputs = browser.inputs
    val pending = inputs.pending
    val visit = pending ?: inputs.attempted ?: return
    Row(Modifier.padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically) {
        Text(if (pending != null) "等待连接" else if (browser.opening) "正在打开" else "待访问", style = IosFont.footnote)
        Text(visit.url, Modifier.weight(1f).padding(horizontal = 8.dp), style = IosFont.footnote,
            maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (pending == null && !browser.opening) {
            TextButton(enabled = !browser.interacting, onClick = { inputs.editor = visit }) { Text("查看网址") }
        }
        IconButton(enabled = pending != null || !browser.interacting, onClick = { inputs.clearAddress() }) {
            Sym("xmark", contentDescription = "取消访问")
        }
    }
}

@Composable
private fun AddressSheet(browser: RemoteBrowser, address: BrowserAddress, dismiss: () -> Unit) {
    var value by remember(address) { mutableStateOf(address.url) }
    val new = address.target == null
    val valid = browserAddress(value) != null
    fun go(url: String) {
        if (browser.inputs.editor != address) return
        browser.open(url, address.target)
        dismiss()
    }
    IosSheet(onDismiss = dismiss) {
        Column(Modifier.fillMaxWidth().imePadding().padding(Theme.Spacing.gutter).verticalScroll(rememberScrollState())) {
            OutlinedTextField(value, { value = it }, Modifier.fillMaxWidth(), singleLine = true,
                label = { Text(if (new) "新标签页网址" else "网址") },
                isError = value.isNotBlank() && !valid,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
                keyboardActions = KeyboardActions(onGo = { if (valid && !browser.interacting) go(value) }),
                trailingIcon = { TextButton(onClick = { go(value) }, enabled = valid && !browser.interacting) { Text("打开") } })
            val query = if (value == address.url) "" else value.trim()
            browser.recent.suggestions(query, browser.current?.url.orEmpty()).forEach { item ->
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f).clickable(enabled = !browser.interacting) { go(item.url) }.padding(vertical = 8.dp)) {
                        Text(item.label, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        if (item.title.isNotBlank()) Text(item.url, style = IosFont.caption, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                    IconButton(onClick = { browser.forget(item.url) }) { Sym("xmark", contentDescription = "移除记录") }
                }
            }
        }
    }
}

@Composable
private fun BrowserKeyboard(browser: RemoteBrowser, page: BrowserTab, enabled: Boolean) {
    val drafts = browser.inputs.drafts
    val text = drafts[page.key].orEmpty()
    fun press(name: String) = browser.input(page, JSONObject().put("kind", "key").put("key", name))
    fun send() {
        val submitted = drafts[page.key].orEmpty()
        if (!enabled) return
        if (submitted.isEmpty()) return press("Enter")
        browser.input(page, JSONObject().put("kind", "type").put("text", submitted)) {
            if (it && drafts[page.key] == submitted) drafts.remove(page.key)
        }
    }
    Row(Modifier.horizontalScroll(rememberScrollState())) {
        for (key in listOf("Tab", "Backspace", "Enter", "ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Escape")) {
            TextButton(enabled = enabled, onClick = { press(key) }) { Text(when (key) {
                "Backspace" -> "退格"; "Enter" -> "回车"; "ArrowLeft" -> "←"; "ArrowRight" -> "→"
                "ArrowUp" -> "↑"; "ArrowDown" -> "↓"; "Escape" -> "Esc"; else -> key
            }) }
        }
    }
    OutlinedTextField(text, { if (browser.canInput(page)) drafts[page.key] = it }, Modifier.fillMaxWidth().padding(horizontal = 8.dp), singleLine = true,
        enabled = enabled,
        placeholder = { Text("输入到网页焦点") }, keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
        keyboardActions = KeyboardActions(onSend = { send() }),
        trailingIcon = { TextButton(onClick = ::send, enabled = enabled) { Text(if (text.isEmpty()) "回车" else "输入") } })
}
