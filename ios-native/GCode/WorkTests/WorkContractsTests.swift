import Foundation
import XCTest

final class WorkContractsTests: XCTestCase {
    func testTabSubscriptionsAndPermissions() throws {
        let raw = #"{"SessionID":"","Offline":false,"Error":"","CanControl":true,"WorkPending":true,"CanManageMemory":false}"#
        let frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        XCTAssertEqual(frame.WorkPending, true)
        XCTAssertEqual(frame.CanManageMemory, false)
        let path: [WorkRoute] = [.board("b"), .card("b", "c"), .conversation("worker")]
        XCTAssertEqual(MobileTab.work.subscription(chat: "main", path: path, memory: false), .session("worker"))
        XCTAssertEqual(MobileTab.chats.subscription(chat: "main", path: path, memory: true), .session("main"))
        XCTAssertEqual(MobileTab.profile.subscription(chat: "main", path: path, memory: true), .memory)
        XCTAssertEqual(MobileTab.work.subscription(chat: "main", path: Array(path.dropLast()), memory: true), .work)
    }

    func testQuestionStopUsesOnlyTheSelectedPrompt() throws {
        let raw = #"""
        {"SessionID":"a","Offline":false,"Error":"","CanControl":true,"Question":{"id":"q","stopRunId":"first","pages":[]}}
        """#
        var frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        XCTAssertEqual(frame.pendingQuestion(in: "a")?.stopRunId, "first")
        XCTAssertNil(frame.pendingQuestion(in: "b"))
        XCTAssertNil(frame.pendingQuestion(in: ""))
        frame.Question = nil
        XCTAssertNil(frame.pendingQuestion(in: "a"))
    }


    func testSwipeWithinProjectUsesListOrderAndAnUnsentPage() throws {
        let raw = #"""
        {"SessionID":"first","Offline":false,"Error":"","CanControl":true,"Sessions":[
          {"ID":"first","Title":"","Project":"p","Status":"","Archived":false,"Pinned":true,"TopLevel":true},
          {"ID":"other","Title":"","Project":"q","Status":"","Archived":false,"Pinned":false,"TopLevel":true},
          {"ID":"old","Title":"","Project":"p","Status":"","Archived":true,"Pinned":false,"TopLevel":true},
          {"ID":"child","Title":"","Project":"p","Status":"","Archived":false,"Pinned":false,"TopLevel":false},
          {"ID":"second","Title":"","Project":"p","Status":"","Archived":false,"Pinned":false,"TopLevel":true}]}
        """#
        let frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        XCTAssertEqual(frame.swipeTarget(id: "second", project: "p", left: true), "first")
        XCTAssertEqual(frame.swipeTarget(id: "first", project: "p", left: false), "second")
        XCTAssertEqual(frame.swipeTarget(id: "first", project: "p", left: true), "")
        XCTAssertEqual(frame.swipeTarget(id: "", project: "p", left: false), "first")
        XCTAssertNil(frame.swipeTarget(id: "", project: "p", left: true))
        XCTAssertNil(frame.swipeTarget(id: "second", project: "p", left: false))
        XCTAssertNil(frame.swipeTarget(id: "old", project: "p", left: true))
        XCTAssertNil(frame.swipeTarget(id: "", project: "", left: false))
    }

    func testProjectModelCatalogControlsChatBoardsAndMembers() throws {
        let raw = #"""
        {"SessionID":"","Offline":false,"Error":"","CanControl":true,
         "Catalog":{"Models":[{"ID":"p/global","Title":"全局"}],"Preferred":"p/global","Error":""},
         "Projects":[
            {"ID":"inherit","Title":"继承","Project":"","Status":"","Archived":false,"Pinned":false},
            {"ID":"local","Title":"专用","Project":"","Status":"","Archived":false,"Pinned":false,
             "Catalog":{"Models":[{"ID":"p/local","Title":"专用"}],"Preferred":"p/local","Error":""}},
            {"ID":"bad","Title":"失败","Project":"","Status":"","Archived":false,"Pinned":false,
             "Catalog":{"Models":[],"Preferred":"","Error":"failed"}},
            {"ID":"empty","Title":"空","Project":"","Status":"","Archived":false,"Pinned":false,
             "Catalog":{"Models":[],"Preferred":"","Error":""}}],
         "Boards":[{"id":"b","projectId":"local","name":"看板","autoRun":false,"parallel":1}],
         "Legion":{"squads":[{"id":"s","projectId":"local","name":"小队","template":"light","members":[]}]}}
        """#
        var frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        XCTAssertEqual(frame.catalog("").selection(""), "p/global")
        XCTAssertEqual(frame.catalog("inherit").selection(""), "p/global")
        let board = try XCTUnwrap(frame.board("b"))
        let local = frame.catalog(board.projectId)
        XCTAssertEqual(local.options.map(\.id), ["p/local"])
        XCTAssertEqual(local.selection(""), "p/local")
        XCTAssertEqual(local.selection("p/global"), "")
        let squad = try XCTUnwrap(frame.Legion?.squads?.first)
        let members = frame.catalog(squad.projectId)
        XCTAssertTrue(members.allowsOverride("") && members.allowsOverride("p/local"))
        XCTAssertFalse(members.allowsOverride("p/global"))
        XCTAssertTrue(frame.catalog("empty").options.isEmpty && frame.catalog("empty").Error.isEmpty)
        for id in ["bad", "missing"] {
            let catalog = frame.catalog(id)
            XCTAssertFalse(catalog.Error.isEmpty || catalog.allowsOverride("p/global"))
            XCTAssertTrue(catalog.allowsOverride("") && catalog.options.isEmpty && catalog.selection("").isEmpty)
        }
        frame.Catalog = ModelCatalog(Models: [], Preferred: "", Error: "")
        XCTAssertEqual(frame.catalog("inherit").selection(""), "")
        XCTAssertEqual(frame.catalog("local").selection(""), "p/local")
    }

    func testRetryBelongsToTheSubmittedDraftAndKeepsItsDefaultModel() throws {
        let page = UUID(), command = UUID()
        let attachment = ChatAttachment(name: "a.txt", data: Data([1])).id
        func draft(_ composer: UUID, file: ChatAttachment.Identity?, project: String = "project", model: String = "",
                   text: String = "同文", delivery: String = "steer") -> SendIntent {
            SendIntent(composer: composer, session: "", project: project, model: model, text: text,
                       delivery: delivery, attachment: file)
        }
        let intent = draft(page, file: attachment)
        let models = [ModelOption(ID: "p/a", Title: "甲"), ModelOption(ID: "p/b", Title: "乙")]
        let initial = ModelCatalog(Models: models, Preferred: "p/a", Error: "")
        let pending = PreparedSend(intent: intent, modelID: initial.selection(intent.model), submission: command)
        let updated = ModelCatalog(Models: models, Preferred: "p/b", Error: "")
        XCTAssertEqual(updated.selection(intent.model), "p/b")
        let retry = try XCTUnwrap(pending.retry(for: draft(page, file: attachment)))
        XCTAssertEqual(retry.submission, command)
        XCTAssertEqual(retry.modelID, "p/a")
        let reselected = ChatAttachment(name: "a.txt", data: Data([1])).id
        XCTAssertEqual(pending.retry(for: draft(page, file: reselected))?.submission, command)
        for other in [draft(UUID(), file: attachment), draft(page, file: nil),
                      draft(page, file: ChatAttachment(name: "a.txt", data: Data([2])).id),
                      draft(page, file: ChatAttachment(name: "b.txt", data: Data([1])).id),
                      draft(page, file: attachment, project: "other"), draft(page, file: attachment, model: "p/b"),
                      draft(page, file: attachment, text: "修改"), draft(page, file: attachment, delivery: "follow-up")] {
            XCTAssertNil(pending.retry(for: other))
        }
    }

    func testMainThreadsExcludeChildrenButKeepManagedQuestions() throws {
        let raw = #"""
        {"SessionID":"agent","Offline":false,"Error":"","CanControl":true,
         "Sessions":[
            {"ID":"parent","Title":"","Project":"","Status":"","Archived":false,"Pinned":false,"TopLevel":true,"CanSend":true},
            {"ID":"branch","Title":"","Project":"","Status":"","Archived":true,"Pinned":false,"TopLevel":true,"CanSend":true},
            {"ID":"side","Title":"","Project":"","Status":"","Archived":false,"Pinned":false,"TopLevel":false,"CanSend":true},
            {"ID":"agent","Title":"","Project":"","Status":"idle","Archived":false,"Pinned":false,"TopLevel":false,"CanSend":false}],
         "Question":{"id":"ask","pages":[]}}
        """#
        var frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        XCTAssertEqual(frame.mainThreads.map(\.id), ["parent", "branch"])
        XCTAssertEqual(frame.Sessions?.last?.id, "agent")
        XCTAssertEqual(frame.pendingQuestion(in: "agent")?.id, "ask")
        XCTAssertNil(frame.pendingQuestion(in: "agent")?.stopRunId)
        XCTAssertFalse(frame.canCompose("agent"))
        frame.Question = nil
        XCTAssertFalse(frame.canCompose("agent") || frame.canCompose("parent") || frame.canCompose("missing"))
        frame.SessionID = "side"
        XCTAssertTrue(frame.canCompose("side") && frame.canCompose(""))
        frame.SessionID = "parent"
        frame.AnswerTargets = [try XCTUnwrap(frame.Sessions?.last)]
        XCTAssertEqual(frame.answerTargets(in: "parent").map(\.id), ["agent"])
        XCTAssertTrue(frame.answerTargets(in: "another").isEmpty && frame.answerTargets(in: "").isEmpty)
        frame.AnswerTargets = nil
        XCTAssertTrue(frame.answerTargets(in: "parent").isEmpty)
    }

    private func payload<T: Encodable>(_ command: T) throws -> [String: Any] {
        let json = try JSONEncoder().encode(command)
        return try XCTUnwrap(JSONSerialization.jsonObject(with: json) as? [String: Any])
    }

    func testChatAndRestrictedWorkFramesDoNotOfferMemory() throws {
        let chat = #"{"SessionID":"original","Offline":false,"Error":"","CanControl":true}"#
        let restricted = #"""
        {"SessionID":"","Offline":false,"Error":"","CanControl":true,"Boards":null,
         "Legion":{"squads":null,"operations":null},
         "Memory":{"restricted":true,"enabled":false,"autoCapture":false,"entries":null}}
        """#
        let normal = try JSONDecoder().decode(Frame.self, from: Data(chat.utf8))
        let work = try JSONDecoder().decode(Frame.self, from: Data(restricted.utf8))
        XCTAssertNil(normal.Agents)
        XCTAssertNil(work.Agents)
        XCTAssertTrue(work.agentChoices(for: nil).isEmpty)
        XCTAssertNil(normal.visibleMemory)
        XCTAssertNil(work.visibleMemory)
        XCTAssertNil(work.Legion?.operations)
        var path = [WorkRoute.board("b"), .card("b", "c")]
        XCTAssertNil(path.last?.sessionID)
        path.append(.conversation("agent"))
        XCTAssertEqual(path.last?.sessionID, "agent")
        path.removeLast()
        XCTAssertNil(path.last?.sessionID)
        XCTAssertEqual(normal.SessionID, "original")
    }

    func testWorkAgentChoicesAndSquadUpdate() throws {
        let raw = #"""
        {"SessionID":"","Offline":false,"Error":"","CanControl":true,
         "Agents":[{"ID":"Plan","Title":"规划","ReadOnly":true},{"ID":"dev","Title":"开发","ReadOnly":false}],
         "Legion":{"squads":[{"id":"s","projectId":"p","name":"小队","template":"light",
           "members":[{"id":"m","role":"engineer","name":"甲","agent":"previous"}]}]}}
        """#
        let frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        XCTAssertEqual(frame.agent("Plan")?.title, "规划")
        for role in [nil, "commander", "reviewer", "scout"] as [String?] {
            XCTAssertEqual(frame.agentChoices(for: role).map(\.id), ["Plan", "dev"])
        }
        let squad = try XCTUnwrap(frame.Legion?.squads?.first)
        var member = try XCTUnwrap(squad.members.first)
        XCTAssertNil(frame.agent(member.agent))
        XCTAssertEqual(member.agent, "previous")
        let choices = frame.agentChoices(for: member.role)
        XCTAssertEqual(choices.map(\.id), ["dev"])
        member.agent = choices.first?.id
        let update = try payload(EditLegion(action: .updateSquad, squadId: squad.id, members: [member]))
        let members = try XCTUnwrap(update["members"] as? [[String: String]])
        XCTAssertEqual(members.first?["agent"], "dev")
    }

    func testBoardProjectionAndCardTargets() throws {
        let raw = #"""
        {"SessionID":"","Offline":false,"Error":"","CanControl":true,
         "Projects":[{"ID":"p","Title":"应用","Project":"","Status":"","Archived":false,"Pinned":false}],
         "Boards":[{"id":"b","projectId":"p","name":"开发","agent":"prior-board","autoRun":false,"parallel":2,
           "cards":[{"id":"1","title":"构建","column":"doing","needsYou":true,"assignedAgent":"prior-board"},
                    {"id":"2","title":"测试","agent":"prior-card","column":"review","result":"通过","sessionId":"agent",
                     "history":[{"column":"review","sessionId":"previous"}]}]}]}
        """#
        let frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        let board = try XCTUnwrap(frame.board("b"))
        XCTAssertEqual(frame.projectTitle(board.projectId), "应用")
        XCTAssertEqual(board.running, 1)
        XCTAssertEqual(EditBoard.Settings(board: nil, defaultProjectId: "p").agent, "")
        var settings = EditBoard.Settings(board: board, defaultProjectId: "")
        let saved = try payload(EditBoard(action: .saveBoard, board: settings))
        let boardFields = try XCTUnwrap(saved["board"] as? [String: Any])
        XCTAssertEqual(boardFields["agent"] as? String, "prior-board")
        settings.agent = ""
        XCTAssertEqual(try payload(settings)["agent"] as? String, "")
        XCTAssertEqual(board.cards?.first?.needsYou, true)
        XCTAssertEqual(EditBoard.Card(card: board.cards?.first).agent, "")
        let card = try XCTUnwrap(board.cards?.last)
        XCTAssertEqual(card.column, .review)
        XCTAssertEqual(card.result, "通过")
        XCTAssertEqual(card.sessionId, "agent")
        XCTAssertEqual(card.history?.first?.sessionId, "previous")

        var draft = EditBoard.Card(card: card)
        draft.title = "重测"
        draft.body = "A\nB"
        draft.modelId = "p/m"
        draft.reasoningLevel = "high"
        let save = try payload(EditBoard(action: .saveCard, boardId: board.id, card: draft))
        XCTAssertEqual(save["action"] as? String, "saveCard")
        XCTAssertEqual(save["boardId"] as? String, "b")
        XCTAssertNil(save["cardId"])
        let fields = try XCTUnwrap(save["card"] as? [String: String])
        XCTAssertEqual(fields["id"], "2")
        XCTAssertEqual(fields["agent"], "prior-card")
        XCTAssertEqual(fields["reasoningLevel"], "high")
        XCTAssertNil(fields["sessionId"])
        draft.agent = ""
        XCTAssertEqual(try payload(draft)["agent"] as? String, "")
        let reject = try payload(EditBoard(action: .rejectCard, boardId: board.id, cardId: card.id, feedback: "再测"))
        XCTAssertEqual(reject["action"] as? String, "rejectCard")
        XCTAssertEqual(reject["feedback"] as? String, "再测")
        XCTAssertEqual(reject["cardId"] as? String, "2")
        XCTAssertNil(reject["card"])
        let move = try payload(EditBoard(action: .moveCard, boardId: "b", cardId: "1", column: .doing, index: 0))
        XCTAssertEqual(move["index"] as? Int, 0)
        XCTAssertEqual(move["column"] as? String, "doing")
    }

    func testMemoryToolSymbolsAndExistingToolRows() throws {
        let raw = #"""
        {"ID":"group","Role":"activity","Text":"工具","Activity":[
          {"ID":"1","Role":"tool","Text":"搜索","Glyph":"magnifer"},
          {"ID":"2","Role":"tool","Text":"添加","Glyph":"document-add"},
          {"ID":"3","Role":"tool-error","Text":"修改","Glyph":"pen","Caption":"失败","Detail":"详情"},
          {"ID":"4","Role":"tool-error","Text":"忘记","Glyph":"trash-bin-minimalistic"},
          {"ID":"5","Role":"tool","Text":"记忆","Glyph":"brain"},
          {"ID":"6","Role":"tool","Text":"命令"},
          {"ID":"7","Role":"tool","Text":"工具","Glyph":"unknown"},
          {"ID":"8","Role":"agent","Text":"委派","Glyph":"brain"}]}
        """#
        let group = try JSONDecoder().decode(Message.self, from: Data(raw.utf8))
        let rows = try XCTUnwrap(group.Activity)
        XCTAssertEqual(rows.map(\.toolSymbol), ["magnifyingglass", "doc.badge.plus", "pencil", "trash",
                                                "brain", "terminal", "terminal", "person.2"])
        let failed = try XCTUnwrap(rows.first { $0.Role == "tool-error" })
        XCTAssertEqual(failed.Caption, "失败")
        XCTAssertEqual(failed.Detail, "详情")
    }

    func testLegionActionsUseTheCurrentStageAndMember() throws {
        let raw = #"""
        {"id":"op","squadId":"s","squadName":"标准小队","projectId":"p","template":"standard",
         "task":"上线","stage":"failed","round":2,"members":[{"id":"m","name":"甲","role":"engineer"}],
         "jobs":[{"id":"job","memberId":"m","task":"测试","stage":"implementing","round":2,"status":"running",
                  "sessionId":"abc","paths":["src"],"worktreePath":"/repo","branch":"review"}]}
        """#
        let operation = try JSONDecoder().decode(LegionOperation.self, from: Data(raw.utf8))
        XCTAssertFalse(operation.canRetry)
        XCTAssertTrue(operation.stage.active)
        XCTAssertEqual(operation.memberName("m"), "甲")
        XCTAssertEqual(operation.jobs?.first?.sessionId, "abc")
        let failed = raw.replacingOccurrences(of: "running", with: "failed")
        XCTAssertTrue(try JSONDecoder().decode(LegionOperation.self, from: Data(failed.utf8)).canRetry)
        XCTAssertTrue(LegionStage.awaitingPlan.allowsRework)
        XCTAssertTrue(LegionStage.changesRequested.allowsRework)
        XCTAssertTrue(LegionStage.awaitingAcceptance.allowsRework)
        XCTAssertFalse(LegionStage.reviewing.allowsRework)
        XCTAssertFalse(LegionStage.stopped.active)
        XCTAssertFalse(LegionStage.accepted.active)
        let create = try payload(EditLegion(action: .createSquad, projectId: "p", template: .assault))
        XCTAssertEqual(create["action"] as? String, "create_squad")
        XCTAssertEqual(create["template"] as? String, "assault")
        XCTAssertNil(create["members"])
        let rework = try payload(EditLegion(action: .rework, operationId: "op", feedback: "补测试", memberId: "m"))
        XCTAssertEqual(rework["operationId"] as? String, "op")
        XCTAssertEqual(rework["memberId"] as? String, "m")
        XCTAssertNil(rework["squadId"])
    }

    func testMemoryScopeAndChangedEntriesBlockStaleConfirmation() throws {
        let raw = #"""
        {"SessionID":"","Offline":false,"Error":"","CanControl":true,
         "Memory":{"enabled":true,"autoCapture":true,"entries":[
            {"id":"g","content":"全局偏好","source":"manual","updatedAt":"2026-01-01T00:00:00Z"},
            {"id":"p1","content":"使用 Swift","projectId":"p","sessionId":"a","source":"user","updatedAt":"2026-01-01T00:00:00Z"}]}}
        """#
        let frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        let state = try XCTUnwrap(frame.visibleMemory)
        XCTAssertEqual(state.entries(in: nil).count, 2)
        XCTAssertEqual(state.entries(in: "").map(\.id), ["g"])
        XCTAssertEqual(state.entries(in: "p", matching: "SWIFT").map(\.id), ["p1"])
        let global = try payload(EditMemory.clear(scope: "", entries: state.entries(in: "")))
        XCTAssertEqual(global["action"] as? String, "clear")
        XCTAssertEqual(global["projectId"] as? String, "")
        let all = try payload(EditMemory.clear(scope: nil, entries: state.entries(in: nil)))
        XCTAssertEqual(all["action"] as? String, "clear_all")
        XCTAssertNil(all["projectId"])
        XCTAssertEqual(global["expected"] as? String, "g@2026-01-01T00:00:00Z")
        XCTAssertEqual(all["expected"] as? String, "g@2026-01-01T00:00:00Z\np1@2026-01-01T00:00:00Z")
        let project = MemoryRemoval(title: "清除项目记忆", message: "p", command: .clear(scope: "p", entries: state.entries(in: "p")),
                                    entries: state.entries(in: "p"))
        XCTAssertTrue(project.matches(state))
        let changed = raw.replacingOccurrences(of: "Swift", with: "Go")
        let latest = try JSONDecoder().decode(Frame.self, from: Data(changed.utf8))
        XCTAssertFalse(project.matches(try XCTUnwrap(latest.visibleMemory)))
        let toggle = try payload(EditMemory(action: .toggleCapture, enabled: false))
        XCTAssertEqual(toggle["action"] as? String, "toggle_capture")
        XCTAssertEqual(toggle["enabled"] as? Bool, false)
    }

    func testMemoryLimitMatchesGoRunes() {
        XCTAssertFalse(EditMemory.validContent(" \n "))
        XCTAssertTrue(EditMemory.validContent(String(repeating: "😀", count: 500)))
        XCTAssertFalse(EditMemory.validContent(String(repeating: "字", count: 501)))
        XCTAssertFalse(EditMemory.validContent(String(repeating: "e\u{301}", count: 251)))
    }
}
