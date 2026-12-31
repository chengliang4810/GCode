package dev.gcode.mobile

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.keyframes
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.ui.graphics.graphicsLayer
import android.os.Build
import android.os.Bundle
import androidx.compose.ui.layout.layoutId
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
import androidx.compose.ui.unit.dp
import hostkit.Client
import hostkit.Hostkit
import hostkit.Submission
import kotlinx.coroutines.*
import org.json.JSONObject

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.addFlags(android.view.WindowManager.LayoutParams.FLAG_SECURE)
        Platform.init(this)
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
                            ProvideGlass { GCode(intent.dataString.orEmpty()) }
                        }
                    }
                }
            }
        }
    }
}

internal fun hasPairingCodeLength(code: String) = code.trim().count { it !in "- _" } == 8

@Composable
private fun GCode(link: String) {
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
    var client by remember { mutableStateOf<Client?>(null) }
    var problem by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    val tasks = rememberCoroutineScope()
    var computers by remember { mutableStateOf(emptyList<Computer>()) }
    fun connect(account:String?=null) {
        if (busy) return
        val target = address.trim()
        val submittedCode = code
        val relayPassword = password
        val enteringCode = account == null && manual && !Hostkit.isPairingQR(target)
        if (enteringCode && !hasPairingCodeLength(submittedCode)) {
            codeError++
            return
        }
        busy = true
        codeError = 0
        problem = ""
        tasks.launch {
            try {
                val host = withContext(Dispatchers.IO) {
                    val saved=if(account==null)"" else requireNotNull(Keychain.get(account)){"设备凭据不可用，请重新扫码"}
                    Hostkit.connect(target, submittedCode, relayPassword, Build.MODEL, saved).also {
                        try {
                            val key=account?:Computers.save(it.credential(),target)
                            Computers.select(key)
                        } catch (e: Exception) { it.close(); throw e }
                    }
                }
                computers=withContext(Dispatchers.IO){Computers.list()}
                client = host
                manual=false
                address = ""; code = ""; password = ""
            } catch (e: Exception) {
                if (e.message != "pairing-code-invalid") problem = e.message.orEmpty()
                else if (!enteringCode) problem = "配对邀请已失效，请重新扫码。"
                else if (manual && address.trim() == target && code == submittedCode) codeError++
            } finally { busy = false }
        }
    }
    LaunchedEffect(Unit) {
        computers=withContext(Dispatchers.IO){Computers.list()}
        if(link.isBlank() && computers.any{it.key==Computers.active}) connect(Computers.active)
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
    val desktop = rememberSaveable { mutableStateOf<String?>(null) }
    val currentTab = remember(client) { mutableStateOf(if (desktop.value == Computers.active) HostTab.Me else HostTab.Chat) }
    val grouped = currentTab.value == HostTab.Me
    Surface(color = if (grouped) Theme.Surface.grouped else MaterialTheme.colorScheme.background) {
        Column(Modifier.fillMaxSize().safeDrawingPadding().imePadding().padding(horizontal = if (client == null) 14.dp else 0.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp)) {
            val host = client
            if (host == null) {
                fun backToScan() {
                    manual = false
                    codeError = 0
                    problem = ""
                }
                BackHandler(manual && !busy, onBack = ::backToScan)
                if(!manual){
                    Column(Modifier.fillMaxWidth().weight(1f).verticalScroll(rememberScrollState()).padding(horizontal=24.dp),horizontalAlignment=Alignment.CenterHorizontally){
                        Spacer(Modifier.weight(1f))
                        androidx.compose.foundation.Image(androidx.compose.ui.res.painterResource(R.drawable.gcode),null,Modifier.size(88.dp))
                        Spacer(Modifier.height(28.dp))
                        Text("GCode",style=IosFont.largeTitle.bold)
                        Spacer(Modifier.height(8.dp))
                        Text("连接你的电脑",style=IosFont.body,color=Sys.secondaryLabel)
                        Spacer(Modifier.weight(1f))
                        computers.forEach{pc->
                            TextButton(onClick={connect(pc.key)},enabled=!busy){IosLabel(pc.name,"desktopcomputer")}
                        }
                        Box(Modifier.fillMaxWidth().height(4.dp)) {
                            if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
                        }
                        ProminentButton(Modifier.fillMaxWidth(),height=52.dp,enabled=!busy,onClick={problem="";scanning=true}){
                            Sym("qrcode.viewfinder",22.dp)
                            Spacer(Modifier.width(8.dp))
                            Text(if(busy)"正在连接…" else "扫描二维码",style=IosFont.body.semibold)
                        }
                        TextButton(enabled=!busy,onClick={manual=true;problem=""}){Text("粘贴配对链接或手动连接")}
                        Text("电脑端打开「设置 → 设备 → 显示配对二维码」",style=IosFont.footnote,color=Sys.secondaryLabel,textAlign=androidx.compose.ui.text.style.TextAlign.Center,modifier=Modifier.padding(bottom=24.dp))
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
                val manager = LocalContext.current.getSystemService(android.net.ConnectivityManager::class.java)
                DisposableEffect(host) {
                    val callback = object : android.net.ConnectivityManager.NetworkCallback() {
                        private var current = manager?.activeNetwork
                        override fun onAvailable(network: android.net.Network) {
                            if (network != current) {
                                current = network
                                host.networkChanged()
                            }
                        }
                        override fun onLost(network: android.net.Network) {
                            if (network == current) current = null
                        }
                    }
                    manager?.registerDefaultNetworkCallback(callback)
                    onDispose {
                        manager?.unregisterNetworkCallback(callback)
                        host.close()
                    }
                }
                key(host){
                    Conversations(host,currentTab,desktop,computers,{pc->
                        if(!busy){
                            client=null
                            if(pc!=null)connect(pc.key)
                        }
                    }){
                        val current=Computers.active
                        Computers.forget()
                        computers=computers.filterNot{it.key==current}
                        client=null
                    }
                }
            }
        }
    }
}

// A restored session draft must keep the submission that owns its attachment and receipt.
internal class ChatDraft<T> {
    val project = mutableStateOf("")
    val model = mutableStateOf("")
    val text = mutableStateOf("")
    val followUp = mutableStateOf(false)
    val file = mutableStateOf<Pair<String, ByteArray>?>(null)
    val readingFile = mutableStateOf(false)
    val unconfirmed = mutableStateOf<PreparedSend<T>?>(null)
    val hasInput get() = text.value.isNotBlank() || file.value != null

    fun selectProject(id: String) {
        if (project.value == id) return
        project.value = id
        model.value = ""
    }

    fun save(session: String, drafts: MutableMap<String, ChatDraft<T>>) {
        if (session.isEmpty()) return
        if (hasInput) drafts[session] = this else drafts.remove(session)
    }

    fun intent(session: String, project: String, model: String) = SendIntent(
        this, session, project, model, text.value, if (followUp.value) "follow-up" else "steer", file.value,
    )
}

@Composable
private fun ColumnScope.Conversations(host: Client, currentTab: MutableState<HostTab>, desktop: MutableState<String?>,
    computers:List<Computer>,switch:(Computer?)->Unit, forget: () -> Unit) {
    var selected by remember { mutableStateOf<String?>(null) }
    var snapshot by remember { mutableStateOf(JSONObject()) }
    var tab by currentTab
    var memoryRequested by remember { mutableStateOf(false) }
    val memoryOpen = tab == HostTab.Me && memoryRequested
    var workPending by remember { mutableStateOf(false) }
    var canManageMemory by remember { mutableStateOf(false) }
    var workSession by remember { mutableStateOf<String?>(null) }
    var answering by remember { mutableStateOf<String?>(null) }
    val watchingWork = tab.watchesWork(memoryOpen, workSession)
    var workSnapshot by remember(watchingWork) { mutableStateOf<JSONObject?>(null) }
    var error by remember { mutableStateOf("") }
    var attempt by remember { mutableIntStateOf(0) }
    var busy by remember { mutableStateOf(false) }
    val tasks = rememberCoroutineScope()
    val conversation = workSession ?: selected
    val activeSession = answering ?: conversation
    val drafts = remember { mutableStateMapOf<String, ChatDraft<Submission>>() }
    val projectDraft = remember(selected == null) { ChatDraft<Submission>() }
    val page = remember(conversation) {
        if (conversation == "") projectDraft else drafts[conversation.orEmpty()] ?: ChatDraft<Submission>()
    }
    val currentPage by rememberUpdatedState(page)
    val id = activeSession.orEmpty()
    val sessions = remember(snapshot) { snapshot.rows("Sessions") }
    val threads = remember(sessions) { sessions.mainThreads() }
    val session = sessions.find { it.optString("ID") == id }
    val runID = session?.optString("RunID").orEmpty()
    val running = session?.optString("Status") == "working"
    val offline = snapshot.optBoolean("Offline")
    LaunchedEffect(id, attempt, watchingWork) {
        error = ""
        val version = withContext(Dispatchers.IO) {
            synchronized(host) {
                ensureActive()
                if (watchingWork) host.watchWork() else host.watch(id)
            }
        }
        while (isActive) {
            val next = withContext(Dispatchers.IO) { host.next(version).takeIf { it.isNotEmpty() }?.let(::JSONObject) }
            if (next == null) {
                if (error.isBlank()) error = "连接已断开"
                break
            }
            if (next.optString("Error").isNotEmpty()) { error = next.getString("Error"); break }
            workPending = next.optBoolean("WorkPending")
            canManageMemory = next.optBoolean("CanManageMemory")
            if (!canManageMemory) memoryRequested = false
            if (watchingWork) workSnapshot = next else snapshot = next
        }
    }
    val draftID = conversation.orEmpty()
    val project by page.project
    var model by page.model
    val catalog = remember(snapshot, project) { snapshot.catalog(project) }
    var draft by page.text
    var followUp by page.followUp
    var file by page.file
    var readingFile by page.readingFile
    var unconfirmed by page.unconfirmed
    DisposableEffect(page) {
        onDispose { page.save(draftID, drafts) }
    }
    fun currentIntent() = page.intent(draftID, project, model)
    val intent = currentIntent()
    val retry = unconfirmed?.retryFor(intent)
    val selectedModel = retry?.modelID ?: if (draftID.isEmpty()) catalog.selection(model) else ""
    val resolver = LocalContext.current.contentResolver
    val list = key(id) { rememberLazyListState() }
    var searching by remember { mutableStateOf(false) }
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
    if (desktop.value == Computers.active) {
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
    val browser = key(host, id) {
        val scope = rememberCoroutineScope()
        if (session != null && id.isNotBlank() && !watchingWork) remember { RemoteBrowser(host, id, scope) } else null
    }
    val context = LocalContext.current
    val links = remember(context, browser) { WebLinks(context, browser?.let { b -> { url -> b.open(url) } }) }
    CompositionLocalProvider(LocalBrowser provides browser, androidx.compose.ui.platform.LocalUriHandler provides links) {
    browser?.let { BrowserCover(it) }
    links.Menu()
    Column(Modifier.fillMaxWidth().weight(1f).padding(horizontal = if (tab == HostTab.Me || watchingWork) 0.dp else 14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        if (watchingWork) {
            pages.SaveableStateProvider(if (memoryOpen) "memory" else HostTab.Work.name) {
                WorkHome(host, workSnapshot, error, session?.optString("Project").orEmpty(),
                    memoryOnly = memoryOpen, retry = { host.wake(); attempt++ }, exit = ::closeMemory,
                    openSession = { target ->
                        history = false
                        workSession = target
                    })
            }
            return@Column
        }
        if (tab == HostTab.Me && workSession == null) {
            pages.SaveableStateProvider(HostTab.Me.name) {
                SettingsView(offline, remember(host) { host.deviceID() },
                    computers, switch, { desktop.value = Computers.active }, forget,
                    if (canManageMemory) ({ memoryRequested = true }) else null)
            }
            return@Column
        }
        if (tab == HostTab.Files || tab == HostTab.Terminal) {
            pages.SaveableStateProvider(tab.name) {
                key(session?.optString("Project")) {
                    Workspace(host, snapshot, session, tab.title) { tab = HostTab.Chat }
                }
            }
            return@Column
        }
        if (history && session != null) {
            Workspace(host, snapshot, session, "历史") { history = false }
            return@Column
        }
        val title = session?.optString("Title")?.ifBlank { "新对话" } ?: if (activeSession == null) "对话" else "新对话"
        NavBar(title = { NavTitle(title) }, principal = true, leading = {
            if (activeSession != null) NavCircleButton("chevron.left", "返回", onClick = ::closeSession)
        }, trailing = {
            if (activeSession == null) NavButtonGroup {
                NavGroupIcon("magnifyingglass", contentDescription = "搜索会话") { searching = !searching }
                NavGroupIcon("square.and.pencil", contentDescription = "新对话") { selected = "" }
            }
            else if (session != null) NavButtonGroup {
                if (browser != null) NavGroupIcon("globe", contentDescription = "电脑浏览器") { browser.show() }
                NavGroupIcon("clock", contentDescription = "历史") { history = true }
            }
        })
        if (error.isNotBlank() || offline) {
            TextButton(onClick = { host.wake(); attempt++ }) { Text(error.ifBlank { "连接中断" } + " · 重试") }
        }
        if (activeSession == null) {
            pages.SaveableStateProvider("threads") {
                ThreadList(host, threads, snapshot.rows("Projects"), { drafts[it]?.hasInput == true },
                    searching, { searching = false }, { selected = it }, { error = it })
            }
            return@Column
        }
        val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
            if (uri == null || readingFile) return@rememberLauncherForActivityResult
            file = null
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
                        name to bytes
                    }
                } catch (e: Exception) { error = e.message.orEmpty() }
                finally { readingFile = false }
            }
        }
        val messages = if (id.isEmpty() || snapshot.optString("SessionID") != id) emptyList() else snapshot.rows("Messages")
        val queue=messages.filter{it.optString("Role")=="queue"}.map{it.getString("ID").removePrefix("queue:")}
        val ripple=remember{SendRipple()}
        LaunchedEffect(messages.size, messages.lastOrNull()?.optString("Text")) {
            if (messages.isNotEmpty() && (!list.canScrollForward || (list.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0) >= messages.size - 2)) {
                list.scrollToItem(messages.lastIndex, 1000000)
            }
        }
        val swipe = projectSwipe(id, workSession == null && answering == null && !busy && !readingFile) { left ->
            val scope = session?.optString("Project") ?: project
            val target = threads.swipeTarget(id, scope, left)
            if (target != null) {
                if (target.isEmpty()) projectDraft.selectProject(scope)
                selected = target
            }
        }
        if (messages.isEmpty() && (id.isEmpty() || snapshot.optString("SessionID") == id)) {
            BoxWithConstraints(Modifier.weight(1f).fillMaxWidth().then(swipe), contentAlignment = Alignment.Center) {
                if (maxHeight >= 80.dp) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        Image(androidx.compose.ui.res.painterResource(R.drawable.gcode), null, Modifier.size(36.dp))
                        T("GCode", IosFont.title2.semibold, Theme.Text.primary)
                    }
                }
            }
        } else Box(Modifier.weight(1f).fillMaxWidth().then(swipe)) {
            LazyColumn(Modifier.fillMaxSize().touchRipple().sendRipple(ripple), state = list, verticalArrangement = Arrangement.spacedBy(Theme.Spacing.messageGap)) {
            items(messages, key = { it.getString("ID") }) { msg ->
                if(msg.optString("Role")=="queue"){
                    QueueCard(host,id,runID,session?.optString("QueuePauseID").orEmpty(),msg.getString("ID").removePrefix("queue:"),msg.getString("Text"),queue){error=it}
                    return@items
                }
                val user = msg.optString("Role") == "user"
                Row(Modifier.fillMaxWidth(), horizontalArrangement = if (user) Arrangement.End else Arrangement.Start) {
                    if (user) {
                        Surface(
                            modifier = Modifier.fillMaxWidth(.85f).wrapContentWidth(Alignment.End),
                            shape = RoundedCornerShape(Theme.Radius.bubble), color = Theme.Bubble.user,
                        ) { SelectionContainer { UserMessage(msg.getString("Text")) } }
                    } else MessageContent(host, msg)
                }
            }
            }
            if (browser != null && !offline && session?.optString("Status") == "working") {
                val active = remember(snapshot, id) { browserActivity(messages) }
                val turn = messages.lastOrNull { it.optString("Role") == "user" }?.optString("ID")
                var hidden by remember(browser, turn) { mutableStateOf(false) }
                if (active != null && !browser.visible && !hidden) Box(Modifier.align(Alignment.BottomEnd)) {
                    key(active) { BrowserPip(browser) { hidden = true } }
                }
            }
        }
        val targets = snapshot.answerTargets(id)
        if (targets.isNotEmpty()) {
            LazyRow(Modifier.fillMaxWidth()) {
                items(targets, key = { it.getString("ID") }) { child ->
                    TextButton(enabled = !offline && !busy, onClick = { answering = child.getString("ID") }) {
                        Text("回答 · " + child.getString("Title"), maxLines = 1)
                    }
                }
            }
        }
        val question = snapshot.pendingQuestion(id)
        if (question != null) {
            val questionID = question.getString("id")
            fun submit(action: () -> Unit) {
                if (busy || offline) return
                busy = true
                tasks.launch {
                    try {
                        withContext(Dispatchers.IO) { action() }
                        if (currentPage === page) error = ""
                    } catch (e: Exception) {
                        if (currentPage === page) error = e.message.orEmpty()
                    } finally { busy = false }
                }
            }
            key(questionID) {
                QuestionForm(question, busy || offline,
                    stop = { target -> submit { host.stop(id, target, questionID) } },
                    answer = { answers -> submit { host.answer(id, questionID, answers) } })
            }
            return@Column
        }
        if (answering != null || !snapshot.canCompose(id, session)) return@Column
        if (file != null) TextButton(enabled = !readingFile, onClick = { file = null }) { Text("移除 " + file!!.first, maxLines = 1) }
        if (id.isEmpty()) {
            FlowRow(
                Modifier.fillMaxWidth().padding(horizontal = 4.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                val global = JSONObject().put("ID", "").put("Title", "默认项目")
                Choice("默认项目", listOf(global) + snapshot.rows("Projects"), project, "folder", page::selectProject)
                when {
                    retry != null && selectedModel !in catalog.names -> Text(selectedModel)
                    catalog.failed -> Text("模型加载失败", color = Theme.Status.failed)
                    catalog.rows.isEmpty() -> Text("暂无可用模型")
                    else -> Choice("选择模型", catalog.rows, selectedModel, "cpu") { model = it }
                }
            }
        }
        val shape = RoundedCornerShape(ComposerBarLayout.cardRadius)
        var editing by remember(id) { mutableStateOf(false) }
        ComposerBar(true, Modifier.fillMaxWidth().padding(bottom = 8.dp, top = 6.dp).heightIn(min = 52.dp)
            .softShadow(shape, if (LocalDark.current) .16f else .065f, 12.dp, 3.dp)
            .floatingChrome(shape).fieldFocus(editing, shape).padding(8.dp)) {
            val stop = running && draft.isBlank() && file == null
            key(id) {
                LocalDictation(draft, { draft = it }, onFocus = { editing = it }) {
                    IconButton(modifier=Modifier.layoutId(ComposerBarLayout.LEADING).size(ComposerBarLayout.actionSize),enabled = !readingFile, onClick={picker.launch(arrayOf("*/*"))}){
                        Sym("plus",21.dp,contentDescription="附件")
                    }
                    if(session?.optString("Status")=="working"){
                        TextButton(modifier=Modifier.layoutId(ComposerBarLayout.LEADING),onClick={followUp=!followUp}){Text(if(followUp)"排队" else "插话")}
                    }
                }
            }
            val sendPress = remember { MutableInteractionSource() }
            IconButton(interactionSource = sendPress,
                colors = IconButtonDefaults.iconButtonColors(contentColor = if (stop) Theme.Text.primary else Theme.accent),
                modifier=Modifier.size(ComposerBarLayout.actionSize).sendRippleSource(ripple),
                enabled = !busy && !offline && (id.isNotEmpty() || selectedModel.isNotEmpty()) &&
                    (if (stop) runID.isNotEmpty() else !readingFile && (draft.isNotBlank() || file != null)), onClick = {
                if (busy || !stop && readingFile) return@IconButton
                if(!stop)ripple.fire()
                busy = true
                tasks.launch {
                    var operation = retry
                    try {
                        if (stop) {
                            withContext(Dispatchers.IO) { host.stop(id, runID, "") }
                        } else {
                            val send = retry ?: withContext(Dispatchers.IO) {
                                val attachment = intent.attachment
                                val submission: Submission = host.prepareSend(intent.session, intent.project, selectedModel, intent.text,
                                    if (running) intent.delivery else "", runID, attachment?.first.orEmpty(), attachment?.second)
                                PreparedSend(intent, selectedModel, submission)
                            }
                            operation = send
                            withContext(Dispatchers.IO) { send.submission.submit() }
                            unconfirmed = null
                            if (!readingFile && currentIntent() == intent) {
                                draft = ""
                                file = null
                                if (currentPage === page && id.isEmpty()) selected = null
                            }
                        }
                        if (currentPage === page) error = ""
                    } catch (e: Exception) {
                        if (!stop) unconfirmed = operation?.takeIf { it.submission.pending() }
                        if (currentPage === page) error = e.message.orEmpty()
                    }
                    finally { busy = false }
                }
            }) {
                val symbol = if (stop) "stop.circle.fill" else if (retry != null) "arrow.clockwise.circle" else "arrow.up.circle.fill"
                val label = if (stop) "停止" else if (retry != null) "核对并重试发送" else "发送"
                Sym(symbol, 32.dp, modifier = Modifier.actionPressure(sendPress), contentDescription = label)
            }
        }
    }
    if (tab != HostTab.Chat || selected != "") HostTabBar(tab, workPending) { next ->
        answering = null
        workSession = null
        if (next != tab) {
            history = false
            tab = next
        }
    }
    }
}

@Composable
internal fun Choice(label: String, rows: List<JSONObject>, selected: String, icon: String? = null, pick: (String) -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box {
        val background = if (icon != null) Modifier.background(Theme.Surface.card, RoundedCornerShape(50)) else Modifier
        Row(
            Modifier.pressable { open = true }.heightIn(min = 48.dp).then(background)
                .padding(horizontal = 12.dp, vertical = 9.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (icon != null) Sym(icon, 16.dp, Theme.Text.secondary, Modifier.padding(end=6.dp))
            T(rows.find{it.getString("ID")==selected}?.optString("Title")?:label,IosFont.subheadline.medium,modifier=Modifier.weight(1f,false),maxLines=1)
            Sym("chevron.down",13.dp,modifier=Modifier.padding(start=6.dp))
        }
        IosMenu(open,{open=false},rows.map{row->
            MenuItem(row.getString("Title"),checked=selected==row.getString("ID")){pick(row.getString("ID"))}
        })
    }
}

@Composable
private fun QuestionForm(question: JSONObject, disabled: Boolean, stop: (String) -> Unit, answer: (String) -> Unit) {
    val pages = question.rows("pages")
    val selected = remember { mutableStateMapOf<Int, Set<String>>() }
    val notes = remember { mutableStateMapOf<Int, String>() }
    Column(Modifier.heightIn(max = 310.dp)) {
        Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState())) {
            pages.forEachIndexed { i, page ->
                Text(page.getString("question"))
                page.rows("options").forEach { option ->
                    val label = option.getString("label")
                    val picks = selected[i].orEmpty()
                    FilterChip(selected = label in picks, onClick = {
                        selected[i] = when {
                            label in picks -> picks - label
                            page.optBoolean("multiSelect") -> picks + label
                            else -> setOf(label)
                        }
                    }, label = { Text(label) })
                }
                OutlinedTextField(notes[i].orEmpty(), { notes[i] = it }, label = { Text("补充回答") })
            }
        }
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End)) {
            val stopRunID = question.optString("stopRunId")
            if (stopRunID.isNotBlank()) {
                IconButton(enabled = !disabled, onClick = { stop(stopRunID) }) {
                    Sym("stop.circle.fill", 32.dp, contentDescription = "停止当前任务")
                }
            }
            Button(enabled = !disabled && pages.indices.all { !selected[it].isNullOrEmpty() || !notes[it].isNullOrBlank() },
                onClick = {
                    val values = JSONArray()
                    pages.indices.forEach { i ->
                        values.put(JSONObject().put("options", JSONArray(selected[i].orEmpty())).put("text", notes[i].orEmpty()))
                    }
                    answer(values.toString())
                }) { Text("提交回答") }
        }
    }
}
