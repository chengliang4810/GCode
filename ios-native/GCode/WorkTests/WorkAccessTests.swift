import Foundation
import XCTest

final class WorkAccessTests: XCTestCase {
    func testOnlyTheRequestedOnlineSubscriptionCanSubmit() throws {
        let raw = #"{"SessionID":"parent","CanControl":true,"Offline":false,"Error":""}"#
        var frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        XCTAssertTrue(MobileSubscription.session("parent").accepts(frame))
        XCTAssertFalse(MobileSubscription.session("other").accepts(frame))
        XCTAssertFalse(MobileSubscription.work.accepts(frame))
        frame.SessionID = ""
        XCTAssertTrue(MobileSubscription.work.accepts(frame))
        XCTAssertTrue(MobileSubscription.memory.accepts(frame))
        XCTAssertFalse(MobileSubscription.alerts.accepts(frame))
        frame.Offline = true
        XCTAssertFalse(MobileSubscription.session("").accepts(frame))
        frame.Offline = false
        frame.Error = "断开"
        XCTAssertFalse(MobileSubscription.memory.accepts(frame))
    }

    func testReadOnlyKeepsCardHistoryAndLegionReports() throws {
        let raw = #"""
        {"SessionID":"","CanControl":false,"Offline":false,"Error":"",
         "Projects":[{"ID":"p","Title":"项目","Project":"","Status":"","Pinned":false,"Archived":false}],
         "Boards":[{"id":"b","projectId":"p","name":"看板","autoRun":false,"parallel":2,
            "cards":[{"id":"c","title":"任务","column":"review","sessionId":"current",
                "history":[{"column":"review","sessionId":"previous"}]}]}],
         "Legion":{"squads":[{"id":"s","projectId":"p","name":"小队","template":"light","members":[]}],
            "operations":[{"id":"o","projectId":"p","squadId":"s","squadName":"小队","task":"任务",
                "template":"light","members":[],"stage":"awaiting_plan","round":1,
                "jobs":[{"id":"j","memberId":"m","status":"done","task":"调查","stage":"scouting",
                    "round":1,"sessionId":"current","output":"报告"}]}]}}
        """#
        let frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        XCTAssertFalse(frame.canEditWork)
        XCTAssertEqual(frame.projectTitle("p"), "项目")
        let card = try XCTUnwrap(frame.board("b")?.cards?.first)
        XCTAssertEqual(card.sessionId, "current")
        XCTAssertEqual(card.history?.first?.sessionId, "previous")
        XCTAssertEqual(frame.Legion?.squads?.first?.id, "s")
        let report = try XCTUnwrap(frame.Legion?.operations?.first?.jobs?.first)
        XCTAssertEqual(report.sessionId, "current")
        XCTAssertEqual(report.output, "报告")
    }

    func testOnlyOnlineControlFramesAllowEdits() throws {
        let raw = #"{"SessionID":"","CanControl":true,"Offline":false,"Error":"","CanManageMemory":false}"#
        var frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        XCTAssertTrue(frame.canEditWork)
        frame.Offline = true
        XCTAssertFalse(frame.canEditWork)
        frame.Offline = false
        frame.Error = "连接中断"
        XCTAssertFalse(frame.canEditWork)
        frame.Error = ""
        XCTAssertTrue(frame.canEditWork)
        frame.CanControl = false
        frame.CanManageMemory = true
        XCTAssertFalse(frame.canEditWork)
    }

    func testWorkAnswerSheetKeepsParentSessionAndRequiresControl() throws {
        let raw = #"""
        {"SessionID":"parent","CanControl":false,"Offline":false,"Error":"",
         "Sessions":[{"ID":"parent","Title":"任务","Project":"p","Status":"working","Pinned":false,"Archived":false}],
         "AnswerTargets":[{"ID":"child","Title":"提问","Project":"p","Status":"awaitingInput","Pinned":false,"Archived":false}]}
        """#
        var frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        var answers = AnswerPath()
        answers.open("child", in: .work, from: frame)
        XCTAssertNil(answers.sheet(in: .work, for: "parent"))
        frame.CanControl = true
        answers.open("child", in: .work, from: frame)
        XCTAssertEqual(answers.subscription(in: .work, over: .session("parent")), .session("child"))
        frame.SessionID = "child"
        frame.Sessions = nil
        let parent = try XCTUnwrap(answers.sheet(in: .work, for: "parent")?.parent)
        XCTAssertEqual(parent.SessionID, "parent")
        XCTAssertEqual(parent.Sessions?.first?.id, "parent")
        XCTAssertNil(answers.sheet(in: .chats, for: "parent"))
        XCTAssertEqual(answers.close(in: .work, for: "parent")?.SessionID, "parent")
        XCTAssertNil(answers.sheet(in: .work, for: "parent"))
    }
}
