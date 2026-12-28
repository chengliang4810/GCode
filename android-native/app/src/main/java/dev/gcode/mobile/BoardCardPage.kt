package dev.gcode.mobile

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import org.json.JSONObject

@Composable
internal fun ColumnScope.BoardCardPage(
    data: WorkData, actions: WorkActions, boardId: String, card: JSONObject,
    lane: List<JSONObject>, back: () -> Unit,
) {
    val id = card.getString("id")
    val column = card.getString("column")
    val index = lane.indexOfFirst { it.optString("id") == id }
    val title = card.getString("title")
    val editable = column != "doing"
    var menu by remember(column) { mutableStateOf(false) }
    var edit by remember(column) { mutableStateOf(false) }
    var delete by remember(column) { mutableStateOf(false) }
    var reject by remember(column) { mutableStateOf(false) }
    WorkHeader("卡片详情", back) {
        if (editable || lane.size > 1) Box {
            NavCircleButton("ellipsis", "卡片操作", enabled = actions.ready) { menu = true }
            IosMenu(menu, { menu = false }, buildList {
                if (editable) add(MenuItem("编辑卡片", "pencil") { edit = true })
                if (index > 0) add(MenuItem("上移", "arrow.up") {
                    actions.board(BoardEdit.move(boardId, id, column, index - 1))
                })
                if (index in 0 until lane.lastIndex) add(MenuItem("下移", "arrow.down") {
                    actions.board(BoardEdit.move(boardId, id, column, index + 1))
                })
                if (column == "done") add(MenuItem("移回待办", "arrow.counterclockwise") {
                    actions.board(BoardEdit.move(boardId, id, "todo"))
                })
                if (column == "review") add(MenuItem("重新投放", "play.fill") {
                    actions.board(BoardEdit.start(boardId, id))
                })
                if (editable) add(MenuItem("删除卡片", "trash", destructive = true) { delete = true })
            }, alignment = Alignment.TopEnd)
        }
    }
    Column(Modifier.weight(1f).verticalScroll(rememberScrollState())) {
        IosSection {
            IosRow(separator = column != "doing" || card.optString("sessionId").isNotBlank()) {
                Column(verticalArrangement = Arrangement.spacedBy(SettingsGrid.stackGapY)) {
                    SelectionContainer { T(title, IosFont.headline) }
                    val model = card.optString("modelId")
                    val label = when (column) {
                        "todo" -> "待办"
                        "doing" -> if (card.optBoolean("needsYou")) "需要你回答" else "进行中"
                        "review" -> "待验收"
                        "done" -> "已完成"
                        else -> column
                    }
                    T(listOf(label, data.boardCatalog(boardId).names[model] ?: model, card.optString("reasoningLevel"))
                        .filter { it.isNotBlank() }.joinToString(" · "), IosFont.footnote, Sys.secondaryLabel)
                    if (card.optString("error").isNotBlank()) T(card.getString("error"), IosFont.subheadline, Theme.Status.failed)
                }
            }
            WorkSession(data, actions, card.optString("sessionId"))
            when (column) {
                "todo" -> WorkAction("投放任务", "play.fill", actions.ready) {
                    actions.board(BoardEdit.start(boardId, id))
                }
                "review" -> {
                    WorkAction("验收通过", "checkmark.circle", actions.ready, separator = true) {
                        actions.board(BoardEdit.accept(boardId, id))
                    }
                    WorkAction("打回修改", "arrow.counterclockwise", actions.ready) { reject = true }
                }
                "done" -> WorkAction("重新验收", "checklist", actions.ready) {
                    actions.board(BoardEdit.move(boardId, id, "review"))
                }
            }
        }
        WorkReport("执行结果", card.optString("result"))
        WorkReport("打回意见", card.optString("feedback"))
        WorkReport("任务说明", card.optString("body"))
        val history = card.rows("history").asReversed()
        if (history.isNotEmpty()) IosSection("卡片记录") {
            history.forEachIndexed { i, event ->
                val target = event.optString("sessionId")
                val note = event.optString("note")
                val at = event.optString("at").substringBefore('.').take(19).replace('T', ' ')
                val open = target in data.sessions && actions.ready
                IosRow(onClick = if (open) ({ actions.openSession(target) }) else null, separator = i < history.lastIndex) {
                    Column(Modifier.weight(1f)) {
                        if (note.isNotBlank()) T(note, IosFont.subheadline)
                        T(at, IosFont.footnote, Sys.secondaryLabel)
                    }
                    if (open) Sym("text.bubble", SettingsGrid.iconWidth, Theme.accent, contentDescription = "打开记录对应的对话")
                }
            }
        }
    }
    if (edit && editable) BoardCardForm(data, actions, boardId, card, { edit = false })
    if (delete && editable) WorkConfirm("删除卡片？", "将删除「${title.take(40)}」，保留相关对话。", { delete = false }) {
        actions.board(BoardEdit.deleteCard(boardId, id), back)
    }
    if (reject && column == "review") {
        var feedback by remember { mutableStateOf("") }
        WorkForm("打回修改", actions, true, { reject = false }, {
            actions.board(BoardEdit.reject(boardId, id, feedback)) { reject = false }
        }, "打回") {
            T(title, IosFont.headline, maxLines = 3)
            WorkField("需要修改的内容", feedback, lines = 4) { feedback = it }
        }
    }
}
