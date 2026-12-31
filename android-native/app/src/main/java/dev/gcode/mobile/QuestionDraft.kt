package dev.gcode.mobile

import org.json.JSONArray
import org.json.JSONObject

internal data class QuestionOption(val label: String, val description: String, val preview: String)

internal data class QuestionPage(
    val header: String,
    val question: String,
    val options: List<QuestionOption>,
    val multiple: Boolean,
    val selected: Set<Int> = emptySet(),
    val text: String = "",
) {
    // 与宿主 strings.TrimSpace 的 Unicode White_Space 范围一致，包括 U+0085。
    val custom = text.trim { it in '\t'..'\r' || it == '\u0085' || Character.isSpaceChar(it) }

    fun choose(index: Int): QuestionPage {
        if (index !in options.indices || custom.isNotEmpty()) return this
        return copy(selected = when {
            !multiple -> setOf(index)
            index in selected -> selected - index
            else -> selected + index
        })
    }

    fun answer(): JSONObject? {
        if (custom.isNotEmpty()) return JSONObject().put("text", custom)
        if (selected.isEmpty() || (!multiple && selected.size != 1)) return null
        val labels = options.filterIndexed { index, _ -> index in selected }.map { it.label }
        if (labels.distinct().size != selected.size) return null
        return JSONObject().put("options", JSONArray(labels))
    }
}

internal data class QuestionDraft(val id: String, val pages: List<QuestionPage>) {
    fun answers(): JSONArray? {
        if (pages.isEmpty()) return null
        val result = JSONArray()
        for (page in pages) result.put(page.answer() ?: return null)
        return result
    }
}

internal class QuestionDrafts(private val sessions: MutableMap<String, QuestionDraft>) {
    private val closed = mutableMapOf<String, String>()

    operator fun get(session: String) = sessions[session]

    fun receive(frame: JSONObject) {
        if (frame.optBoolean("Offline") || frame.optString("Error").isNotEmpty() || !frame.optBoolean("CanControl")) return
        val session = frame.optString("SessionID")
        val prompt = frame.pendingQuestion(session)
        if (prompt == null && sessions.isEmpty()) return
        if (prompt != null && closed[session] == prompt.getString("id")) return
        var ended = false
        for (row in frame.rows("Sessions")) {
            val status = row.optString("Status")
            if (status.isEmpty() || status == "awaitingInput") continue
            val key = row.getString("ID")
            retire(key)
            if (key == session) ended = true
        }
        if (ended || prompt == null || prompt.optBoolean("resolved")) {
            retire(session)
            return
        }
        val id = prompt.getString("id")
        if (sessions[session]?.id == id) return
        retire(session)
        sessions[session] = QuestionDraft(id, prompt.rows("pages").map { page ->
            val options = page.rows("options").map {
                QuestionOption(it.getString("label"), it.getString("description"), it.optString("preview"))
            }
            QuestionPage(page.getString("header"), page.getString("question"), options, page.optBoolean("multiSelect"))
        })
    }

    fun edit(session: String, id: String, index: Int, change: (QuestionPage) -> QuestionPage) {
        val draft = sessions[session]?.takeIf { it.id == id } ?: return
        val pages = draft.pages.toMutableList()
        pages[index] = change(pages[index])
        sessions[session] = draft.copy(pages = pages)
    }

    fun finish(session: String, id: String) {
        if (sessions[session]?.id == id) retire(session)
    }

    private fun retire(session: String) {
        val draft = sessions[session] ?: return
        sessions.remove(session)
        closed[session] = draft.id
    }
}
