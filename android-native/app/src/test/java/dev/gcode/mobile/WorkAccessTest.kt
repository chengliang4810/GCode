package dev.gcode.mobile

import org.json.JSONObject
import org.junit.Test

class WorkAccessTest {
    @Test fun readOnlyKeepsCardHistoryAndLegionReports() {
        val frame = JSONObject("""
            {"SessionID":"","CanControl":false,"Offline":false,"Error":"",
             "Projects":[{"ID":"p","Title":"项目"}],
             "Sessions":[{"ID":"current"},{"ID":"previous"}],
             "Boards":[{"id":"b","projectId":"p","cards":[{"id":"c","column":"review",
                "sessionId":"current","history":[{"sessionId":"previous"}]}]}],
             "Legion":{"squads":[{"id":"s"}],"operations":[{"id":"o","stage":"awaiting_plan",
                "jobs":[{"sessionId":"current","output":"报告"}]}]}}
        """)
        val data = WorkData(frame, "p")
        check(!data.canControl && !data.offline && !data.canEdit)
        check(data.defaultProject == "p")
        check(WorkTarget("b", "c", "").area(data) == WorkArea.Boards)
        check(WorkTarget("", "", "o").area(data) == WorkArea.Legion)
        val card = data.boards.single().rows("cards").single()
        check(card.getString("sessionId") in data.sessions)
        check(card.rows("history").single().getString("sessionId") in data.sessions)
        check(data.squads.single().getString("id") == "s")
        val report = data.operations.single().rows("jobs").single()
        check(report.getString("sessionId") in data.sessions && report.getString("output") == "报告")
    }

    @Test fun onlyOnlineControlFramesAllowEdits() {
        val frame = JSONObject("""{"SessionID":"","CanControl":true,"Offline":false,"Error":"","CanManageMemory":false}""")
        check(WorkData(frame, "").canEdit)
        frame.put("Offline", true)
        check(!WorkData(frame, "").canEdit)
        frame.put("Offline", false).put("Error", "连接中断")
        check(!WorkData(frame, "").canEdit)
        frame.put("Error", "")
        check(WorkData(frame, "").canEdit)
        frame.put("CanControl", false).put("CanManageMemory", true)
        check(!WorkData(frame, "").canEdit)
        frame.remove("CanControl")
        check(!WorkData(frame, "").canEdit)
    }
}
