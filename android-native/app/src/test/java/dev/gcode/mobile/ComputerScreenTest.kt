package dev.gcode.mobile

import org.junit.Test

class ComputerScreenTest {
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
