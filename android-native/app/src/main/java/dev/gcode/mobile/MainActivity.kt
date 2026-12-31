package dev.gcode.mobile

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.keyframes
import androidx.compose.ui.graphics.graphicsLayer
import android.os.Build
import android.os.Bundle
import android.provider.OpenableColumns
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.ui.platform.LocalContext
import org.json.JSONArray
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import hostkit.Client
import hostkit.Hostkit
import hostkit.Submission
import kotlinx.coroutines.*
import org.json.JSONObject

class MainActivity : ComponentActivity() {
    private var invitation by mutableStateOf("")

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.addFlags(android.view.WindowManager.LayoutParams.FLAG_SECURE)
        Platform.init(this)
        if (savedInstanceState == null || noticeToken(intent) != null) accept(intent)
        val pool = androidx.lifecycle.ViewModelProvider(this)[ComputerConnections::class.java]
        HighRefresh.attach(this)
        setContent {
            val dark=when(Appearance.mode){1->false;2->true;else->isSystemInDarkTheme()}
            CompositionLocalProvider(LocalDark provides dark) {
                val p=Theme.Palette
                val colors=(if(dark) darkColorScheme() else lightColorScheme()).copy(
                    primary=p.primary,onPrimary=p.primaryForeground,background=p.background,onBackground=p.foreground,
                    primaryContainer=p.secondary,onPrimaryContainer=p.foreground,secondary=p.primary,onSecondary=p.primaryForeground,
                    secondaryContainer=p.secondary,onSecondaryContainer=p.foreground,surface=p.card,onSurface=p.foreground,
                    surfaceVariant=p.muted,onSurfaceVariant=p.mutedForeground,surfaceContainer=p.card,surfaceContainerHigh=p.popover,
                    surfaceContainerHighest=p.muted,outline=p.input,outlineVariant=p.border,error=p.destructive,surfaceTint=p.primary)
                val type=with(IosFont){Typography(
                    displayLarge=largeTitle,displayMedium=largeTitle,displaySmall=title,
                    headlineLarge=title,headlineMedium=title2,headlineSmall=title3,
                    titleLarge=title3.semibold,titleMedium=headline,titleSmall=subheadline.semibold,
                    bodyLarge=body,bodyMedium=callout,bodySmall=footnote,
                    labelLarge=subheadline.medium,labelMedium=footnote,labelSmall=caption)}
                MaterialTheme(colorScheme=colors,typography=type) {
                    AtTextSize {
                        val systemReduced by systemMotionDisabled()
                        CompositionLocalProvider(LocalReduceMotion provides (systemReduced || !VisualEffects.on)) {
                            ProvideGlass { GCode(invitation, pool) { invitation = "" } }
                        }
                    }
                }
            }
        }
    }
    override fun onNewIntent(intent: android.content.Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        accept(intent)
    }

    private fun accept(intent: android.content.Intent) {
        MobileNotifications.accept(intent)
        intent.data?.takeIf { it.scheme == "gcode" && it.host == "connect" }?.let { invitation = it.toString() }
    }
}

internal fun hasPairingCodeLength(code: String) = code.trim().count { it !in "- _" } == 8

@Composable
private fun GCode(link: String, pool: ComputerConnections, handled: () -> Unit) {
    HostNotifications()
    NoticeTimeout()
    val computers = pool.computers
    var adding by pool::adding
    val active = pool.active
    val current = pool.connections[active].takeUnless { adding }
    val states = androidx.compose.runtime.saveable.rememberSaveableStateHolder()
    fun forget(key: String) {
        states.removeState(key)
        MobileNotifications.forget(key)
        pool.forget(key)
    }
    val visibleSession = current?.takeIf {
        it.screen.desktop.value == null && (it.screen.tab.value == HostTab.Chat || it.screen.workSession != null)
    }?.screen?.sessionID?.takeIf { it.isNotBlank() }
    LaunchedEffect(current, visibleSession) { MobileNotifications.visible(current?.computer?.key.orEmpty(), visibleSession) }

    var scanning by remember { mutableStateOf(false) }
    var manual by rememberSaveable { mutableStateOf(link.isNotBlank()) }
    var address by remember { mutableStateOf(link) }
    var code by remember { mutableStateOf("") }
    var codeError by remember { mutableIntStateOf(0) }
    val shake = remember { Animatable(0f) }
    val reduced = plainEffects
    LaunchedEffect(codeError, reduced, manual) {
        shake.snapTo(0f)
        if (manual && !reduced && codeError > 0) shake.animateTo(0f, keyframes {
            durationMillis = 280
            -5f at 45
            5f at 105
            -3f at 165
            2f at 225
        })
    }
    var password by remember { mutableStateOf("") }
    var problem by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    val tasks = rememberCoroutineScope()
    LaunchedEffect(link, busy) {
        if (busy || link.isBlank()) return@LaunchedEffect
        scanning = false
        adding = true
        manual = true
        address = link; code = ""; password = ""
        handled()
    }
    val notice = MobileNotifications.target
    LaunchedEffect(notice, pool.ready, pool.connections[notice?.key.orEmpty()], busy, computers) {
        if (!pool.ready || notice == null || busy) return@LaunchedEffect
        if (computers.none { it.key == notice.key }) {
            MobileNotifications.consumed()
            return@LaunchedEffect
        }
        scanning = false
        adding = false
        manual = false
        address = ""; code = ""; password = ""
        pool.select(notice.key)
        val connection = pool.connections[notice.key] ?: return@LaunchedEffect
        connection.screen.open(notice)
        MobileNotifications.consumed()
    }
    fun connect() {
        if (busy) return
        val target = address.trim()
        val submittedCode = code
        val relayPassword = password
        val enteringCode = manual && !Hostkit.isPairingQR(target)
        if (enteringCode && !hasPairingCodeLength(submittedCode)) {
            codeError++
            return
        }
        busy = true
        codeError = 0
        problem = ""
        tasks.launch {
            var opened: Client? = null
            try {
                val pc = withContext(Dispatchers.IO) {
                    val host = Hostkit.connect(target, submittedCode, relayPassword, Build.MODEL, "")
                    opened = host
                    Computers.save(host.credential(), target)
                }
                states.removeState(pc.key)
                pool.install(pc, requireNotNull(opened))
                opened = null
                adding = false
                manual=false
                address = ""; code = ""; password = ""
            } catch (e: Exception) {
                if (e.message != "pairing-code-invalid") problem = e.message.orEmpty()
                else if (!enteringCode) problem = "配对邀请已失效，请重新扫码。"
                else if (manual && address.trim() == target && code == submittedCode) codeError++
            } finally { opened?.close(); busy = false }
        }
    }
    if (!pool.ready) return
    BackHandler(adding && computers.isNotEmpty() && !manual && !scanning && !busy) {
        adding = false
        address = ""; code = ""; password = ""
    }
    if(scanning){
        QRScannerView(onCode={ raw ->
            scanning=false
            if(Hostkit.isPairingQR(raw)){
                address=raw.trim();code="";password=""
                connect()
            }else problem="未识别到 GCode 配对邀请，请扫描电脑上的配对二维码。"
        }, onCancel={scanning=false})
        return
    }
    val pairing = adding || computers.isEmpty()
    val grouped = current?.screen?.tab?.value == HostTab.Me
    Surface(color = if (grouped) Theme.Surface.grouped else MaterialTheme.colorScheme.background) {
        Column(Modifier.fillMaxSize().safeDrawingPadding().imePadding()
            .padding(horizontal = if (pairing) Theme.Spacing.gutter else 0.dp),
            verticalArrangement = Arrangement.spacedBy(Theme.Spacing.compact)) {
            if (pairing) {
                fun backToScan() {
                    manual = false
                    codeError = 0
                    problem = ""
                }
                BackHandler(manual && !busy, onBack = ::backToScan)
                if(!manual){
                    Column(Modifier.weight(1f).align(Alignment.CenterHorizontally).widthIn(max = 400.dp).fillMaxWidth()
                        .verticalScroll(rememberScrollState()).padding(vertical = Theme.Spacing.gutter),
                        horizontalAlignment = Alignment.CenterHorizontally) {
                        Spacer(Modifier.weight(1f))
                        androidx.compose.foundation.Image(androidx.compose.ui.res.painterResource(R.drawable.gcode),null,Modifier.size(88.dp))
                        Spacer(Modifier.height(Theme.Spacing.gutter))
                        T("连接电脑", IosFont.title.bold, Theme.Text.primary)
                        Spacer(Modifier.height(Theme.Spacing.inline))
                        T("在电脑端 GCode 的「设置 → 设备」中\n选择「配对新设备」", IosFont.subheadline, Theme.Text.detail,
                            align = androidx.compose.ui.text.style.TextAlign.Center)
                        Spacer(Modifier.height(Theme.Spacing.action))
                        Box(Modifier.fillMaxWidth().height(4.dp)) {
                            if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
                        }
                        ProminentButton(Modifier.fillMaxWidth(),height=52.dp,enabled=!busy,onClick={problem="";scanning=true}){
                            Sym("qrcode.viewfinder",22.dp)
                            Spacer(Modifier.width(8.dp))
                            Text(if(busy)"正在连接…" else "扫描二维码",style=IosFont.body.semibold)
                        }
                        TextButton(enabled = !busy, onClick = { manual = true; problem = "" }) {
                            T("粘贴链接或手动连接", IosFont.subheadline.medium, align = androidx.compose.ui.text.style.TextAlign.Center)
                        }
                        if (computers.isNotEmpty()) {
                            TextButton(onClick = { adding = false; address = ""; code = ""; password = "" }, enabled = !busy) { Text("取消") }
                        }
                        Spacer(Modifier.weight(1f))
                    }
                } else {
                    Column(
                        Modifier.fillMaxWidth().weight(1f).verticalScroll(rememberScrollState()),
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        TextButton(enabled = !busy, onClick = ::backToScan) { Text("返回扫码") }
                        Text("连接 GCode", style = MaterialTheme.typography.headlineMedium)
                        OutlinedTextField(
                            address, { address = it; codeError = 0 }, Modifier.fillMaxWidth(),
                            singleLine = true, label = { Text("邀请链接或宿主地址", style = IosFont.callout) },
                        )
                        OutlinedTextField(
                            code, { code = it; codeError = 0 },
                            Modifier.fillMaxWidth().graphicsLayer { translationX = shake.value * density },
                            singleLine = true, label = { Text("配对码", style = IosFont.callout) },
                            visualTransformation = PasswordVisualTransformation(),
                            isError = codeError > 0,
                            supportingText = {
                                Text(
                                    if (hasPairingCodeLength(code)) "配对码错误或已过期" else "请输入 8 位配对码",
                                    modifier = if (codeError > 0) Modifier.semantics { liveRegion = LiveRegionMode.Polite }
                                        else Modifier.alpha(0f).clearAndSetSemantics { },
                                )
                            },
                        )
                        OutlinedTextField(
                            password, { password = it }, Modifier.fillMaxWidth(),
                            singleLine = true, label = { Text("中继密码（可选）", style = IosFont.callout) },
                            visualTransformation = PasswordVisualTransformation(),
                        )
                        ProminentButton(
                            Modifier.fillMaxWidth(), height = 52.dp,
                            enabled = !busy && address.isNotBlank(), onClick = { connect() },
                        ) {
                            Text(if (busy) "正在连接…" else "连接", style = IosFont.body.semibold)
                        }
                    }
                }
                if (problem.isNotBlank()) {
                    IosAlert(
                        "连接失败", problem, listOf(AlertButton("好") { problem = "" }),
                        onDismiss = { problem = "" },
                    )
                }
            } else {
                val online = pool.connections.values.filter { it.online }.map { it.computer.key }.toSet()
                val reconnect = if (current != null && !current.online) current::reconnect else null
                val menu = ComputerMenu(computers, active, online, pool::select, { adding = true }, ::forget, reconnect)
                if (current != null) {
                    states.SaveableStateProvider(active) {
                        key(current, current.screen.navigation) {
                            BoxWithConstraints(Modifier.fillMaxSize()) {
                                val availableHeight = maxHeight
                                Column(Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(Theme.Spacing.compact)) {
                                    Conversations(current, menu, availableHeight)
                                }
                            }
                        }
                    }
                } else {
                    ComputerBar(menu)
                    ComputerContent(inset = false, showNotice = true) {
                        if (pool.failed[active] == true) {
                            TextButton(onClick = { computers.find { it.key == active }?.let(pool::restore) }) { Text("重新连接") }
                        } else LinearProgressIndicator(Modifier.fillMaxWidth())
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ColumnScope.Conversations(connection: ComputerConnection, menu: ComputerMenu, availableHeight: Dp) {
    val host = connection.host
    val screen = connection.screen
    val desktop = screen.desktop
    var selected by screen::selected
    val snapshot = screen.snapshot
    var tab by screen.tab
    var memoryRequested by screen::memoryRequested
    val memoryOpen = screen.memoryOpen
    val workPending = screen.workPending
    val canManageMemory = screen.canManageMemory
    var workSession by screen::workSession
    var answering by screen::answering
    val watchingWork = screen.watchingWork
    val workSnapshot = screen.workSnapshot
    var error by screen::error
    var busy by screen::busy
    val tasks = connection.tasks
    val conversation = workSession ?: selected
    val activeSession = answering ?: conversation
    val drafts = screen.drafts
    val page = if (conversation == "") screen.projectDrafts.current else remember(conversation) {
        drafts[conversation.orEmpty()] ?: ChatDraft<Submission>()
    }
    val pageScope = key(page) { rememberCoroutineScope() }
    fun isCurrentPage() = pageScope.isActive && (screen.workSession ?: screen.selected) == conversation &&
        (conversation != "" || screen.projectDrafts.current === page)
    val id = activeSession.orEmpty()
    val sessions = remember(snapshot) { snapshot.rows("Sessions") }
    val threads = remember(sessions) { sessions.mainThreads() }
    val session = sessions.find { it.optString("ID") == id }
    val runID = session?.optString("RunID").orEmpty()
    val resumeID = session?.optString("RetryableRunID").orEmpty()
    val running = session?.optString("Status") == "working"
    val live = connection.ready
    val canControl = snapshot.optBoolean("CanControl")
    val draftID = conversation.orEmpty()
    val project by page.project
    var model by page.model
    val catalog = remember(snapshot, project) { snapshot.catalog(project) }
    var followUp by page.followUp
    var file by page.file
    var readingFile by page.readingFile
    var unconfirmed by page.unconfirmed
    DisposableEffect(page) {
        if (draftID.isNotEmpty()) drafts[draftID] = page
        onDispose { page.save(draftID, drafts) }
    }
    fun currentIntent() = page.intent(draftID, project, model)
    val intent = currentIntent()
    val pending = unconfirmed
    val retry = pending?.retryFor(intent)
    val selectedModel = retry?.modelID ?: if (draftID.isEmpty()) catalog.selection(model) else ""
    val resolver = LocalContext.current.contentResolver
    var searching by rememberSaveable { mutableStateOf(false) }
    val selection = remember(tab, activeSession) { ThreadSelection() }
    var history by remember(id) { mutableStateOf(false) }
    val pages = androidx.compose.runtime.saveable.rememberSaveableStateHolder()
    fun closeMemory() {
        pages.removeState("memory")
        memoryRequested = false
    }
    fun closeSession() {
        when {
            answering != null -> answering = null
            workSession != null -> workSession = null
            else -> selected = null
        }
    }
    if (canControl && desktop.value == Computers.active) {
        RemoteDesktop(host) { desktop.value = null }
        return
    }
    BackHandler(tab != HostTab.Chat || selected != null) {
        when {
            workSession != null || tab == HostTab.Chat -> closeSession()
            memoryOpen -> closeMemory()
            else -> tab = HostTab.Chat
        }
    }
    val browser = key(host, id, canControl, live) {
        val scope = rememberCoroutineScope()
        if (live && canControl && session != null && id.isNotBlank() && !watchingWork) remember { RemoteBrowser(host, id, scope) } else null
    }
    val context = LocalContext.current
    val links = remember(context, browser) { WebLinks(context, browser?.let { b -> { url -> b.open(url) } }) }
    CompositionLocalProvider(LocalBrowser provides browser, androidx.compose.ui.platform.LocalUriHandler provides links) {
    browser?.let { BrowserCover(it) }
    links.Menu()
    val keyboard = WindowInsets.isImeVisible
    val viewingChat = (tab == HostTab.Chat || workSession != null) && !(history && session != null)
    val compactChat = viewingChat && activeSession != null && availableHeight < 320.dp
    val inputOnly = keyboard && availableHeight < 240.dp && viewingChat && (activeSession != null || searching)
    if (!inputOnly && viewingChat) {
        val title = if (activeSession == null) null else session?.optString("Title").orEmpty().ifBlank { "新对话" }
        val actions = buildList {
            if (activeSession == null) {
                add(MenuItem(if (searching) "关闭搜索" else "搜索会话", if (searching) "xmark" else "magnifyingglass") {
                    selection.close()
                    searching = !searching
                })
                if (canControl) add(MenuItem("新对话", "square.and.pencil") { selected = "" })
            } else if (session != null) {
                if (browser != null) add(MenuItem("电脑浏览器", "globe") { browser.show() })
                add(MenuItem("历史", "clock") { history = true })
            }
        }
        ComputerBar(menu, title, if (title == null) null else ::closeSession, actions)
    } else if (!inputOnly) ComputerBar(menu)
    ComputerContent(inset = tab != HostTab.Me && !watchingWork, showNotice = !viewingChat || activeSession == null) {
        if (watchingWork) {
            pages.SaveableStateProvider(if (memoryOpen) "memory" else HostTab.Work.name) {
                WorkHome(host, workSnapshot, live, error, session?.optString("Project").orEmpty(),
                    route = screen.route, routed = { screen.route = null },
                    memoryOnly = memoryOpen, retry = connection::reconnect, exit = ::closeMemory,
                    openSession = { target ->
                        history = false
                        workSession = target
                    })
            }
            return@ComputerContent
        }
        if (tab == HostTab.Me && workSession == null) {
            pages.SaveableStateProvider(HostTab.Me.name) {
                SettingsView(remember(host) { host.deviceID() },
                    menu.computers, { pc -> if (pc == null) menu.add() else menu.select(pc.key) },
                    if (canControl) ({ if (connection.ready) desktop.value = menu.active }) else null, live, { menu.forget(menu.active) },
                    if (canManageMemory) ({ memoryRequested = true }) else null)
            }
            return@ComputerContent
        }
        if (tab == HostTab.Files || tab == HostTab.Terminal) {
            pages.SaveableStateProvider(tab.name) {
                key(session?.optString("Project")) {
                    Workspace(host, snapshot, session, tab.title, screen, live) { tab = HostTab.Chat }
                }
            }
            return@ComputerContent
        }
        if (history && session != null) {
            Workspace(host, snapshot, session, "历史", screen, live) { history = false }
            return@ComputerContent
        }
        if (error.isNotBlank() && live) {
            IosAlert("操作失败", error, listOf(AlertButton("好") { error = "" }), onDismiss = { error = "" })
        }
        if (activeSession == null) {
            pages.SaveableStateProvider("threads") {
                ThreadList(host, threads, snapshot.rows("Projects"), canControl, live, selection, { drafts[it]?.hasDraft == true },
                    searching, { searching = false }, { selected = it }, { error = it })
            }
            return@ComputerContent
        }
        val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
            if (uri == null || readingFile) return@rememberLauncherForActivityResult
            readingFile = true
            tasks.launch {
                try {
                    file = withContext(Dispatchers.IO) {
                        val name = resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use {
                            if (it.moveToFirst()) it.getString(0) else null
                        } ?: "file"
                        val bytes = requireNotNull(resolver.openInputStream(uri)).use { input ->
                            val buffer = java.io.ByteArrayOutputStream()
                            val chunk = ByteArray(65536)
                            while (true) {
                                val n = input.read(chunk)
                                if (n < 0) break
                                require(buffer.size() + n <= 24 * 1024 * 1024) { "附件最大 24 MiB" }
                                buffer.write(chunk, 0, n)
                            }
                            buffer.toByteArray()
                        }
                        require(bytes.isNotEmpty()) { "附件为空" }
                        ChatAttachment(name, bytes)
                    }
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) { page.issue = e.message ?: "无法读取附件" }
                finally { readingFile = false }
            }
        }
        if (page.issue.isNotBlank()) {
            IosAlert("操作失败", page.issue, listOf(AlertButton("好") { page.issue = "" }), onDismiss = { page.issue = "" })
        }
        val messages = remember(snapshot, id) {
            if (id.isEmpty() || snapshot.optString("SessionID") != id) emptyList() else snapshot.rows("Messages")
        }
        val queue = remember(messages) {
            messages.filter { it.optString("Role") == "queue" }.map { it.getString("ID").removePrefix("queue:") }
        }
        val canManageQueue = canControl && session?.optBoolean("CanSend") == true
        screen.queueEdits[id]?.let { edit ->
            QueueEditor(connection, id, edit, edit.current(messages), canManageQueue)
        }
        val ripple = remember { SendRipple() }
        val swipe = projectSwipe(id, workSession == null && answering == null && !busy && !readingFile) { left ->
            val scope = session?.optString("Project") ?: project
            val target = threads.swipeTarget(id, scope, left)
            if (target != null && (target.isNotEmpty() || canControl)) {
                if (target.isEmpty()) screen.projectDrafts.open(scope)
                selected = target
            }
        }
        if (messages.isEmpty()) {
            BoxWithConstraints(Modifier.weight(1f).fillMaxWidth().then(swipe), contentAlignment = Alignment.Center) {
                if (maxHeight >= 80.dp && (id.isEmpty() || snapshot.optString("SessionID") == id)) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        Image(androidx.compose.ui.res.painterResource(R.drawable.gcode), null, Modifier.size(36.dp))
                        T("GCode", IosFont.title2.semibold, Theme.Text.primary)
                    }
                }
                ForegroundNotice(Alignment.TopCenter)
            }
        } else Box(Modifier.weight(1f).fillMaxWidth().then(swipe)) {
            val list = rememberTranscriptState(screen, id, messages)
            val preview = rememberPicturePreview(host, id, messages)
            LazyColumn(
                Modifier.fillMaxSize().touchRipple().sendRipple(ripple), state = list,
                reverseLayout = true, verticalArrangement = Arrangement.spacedBy(Theme.Spacing.messageGap, Alignment.Top),
            ) {
                items(messages.asReversed(), key = { it.getString("ID") }) { msg ->
                    if (msg.optString("Role") == "queue") {
                        QueueCard(host, id, runID, session?.optString("QueuePauseID").orEmpty(), msg, queue,
                            canManageQueue, live, { screen.queueEdits[id] = it }) { error = it }
                        return@items
                    }
                    val user = msg.optString("Role") == "user"
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = if (user) Arrangement.End else Arrangement.Start) {
                        if (user) {
                            Surface(
                                modifier = Modifier.fillMaxWidth(.85f).wrapContentWidth(Alignment.End),
                                shape = RoundedCornerShape(Theme.Radius.bubble), color = Theme.Bubble.user,
                            ) {
                                SelectionContainer {
                                    Column {
                                        val text = msg.getString("Text")
                                        if (text.isNotEmpty()) UserMessage(text)
                                        MessageAttachments(msg.attachmentNames(), user = true)
                                    }
                                }
                            }
                        } else {
                            val anchor = screen.reading[id]?.takeIf { it.rowID == msg.getString("ID") }
                            MessageContent(host, msg, preview, anchor?.height ?: 0)
                        }
                    }
                }
            }
            Row(Modifier.align(Alignment.BottomEnd), verticalAlignment = Alignment.Bottom) {
                if (list.canShowLatestAction()) {
                    val scope = rememberCoroutineScope()
                    Box(Modifier.padding(Theme.Spacing.compact)) {
                        FloatingAction("arrow.down", "回到最新消息") { scope.launch { list.scrollToItem(0) } }
                    }
                }
                if (browser != null && session?.optString("Status") == "working") {
                    val active = remember(snapshot, id) { browserActivity(messages) }
                    val turn = messages.lastOrNull { it.optString("Role") == "user" }?.optString("ID")
                    var hidden by remember(browser, turn) { mutableStateOf(false) }
                    if (active != null && !browser.visible && !hidden) {
                        key(active) { BrowserPip(browser) { hidden = true } }
                    }
                }
            }
            ForegroundNotice(Alignment.TopCenter)
        }
        val targets = snapshot.answerTargets(id)
        if (targets.isNotEmpty()) {
            LazyRow(Modifier.fillMaxWidth()) {
                items(targets, key = { it.getString("ID") }) { child ->
                    TextButton(enabled = live && !busy, onClick = { answering = child.getString("ID") }) {
                        Text("回答 · " + child.getString("Title"), maxLines = 1)
                    }
                }
            }
        }
        val question = snapshot.pendingQuestion(id)
        if (question != null) {
            LaunchedEffect(screen) {
                screen.questions.observe(tasks, { screen.snapshot }, { screen.workSnapshot })
            }
            val questionDrafts = screen.questions.drafts
            val questionID = question.getString("id")
            val questionDraft = questionDrafts[id]?.takeIf { it.id == questionID } ?: return@ComputerContent
            fun submit(action: () -> Unit) {
                if (busy || !connection.ready || screen.sessionID != id || questionDrafts[id] !== questionDraft ||
                    screen.snapshot.pendingQuestion(id)?.optString("id") != questionID) return
                busy = true
                tasks.launch {
                    try {
                        withContext(Dispatchers.IO) { action() }
                        questionDrafts.finish(id, questionID)
                        if (isCurrentPage()) error = ""
                    } catch (e: Exception) {
                        if (isCurrentPage()) error = e.message.orEmpty()
                    } finally { busy = false }
                }
            }
            key(id, questionID) {
                QuestionForm(questionDraft, question.optString("stopRunId"), busy || !live,
                    edit = { index, change -> questionDrafts.edit(id, questionID, index, change) },
                    stop = { target -> submit { host.stop(id, target, questionID) } },
                    answer = { answers: JSONArray -> submit { host.answer(id, questionID, answers.toString()) } })
            }
            return@ComputerContent
        }
        if (answering != null || !snapshot.canCompose(id, session)) return@ComputerContent
        val attachment = file
        val fileName = attachment?.name
        val compactFile = availableHeight < 320.dp
        if (fileName != null && !compactFile) {
            ComposerAttachment(fileName, !readingFile && !busy) { file = null }
        }
        if (id.isEmpty() && (!keyboard || availableHeight >= 420.dp)) {
            var destination by remember(page) { mutableStateOf<String?>(null) }
            val draftsByProject = screen.projectDrafts
            destination?.let { target ->
                IosAlert("切换项目？", "当前草稿会留在原项目。", listOf(
                    AlertButton("取消") { destination = null },
                    AlertButton("保留并切换") { destination = null; draftsByProject.open(target) },
                ), onDismiss = { destination = null })
            }
            FlowRow(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(Theme.Spacing.inline),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                val global = JSONObject().put("ID", "").put("Title", "默认项目")
                Choice("默认项目", listOf(global) + snapshot.rows("Projects"), project, "folder", !busy && !readingFile) { target ->
                    if (draftsByProject.needsConfirmation(target)) destination = target
                    else draftsByProject.select(target)
                }
                when {
                    retry != null && selectedModel !in catalog.names -> Text(selectedModel)
                    catalog.failed -> Text("模型加载失败", color = Theme.Status.failed)
                    catalog.rows.isEmpty() -> Text("暂无可用模型")
                    else -> Choice("选择模型", catalog.rows, selectedModel, "cpu", !busy && !readingFile) { model = it }
                }
            }
        }
        var editing by remember(page) { mutableStateOf(false) }
        val actions = composerActions(running, page.hasInput, pending != null, resumeID)
        var reviewing by remember(page) { mutableStateOf(false) }
        val inputMethod = androidx.compose.ui.platform.LocalSoftwareKeyboardController.current
        val ready = !busy && live
        fun perform(action: ComposerAction) {
            val sending = action == ComposerAction.Send || action == ComposerAction.Retry
            if (!connection.ready || busy || !isCurrentPage() || unconfirmed !== pending) return
            if (sending && (readingFile || currentIntent() != intent)) return
            if (sending) ripple.fire()
            busy = true
            page.submitting = sending
            tasks.launch {
                var operation = pending
                try {
                    when (action) {
                        ComposerAction.Stop -> withContext(Dispatchers.IO) { host.stop(id, runID, "") }
                        ComposerAction.Resume -> withContext(Dispatchers.IO) { host.resume(id, resumeID) }
                        else -> {
                            val send = pending ?: withContext(Dispatchers.IO) {
                                val submission = host.prepareSend(intent.session, intent.project, selectedModel, intent.text,
                                    if (running) intent.delivery else "", runID, attachment?.name.orEmpty(), attachment?.bytes)
                                PreparedSend(intent, selectedModel, submission)
                            }
                            operation = send
                            withContext(Dispatchers.IO) { send.submission.submit() }
                            if (page.confirm(send.intent) && isCurrentPage() && id.isEmpty()) selected = null
                        }
                    }
                    page.issue = ""
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    if (sending) unconfirmed = operation?.takeIf { it.submission.pending() }
                    if (sending && unconfirmed != null && isCurrentPage()) {
                        inputMethod?.hide()
                        reviewing = true
                    } else page.issue = e.message ?: "请稍后重试"
                } finally {
                    page.submitting = false
                    busy = false
                }
            }
        }
        if (reviewing && pending != null) {
            IosAlert("发送结果待确认", pending.reviewText, listOf(
                AlertButton("核对并重试") { perform(ComposerAction.Retry) },
                AlertButton("已确认收到", AlertButton.Role.Destructive) {
                    if (!busy && isCurrentPage() && unconfirmed === pending) page.confirm(pending.intent)
                },
                AlertButton("稍后", AlertButton.Role.Cancel),
            ), onDismiss = { reviewing = false })
        }
        ComposerSurface(page.editor.text.toString(), editing, running) {
            key(page) {
                LocalDictation(page.editor, onFocus = { editing = it }) {
                    AttachmentButton(fileName.takeIf { compactFile }, readingFile, busy,
                        pick = { picker.launch(arrayOf("*/*")) }, remove = { file = null })
                    if (running) DeliveryButton(followUp, !busy) { followUp = !followUp }
                }
            }
            for (action in actions) key(action) {
                val sending = action == ComposerAction.Send || action == ComposerAction.Retry
                val enabled = ready && when (action) {
                    ComposerAction.Stop -> runID.isNotEmpty()
                    ComposerAction.Resume -> !readingFile
                    ComposerAction.Retry -> !readingFile
                    ComposerAction.Send -> !readingFile && page.hasInput && (id.isNotEmpty() || selectedModel.isNotEmpty())
                }
                ComposerButton(action, enabled, if (sending) ripple else null) {
                    if (action == ComposerAction.Retry) {
                        inputMethod?.hide()
                        reviewing = true
                    } else perform(action)
                }
            }
        }
    }
    if (!selection.active && !compactChat && (tab != HostTab.Chat || selected != "")) HostTabBar(tab, workPending) { next ->
        answering = null
        workSession = null
        if (next != tab) {
            history = false
            tab = next
        }
    }
    }
}
