package dev.gcode.mobile

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.material3.IconButton
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import org.json.JSONObject

private val boardLanes = linkedMapOf("todo" to "待办", "doing" to "进行中", "review" to "待验收", "done" to "完成")

@Composable
internal fun ColumnScope.BoardsPage(data: WorkData, actions: WorkActions, picker: @Composable () -> Unit,
    route: WorkTarget?, routed: () -> Unit
) {
    var selected by rememberSaveable { mutableStateOf("") }
    var cardID by rememberSaveable { mutableStateOf("") }
    if (route != null) LaunchedEffect(route) {
        selected = route.boardID
        cardID = route.cardID
        routed()
    }
    var creating by remember(data.canControl) { mutableStateOf(false) }
    val list = rememberLazyListState()
    val board = data.boards.find { it.optString("id") == selected }
    if (board != null) {
        key(selected) { BoardPage(data, actions, board, cardID, { cardID = it }) { selected = "" } }
        return
    }
    val canCreate = data.projects.isNotEmpty() && actions.canEdit
    NavBar(title = picker, principal = true, trailing = {
        if (data.canControl) NavCircleButton("plus", "新建看板", enabled = canCreate) { creating = true }
    })
    LazyColumn(Modifier.weight(1f), state = list) {
        if (data.boards.isEmpty()) item {
            ContentUnavailable("暂无看板", "checklist",
                if (data.canControl && data.projects.isEmpty()) "请先在电脑上添加项目。" else null) {
                if (canCreate) BorderedButton("新建看板") { creating = true }
            }
        }
        items(data.boards, key = { it.getString("id") }) { item ->
            val groups = item.rows("cards").groupingBy { it.optString("column") }.eachCount()
            val counts = boardLanes.mapNotNull { (lane, label) -> groups[lane]?.let { "$label $it" } }
            val project = data.projectName(item.getString("projectId"))
            IosSection(modifier = workRowMotion()) {
                WorkLink(item.getString("name"), "checklist", "$project · " + counts.joinToString(" · ").ifBlank { "暂无卡片" }, false) {
                    cardID = ""
                    selected = item.getString("id")
                }
            }
        }
    }
    if (creating) BoardForm(data, actions, null) { creating = false }
}

@Composable
private fun ColumnScope.BoardPage(data: WorkData, actions: WorkActions, board: JSONObject,
    selected: String, selectCard: (String) -> Unit, back: () -> Unit) {
    val boardId = board.getString("id")
    val cards = remember(board) { board.rows("cards") }
    val groups = remember(cards) { cards.groupBy { it.getString("column") } }
    var lane by rememberSaveable { mutableStateOf(listOf("review", "todo", "doing", "done").firstOrNull { it in groups } ?: "todo") }
    var menu by remember(data.canControl) { mutableStateOf(false) }
    var edit by remember(data.canControl) { mutableStateOf(false) }
    var delete by remember(data.canControl) { mutableStateOf(false) }
    var add by remember(data.canControl) { mutableStateOf(false) }
    val card = cards.find { it.optString("id") == selected }
    val list = key(lane) { rememberLazyListState() }
    if (card != null) {
        val current = card.getString("column")
        if (lane != current) LaunchedEffect(current) { lane = current }
        key(selected, data.canControl) {
            BoardCardPage(data, actions, boardId, card, groups[current].orEmpty()) { selectCard("") }
        }
        return
    }
    val name = board.getString("name")
    WorkHeader(name, back) {
        NavButtonGroup {
            NavGroupIcon("plus", actions.canEdit, "新建卡片") { add = true }
            Box {
                NavGroupIcon("ellipsis", actions.canEdit, "看板设置") { menu = true }
                IosMenu(menu, { menu = false }, listOf(
                    MenuItem("编辑看板", "pencil") { edit = true },
                    MenuItem("删除看板", "trash", destructive = true, enabled = groups["doing"].isNullOrEmpty()) { delete = true },
                ), alignment = Alignment.TopEnd)
            }
        }
    }
    val project = data.projectName(board.getString("projectId"))
    val mode = if (board.optBoolean("autoRun")) "自动投放" else "手动投放"
    val running = groups["doing"]?.size ?: 0
    Column(Modifier.padding(horizontal = SettingsGrid.pagePadX, vertical = SettingsGrid.stackGapY),
        verticalArrangement = Arrangement.spacedBy(SettingsGrid.stackGapY)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            T("$project · $mode · 并行 ", IosFont.footnote, Sys.secondaryLabel, Modifier.weight(1f, fill = false), maxLines = 1)
            CountText(running, IosFont.footnote, Sys.secondaryLabel, pulse = true)
            T("/${board.optInt("parallel")}", IosFont.footnote.tabularDigits, Sys.secondaryLabel, maxLines = 1)
        }
        SegmentedPicker(boardLanes.keys.toList(), lane,
            { "${boardLanes[it]} ${groups[it]?.size ?: 0}" }, { lane = it })
    }
    val visible = groups[lane].orEmpty()
    LazyColumn(Modifier.weight(1f), state = list) {
        if (visible.isEmpty()) item {
            ContentUnavailable("暂无${boardLanes[lane]}卡片", "checklist") {
                if (actions.canEdit) BorderedButton("新建卡片") { add = true }
            }
        }
        items(visible, key = { it.getString("id") }) { row ->
            val problem = row.optString("error")
            val feedback = row.optString("feedback").takeIf { lane == "todo" }.orEmpty()
            val preview = feedback.ifBlank { row.optString("result").ifBlank { row.optString("body") } }
            IosSection(modifier = workRowMotion()) {
                IosRow(onClick = { selectCard(row.getString("id")) }, separator = false) {
                    Column(Modifier.weight(1f).padding(end = SettingsGrid.rowGapX),
                        verticalArrangement = Arrangement.spacedBy(SettingsGrid.subtitleGapY)) {
                        T(row.getString("title"), IosFont.headline, maxLines = 2)
                        if (row.optBoolean("needsYou")) IosLabel("需要你回答", "exclamationmark.bubble", IosFont.footnote, Theme.Status.waiting)
                        if (preview.isNotBlank()) T(preview, IosFont.subheadline, Sys.secondaryLabel, maxLines = 3)
                        if (problem.isNotBlank()) T(problem, IosFont.footnote, Theme.Status.failed, maxLines = 2)
                    }
                    Disclosure()
                }
            }
        }
    }
    if (edit) BoardForm(data, actions, board) { edit = false }
    if (add) BoardCardForm(data, actions, boardId, null, { add = false }) { lane = "todo" }
    if (delete) WorkConfirm("删除看板？", "将删除「${name.take(40)}」及其 ${cards.size} 张卡片，保留相关对话。", { delete = false }) {
        actions.board(BoardEdit.delete(boardId), back)
    }
}

@Composable
private fun BoardForm(data: WorkData, actions: WorkActions, board: JSONObject?, dismiss: () -> Unit) {
    var name by remember { mutableStateOf(board?.optString("name").orEmpty()) }
    var project by remember { mutableStateOf(board?.getString("projectId") ?: data.defaultProject) }
    var agent by remember { mutableStateOf(board?.optString("agent").orEmpty()) }
    var model by remember { mutableStateOf(board?.optString("modelId").orEmpty()) }
    var autoRun by remember { mutableStateOf(board?.optBoolean("autoRun") == true) }
    var parallel by remember { mutableIntStateOf(board?.optInt("parallel") ?: 5) }
    var pause by remember { mutableStateOf(board?.optString("pause").orEmpty()) }
    val catalog = data.catalog(project)
    WorkForm(if (board == null) "新建看板" else "编辑看板", actions,
        name.isNotBlank() && project in data.projects && catalog.allowsOverride(model),
        dismiss, {
            actions.board(BoardEdit.save(board?.getString("id").orEmpty(), project, name,
                agent, model, autoRun, parallel, pause), dismiss)
        }) {
        WorkField("看板名称", name) { name = it }
        WorkPicker("项目", project, data.projects, enabled = board == null) {
            if (!data.catalog(it).allowsOverride(model)) model = ""
            project = it
        }
        WorkPicker("智能体", agent, mapOf("" to "主智能体") + data.agents) { agent = it }
        WorkModelPicker(catalog, model, "项目默认") { model = it }
        WorkSwitch("自动投放待办卡片", autoRun, !actions.busy) { autoRun = it }
        IosRow(separator = false) {
            T("并行上限", modifier = Modifier.weight(1f))
            IconButton(enabled = !actions.busy && parallel > 1, onClick = { parallel-- }) {
                Sym("minus", 18.dp, contentDescription = "减少并行任务")
            }
            CountText(parallel, IosFont.headline, pulse = true)
            IconButton(enabled = !actions.busy && parallel < 20, onClick = { parallel++ }) {
                Sym("plus", 18.dp, contentDescription = "增加并行任务")
            }
        }
        WorkField("暂停自动投放时段（电脑时间）", pause, placeholder = "22:00-08:00") { pause = it }
    }
}

@Composable
internal fun BoardCardForm(
    data: WorkData, actions: WorkActions, boardId: String, card: JSONObject?,
    dismiss: () -> Unit, saved: () -> Unit = {},
) {
    var title by remember { mutableStateOf(card?.optString("title").orEmpty()) }
    var body by remember { mutableStateOf(card?.optString("body").orEmpty()) }
    var agent by remember { mutableStateOf(card?.optString("agent").orEmpty()) }
    val originalModel = card?.optString("modelId").orEmpty()
    var model by remember { mutableStateOf(originalModel) }
    val catalog = data.boardCatalog(boardId)
    WorkForm(if (card == null) "新建卡片" else "编辑卡片", actions, title.isNotBlank() && catalog.allowsOverride(model), dismiss, {
        val reasoning = if (model == originalModel) card?.optString("reasoningLevel").orEmpty() else ""
        actions.board(BoardEdit.saveCard(boardId, card?.getString("id").orEmpty(), title, body, agent, model, reasoning)) {
            dismiss()
            saved()
        }
    }) {
        WorkField("任务标题", title) { title = it }
        WorkField("任务说明", body, lines = 5) { body = it }
        WorkPicker("智能体", agent, mapOf("" to "跟随看板") + data.agents) { agent = it }
        WorkModelPicker(catalog, model, "跟随看板") { model = it }
    }
}
