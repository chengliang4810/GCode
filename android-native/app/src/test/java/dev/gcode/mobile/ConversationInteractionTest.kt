package dev.gcode.mobile

import dev.gcode.mobile.ComposerAction.*
import org.junit.Test
import org.json.JSONObject
import java.time.Instant
import java.time.ZoneId

class ConversationInteractionTest {
    @Test fun searchUsesTheVisibleDefaultNamesAndTrimsWhitespace() {
        val row = JSONObject().put("Project", "").put("Title", "")
        val names = mapOf("" to "默认项目", "p" to "移动客户端")
        check(row.matchesThread("  默认项目 ", names))
        check(row.matchesThread("新对话", names))
        check(row.matchesThread("   ", names))
        row.put("Project", "p").put("Title", "Check Go")
        check(!row.matchesThread(" 默认 ", names))
        check(row.matchesThread("go ", names) && row.matchesThread("移动", names))
    }

    @Test fun queuedAttachmentsRemainSeparateFromEditableText() {
        val row = JSONObject("""{"Text":"","AttachmentNames":["报告.pdf","a.txt"]}""")
        check(row.attachmentNames() == listOf("报告.pdf", "a.txt"))
        check(row.getString("Text").isEmpty())
        check(JSONObject().attachmentNames().isEmpty())
    }

    @Test fun multiSelectStartsOnTheInvokingRowAndClosesCleanly() {
        val selection = ThreadSelection()
        selection.start("one")
        check(selection.active && "one" in selection)
        selection.toggle("two")
        selection.toggle("one")
        check("one" !in selection && "two" in selection)
        selection.close()
        check(!selection.active && "two" !in selection)
        selection.start("three")
        check("three" in selection && "one" !in selection)
    }

    @Test fun navigatingProjectsKeepsTheirOwnDraftsAndPendingSubmissions() {
        val projects = ProjectDrafts<String>()
        projects.open("a")
        val original = projects.current
        original.text.value = "next task"
        original.model.value = "model-a"
        original.file.value = ChatAttachment("file", byteArrayOf(1))
        original.unconfirmed.value = PreparedSend(original.intent("", "a", "model-a"), "model-a", "receipt")
        check(!projects.needsConfirmation("a") && projects.needsConfirmation("b"))
        projects.select("b")
        check(!projects.current.hasInput && projects.current.unconfirmed.value == null)
        projects.current.text.value = "another task"
        val second = projects.current
        projects.select("a")
        check(projects.current === original)
        check(original.unconfirmed.value?.retryFor(original.intent("", "a", "model-a"))?.submission == "receipt")
        projects.open("b")
        check(projects.current === second && projects.current.text.value == "another task")
    }

    @Test fun explicitProjectChoiceCarriesAnUnsentDraftButNeverOverwritesAnother() {
        val projects = ProjectDrafts<String>()
        val draft = projects.current
        draft.text.value = "notes"
        draft.model.value = "model"
        check(!projects.needsConfirmation("a"))
        projects.select("a")
        check(projects.current === draft && draft.project.value == "a" && draft.model.value.isEmpty())
        projects.open("b")
        val inFlight = projects.current
        inFlight.readingFile.value = true
        check(projects.needsConfirmation("c"))
        projects.select("c")
        check(projects.current !== inFlight)
        inFlight.file.value = ChatAttachment("data", byteArrayOf(9))
        inFlight.readingFile.value = false
        projects.current.text.value = "draft-c"
        check(projects.needsConfirmation("a"))
        projects.select("a")
        check(projects.current === draft && projects.current.text.value == "notes")
        projects.open("b")
        check(projects.current.file.value?.name == "data")
        projects.open("c")
        check(projects.current.text.value == "draft-c")
    }

    @Test fun stopRemainsAvailableBesideADraftAndResumeRequiresAnEmptyComposer() {
        check(composerActions(true, false, false, "") == listOf(Stop))
        check(composerActions(true, false, true, "") == listOf(Retry, Stop))
        check(composerActions(false, false, true, "run") == listOf(Retry))
        check(composerActions(true, true, false, "") == listOf(Send, Stop))
        check(composerActions(true, true, true, "") == listOf(Retry, Stop))
        check(composerActions(false, false, false, "run") == listOf(Resume))
        check(composerActions(false, true, false, "run") == listOf(Send))
        check(composerActions(false, true, true, "run") == listOf(Retry))
        check(composerActions(false, false, false, "") == listOf(Send))
    }

    @Test fun confirmationConsumesTheSentFileButPreservesLaterTextAndReplacement() {
        val page = ChatDraft<String>()
        page.text.value = "原文"
        page.file.value = ChatAttachment("a.txt", byteArrayOf(1))
        val sent = page.intent("", "", "")
        page.text.value = "新稿"
        check(!page.confirm(sent))
        check(page.text.value == "新稿" && page.file.value == null)
        page.file.value = ChatAttachment("a.txt", byteArrayOf(2))
        check(!page.confirm(sent) && page.file.value?.bytes?.single() == 2.toByte())
        check(page.confirm(page.intent("", "", "")) && !page.hasDraft)
    }

    @Test fun pendingSendStaysWithItsDraftAfterChangingDeliveryOrClearingTheField() {
        val drafts = mutableMapOf<String, ChatDraft<String>>()
        val page = ChatDraft<String>()
        page.text.value = "排队中"
        page.followUp.value = true
        val sent = page.intent("id", "", "")
        page.submitting = true
        page.text.value = ""
        page.save("id", drafts)
        check(drafts["id"] === page)
        page.unconfirmed.value = PreparedSend(sent, "", "previous")
        page.submitting = false
        page.followUp.value = false
        page.save("id", drafts)
        val reopened = drafts.getValue("id")
        check(!reopened.hasInput && reopened.hasDraft && reopened.unconfirmed.value?.submission == "previous")
        check(reopened.inFlight)
        check(reopened.unconfirmed.value!!.reviewText.contains(sent.text))
        reopened.text.value = sent.text
        check(!ChatDraft<String>().confirm(sent))
        check(reopened.confirm(sent) && !reopened.keep && !reopened.inFlight)
    }

    @Test fun recencyUsesLocalDayBoundariesAndChineseLabels() {
        val zone = ZoneId.of("Asia/Shanghai")
        val now = Instant.parse("2026-12-30T16:30:00Z").toEpochMilli()
        check(threadTime(0L, now, zone).isEmpty())
        check(threadTime(now + 2000L, now, zone) == "刚刚")
        check(threadTime(now - 60_000L, now, zone) == "1分钟前")
        check(threadTime(now - 3_600_000L, now, zone) == "昨天")
        check(threadTime(now, now + 3_600_000L, zone) == "1小时前")
        check(threadTime(now - 172_800_000L, now, zone) == "12月29日")
        check(threadTime(now - 365L * 86_400_000L, now, zone) == "2025/12/31")
    }
}
