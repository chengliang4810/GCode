package dev.gcode.mobile

import androidx.compose.foundation.*
import androidx.compose.foundation.pager.*
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import hostkit.Client
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.first
import org.json.JSONObject
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

internal class ThreadSelection {
    private val picked = mutableStateMapOf<String, Boolean>()
    var active by mutableStateOf(false)
        private set

    operator fun contains(id: String) = id in picked

    fun start(id: String) {
        picked.clear()
        picked[id] = true
        active = true
    }

    fun toggle(id: String) {
        if (picked.remove(id) == null) picked[id] = true
    }

    fun close() {
        active = false
        picked.clear()
    }
}

internal fun threadPageScale(distance: Float): Float =
    1f - .045f * kotlin.math.abs(distance).coerceIn(0f, 1f)

@Composable
internal fun ColumnScope.ThreadList(host: Client, sessions: List<JSONObject>, projects: List<JSONObject>,
    canControl: Boolean, online: Boolean,
    selection: ThreadSelection, hasDraft: (String) -> Boolean, searching: Boolean,
    closeSearch: () -> Unit, open: (String) -> Unit, fail: (String) -> Unit) {
    var query by androidx.compose.runtime.saveable.rememberSaveable { mutableStateOf("") }
    val pager = rememberPagerState { 3 }
    val editable = canControl && online
    val picking = selection.active && editable
    androidx.activity.compose.BackHandler(picking, onBack = selection::close)
    var rename by remember { mutableStateOf("") }
    var title by remember { mutableStateOf("") }
    val tasks=rememberCoroutineScope()
    val reduced = plainEffects
    var revealed by remember(host, query, picking, pager.currentPage, editable) { mutableStateOf<String?>(null) }
    var deleting by remember(host) { mutableStateOf<String?>(null) }
    val pendingPins = remember(host) { mutableStateMapOf<String, Boolean>() }
    val latestSessions by rememberUpdatedState(sessions)
    LaunchedEffect(editable) {
        if (!editable) {
            selection.close()
            deleting = null
            rename = ""
        }
    }
    androidx.activity.compose.BackHandler(revealed != null) { revealed = null }
    fun pinThread(id: String, target: Boolean) {
        if (pendingPins.containsKey(id)) return
        pendingPins[id] = target
        tasks.launch {
            try {
                withContext(Dispatchers.IO) { host.pin(id, target) }
                withTimeoutOrNull(5_000) {
                    snapshotFlow { latestSessions.find { it.optString("ID") == id }?.optBoolean("Pinned") }
                        .first { it == target || it == null }
                }
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) { fail(e.message.orEmpty()) }
            finally { pendingPins.remove(id) }
        }
    }
    val names = remember(projects) {
        projects.associate { it.getString("ID") to it.optString("Title") } + ("" to "默认项目")
    }
    fun execute(work:()->Unit) {
        tasks.launch {
            try { withContext(Dispatchers.IO){work()} }
            catch(e:Exception){fail(e.message.orEmpty())}
        }
    }
    val (archivedSessions, activeSessions) = remember(sessions, names, query) {
        val matches = if (query.isBlank()) sessions else sessions.filter { it.matchesThread(query, names) }
        matches.partition { it.optBoolean("Archived") }
    }
    if (searching) {
        val requester = remember { FocusRequester() }
        SearchField(query, { selection.close(); query = it }, "会话或项目",
            hidesKeyboard = true, focusRequester = requester, label = "搜索会话或项目")
        LaunchedEffect(Unit) { requester.requestFocus() }
        androidx.activity.compose.BackHandler(!picking) { closeSearch() }
    } else LaunchedEffect(Unit) { query = "" }
    ThreadPicker(pager, selection::close)
    val now by produceState(System.currentTimeMillis()) {
        while (true) { delay(60_000); value = System.currentTimeMillis() }
    }
    val targets = if (picking) activeSessions.filter { it.getString("ID") in selection } else emptyList()
    val allPinned=targets.isNotEmpty() && targets.all{pendingPins[it.getString("ID")] ?: it.optBoolean("Pinned")}
    fun batch(update:(String)->Unit){
        val ids=targets.map{it.getString("ID")}
        selection.close()
        execute{ids.forEach(update)}
    }
    HorizontalPager(
        state = pager, modifier = Modifier.weight(1f).fillMaxWidth(),
        pageSpacing = 12.dp, beyondViewportPageCount = 1, userScrollEnabled = !picking
    ) { page ->
        val pageLayer = if (reduced) Modifier.fillMaxSize() else Modifier.fillMaxSize().graphicsLayer {
            val scale = threadPageScale(page - pager.currentPage - pager.currentPageOffsetFraction)
            scaleX = scale
            scaleY = scale
        }
        val visible = if (page == 2) archivedSessions else activeSessions
        val sections = remember(visible, page) {
            if (page == 1) visible.groupBy { it.optString("Project") } else mapOf("" to visible)
        }
        if (visible.isEmpty()) {
            Box(pageLayer, contentAlignment = Alignment.Center) {
                ContentUnavailable(if (query.isNotBlank()) "无匹配结果" else if (page == 2) "暂无归档" else "暂无对话",
                    if (query.isNotBlank()) "magnifyingglass" else if (page == 2) "archivebox" else "bubble.left.and.bubble.right")
            }
            return@HorizontalPager
        }
        LazyColumn(pageLayer, contentPadding = PaddingValues(vertical = 6.dp)){
            sections.forEach { (pid,threads)->
                if(page==1) item(key="project:$pid"){ T(names[pid]?:"未分组", IosFont.headline, Theme.Text.primary, Modifier.padding(start=12.dp,top=16.dp,bottom=8.dp)) }
                itemsIndexed(threads,key={_,item->item.getString("ID")}){ index, r->
                    val id=r.getString("ID")
                    var menu by remember(editable) { mutableStateOf(false) }
                    val pinned=pendingPins[id] ?: r.optBoolean("Pinned")
                    val archived=r.optBoolean("Archived")
                    val pin=SwipeAction(if(pinned)"取消置顶" else "置顶","pin.fill",Theme.Status.star){pinThread(id,!pinned)}
                    val delete=SwipeAction("删除","trash",Sys.red){deleting=id}
                    val archive=SwipeAction(if(archived)"恢复" else "归档","archivebox",MaterialTheme.colorScheme.primary){execute{host.archive(id,!archived)}}
                    val edit=SwipeAction("重命名","pencil",Theme.accent){title=r.optString("Title");rename=id}
                    val top = if (index == 0) 22.dp else 0.dp
                    val bottom = if (index == threads.lastIndex) 22.dp else 0.dp
                    val shape = RoundedCornerShape(top, top, bottom, bottom)
                    val expanded = !picking && page == pager.currentPage && revealed == id
                    SwipeActions(editable && !picking, expanded, { revealed = if (it) id else null }, archive, delete,
                        (if (reduced) Modifier else Modifier.animateItem()).clip(shape)) {
                        val checked = id in selection
                        val interaction = if (picking) Modifier.toggleable(checked, role = Role.Checkbox) {
                            selection.toggle(id)
                        } else Modifier.combinedClickable(
                                onClick = {
                                    if (revealed != null) revealed = null
                                    else if (archived && editable) menu = true else open(id)
                                }, onLongClick = if (editable) ({ revealed = null; menu = true }) else null
                            )
                        Column(Modifier.fillMaxWidth().background(if (checked) Theme.Surface.cardPicked else Theme.Surface.card)) {
                            if (index > 0) HorizontalDivider(Modifier.padding(start = Theme.Spacing.gutter), 0.5.dp, Theme.Palette.border)
                            Row(Modifier.fillMaxWidth().then(interaction).heightIn(min = 64.dp)
                                .padding(start = Theme.Spacing.gutter, end = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                                ThreadSummary(r, if (page == 1) null else names[r.optString("Project")], pinned, hasDraft(id), now)
                                if (picking) Box(Modifier.size(Theme.Spacing.action), contentAlignment = Alignment.Center) {
                                    Sym(if (checked) "checkmark.circle.fill" else "circle", 19.dp, Theme.accent)
                                } else if (canControl) Box {
                                    IconButton(enabled=online,onClick={revealed=null;menu=true}){Sym("ellipsis",17.dp,Theme.Text.detail,contentDescription="更多")}
                                    IosMenu(menu,{menu=false},buildList{
                                        for(action in if(archived)listOf(archive,delete) else listOf(pin,edit,archive,delete)){
                                            add(MenuItem(action.title,action.symbol){action.action()})
                                        }
                                        if (!archived) add(MenuItem("多选","checkmark.circle") { selection.start(id) })
                                    },alignment=Alignment.TopEnd)
                                }
                            }
                        }
                    }
                }
            }
        }
    }
    if (picking) ThreadPickBar(targets.size, allPinned,
        pin = { batch { host.pin(it, !allPinned) } }, archive = { batch { host.archive(it, true) } }, done = selection::close)
    deleting?.let { id ->
        val target = sessions.firstOrNull { it.optString("ID") == id }
        if (target == null) LaunchedEffect(id) { deleting = null }
        else key(id) {
            val name = target.optString("Title").ifBlank { "新对话" }.take(48)
            WorkConfirm("永久删除会话？", "将删除「$name」及其消息，此操作无法撤销。", { deleting = null }) {
                execute { host.deleteSession(id) }
            }
        }
    }
    if(rename.isNotEmpty()) IosAlert("重命名会话",buttons=listOf(
        AlertButton("取消",AlertButton.Role.Cancel){rename=""},
        AlertButton("保存"){val target=rename;val text=title;rename="";execute{host.rename(target,text)}}
    ),onDismiss={rename=""},field=AlertField("会话名称",title,{title=it}))
}

// Reading currentPage here keeps a selection change out of the list composition.
@Composable
private fun ThreadPicker(pager: PagerState, onSwitch: () -> Unit) {
    val tasks = rememberCoroutineScope()
    val reduced = plainEffects
    val labels = remember { listOf("最近", "项目", "已归档") }
    SegmentedPicker(labels.indices.toList(), pager.currentPage, { labels[it] }, { page ->
        onSwitch()
        tasks.launch {
            if (reduced) pager.scrollToPage(page)
            else pager.animateScrollToPage(page, animationSpec = Motion.snappy())
        }
    }, dragPosition = { pager.currentPage + pager.currentPageOffsetFraction })
}

internal class QueueEdit(val id: String, original: String, val files: List<String>) {
    var expected = original
        private set
    var draft by mutableStateOf(original)
    var saving by mutableStateOf(false)
    var notice by mutableStateOf<Notice?>(null)
        private set

    fun current(messages: List<JSONObject>): JSONObject? =
        messages.find { it.optString("Role") == "queue" && it.optString("ID") == "queue:$id" }

    fun canSave(row: JSONObject?): Boolean = row != null && (draft.isNotBlank() || files.isNotEmpty())

    class Notice(reason: String, val latest: String?) {
        val message = if (latest == null) reason else "$reason\n\n当前正文\n${latest.ifEmpty { "（空）" }}"
    }

    fun failed(reason: String, current: String) {
        notice = Notice(reason, current.takeIf { it != expected })
    }

    fun onProjection(current: String) {
        val pending = notice ?: return
        if (pending.latest == null && current != expected) notice = Notice(pending.message, current)
    }

    fun dismiss() {
        notice = null
    }

    fun continueFrom(shown: String) {
        expected = shown
    }
}

@Composable
internal fun QueueCard(
    host: Client, session: String, runID: String, pauseID: String, message: JSONObject,
    queue: List<String>, canManage: Boolean, online: Boolean, edit: (QueueEdit) -> Unit, fail: (String) -> Unit,
) {
    val id = message.getString("ID").removePrefix("queue:")
    val text = message.getString("Text")
    val files = remember(message) { message.attachmentNames() }
    val index = queue.indexOf(id)
    var menu by remember(online) { mutableStateOf(false) }
    var removing by remember(online) { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    val tasks = rememberCoroutineScope()
    val ready = canManage && online && index >= 0
    fun submit(work: () -> Unit) {
        if (!ready || busy) return
        busy = true
        tasks.launch {
            try {
                withContext(Dispatchers.IO) { work() }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                fail(e.message.orEmpty().ifBlank { "电脑未能完成操作，请重试。" })
            } finally { busy = false }
        }
    }
    if (canManage && pauseID.isNotEmpty() && index == 0) {
        TextButton(enabled = online && !busy && runID.isEmpty(), onClick = { submit { host.resumeQueue(session, pauseID) } }) {
            Sym("pause.fill")
            Text("恢复队列", Modifier.padding(start = Theme.Spacing.inline))
        }
    }
    OutlinedCard(Modifier.fillMaxWidth()) {
        Row(Modifier.padding(horizontal = 12.dp).heightIn(min = Theme.Spacing.action),
            verticalAlignment = Alignment.CenterVertically) {
            Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically) {
                Sym("clock", 16.dp, Theme.Text.detail, contentDescription = "排队中")
                T((index + 1).toString(), IosFont.footnote.tabularDigits, Theme.Text.detail,
                    Modifier.padding(start = Theme.Spacing.compact), maxLines = 1)
            }
            if (canManage) {
                if (runID.isNotEmpty()) {
                    TextButton(enabled = ready && !busy, onClick = { submit { host.steerQueued(session, id, runID) } }) { Text("插话") }
                } else {
                    TextButton(enabled = ready && !busy, onClick = { submit { host.runQueued(session, id) } }) { Text("单独执行") }
                }
                Box {
                    IconButton(enabled = ready && !busy, onClick = { menu = true }) {
                        Sym("ellipsis", 17.dp, Theme.Text.detail, contentDescription = "队列操作")
                    }
                    if (menu) IosMenu(true, { menu = false }, buildList {
                        add(MenuItem("编辑", "pencil") { edit(QueueEdit(id, text, files)) })
                        if (index > 0) add(MenuItem("上移", "arrow.up") {
                            submit { host.moveQueued(session, id, queue[index - 1], false) }
                        })
                        if (index < queue.lastIndex) add(MenuItem("下移", "arrow.down") {
                            submit { host.moveQueued(session, id, queue[index + 1], true) }
                        })
                        add(MenuItem("移除", "trash", destructive = true) { removing = true })
                    }, alignment = Alignment.TopEnd)
                }
            }
        }
        if (text.isNotBlank()) Text(text, Modifier.padding(start = 12.dp, end = 12.dp, bottom = 12.dp))
        MessageAttachments(files, user = false)
    }
    if (removing && canManage) {
        val detail = (listOf(text) + files).filter { it.isNotBlank() }.joinToString("\n").take(160)
        WorkConfirm("移除排队消息？", detail, { removing = false }, "移除") {
            submit { host.removeQueued(session, id) }
        }
    }
}

@Composable
internal fun QueueEditor(
    connection: ComputerConnection, session: String, edit: QueueEdit, row: JSONObject?, canManage: Boolean,
) {
    val live = connection.ready
    val current = row?.getString("Text")
    val edits = connection.screen.queueEdits
    val allowed = canManage && edit.canSave(row)
    LaunchedEffect(edit, current, edit.notice) { current?.let(edit::onProjection) }
    fun close() { edits.remove(session, edit) }
    fun save() {
        if (edit.saving || !connection.ready || !allowed || edits[session] !== edit) return
        val expected = edit.expected
        val value = edit.draft
        edit.saving = true
        connection.tasks.launch {
            try {
                withContext(Dispatchers.IO) { connection.host.editQueued(session, edit.id, expected, value) }
                close()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                val frame = connection.screen.snapshot
                val latest = if (frame.optString("SessionID") == session) edit.current(frame.rows("Messages")) else null
                edit.failed(e.message.orEmpty().ifBlank { "电脑未能完成操作，请重试。" }, latest?.optString("Text") ?: expected)
            } finally { edit.saving = false }
        }
    }
    EditorSheet("编辑排队消息", edit.saving, live, allowed, ::close, ::save, "保存") {
        WorkField("消息", edit.draft, lines = 3) { edit.draft = it }
        MessageAttachments(edit.files, user = false)
        val showNotice = live && !edit.saving && (row == null || !canManage)
        T(if (row == null) "消息已离开队列，仍可复制草稿。" else "当前不可再编辑，仍可复制草稿。",
            IosFont.footnote, Theme.Text.detail,
            if (showNotice) Modifier.semantics { liveRegion = LiveRegionMode.Polite }
            else Modifier.clearAndSetSemantics { }.alpha(0f))
        edit.notice?.let { notice ->
            val shown = notice.latest
            val buttons = if (shown == null) listOf(AlertButton("好")) else listOf(
                AlertButton("取消", AlertButton.Role.Cancel),
                AlertButton("基于此版本继续") { edit.continueFrom(shown) },
            )
            IosAlert("未能保存排队消息", notice.message, buttons, onDismiss = edit::dismiss)
        }
    }
}

@Composable
private fun RowScope.ThreadSummary(row: JSONObject, project: String?, pinned: Boolean, draft: Boolean, now: Long) {
    val status = row.optString("Status")
    val waiting = status == "awaitingInput"
    val updated = row.optLong("UpdatedAt")
    val largeText = LocalDensity.current.fontScale > 1.5f
    val whenUpdated = remember(updated, now) { threadTime(updated, now, ZoneId.systemDefault()) }
    Column(Modifier.weight(1f).padding(vertical = 9.dp), verticalArrangement = Arrangement.spacedBy(SettingsGrid.subtitleGapY)) {
        Row(verticalAlignment=Alignment.CenterVertically, horizontalArrangement=Arrangement.spacedBy(5.dp)) {
            if (pinned) Sym("pin.fill", 13.dp, Theme.accent, contentDescription = "已置顶")
            T(row.threadTitle,
                if (waiting) IosFont.body.semibold else IosFont.body.medium,
                Theme.Text.primary, maxLines = 2)
        }
        @Composable fun Details() {
            when (status) {
                "awaitingInput" -> Sym("exclamationmark.bubble", 14.dp, Theme.Status.waiting, contentDescription = "等待回答")
                "working" -> Sym("timer", 14.dp, Theme.accent, contentDescription = "进行中")
                "errored" -> Sym("exclamationmark.circle", 14.dp, Theme.Status.failed, contentDescription = "执行失败")
            }
            if (draft) Sym("pencil", 14.dp, Theme.accent, contentDescription = "草稿")
            if (!project.isNullOrBlank()) {
                T(project, IosFont.footnote, Theme.Text.detail, maxLines = if (largeText) 2 else 1)
            }
        }
        val spacing = Arrangement.spacedBy(Theme.Spacing.compact)
        if (largeText && !project.isNullOrBlank()) {
            FlowRow(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween,
                itemVerticalAlignment = Alignment.CenterVertically) {
                Row(Modifier.padding(end = Theme.Spacing.compact), verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = spacing) { Details() }
                if (whenUpdated.isNotEmpty()) {
                    T(whenUpdated, IosFont.caption.tabularDigits, Theme.Text.detail, maxLines = 1)
                }
            }
        } else {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = spacing) {
                Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = spacing) { Details() }
                if (whenUpdated.isNotEmpty()) {
                    T(whenUpdated, IosFont.footnote.tabularDigits, Theme.Text.detail, maxLines = 1)
                }
            }
        }
    }
}

private val threadDate = DateTimeFormatter.ofPattern("M月d日", Locale.CHINA)
private val threadFullDate = DateTimeFormatter.ofPattern("yyyy/M/d", Locale.CHINA)

internal fun threadTime(updated: Long, now: Long, zone: ZoneId): String {
    if (updated <= 0) return ""
    val minutes = (now - updated) / 60_000
    if (minutes < 1) return "刚刚"
    if (minutes < 60) return "${minutes}分钟前"
    val date = Instant.ofEpochMilli(updated).atZone(zone).toLocalDate()
    val today = Instant.ofEpochMilli(now).atZone(zone).toLocalDate()
    return when {
        date == today -> "${minutes / 60}小时前"
        date == today.minusDays(1) -> "昨天"
        date.year == today.year -> date.format(threadDate)
        else -> date.format(threadFullDate)
    }
}
