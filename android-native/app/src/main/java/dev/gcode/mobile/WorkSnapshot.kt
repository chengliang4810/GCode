package dev.gcode.mobile

import org.json.JSONObject

internal fun JSONObject.rows(key: String): List<JSONObject> {
    val array = optJSONArray(key) ?: return emptyList()
    return List(array.length()) { array.getJSONObject(it) }
}

internal class ModelCatalog(source: JSONObject?) {
    val failed = source == null || source.optString("Error").isNotEmpty()
    val rows = if (failed) emptyList() else source?.rows("Models").orEmpty()
    val names = rows.associate { it.getString("ID") to it.getString("Title") }
    private val preferred = source?.optString("Preferred").orEmpty()

    fun selection(model: String) = model.ifEmpty { preferred }.takeIf { it in names }.orEmpty()
    fun allowsOverride(model: String) = model.isEmpty() || model in names
}

internal fun JSONObject.catalog(project: String): ModelCatalog {
    val global = optJSONObject("Catalog")
    if (project.isEmpty()) return ModelCatalog(global)
    val entry = rows("Projects").find { it.getString("ID") == project } ?: return ModelCatalog(null)
    return ModelCatalog(entry.optJSONObject("Catalog") ?: global)
}

internal fun List<JSONObject>.mainThreads() = filter { it.optBoolean("TopLevel") }
    .sortedByDescending { it.optBoolean("Pinned") }

internal val JSONObject.threadTitle get() = optString("Title").ifBlank { "新对话" }

internal fun JSONObject.matchesThread(query: String, projects: Map<String, String>): Boolean {
    val search = query.trim()
    return search.isEmpty() || threadTitle.contains(search, true) ||
        projects[optString("Project")].orEmpty().contains(search, true)
}

internal fun JSONObject.attachmentNames(): List<String> {
    val names = optJSONArray("AttachmentNames") ?: return emptyList()
    return List(names.length()) { names.getString(it) }
}

internal fun List<JSONObject>.swipeTarget(id: String, project: String, left: Boolean): String? {
    if (project.isEmpty()) return null
    val ids = filter { it.optString("Project") == project && !it.optBoolean("Archived") }
        .map { it.getString("ID") }
    if (id.isEmpty()) return if (left) null else ids.firstOrNull()
    val index = ids.indexOf(id)
    if (index < 0) return null
    if (left && index == 0) return ""
    return ids.getOrNull(if (left) index - 1 else index + 1)
}

internal fun JSONObject.pendingQuestion(id: String): JSONObject? =
    optJSONObject("Question")?.takeIf {
        id.isNotEmpty() && optString("SessionID") == id && it.optString("id").isNotBlank()
    }

internal fun JSONObject.answerTargets(id: String) =
    if (id.isNotEmpty() && optString("SessionID") == id) rows("AnswerTargets") else emptyList()

internal data class SendIntent(
    val composer: Any, val session: String, val project: String, val model: String,
    val text: String, val delivery: String, val attachment: ChatAttachment.Identity?,
)

internal class PreparedSend<T>(val intent: SendIntent, val modelID: String, val submission: T) {
    fun retryFor(current: SendIntent) = takeIf { intent == current }
    val reviewText get() = listOfNotNull(
        intent.text.trim().takeIf(String::isNotEmpty)?.take(160),
        intent.attachment?.name,
        "电脑未收到时才会重试原消息。当前修改会保留。",
    ).joinToString("\n")
}

internal fun JSONObject.canCompose(id: String, session: JSONObject?) =
    optBoolean("CanControl") && (id.isEmpty() || (session != null && optString("SessionID") == id &&
        session.optString("ID") == id && session.optBoolean("CanSend")))

internal class WorkData(private val snapshot: JSONObject, selectedProject: String) {
    val canControl = snapshot.optBoolean("CanControl")
    val error = snapshot.optString("Error")
    val offline = snapshot.optBoolean("Offline") || error.isNotEmpty()
    val canEdit = canControl && !offline
    val boards = snapshot.rows("Boards")
    val squads = snapshot.optJSONObject("Legion")?.rows("squads").orEmpty()
    val operations = snapshot.optJSONObject("Legion")?.rows("operations").orEmpty().asReversed()
    val memory = snapshot.optJSONObject("Memory")?.takeIf {
        snapshot.optBoolean("CanManageMemory") && !it.optBoolean("restricted")
    }
    val projects = snapshot.rows("Projects").associate { it.getString("ID") to it.getString("Title") }
    fun catalog(project: String) = snapshot.catalog(project)
    fun boardCatalog(board: String): ModelCatalog {
        val entry = boards.find { it.getString("id") == board } ?: return ModelCatalog(null)
        return catalog(entry.getString("projectId"))
    }
    private val profiles = snapshot.rows("Agents").associateBy { it.getString("ID") }
    val agents = profiles.mapValues { (id, profile) -> profile.getString("Title").ifBlank { id } }
    val sessions = snapshot.rows("Sessions").mapTo(mutableSetOf()) { it.getString("ID") }
    val currentProject = selectedProject.takeIf { it in projects }.orEmpty()
    val defaultProject = currentProject.ifEmpty { projects.keys.firstOrNull().orEmpty() }

    fun projectName(id: String) = projects[id] ?: id

    fun canAssign(role: String, agent: String) = role != "engineer" || profiles[agent]?.optBoolean("ReadOnly") != true

    fun memberAgents(role: String) = agents.filterKeys { canAssign(role, it) }
}
