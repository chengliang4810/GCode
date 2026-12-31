package dev.gcode.mobile

import android.content.Context
import android.view.inputmethod.InputMethodManager
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.draw.clip
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.*
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import hostkit.Client
import kotlinx.coroutines.*
import kotlinx.coroutines.channels.Channel
import org.json.JSONObject

internal data class FileDraft(
    val project: String, val directory: String, val path: String, val ref: String,
    val binding: String, val original: String, var text: String
)

@Composable
internal fun ColumnScope.Workspace(host: Client, snapshot: JSONObject, session: JSONObject?, tab: String,
    screen: ComputerScreen, live: Boolean, exit: () -> Unit
) {
    val canControl = snapshot.optBoolean("CanControl")
    val writable = canControl && live
    val draft = screen.fileDraft.takeIf { tab == "文件" && canControl }

    var project by rememberSaveable { mutableStateOf(draft?.project ?: session?.optString("Project").orEmpty()) }
    var path by rememberSaveable { mutableStateOf(draft?.directory.orEmpty()) }
    var fileID by rememberSaveable { mutableStateOf(draft?.ref.orEmpty()) }
    var file by rememberSaveable { mutableStateOf(draft?.path.orEmpty()) }
    var terminal by rememberSaveable { mutableStateOf("") }
    var error by remember { mutableStateOf("") }
    var confirm by remember { mutableStateOf("") }
    var revision by remember { mutableIntStateOf(0) }
    var pending by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    fun action(work: () -> Unit) {
        if (!writable || pending) return
        pending = true
        scope.launch {
            try { withContext(Dispatchers.IO) { work() }; error = "" }
            catch (e: Exception) { error = e.message.orEmpty() }
            finally { pending = false }
        }
    }
    fun back() {
        when {
            terminal.isNotEmpty() -> terminal = ""
            file.isNotEmpty() -> file = ""
            path.isNotEmpty() -> path = path.substringBeforeLast('/', "")
            tab == "文件" && session == null && project.isNotEmpty() -> project = ""
            else -> exit()
        }
        error = ""
    }
    BackHandler { back() }
    if (tab == "终端" && !canControl) {
        NavBar(title = { NavTitle(tab) })
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
            ContentUnavailable("终端不可用", "terminal", "当前设备只有读取权限。")
        }
        return
    }
    val projects = snapshot.rows("Projects")
    val projectTitle = projects.find { it.optString("ID") == project }?.optString("Title").orEmpty()
    val root = if (tab == "文件") projectTitle.ifBlank { tab } else tab
    NavBar(title={NavTitle(file.ifEmpty{path.ifEmpty{root}}.substringAfterLast('/'))},
        leading={
            if (tab == "历史" || (tab == "文件" && session == null && project.isNotEmpty()) || terminal.isNotEmpty() || file.isNotEmpty() || path.isNotEmpty())
                NavCircleButton("chevron.left","返回",onClick=::back)
        },
        trailing={
            if(terminal.isEmpty()&&file.isEmpty()&&path.isEmpty()&&session==null&&tab=="终端"){
                Box(Modifier.widthIn(max=132.dp)){Choice("项目",snapshot.rows("Projects"),project){project=it}}
            }
            if(tab=="终端"&&terminal.isEmpty())NavCircleButton("plus","新建终端",enabled=writable && !pending){
                action{host.createTerminal(project,session?.optString("ID").orEmpty())}
            }
        })
    if (error.isNotBlank()) Text(error, color = MaterialTheme.colorScheme.error)
    when {
        tab == "历史" -> History(host, session!!.getString("ID"))
        tab == "终端" && terminal.isNotEmpty() -> key(terminal,revision) {
            TerminalBrowserLinks(host, snapshot, terminal) {
                TerminalPane(host,terminal) { error = ""; revision++ }
            }
        }
        tab == "终端" -> {
            val terms = snapshot.rows("Terminals").filter { project.isEmpty() || it.optString("Project") == project }
            if (terms.isEmpty()) {
                Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    ContentUnavailable("暂无终端", "terminal", "使用终端前，请在电脑上授权此设备。") {
                        if (writable) UnavailableActionButton("新建终端") {
                            action { host.createTerminal(project, session?.optString("ID").orEmpty()) }
                        }
                    }
                }
            }
            LazyColumn {
                itemsIndexed(terms,key={_,item -> item.getString("ID")}) { index, term ->
                    val tid = term.getString("ID")
                    WorkspaceRow(index, terms.size, "terminal", term.optString("Title").ifBlank { tid },
                        onClick = { if (writable) terminal = tid }) {
                        Box {
                            var menu by remember { mutableStateOf(false) }
                            IconButton(enabled = writable && !pending, onClick = { menu = true }) { Sym("ellipsis", tint=Sys.secondaryLabel, contentDescription="终端操作") }
                            IosMenu(menu,{menu=false},listOf(MenuItem("结束终端","trash"){confirm=tid}),alignment=Alignment.TopEnd)
                        }
                    }
                }
            }
            if(confirm.isNotEmpty()) AlertDialog(onDismissRequest={confirm=""},title={Text("结束宿主上的终端进程？")},
                confirmButton={ TextButton(enabled = writable && !pending, onClick={val id=confirm;confirm="";action{host.endTerminal(id)}}){Text("结束")} },
                dismissButton={ TextButton(onClick={confirm=""}){Text("取消")} })
        }
        project.isEmpty() -> {
            if (projects.isEmpty()) {
                Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    ContentUnavailable("暂无项目", "folder", "在电脑上打开项目后即可浏览文件。")
                }
            } else {
                var filter by rememberSaveable { mutableStateOf("") }
                SearchField(filter, { filter = it }, "搜索项目")
                val matches = projects.filter { it.optString("Title").contains(filter, true) }
                LazyColumn(contentPadding=PaddingValues(vertical=6.dp)) {
                    if (matches.isEmpty()) item { ContentUnavailable("没有匹配的项目","magnifyingglass",modifier=Modifier.padding(top=56.dp)) }
                    itemsIndexed(matches, key={_,r->r.getString("ID")}) { index, row ->
                        WorkspaceRow(index, matches.size, "folder.fill", row.optString("Title"),
                            onClick={ project=row.getString("ID") }) { Disclosure() }
                    }
                }
            }
        }
        else -> key(project,path,file,revision) {
            var listing by remember { mutableStateOf<JSONObject?>(null) }
            var picture by remember{mutableStateOf<android.graphics.Bitmap?>(null)}
            var content by remember { mutableStateOf<String?>(null) }
            val restored = draft?.takeIf { it.ref == fileID && it.path == file && it.project == project }
            var document by remember { mutableStateOf(restored?.binding.orEmpty()) }
            val editorScope = rememberCoroutineScope()
            var loading by remember { mutableStateOf(true) }
            val pid=project
            val dir=path
            val target=file
            LaunchedEffect(Unit) {
                error=""
                try {
                    if(target.isEmpty()) listing=withContext(Dispatchers.IO){JSONObject(host.files(pid,dir).decodeToString())}
                    else if(target.substringAfterLast('.',"").lowercase() in setOf("jpg","jpeg","png","webp","bmp","gif","heic","avif")){
                        picture=withContext(Dispatchers.IO){decodePicture(host.download(pid,target))}
                    }
                    else content=withContext(Dispatchers.IO){host.preview(pid,target).decodeToString()}
                } catch(e:CancellationException){throw e}
                catch(e:Exception){error=e.message.orEmpty()}
                finally{loading=false}
            }
            if(loading) LinearProgressIndicator(Modifier.fillMaxWidth())
            else if(error.isNotEmpty()) TextButton(onClick={revision++}){Text("重试")}
            var operation by remember { mutableStateOf(if (restored == null) "" else "编辑") }
            var name by remember { mutableStateOf(restored?.text.orEmpty()) }
            var entryID by remember { mutableStateOf(restored?.ref.orEmpty()) }
            fun endEditing() {
                if (operation == "编辑") screen.fileDraft = null
                operation = ""
            }
            var problem by remember{mutableStateOf("")}
            var saving by remember{mutableStateOf(false)}
            fun mutate(work:()->Unit){
                if (!writable || saving) return
                saving=true
                scope.launch{
                    try{
                        withContext(Dispatchers.IO){work()}
                        if (operation == "编辑") content = name else revision++
                        endEditing()
                    }catch(e:CancellationException){throw e}
                    catch(e:Exception){problem=e.message.orEmpty().ifBlank { "电脑未能完成操作，请重试。" }}
                    finally{saving=false}
                }
            }
            if (canControl && operation.isNotEmpty()) {
                if (operation == "删除") {
                    AlertDialog(
                        onDismissRequest = { if (!saving) endEditing() },
                        title = { Text("永久删除 $name？") },
                        confirmButton = {
                            TextButton(enabled = writable && !saving, onClick = {
                                val ref = entryID
                                mutate { host.deleteFile(ref) }
                            }) { Text("删除") }
                        },
                        dismissButton = {
                            TextButton(enabled = !saving, onClick = ::endEditing) { Text("取消") }
                        },
                    )
                } else {
                    val editing = operation == "编辑"
                    EditorSheet(if (editing) file.substringAfterLast('/') else operation,
                        saving, live, editing || name.isNotBlank(), ::endEditing, save = {
                            val value = name
                            val ref = entryID
                            val old = screen.fileDraft?.original ?: content.orEmpty()
                            val binding = document
                            val mode = operation
                            mutate {
                                when (mode) {
                                    "编辑" -> host.saveFile(ref, binding, old, value)
                                    "重命名" -> host.renameFile(ref, value)
                                    "新建文件", "新建目录" -> host.createFile(pid, dir, value, mode == "新建目录")
                                }
                            }
                        }, submit = "保存") {
                        if (editing) WorkCodeField(name) {
                            name = it
                            screen.fileDraft?.text = it
                        } else WorkField("名称", name) { name = it }
                    }
                }
                if (problem.isNotBlank()) {
                    IosAlert("操作失败", problem, listOf(AlertButton("好")), onDismiss = { problem = "" })
                }
            }
            listing?.let { data ->
                val entries=data.rows("files")
                var query by remember { mutableStateOf("") }
                Row(Modifier.fillMaxWidth(), verticalAlignment=Alignment.CenterVertically, horizontalArrangement=Arrangement.spacedBy(8.dp)) {
                    SearchField(query, { query = it }, "筛选当前目录", modifier = Modifier.weight(1f))
                    if (!canControl) {
                        NavCircleButton("arrow.clockwise", "刷新") { revision++ }
                    } else Box {
                        var show by remember { mutableStateOf(false) }
                        NavCircleButton("ellipsis.circle", "目录操作", enabled = writable) { show=true }
                        IosMenu(show,{show=false},listOf(
                            MenuItem("新建文件","doc"){problem="";name="";operation="新建文件"},
                            MenuItem("新建目录","folder.badge.plus"){problem="";name="";operation="新建目录"},
                            MenuItem("刷新","arrow.clockwise"){revision++}
                        ),alignment=Alignment.TopEnd)
                    }
                }
                if(data.optBoolean("truncated")) T("目录过大，宿主只返回部分文件",IosFont.footnote,Sys.secondaryLabel)
                val filtered=entries.filter{it.optString("name").contains(query,true)}
                LazyColumn(contentPadding=PaddingValues(vertical=6.dp)) {
                    if(filtered.isEmpty()) item { ContentUnavailable(if(query.isEmpty()) "空目录" else "没有匹配的文件","folder",modifier=Modifier.padding(top=56.dp)) }
                    itemsIndexed(filtered,key={_,entry->entry.getString("path")}){index,entry->
                        val folder=entry.optString("kind")=="directory"
                        val ref=entry.optString("id")
                        WorkspaceRow(index,filtered.size,if(folder)"folder.fill" else "doc.text",entry.getString("name"),onClick={
                            if(folder) path=entry.getString("path") else {fileID=ref;file=entry.getString("path")}
                        }) {
                            if(canControl && ref.isNotEmpty()) Box {
                                var menu by remember{mutableStateOf(false)}
                                IconButton(enabled = writable, onClick={menu=true}){Sym("ellipsis",tint=Sys.secondaryLabel,contentDescription="文件操作")}
                                IosMenu(menu,{menu=false},listOf("重命名","删除").map { label ->
                                    MenuItem(label,if(label=="重命名")"pencil" else "trash"){
                                        problem="";entryID=ref;name=entry.getString("name");operation=label
                                    }
                                },alignment=Alignment.TopEnd)
                            } else if(folder) Disclosure()
                        }
                    }
                }
            }
            picture?.let { ImageViewer(it, target.substringAfterLast('/'), ::back) }
            content?.let { text ->
                val html = target.substringAfterLast('.').lowercase() in setOf("html", "htm")
                var preview by remember(target) { mutableStateOf(false) }
                Row {
                    if (html) TextButton(onClick = { preview = !preview }) { Text(if (preview) "查看源码" else "静态预览") }
                    if (canControl && fileID.isNotEmpty()) TextButton(enabled = writable && !saving, onClick = {
                        val ref = fileID
                        saving = true
                        editorScope.launch {
                            try {
                                if (document.isEmpty()) document = withContext(Dispatchers.IO) { host.openEditor(ref, text) }
                                problem = ""
                                entryID = ref
                                name = text
                                screen.fileDraft = FileDraft(pid, dir, target, ref, document, text, text)
                                operation = "编辑"
                            } catch (e: CancellationException) {
                                throw e
                            } catch (e: Exception) {
                                error = e.message.orEmpty()
                            } finally {
                                saving = false
                            }
                        }
                    }) { Text("编辑") }
                }
                if (preview) StaticHtml(text) else {
                    val lines=remember(text){text.lines()}
                    SelectionContainer { LazyColumn(Modifier.horizontalScroll(rememberScrollState())){
                        itemsIndexed(lines){i,line-> Text("${i+1}   $line",fontFamily=TerminalFont.Jetbrains.fontFamily,softWrap=false) }
                    }}
                }
            }
        }
    }
}

@Composable
private fun History(host:Client,id:String){
    val rows=remember(id){mutableStateListOf<JSONObject>()}
    var cursor by remember(id){ mutableStateOf("") }
    var next by remember(id){ mutableStateOf("") }
    var error by remember(id){ mutableStateOf("") }
    var retry by remember{mutableIntStateOf(0)}
    var loading by remember{mutableStateOf(true)}
    LaunchedEffect(id,cursor,retry){
        loading=true;error=""
        try{
            val page=withContext(Dispatchers.IO){ JSONObject(host.history(id,cursor).decodeToString()) }
            rows.addAll(page.rows("Messages"))
            next=page.optString("Next")
        }catch(e:Exception){error=e.message.orEmpty()}finally{loading=false}
    }
    val preview = rememberPicturePreview(host, id, rows)
    LazyColumn(verticalArrangement=Arrangement.spacedBy(12.dp)){
        items(rows){ MessageContent(host, it, preview, 0) }
        item {
            when {
                loading -> CircularProgressIndicator()
                error.isNotEmpty() -> TextButton(onClick={retry++}){Text("$error · 重试")}
                next.isNotEmpty() -> TextButton(onClick={cursor=next}){Text("下一页")}
            }
        }
    }
}

@Composable
private fun ColumnScope.TerminalPane(host:Client,id:String,reconnect:()->Unit){
    val ctx=LocalContext.current
    val links by rememberUpdatedState(androidx.compose.ui.platform.LocalUriHandler.current)
    var failure by remember{mutableStateOf("")}
    val writes=remember{Channel<(hostkit.Terminal)->Unit>(128)}
    var attached by remember{mutableStateOf<hostkit.Terminal?>(null)}
    DisposableEffect(id){onDispose{attached?.detach();writes.close()}}
    val prefs=remember{ctx.getSharedPreferences("terminal",0)}
    var font by remember{mutableStateOf(TerminalFont.entries.firstOrNull{it.id==prefs.getString("font","")}?:TerminalFont.Jetbrains)}
    var dark by remember{mutableStateOf(prefs.getBoolean("dark",true))}
    var scheme by remember{mutableStateOf(terminalSchemesBase46.firstOrNull{it.id==prefs.getString("scheme",null)}?:TerminalScheme.alma(dark))}
    var chooseScheme by remember{mutableStateOf(false)}
    var menu by remember{mutableStateOf(false)}
    val view=remember{ TerminalHostView(ctx,80,24).apply{
        applyFace(font)
        applyTextSize(ctx.getSharedPreferences("terminal",0).getFloat("size",13f))
        applyScheme(scheme)
        onFit={cols,rows->setGrid(cols,rows);writes.trySend{it.fit(cols.toLong(),rows.toLong())}}
        onOpenLink = { links.openUri(it) }
        onLinkMenu = { (links as? WebLinks)?.menu = it }
        onInput={text-> if(writes.trySend{it.sendBytes(text.encodeToByteArray())}.isFailure) failure="终端输入过快" }
        onWantsKeys={ requestFocus();ctx.getSystemService(InputMethodManager::class.java).showSoftInput(this,0) }
    }}
    LaunchedEffect(id){
        try{
            withContext(Dispatchers.IO){
                val stream=host.attach(id)
                try{
                    withContext(Dispatchers.Main){attached=stream}
                    coroutineScope{
                        val output=launch{
                            while(isActive){
                                val bytes=stream.receive()
                                if(bytes.isEmpty())break
                                withContext(Dispatchers.Main){view.mirrorFeed(bytes)}
                            }
                        }
                        val writer=launch{try{for(write in writes)write(stream)}finally{stream.detach()}}
                        output.join()
                        writer.cancel()
                    }
                }finally{stream.detach()}
            }
            failure="终端已断开"
        }catch(e:Exception){failure=e.message.orEmpty()}
    }
    if(chooseScheme) TerminalThemes(scheme,{chooseScheme=false}){picked->
        scheme=picked
        view.applyScheme(picked)
        prefs.edit().putString("scheme",picked.id).putBoolean("dark",picked.isDark).apply()
        chooseScheme=false
    }
    if(failure.isNotBlank()) TextButton(onClick=reconnect){Text("$failure · 重连")}
    AndroidView(factory={view},modifier=Modifier.fillMaxWidth().weight(1f))
    Row(Modifier.horizontalScroll(rememberScrollState())){
        Box{
            TextButton(onClick={menu=true}){Text("Aa")}
            DropdownMenu(expanded=menu,onDismissRequest={menu=false}){
                for(f in TerminalFont.entries) DropdownMenuItem(text={Text((if(font==f)"✓ " else "")+f.title,fontFamily=f.fontFamily)},onClick={
                    font=f;view.applyFace(f);prefs.edit().putString("font",f.id).apply();menu=false
                })
                DropdownMenuItem(text={Text("配色方案 · "+scheme.title)},onClick={chooseScheme=true;menu=false})
            }
        }
        for((name,sequence) in listOf("Esc" to "\u001b","Tab" to "\t","Ctrl+C" to "\u0003","↑" to "\u001b[A","↓" to "\u001b[B","←" to "\u001b[D","→" to "\u001b[C","↵" to "\r")){
            TextButton(onClick={view.onInput?.invoke(sequence)}){Text(name)}
        }
    }
}


@Composable
private fun TerminalThemes(current:TerminalScheme,close:()->Unit,select:(TerminalScheme)->Unit){
    var query by remember{mutableStateOf("")}
    var dark by remember{mutableStateOf(current.isDark)}
    FullScreenCover(true,close){
        Column(Modifier.fillMaxSize().background(Theme.Surface.grouped).safeDrawingPadding().padding(horizontal=16.dp),verticalArrangement=Arrangement.spacedBy(10.dp)){
            NavBar(title={NavTitle("终端配色方案")},leading={NavCircleButton("xmark","关闭",onClick=close)})
            SearchField(query,{query=it},"搜索配色方案")
            SegmentedPicker(listOf(false,true),dark,{if(it)"深色" else "浅色"},{dark=it},Modifier.fillMaxWidth())
            val themes=listOf(TerminalScheme.alma(dark))+terminalSchemesBase46.filter{it.isDark==dark}
            LazyColumn(verticalArrangement=Arrangement.spacedBy(8.dp)){
                items(themes.filter{it.title.contains(query,true)},key={it.id}){t->
                    Column(Modifier.fillMaxWidth().background(t.backgroundColor,androidx.compose.foundation.shape.RoundedCornerShape(18.dp)).pressable{select(t)}.padding(16.dp)){
                        T(t.title+(if(current.id==t.id)"  ✓" else ""),IosFont.headline,t.foregroundColor)
                        T("$ git status",IosFont.code,t.foregroundColor)
                        Row(horizontalArrangement=Arrangement.spacedBy(5.dp)){
                            t.accents.forEach{Box(Modifier.size(16.dp).background(it,androidx.compose.foundation.shape.CircleShape))}
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun WorkspaceRow(index: Int, count: Int, symbol: String, title: String, onClick: () -> Unit, trailing: @Composable () -> Unit) {
    val top = if (index == 0) 22.dp else 0.dp
    val bottom = if (index == count - 1) 22.dp else 0.dp
    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(top, top, bottom, bottom)).background(Theme.Surface.card)) {
        if (index > 0) HorizontalDivider(Modifier.padding(start=54.dp), 0.5.dp, Sys.separator)
        Row(Modifier.fillMaxWidth().clickable(onClick=onClick).heightIn(min=56.dp).padding(horizontal=16.dp),
            horizontalArrangement=Arrangement.spacedBy(12.dp), verticalAlignment=Alignment.CenterVertically) {
            Sym(symbol, 23.dp, if(symbol=="doc.text") Theme.Text.secondary else Theme.accent)
            T(title, IosFont.body.medium, Theme.Text.primary, Modifier.weight(1f), maxLines=2)
            trailing()
        }
    }
}
