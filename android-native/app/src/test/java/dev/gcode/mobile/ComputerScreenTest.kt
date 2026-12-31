package dev.gcode.mobile

import org.junit.Test
import org.json.JSONObject

class ComputerScreenTest {
    @Test fun queueEditorsFollowTheirComputerAndSessionAcrossScreenChanges() {
        val first = ComputerScreen()
        val second = ComputerScreen()
        first.selected = "one"
        val edit = QueueEdit("q", "原文", listOf("note.txt"))
        edit.draft = "手机草稿"
        edit.saving = true
        first.queueEdits[first.sessionID] = edit
        first.selected = "two"
        check(first.queueEdits[first.sessionID] == null && second.queueEdits["one"] == null)
        first.selected = "one"
        check(first.queueEdits.getValue(first.sessionID).let { it.saving && it.draft == "手机草稿" })
        first.queueEdits["one"] = QueueEdit("next", "下一条", emptyList())
        first.queueEdits.remove("one", edit)
        check(first.queueEdits["one"]?.id == "next")
    }

    @Test fun onlyAFreshFullFrameMatchesTheCurrentSubscription() {
        val screen = ComputerScreen()
        screen.selected = "one"
        val chat = screen.watch(true)
        val next = JSONObject().put("SessionID", "one").put("CanControl", true)
        check(chat.accepts(next))
        check(!screen.watch(false).accepts(next))
        check(!chat.accepts(next.put("Offline", true)))
        check(!chat.accepts(next.put("Offline", false).put("Error", "断开")))
        check(!chat.accepts(next.put("Error", "").put("SessionID", "two")))
        screen.attempt++
        check(screen.watch(true) != chat)
        val refreshed = screen.watch(true)
        screen.navigation++
        check(screen.watch(true) != refreshed)
        screen.selected = null
        val list = screen.watch(true)
        check(!list.accepts(JSONObject().put("Offline", false)))
        check(list.accepts(next.put("SessionID", "").put("CanControl", false)))
        screen.switchTab(HostTab.Work)
        check(screen.watch(true) != list)
    }

    @Test fun sameSessionOnDifferentComputersKeepsIndependentDrafts() {
        val first = ComputerScreen()
        val second = ComputerScreen()
        first.selected = "shared"
        second.selected = "shared"
        first.projectDrafts.current.text.value = "未发送"
        first.drafts["shared"] = ChatDraft()
        val draft = first.drafts.getValue("shared")
        draft.readingFile.value = true
        draft.save(first.sessionID, first.drafts)
        draft.file.value = ChatAttachment("note.txt", byteArrayOf(1))
        check(first.drafts.getValue("shared").file.value != null)
        check(second.drafts.isEmpty() && second.projectDrafts.current.text.value.isEmpty())
    }

    @Test fun notificationClosesOverlaysAndRoutesToWorkOrChat() {
        val screen = ComputerScreen()
        screen.desktop.value = "pc"
        screen.tab.value = HostTab.Me
        screen.memoryRequested = true
        screen.workSession = "old"
        screen.answering = "child"
        val notice = MobileNotice("pc", "电脑", "id", "", "", "session", "board", "card", "", 1L, true, false)
        screen.open(notice)
        check(screen.watchingWork && screen.route == WorkTarget("board", "card", ""))
        check(!screen.memoryRequested && screen.desktop.value == null && screen.answering == null)
        screen.open(notice.copy(boardID = "", cardID = ""))
        check(screen.route == null && screen.tab.value == HostTab.Chat)
        check(screen.sessionID == "session" && screen.navigation == 2)
    }
}
