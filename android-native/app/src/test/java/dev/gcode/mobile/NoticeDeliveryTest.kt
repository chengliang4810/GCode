package dev.gcode.mobile

import org.json.JSONObject
import org.junit.Test

class NoticeDeliveryTest {
    @Test fun outstandingActionsAcrossHostsComeFirstInNewestFirstOrder() {
        val question = MobileNotice("A", "工作电脑", "1", "question", "提问", "s", "", "", "", 1, true, true)
        val result = question.copy(id = "2", pending = false, read = false, at = 9)
        val approval = question.copy(key = "B", id = "3", kind = "approval", at = 5)
        check(listOf(result, question, approval).sortedWith(noticeOrder) == listOf(approval, question, result))
    }

    @Test fun foregroundSuppressesOnlyTheVisibleConversation() {
        val notice = MobileNotice("A", "电脑", "1", "question", "问题", "s", "", "", "", 1, true, false)
        check(notice.delivery(true, "A", "s", true, true) == Delivery.Silent)
        check(notice.delivery(true, "B", "s", true, true) == Delivery.Banner)
        check(notice.delivery(true, "A", null, true, false) == Delivery.Banner)
        check(notice.delivery(true, "A", "other", false, true) == Delivery.Silent)
        check(notice.delivery(false, "A", "s", true, true) == Delivery.System)
        check(notice.delivery(false, "A", null, true, false) == Delivery.Silent)
        check(notice.copy(read = true).delivery(false, "B", null, true, true) == Delivery.Silent)
    }

    @Test fun workTargetsMustExistOnTheSelectedHost() {
        val data = WorkData(JSONObject("""{"Boards":[{"id":"b","cards":[{"id":"c"}]}],
            "Legion":{"operations":[{"id":"o"}]}}"""), "")
        check(WorkTarget("b", "c", "").area(data) == WorkArea.Boards)
        check(WorkTarget("b", "missing", "").area(data) == null)
        check(WorkTarget("other", "c", "").area(data) == null)
        check(WorkTarget("", "", "o").area(data) == WorkArea.Legion)
        check(WorkTarget("", "", "gone").area(data) == null)
    }

    @Test fun changingComputerKeepsTabButNotAnUnrelatedOverlay() {
        val screen = ComputerScreen()
        screen.selected = "existing"
        screen.answering = "question"
        screen.switchTab(HostTab.Files)
        check(screen.tab.value == HostTab.Files && screen.answering == null)
        screen.switchTab(HostTab.Chat)
        check(screen.sessionID == "existing")
    }
}
