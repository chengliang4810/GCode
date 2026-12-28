package dev.gcode.mobile

import org.json.JSONArray
import org.json.JSONObject

internal object BoardEdit {
    fun save(id: String, project: String, name: String, agent: String, model: String,
             autoRun: Boolean, parallel: Int, pause: String) =
        JSONObject().put("action", "saveBoard").put("board", JSONObject()
            .put("id", id).put("projectId", project).put("name", name.trim()).put("agent", agent).put("modelId", model)
            .put("autoRun", autoRun).put("parallel", parallel).put("pause", pause.trim()))

    fun delete(board: String) = JSONObject().put("action", "deleteBoard").put("boardId", board)

    fun saveCard(board: String, id: String, title: String, body: String, agent: String, model: String, reasoning: String) =
        JSONObject().put("action", "saveCard").put("boardId", board).put("card", JSONObject()
            .put("id", id).put("title", title.trim()).put("body", body.trim())
            .put("agent", agent).put("modelId", model).put("reasoningLevel", reasoning))

    private fun card(action: String, board: String, id: String) =
        JSONObject().put("action", action).put("boardId", board).put("cardId", id)

    fun deleteCard(board: String, id: String) = card("deleteCard", board, id)
    fun start(board: String, id: String) = card("startCard", board, id)
    fun accept(board: String, id: String) = card("acceptCard", board, id)
    fun reject(board: String, id: String, feedback: String) =
        card("rejectCard", board, id).put("feedback", feedback.trim())

    fun move(board: String, id: String, column: String, index: Int? = null) =
        card("moveCard", board, id).put("column", column).apply { if (index != null) put("index", index) }
}

internal object LegionEdit {
    fun squad(id: String, project: String, name: String, template: String, orders: String, objectives: String,
              members: List<JSONObject>) =
        JSONObject().put("action", if (id.isEmpty()) "create_squad" else "update_squad")
            .put("projectId", project).put("name", name.trim()).put("template", template)
            .put("orders", orders.trim()).put("objectives", objectives.trim()).apply {
                if (id.isNotEmpty()) put("squadId", id)
                if (members.isNotEmpty()) put("members", JSONArray(members))
            }

    fun delete(id: String) = JSONObject().put("action", "delete_squad").put("squadId", id)
    fun deploy(id: String, task: String) =
        JSONObject().put("action", "deploy").put("squadId", id).put("task", task.trim())

    fun operation(action: String, id: String) = JSONObject().put("action", action).put("operationId", id)
    fun rework(id: String, feedback: String, member: String) =
        operation("rework", id).put("feedback", feedback.trim()).apply {
            if (member.isNotEmpty()) put("memberId", member)
        }
}

internal object MemoryEdit {
    const val limit = 500
    fun length(content: String): Int = content.trim().let { it.codePointCount(0, it.length) }

    fun toggle(enabled: Boolean, capture: Boolean = false) =
        JSONObject().put("action", if (capture) "toggle_capture" else "toggle").put("enabled", enabled)

    fun save(project: String, entry: MemoryEntry?, content: String) =
        JSONObject().put("action", "save").put("projectId", project).put("content", content.trim()).apply {
            if (entry != null) put("id", entry.id).put("expected", entry.revision)
        }

    fun delete(entry: MemoryEntry) =
        JSONObject().put("action", "delete").put("projectId", entry.project)
            .put("id", entry.id).put("expected", entry.revision)

    // null 代表全部范围，空字符串只代表全局。
    fun clear(project: String?, entries: List<MemoryEntry>) =
        JSONObject().put("action", if (project == null) "clear_all" else "clear")
            .put("projectId", project).put("expected", entries.joinToString("\n") { it.revision })
}

internal data class MemoryEntry(
    val id: String, val project: String, val content: String, val source: String, val session: String,
    val updatedAt: String,
) {
    val revision get() = "$id@$updatedAt"

    constructor(row: JSONObject) : this(
        row.getString("id"), row.optString("projectId"), row.getString("content"),
        row.optString("source"), row.optString("sessionId"), row.optString("updatedAt"),
    )
}

internal fun List<MemoryEntry>.inScope(project: String?, query: String): List<MemoryEntry> {
    val term = query.trim()
    return filter { (project == null || it.project == project) && it.content.contains(term, ignoreCase = true) }
}

internal fun JSONObject.activeOperation(): Boolean = optString("stage") !in listOf("accepted", "stopped")

internal fun JSONObject.operationActions(): List<String> {
    val stage = optString("stage")
    if (!activeOperation() || stage == "stopping") return emptyList()
    return buildList {
        when (stage) {
            "awaiting_plan" -> add("confirm")
            "awaiting_acceptance" -> add("accept")
            "failed" -> if (rows("jobs").none { it.optString("status") in listOf("starting", "running") }) add("retry")
        }
        if (stage in listOf("awaiting_plan", "changes_requested", "awaiting_acceptance")) add("rework")
        add("stop")
    }
}
