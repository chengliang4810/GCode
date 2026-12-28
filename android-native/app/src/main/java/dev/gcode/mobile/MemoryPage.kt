package dev.gcode.mobile

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.IconButton
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import org.json.JSONObject

private val sources = mapOf("manual" to "手动添加", "user" to "主动要求记住", "preference" to "自动偏好", "model" to "模型保存")

@Composable
internal fun ColumnScope.MemoryPage(data: WorkData, memory: JSONObject, actions: WorkActions, back: () -> Unit) {
    val enabled = memory.optBoolean("enabled")
    val entries = remember(memory) { memory.rows("entries").map { MemoryEntry(it) } }
    val scopes = mapOf("" to "全局") + data.projects
    val filters = mapOf<String?, String>(null to "全部范围") + scopes
    var scope by rememberSaveable { mutableStateOf<String?>(data.currentProject) }
    var query by remember { mutableStateOf("") }
    var adding by remember { mutableStateOf(false) }
    var editing by remember { mutableStateOf<MemoryEntry?>(null) }
    var deleting by remember { mutableStateOf<MemoryEntry?>(null) }
    var clearing by remember { mutableStateOf<List<MemoryEntry>?>(null) }
    val shown = remember(entries, scope, query) { entries.inScope(scope, query) }
    val canWrite = enabled && actions.ready
    val changed = "记忆已在其他地方更新，请核对最新内容后重试。"
    WorkHeader("记忆", back) {
        NavCircleButton("plus", "添加记忆", enabled = canWrite) { adding = true }
    }
    LazyColumn(Modifier.weight(1f)) {
        item("switches") {
            IosSection(footer = "相关记忆可能会发送给模型。关闭后保留已保存的内容。") {
                WorkSwitch("跨对话记忆", enabled, actions.ready, separator = true) {
                    actions.memory(MemoryEdit.toggle(it))
                }
                WorkSwitch("自动记住偏好", memory.optBoolean("autoCapture"), canWrite) {
                    actions.memory(MemoryEdit.toggle(it, capture = true))
                }
            }
        }
        item("filters") {
            SearchField(query, { query = it }, "搜索记忆", Modifier.padding(
                horizontal = SettingsGrid.pagePadX, vertical = SettingsGrid.rowPadY))
            IosSection {
                WorkPicker("范围 · ${shown.size} 条", scope, filters) { scope = it }
            }
        }
        if (shown.isEmpty()) item("empty") {
            ContentUnavailable(if (query.isBlank()) "暂无记忆" else "没有匹配的记忆", "brain") {
                if (canWrite) BorderedButton("添加记忆") { adding = true }
            }
        }
        items(shown, key = { it.id }) { entry ->
            var menu by remember { mutableStateOf(false) }
            IosSection(modifier = workRowMotion()) {
                IosRow(separator = false) {
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(SettingsGrid.stackGapY)) {
                        val location = scopes[entry.project] ?: entry.project
                        val source = sources[entry.source] ?: entry.source
                        T("$location · $source", IosFont.footnote, Sys.secondaryLabel)
                        SelectionContainer { T(entry.content) }
                    }
                    Box(Modifier.align(Alignment.Top)) {
                        IconButton(onClick = { menu = true }, enabled = actions.ready) {
                            Sym("ellipsis", 17.dp, Sys.secondaryLabel, contentDescription = "记忆操作")
                        }
                        IosMenu(menu, { menu = false }, buildList {
                            if (entry.session in data.sessions) add(MenuItem("打开来源对话", "text.bubble") {
                                actions.openSession(entry.session)
                            })
                            add(MenuItem("编辑记忆", "pencil", enabled = canWrite && entry.project in scopes) { editing = entry })
                            add(MenuItem("删除记忆", "trash", destructive = true) { deleting = entry })
                        }, alignment = Alignment.TopEnd)
                    }
                }
            }
        }
        if (shown.isNotEmpty() && query.isBlank()) item("clear") {
            IosSection {
                val label = when (scope) {
                    null -> "清空全部记忆"
                    "" -> "清空全局记忆"
                    else -> "清空当前项目记忆"
                }
                WorkAction(label, "trash", actions.ready, destructive = true) { clearing = shown }
            }
        }
    }
    deleting?.let { entry ->
        val location = scopes[entry.project] ?: entry.project
        WorkConfirm("删除这条记忆？", "「${location.take(32)}」中的“${entry.content.take(48)}”将被永久删除。", { deleting = null }) {
            if (entry !in entries) actions.failure = changed
            else actions.memory(MemoryEdit.delete(entry))
        }
    }
    clearing?.let { before ->
        val target = scope
        val location = when (target) {
            null -> "全局和所有项目"
            "" -> "全局"
            else -> "项目「${(scopes[target] ?: target).take(36)}」"
        }
        WorkConfirm("清空记忆？", "将永久删除${location}中的 ${before.size} 条记忆。", { clearing = null }, "清空") {
            if (before != entries.inScope(target, "")) actions.failure = changed
            else actions.memory(MemoryEdit.clear(target, before))
        }
    }
    if (adding || editing != null) {
        val entry = editing
        var project by remember { mutableStateOf(entry?.project ?: scope ?: data.currentProject) }
        var text by remember { mutableStateOf(entry?.content.orEmpty()) }
        val length = MemoryEdit.length(text)
        val valid = enabled && length in 1..MemoryEdit.limit && project in scopes
        val dismiss = { adding = false; editing = null }
        WorkForm(if (entry == null) "添加记忆" else "编辑记忆", actions, valid, dismiss, {
            if (entry != null && entry !in entries) actions.failure = changed
            else actions.memory(MemoryEdit.save(project, entry, text)) {
                if (entry == null) {
                    query = ""
                    scope = project
                }
                dismiss()
            }
        }) {
            WorkPicker("适用范围", project, scopes, enabled = entry == null) { project = it }
            val hint = if (project.isEmpty()) "所有项目都可使用，请勿填写密钥。" else "仅当前项目可使用，请勿填写密钥。"
            T(hint, IosFont.footnote, Sys.secondaryLabel)
            WorkField("记忆内容", text, lines = 4) { text = it }
            val color = if (length > MemoryEdit.limit) Theme.Status.failed else Sys.secondaryLabel
            Row(Modifier.align(Alignment.End), verticalAlignment = Alignment.CenterVertically) {
                CountText(length, IosFont.footnote, color)
                T(" / ${MemoryEdit.limit}", IosFont.footnote.tabularDigits, color, maxLines = 1)
            }
        }
    }
}
