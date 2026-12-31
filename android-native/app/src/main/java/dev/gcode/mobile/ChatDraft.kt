package dev.gcode.mobile

import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.clearText
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import java.security.MessageDigest

internal class ChatAttachment(val name: String, val bytes: ByteArray) {
    data class Identity(val name: String, val digest: List<Byte>)
    val id = Identity(name, MessageDigest.getInstance("SHA-256").digest(bytes).asList())
}

// A restored session draft must keep the submission that owns its attachment and receipt.
internal class ChatDraft<T> {
    val project = mutableStateOf("")
    val model = mutableStateOf("")
    val editor = TextFieldState()
    val followUp = mutableStateOf(false)
    val file = mutableStateOf<ChatAttachment?>(null)
    val readingFile = mutableStateOf(false)
    val unconfirmed = mutableStateOf<PreparedSend<T>?>(null)
    var submitting by mutableStateOf(false)
    var issue by mutableStateOf("")
    val hasInput get() = editor.text.isNotBlank() || file.value != null
    val hasDraft get() = hasInput || unconfirmed.value != null
    val inFlight get() = readingFile.value || submitting || unconfirmed.value != null
    val keep get() = hasInput || inFlight

    fun confirm(sent: SendIntent): Boolean {
        if (sent.composer !== this || sent.project != project.value) return false
        unconfirmed.value = null
        if (readingFile.value || file.value?.id != sent.attachment) return false
        file.value = null
        if (!editor.text.contentEquals(sent.text)) return false
        editor.clearText()
        return true
    }

    fun selectProject(id: String) {
        if (project.value == id) return
        project.value = id
        model.value = ""
    }

    fun save(session: String, drafts: MutableMap<String, ChatDraft<T>>) {
        if (session.isEmpty()) return
        if (keep) drafts[session] = this else drafts.remove(session, this)
    }

    fun intent(session: String, project: String, model: String) = SendIntent(
        this, session, project, model, editor.text.toString(), if (followUp.value) "follow-up" else "steer", file.value?.id,
    )
}

internal class ProjectDrafts<T> {
    private val saved = mutableMapOf<String, ChatDraft<T>>()
    var current by mutableStateOf(ChatDraft<T>())
        private set

    fun open(project: String) {
        if (current.project.value == project) return
        if (current.keep) saved[current.project.value] = current
        current = saved.remove(project) ?: ChatDraft<T>().also { it.selectProject(project) }
    }

    fun needsConfirmation(project: String) = current.project.value != project &&
        (current.unconfirmed.value != null || current.readingFile.value || current.hasInput && project in saved)

    fun select(project: String) {
        if (project in saved || current.readingFile.value || current.unconfirmed.value != null) open(project)
        else current.selectProject(project)
    }
}

internal enum class ComposerAction(val symbol: String, val label: String) {
    Send("arrow.up.circle.fill", "发送"),
    Retry("arrow.clockwise.circle", "核对并重试发送"),
    Resume("play.fill", "继续执行"),
    Stop("stop.circle.fill", "停止"),
}

internal fun composerActions(running: Boolean, hasInput: Boolean, retry: Boolean, resumeID: String): List<ComposerAction> {
    if (retry) return if (running) listOf(ComposerAction.Retry, ComposerAction.Stop) else listOf(ComposerAction.Retry)
    if (running) return if (hasInput) listOf(ComposerAction.Send, ComposerAction.Stop) else listOf(ComposerAction.Stop)
    return if (!hasInput && resumeID.isNotBlank()) listOf(ComposerAction.Resume) else listOf(ComposerAction.Send)
}
