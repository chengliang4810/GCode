package dev.gcode.mobile

import androidx.compose.foundation.*
import androidx.compose.foundation.pager.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.focus.FocusRequester
import hostkit.Client
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.first
import org.json.JSONObject

internal fun threadPageScale(distance: Float): Float =
    1f - .045f * kotlin.math.abs(distance).coerceIn(0f, 1f)

@Composable
fun ColumnScope.ThreadList(host:Client,sessions:List<JSONObject>,projects:List<JSONObject>,hasDraft:(String)->Boolean,searching:Boolean,closeSearch:()->Unit,open:(String)->Unit,fail:(String)->Unit) {
    var query by androidx.compose.runtime.saveable.rememberSaveable { mutableStateOf("") }
    val pager = rememberPagerState { 3 }
    var picking by remember(query) { mutableStateOf(false) }
    val picked=remember(picking){mutableStateMapOf<String,Boolean>()}
    androidx.activity.compose.BackHandler(picking){picking=false}
    var rename by remember { mutableStateOf("") }
    var title by remember { mutableStateOf("") }
    val tasks=rememberCoroutineScope()
    val reduced = plainEffects
    var revealed by remember(host, query, picking, pager.currentPage) { mutableStateOf<String?>(null) }
    var deleting by remember(host) { mutableStateOf<String?>(null) }
    val pendingPins = remember(host) { mutableStateMapOf<String, Boolean>() }
    val latestSessions by rememberUpdatedState(sessions)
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
    val names = remember(projects) { projects.associate { it.getString("ID") to it.optString("Title") } }
    fun execute(work:()->Unit) {
        tasks.launch {
            try { withContext(Dispatchers.IO){work()} }
            catch(e:Exception){fail(e.message.orEmpty())}
        }
    }
    val (archivedSessions, activeSessions) = remember(sessions, names, query) {
        val matches = if (query.isEmpty()) sessions else sessions.filter {
            it.optString("Title").contains(query, true) ||
                names[it.optString("Project")].orEmpty().contains(query, true)
        }
        matches.partition { it.optBoolean("Archived") }
    }
    if (searching) {
        val requester = remember { FocusRequester() }
        SearchField(query, { query = it }, "搜索会话或项目", height = 40.dp, focusRequester = requester)
        LaunchedEffect(Unit) { requester.requestFocus() }
        androidx.activity.compose.BackHandler(!picking) { closeSearch() }
    } else LaunchedEffect(Unit) { query = "" }
    ThreadPicker(pager) { picking = false }
    val now by produceState(System.currentTimeMillis()) {
        while (true) { delay(60_000); value = System.currentTimeMillis() }
    }
    val targets = if (picking) activeSessions.filter { it.getString("ID") in picked } else emptyList()
    val allPinned=targets.isNotEmpty() && targets.all{pendingPins[it.getString("ID")] ?: it.optBoolean("Pinned")}
    fun batch(update:(String)->Unit){
        val ids=targets.map{it.getString("ID")}
        picking=false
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
                ContentUnavailable(if (query.isNotEmpty()) "没有匹配的会话" else if (page == 2) "暂无归档" else "暂无对话",
                    if (query.isNotEmpty()) "magnifyingglass" else if (page == 2) "archivebox" else "bubble.left.and.bubble.right")
            }
            return@HorizontalPager
        }
        LazyColumn(pageLayer, contentPadding = PaddingValues(vertical = 6.dp)){
            sections.forEach { (pid,threads)->
                if(page==1) item(key="project:$pid"){ T(names[pid]?:"未分组", IosFont.headline, Theme.Text.primary, Modifier.padding(start=12.dp,top=16.dp,bottom=8.dp)) }
                itemsIndexed(threads,key={_,item->item.getString("ID")}){ index, r->
                    val id=r.getString("ID")
                    var menu by remember{mutableStateOf(false)}
                    val pinned=pendingPins[id] ?: r.optBoolean("Pinned")
                    val archived=r.optBoolean("Archived")
                    val pin=SwipeAction(if(pinned)"取消置顶" else "置顶","pin.fill",androidx.compose.ui.graphics.Color(0xff965500)){pinThread(id,!pinned)}
                    val delete=SwipeAction("删除","trash",Sys.red){deleting=id}
                    val archive=SwipeAction(if(archived)"恢复" else "归档","archivebox",MaterialTheme.colorScheme.primary){execute{host.archive(id,!archived)}}
                    val edit=SwipeAction("重命名","pencil",androidx.compose.ui.graphics.Color(0xff4662a5)){title=r.optString("Title");rename=id}
                    val top = if (index == 0) 22.dp else 0.dp
                    val bottom = if (index == threads.lastIndex) 22.dp else 0.dp
                    val shape = RoundedCornerShape(top, top, bottom, bottom)
                    val expanded = !picking && page == pager.currentPage && revealed == id
                    SwipeActions(!picking, expanded, { revealed = if (it) id else null }, archive, delete,
                        (if (reduced) Modifier else Modifier.animateItem()).clip(shape)) {
                        Column(Modifier.fillMaxWidth().background(if (id in picked) Theme.Surface.cardPicked else Theme.Surface.card)) {
                            if (index > 0) HorizontalDivider(Modifier.padding(start = 16.dp), 0.5.dp, Sys.separator)
                            Row(Modifier.fillMaxWidth().combinedClickable(
                                onClick = {
                                    if (revealed != null) revealed = null
                                    else if (picking) { if (picked.remove(id) == null) picked[id] = true }
                                    else if (archived) menu = true else open(id)
                                }, onLongClick = { revealed = null; menu = true }
                            ).heightIn(min = 64.dp).padding(start=16.dp,end=4.dp), verticalAlignment=Alignment.CenterVertically) {
                                if (picking) Sym(if (id in picked) "checkmark.circle.fill" else "circle",20.dp,modifier=Modifier.padding(end=10.dp))
                                ThreadSummary(r, if (page == 1) null else names[r.optString("Project")], pinned, hasDraft(id), now)
                                Box{
                                    IconButton(onClick={revealed=null;menu=true}){Sym("ellipsis",17.dp,Sys.secondaryLabel,contentDescription="更多")}
                                    IosMenu(menu,{menu=false},buildList{
                                        for(action in if(archived)listOf(archive,delete) else listOf(pin,edit,archive,delete)){
                                            add(MenuItem(action.title,action.symbol){action.action()})
                                        }
                                        if(!archived&&!picking)add(MenuItem("多选","checkmark.circle"){picking=true;picked[id]=true})
                                    },alignment=Alignment.TopEnd)
                                }
                            }
                        }
                    }
                }
            }
        }
    }
    if(picking) ThreadPickBar(targets.size,allPinned,Modifier.align(Alignment.CenterHorizontally).padding(bottom=8.dp),
        pin={batch{host.pin(it,!allPinned)}},archive={batch{host.archive(it,true)}},done={picking=false})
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

@Composable
fun QueueCard(host:Client,session:String,runID:String,pauseID:String,id:String,text:String,queue:List<String>,fail:(String)->Unit){
    var edit by remember{mutableStateOf(false)}
    var draft by remember{mutableStateOf(text)}
    var menu by remember{mutableStateOf(false)}
    var remove by remember{mutableStateOf(false)}
    val tasks=rememberCoroutineScope()
    val index=queue.indexOf(id)
    fun run(work:()->Unit){
        menu=false
        tasks.launch{
            try{withContext(Dispatchers.IO){work()};edit=false;remove=false}
            catch(e:Exception){fail(e.message.orEmpty())}
        }
    }
    if (pauseID.isNotEmpty() && index == 0) {
        TextButton(enabled = runID.isEmpty(), onClick = { run { host.resumeQueue(session, pauseID) } }) {
            Sym("pause.fill", contentDescription = "队列已暂停")
            Text("恢复队列", Modifier.padding(start = 8.dp))
        }
    }
    OutlinedCard(Modifier.fillMaxWidth()){
        Row(Modifier.padding(horizontal=12.dp),verticalAlignment=Alignment.CenterVertically){
            Text("排队中 · ${index+1}",Modifier.weight(1f),style=MaterialTheme.typography.labelMedium)
            if (runID.isNotEmpty()) {
                TextButton(onClick = { run { host.steerQueued(session, id, runID) } }) { Text("插话") }
            } else {
                TextButton(onClick = { run { host.runQueued(session, id) } }) { Text("单独执行") }
            }
            Box{
                IconButton(onClick={menu=true}){Sym("ellipsis",17.dp,Sys.secondaryLabel,contentDescription="更多")}
                DropdownMenu(expanded=menu,onDismissRequest={menu=false}){
                    DropdownMenuItem(text={Text("编辑")},onClick={draft=text;edit=true;menu=false})
                    if(index>0) DropdownMenuItem(text={Text("上移")},onClick={run{host.moveQueued(session,id,queue[index-1],false)}})
                    if(index<queue.lastIndex) DropdownMenuItem(text={Text("下移")},onClick={run{host.moveQueued(session,id,queue[index+1],true)}})
                    DropdownMenuItem(text={Text("移除")},onClick={remove=true;menu=false})
                }
            }
        }
        Text(text,Modifier.padding(12.dp))
    }
    if(edit||remove) AlertDialog(onDismissRequest={edit=false;remove=false},
        title={Text(if(edit)"编辑排队消息" else "移除排队消息？")},
        text={if(edit)OutlinedTextField(draft,{draft=it},maxLines=8) else Text(text,maxLines=4)},
        confirmButton={TextButton(enabled=remove||draft.isNotBlank(),onClick={
            if(edit)run{host.editQueued(session,id,draft)} else run{host.removeQueued(session,id)}
        }){Text(if(edit)"保存" else "移除")}},
        dismissButton={TextButton(onClick={edit=false;remove=false}){Text("取消")}})
}

@Composable
private fun RowScope.ThreadSummary(row: JSONObject, project: String?, pinned: Boolean, draft: Boolean, now: Long) {
    val status = row.optString("Status")
    val waiting = status == "awaitingInput"
    val subtitle = IosFont.subheadline
    Column(Modifier.weight(1f).padding(vertical=9.dp), verticalArrangement=Arrangement.spacedBy(3.dp)) {
        Row(verticalAlignment=Alignment.CenterVertically, horizontalArrangement=Arrangement.spacedBy(5.dp)) {
            if (pinned) Sym("pin.fill", 13.dp, Theme.Status.star)
            T(row.optString("Title").ifBlank { "新对话" },
                if (waiting) IosFont.body.semibold else IosFont.body.medium,
                Theme.Text.primary, maxLines = 2)
        }
        Row(verticalAlignment=Alignment.CenterVertically, horizontalArrangement=Arrangement.spacedBy(6.dp)) {
            if (!project.isNullOrBlank()) {
                T(project, subtitle, Sys.secondaryLabel, Modifier.weight(1f, false), maxLines=1)
            }
            when {
                waiting -> T("等待回答", subtitle, Theme.Status.waiting)
                status == "working" -> {
                    BreathingDot(Theme.accent, 8.dp, true)
                    T("进行中", subtitle, Theme.accent)
                }
                else -> {
                    val updated = row.optLong("UpdatedAt")
                    if (updated > 0) T(android.text.format.DateUtils.getRelativeTimeSpanString(
                        updated, now, android.text.format.DateUtils.MINUTE_IN_MILLIS,
                        android.text.format.DateUtils.FORMAT_ABBREV_RELATIVE).toString(), subtitle, Sys.secondaryLabel, maxLines=1)
                }
            }
            if (draft) {
                Sym("pencil", 12.dp, Theme.accent)
                T("草稿", subtitle, Theme.accent)
            }
        }
    }
    if (waiting) BreathingDot(Theme.Status.waiting,9.dp,false)
}
