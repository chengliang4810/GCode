package dev.gcode.mobile

import org.junit.Test

class QueueEditTest {
    @Test fun onlyExplicitReviewChangesTheExpectedText() {
        val edit = QueueEdit("")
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
        val edit = QueueEdit("原文")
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
