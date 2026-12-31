package dev.gcode.mobile

import org.junit.Test
import org.json.JSONObject

class QueueEditTest {
    @Test fun draftAndNamesSurviveRemovalWithoutEnablingAnotherRow() {
        val names = listOf("note.txt", "说明.pdf")
        val edit = QueueEdit("q", "", names)
        val row = JSONObject().put("ID", "queue:q").put("Role", "queue")
            .put("AttachmentNames", org.json.JSONArray(names))
        check(edit.canSave(edit.current(listOf(row))))
        edit.draft = "手机保留草稿"
        val other = JSONObject().put("ID", "queue:other").put("Role", "queue")
        check(!edit.canSave(edit.current(listOf(other))))
        check(!edit.canSave(edit.current(listOf(row.put("Role", "user")))))
        check(edit.files == names && edit.draft == "手机保留草稿")
    }

    @Test fun onlyExplicitReviewChangesTheExpectedText() {
        val edit = QueueEdit("q", "", emptyList())
        edit.draft = "  我的草稿\n"
        edit.failed("排队消息已在别处修改。", "另一端的修改")
        check(edit.notice?.message?.contains("另一端的修改") == true)
        edit.dismiss()
        edit.onProjection("取消后修改")
        check(edit.notice == null && edit.expected.isEmpty() && edit.draft == "  我的草稿\n")
        edit.failed("排队消息已在别处修改。", "")
        edit.onProjection("另一端的修改")
        edit.onProjection("再次修改")
        val shown = checkNotNull(edit.notice?.latest)
        edit.dismiss()
        edit.continueFrom(shown)
        edit.failed("排队消息已在别处修改。", "再次修改")
        check(edit.expected == "另一端的修改" && edit.notice?.latest == "再次修改" && edit.draft == "  我的草稿\n")
    }

    @Test fun emptyLatestTextIsDistinctFromAnUnchangedMessage() {
        val edit = QueueEdit("q", "原文", emptyList())
        edit.failed("保存失败", "原文")
        check(edit.notice?.latest == null && edit.notice?.message == "保存失败")
        edit.failed("排队消息已在别处修改。", "")
        check(edit.notice?.message?.contains("（空）") == true)
        val shown = checkNotNull(edit.notice?.latest)
        edit.dismiss()
        edit.continueFrom(shown)
        check(edit.expected.isEmpty() && edit.draft == "原文")
    }
}
