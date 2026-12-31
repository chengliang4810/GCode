package dev.gcode.mobile

import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import org.junit.Test
import org.json.JSONObject

class ComputerScreenTest {
    @Test fun readingAnchorTracksTheSameRowAcrossAppendsAndDisappearingQueueEntries() {
        val first = ComputerScreen()
        val second = ComputerScreen()
        val rows = listOf("a", "b", "queue:q", "c").map { JSONObject().put("ID", it) }
        first.reading["shared"] = ReadingAnchor("b", 53, 319)
        check(first.reading["shared"].startIn(rows) == (2 to 53))
        check(first.reading["shared"].startIn(rows + JSONObject().put("ID", "d")) == (3 to 53))
        check(first.reading["shared"].startIn(rows.take(2)) == (0 to 53))
        check(ReadingAnchor("queue:q", 31, 146).startIn(rows.take(2)) == (0 to 0))
        check(second.reading["shared"].startIn(rows) == (0 to 0))
        check(first.reading["other"].startIn(rows) == (0 to 0))
    }

    @Test fun onlyAnOnlineListOrOpeningANoticeClearsSavedReadingPositions() {
        val screen = ComputerScreen()
        val item = ReadingAnchor("message", 23, 138)
        for (id in listOf("active", "archived", "removed")) screen.reading[id] = item
        val list = screen.watch(true)
        val rows = org.json.JSONArray().put(JSONObject().put("ID", "active"))
            .put(JSONObject().put("ID", "archived").put("Archived", true))
        val frame = JSONObject().put("SessionID", "").put("CanControl", true).put("Sessions", rows)
        screen.receive(list, frame.put("Offline", true))
        check(screen.reading.size == 3)
        screen.receive(list, frame.put("Offline", false))
        check(screen.reading.keys == setOf("active", "archived"))
        screen.open(MobileNotice("pc", "电脑", "id", "", "", "active", "", "", "", 1L, true, false))
        check(screen.reading == mapOf("archived" to item))
    }

    @Test fun onlyACompleteOnlineListReleasesDraftsOfDeletedSessions() {
        val screen = ComputerScreen()
        val list = screen.watch(true)
        val keep = listOf("archived", "active", "uploading", "reading")
        val attachment = ChatAttachment("draft.txt", ByteArray(1024))
        for (id in keep + "removed") {
            screen.drafts[id] = ChatDraft()
            screen.drafts.getValue(id).file.value = attachment
        }
        screen.drafts.getValue("reading").readingFile.value = true
        screen.drafts.getValue("uploading").submitting = true
        screen.queueEdits["removed"] = QueueEdit("q", "草稿", emptyList())
        screen.queueEdits["uploading"] = QueueEdit("saving", "保存中", emptyList()).also { it.saving = true }
        val rows = org.json.JSONArray().put(JSONObject().put("ID", "archived").put("Archived", true))
            .put(JSONObject().put("ID", "active"))
        val frame = JSONObject().put("Offline", true).put("SessionID", "").put("CanControl", true)
        screen.receive(list, frame.put("Sessions", rows))
        screen.receive(list, frame.put("Offline", false).put("Error", "重连失败"))
        screen.receive(list, frame.put("Error", "").put("Sessions", JSONObject.NULL))
        screen.receive(list.copy(work = true), frame.put("Sessions", rows))
        screen.receive(list.copy(id = "active"), frame.put("SessionID", "active"))
        check(screen.drafts["removed"]?.file?.value === attachment && screen.queueEdits.containsKey("removed"))
        screen.receive(list, frame.put("SessionID", ""))
        check(screen.drafts["removed"] == null && screen.queueEdits["removed"] == null) {
            "Deleted session still holds ${screen.drafts["removed"]?.file?.value?.bytes?.size} attachment bytes"
        }
        check(screen.queueEdits["uploading"]?.saving == true)
        check(keep.all { screen.drafts[it]?.file?.value === attachment })
    }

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
        first.projectDrafts.current.editor.setTextAndPlaceCursorAtEnd("未发送")
        first.drafts["shared"] = ChatDraft()
        val draft = first.drafts.getValue("shared")
        draft.readingFile.value = true
        draft.save(first.sessionID, first.drafts)
        draft.file.value = ChatAttachment("note.txt", byteArrayOf(1))
        check(first.drafts.getValue("shared").file.value != null)
        check(second.drafts.isEmpty() && second.projectDrafts.current.editor.text.isEmpty())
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
