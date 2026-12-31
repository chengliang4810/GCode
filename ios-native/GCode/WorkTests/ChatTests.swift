import Foundation
import XCTest

final class ChatTests: XCTestCase {
    func testOpeningANoticeOnTheSameComputerStartsANewPresentation() {
        let computer = UUID()
        let original = ComputerSelection(computer: computer)
        let reopened = ComputerSelection(computer: computer)
        XCTAssertEqual(original.computer, reopened.computer)
        XCTAssertNotEqual(original.id, reopened.id)
        XCTAssertNotEqual(original.id, ComputerSelection(computer: UUID()).id)
    }

    func testHistoryAppliesEachRequestedPageOnceAndRetriesTheSameCursor() throws {
        let first = #"{"Messages":[{"ID":"a","Role":"user","Text":"问题"}],"Next":"a","Total":2}"#
        let last = #"{"Messages":[{"ID":"b","Role":"assistant","Text":"答复"}],"Next":"","Total":2}"#
        let page = try JSONDecoder().decode(HistoryPages.Page.self, from: Data(first.utf8))
        let end = try JSONDecoder().decode(HistoryPages.Page.self, from: Data(last.utf8))
        var history = HistoryPages()
        XCTAssertEqual(history.phase, .loading(""))
        history.fail("连接中断", after: "")
        XCTAssertEqual(history.phase, .failed("", "连接中断"))
        history.requestNext()
        history.append(page, after: "")
        history.append(page, after: "")
        XCTAssertEqual(history.rows.map(\.id), ["a"])
        XCTAssertEqual(history.phase, .more("a"))
        history.requestNext()
        history.requestNext()
        history.fail("超时", after: "a")
        XCTAssertEqual(history.rows.map(\.id), ["a"])
        history.requestNext()
        history.append(page, after: "")
        history.fail("旧错误", after: "")
        XCTAssertEqual(history.phase, .loading("a"))
        history.append(end, after: "a")
        history.requestNext()
        history.append(end, after: "a")
        XCTAssertEqual(history.rows.map(\.id), ["a", "b"])
        XCTAssertEqual(history.phase, .complete)
    }

    func testOnlyAttachmentPicturesOfferPreview() throws {
        let raw = #"""
        {"SessionID":"s","Offline":false,"Error":"","CanControl":false,
         "Messages":[
          {"ID":"a","Role":"attachment","Text":"截图.png","Picture":{"Ref":"resource://managed/home/image","Width":784,"Height":1696}},
          {"ID":"b","Role":"attachment","Text":"文件.png"},
          {"ID":"c","Role":"attachment","Text":"未知","Picture":{"Ref":"missing-size","Width":1,"Height":0}},
          {"ID":"d","Role":"attachment","Text":"空","Picture":{"Ref":"","Width":1,"Height":1}},
          {"ID":"e","Role":"html-render","Text":"页面","Picture":{"Ref":"page","Width":10,"Height":10}}]}
        """#
        let frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        let messages = try XCTUnwrap(frame.Messages)
        let pictures = messages.compactMap(\.imagePreview)
        XCTAssertEqual(pictures.count, 1)
        XCTAssertEqual(pictures.first?.Ref, "resource://managed/home/image")
        XCTAssertEqual(pictures.first?.Width, 784)
        XCTAssertEqual(pictures.first?.Height, 1696)
        XCTAssertEqual(messages[1].Text, "文件.png")
    }

    func testReadingPositionBelongsToOneSessionOnOneComputer() throws {
        let raw = #"""
        {"SessionID":"same","CanControl":true,"Offline":false,"Error":"",
         "Messages":[{"ID":"one","Role":"user","Text":"问题"},{"ID":"two","Role":"assistant","Text":"答复"},
                     {"ID":"three","Role":"assistant","Text":"追加"}]}
        """#
        let frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        let all = try XCTUnwrap(frame.Messages)
        let original = Array(all.prefix(2))
        let first = ChatDrafts<UUID>()
        let second = ChatDrafts<UUID>()
        let input = first.session("same")
        input.draft = "未发"
        XCTAssertEqual(input.readingTarget(in: original), .end("two"))
        input.recordReading(.message("one"), in: original)
        input.recordReading(nil, in: [])
        input.recordReading(.message("missing"), in: all)
        XCTAssertNil(input.readingTarget(in: []))
        XCTAssertEqual(first.page("same").input.readingTarget(in: all), .message("one"))
        XCTAssertEqual(first.page("other").input.readingTarget(in: all), .end("three"))
        XCTAssertEqual(second.page("same").input.readingTarget(in: all), .end("three"))
        XCTAssertEqual(input.readingTarget(in: Array(all.dropFirst())), .end("three"))
        input.readLatest()
        XCTAssertEqual(input.readingTarget(in: all), .end("three"))
        XCTAssertEqual(input.draft, "未发")
        input.recordReading(original.last?.readingAnchor, in: original)
        XCTAssertEqual(input.readingTarget(in: original), .message("two"))
        input.recordReading(.end("two"), in: all)
        XCTAssertEqual(input.readingTarget(in: all), .message("two"))
        input.recordReading(.end("three"), in: all)
        XCTAssertEqual(input.readingTarget(in: all), .end("three"))
        input.recordReading(.message("one"), in: all)
        first.removeSession("same")
        XCTAssertEqual(first.page("same").input.readingTarget(in: all), .end("three"))
    }

    func testOnlyTheCompleteListReleasesDeletedIdleDrafts() throws {
        let raw = #"""
        {"SessionID":"","Offline":true,"Error":"","CanControl":true,
         "Sessions":[{"ID":"archived","Title":"归档","Project":"p","Status":"idle","Archived":true,"Pinned":false}]}
        """#
        var frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        let book = ChatDrafts<UUID>()
        for id in ["gone", "archived", "reading", "sending", "pending"] {
            book.session(id).attachment = ChatAttachment(name: "note.txt", data: Data([1]))
        }
        book.session("reading").readingFile = true
        book.session("sending").pending = true
        let pending = book.session("pending")
        pending.unconfirmed = PreparedSend(intent: pending.intent, modelID: "", submission: UUID())
        book.receiveList(frame)
        XCTAssertTrue(book.hasDraft(in: "gone"))
        frame.Offline = false
        frame.SessionID = "another"
        book.receiveList(frame)
        XCTAssertTrue(book.hasDraft(in: "gone"))
        frame.SessionID = ""
        book.receiveList(frame)
        XCTAssertFalse(book.hasDraft(in: "gone"))
        for id in ["archived", "reading", "sending", "pending"] { XCTAssertTrue(book.hasDraft(in: id)) }
    }

    func testFullAttachmentBatchKeepsNamesAndEditableTextSeparate() throws {
        let files = (0..<20).map { "同名文件-\($0 / 2)-补充材料.txt" }
        let row: [String: Any] = ["ID": "queue:q", "Role": "queue", "Text": "", "AttachmentNames": files]
        let data = try JSONSerialization.data(withJSONObject: row)
        let item = try JSONDecoder().decode(Message.self, from: data)
        XCTAssertEqual(item.AttachmentNames, files)
        XCTAssertTrue(item.Text.isEmpty)
        XCTAssertTrue(item.canSaveQueuedText(""))
        XCTAssertTrue(item.canSaveQueuedText("已确认\n全部附件"))
    }

    func testReadOnlyCanInspectQueueWithoutSendingOrCreatingThreads() throws {
        let raw = #"""
        {"SessionID":"s","Offline":false,"Error":"","CanControl":false,
         "Sessions":[{"ID":"s","Title":"记录","Project":"p","Status":"working","Archived":false,
           "Pinned":false,"TopLevel":true,"CanSend":true,"RunID":"r"}],
         "Messages":[{"ID":"queue:q","Role":"queue","Text":"","AttachmentNames":["note.txt","说明.pdf"]},
                     {"ID":"queue:t","Role":"queue","Text":"文字"}]}
        """#
        var frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        let input = ChatDrafts<UUID>().session("s")
        input.draft = "补充"
        XCTAssertNil(input.stopTarget(in: frame))
        XCTAssertFalse(input.begin(input.action(in: frame), in: frame))
        XCTAssertFalse(frame.canCompose("") || frame.canCompose("s"))
        XCTAssertNil(frame.swipeTarget(id: "s", project: "p", left: true))
        let queue = try XCTUnwrap(frame.Messages)
        XCTAssertEqual(queue.count, 2)
        XCTAssertEqual(queue[0].AttachmentNames, ["note.txt", "说明.pdf"])
        XCTAssertTrue(queue[0].Text.isEmpty && queue[0].canSaveQueuedText(""))
        XCTAssertFalse(queue[1].canSaveQueuedText("  "))
        XCTAssertEqual(frame.queuedMessage("queue:q", in: "s")?.AttachmentNames, ["note.txt", "说明.pdf"])
        XCTAssertNil(frame.queuedMessage("queue:q", in: "another"))
        frame.Messages = [queue[1]]
        XCTAssertNil(frame.queuedMessage("queue:q", in: "s"))
        XCTAssertEqual(queue[0].AttachmentNames?.count, 2)
        frame.CanControl = true
        XCTAssertTrue(frame.canCompose("") && frame.canCompose("s"))
        XCTAssertEqual(frame.swipeTarget(id: "s", project: "p", left: true), "")
        XCTAssertTrue(input.begin(input.action(in: frame), in: frame))
    }

    func testAnswerSheetResumesItsOwnSessionAndRestoresParent() throws {
        let raw = #"""
        {"SessionID":"parent","Offline":false,"Error":"","CanControl":true,"AnswerTargets":[
          {"ID":"child","Title":"子任务","Project":"","Status":"awaitingInput","Archived":false,"Pinned":false}]}
        """#
        let parent = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        let base = MobileSubscription.session("parent")
        var path = AnswerPath()
        path.open("missing", in: .chats, from: parent)
        XCTAssertEqual(path.subscription(in: .chats, over: base), base)
        path.open("child", in: .chats, from: parent)
        XCTAssertEqual(path.subscription(in: .chats, over: base), .session("child"))
        XCTAssertEqual(path.subscription(in: .chats, over: .alerts), .alerts)
        XCTAssertEqual(path.subscription(in: .chats, over: base), .session("child"))
        XCTAssertEqual(path.subscription(in: .work, over: base), base)
        XCTAssertEqual(path.subscription(in: .chats, over: .session("next")), .session("next"))
        XCTAssertNil(path.sheet(in: .work, for: "parent"))
        var child = parent
        child.SessionID = "child"
        child.AnswerTargets = try JSONDecoder().decode(Frame.self, from: Data(
            raw.replacingOccurrences(of: "child", with: "nested").utf8
        )).AnswerTargets
        path.open("nested", in: .chats, from: child)
        XCTAssertEqual(path.subscription(in: .chats, over: base), .session("nested"))
        XCTAssertEqual(path.close(in: .chats, for: "child")?.SessionID, "child")
        XCTAssertEqual(path.subscription(in: .chats, over: base), .session("child"))
        XCTAssertEqual(path.close(in: .chats, for: "parent")?.SessionID, "parent")
        XCTAssertNil(path.close(in: .chats, for: "parent"))
        XCTAssertEqual(path.subscription(in: .chats, over: base), base)
    }

    func testReadAttachmentChecksByteBoundaryBeforeReplacingDraft() throws {
        let url = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: url) }
        try Data().write(to: url)
        XCTAssertThrowsError(try ChatAttachment.read(from: url)) {
            XCTAssertEqual($0.localizedDescription, "附件为空")
        }
        let size = 24 * 1024 * 1024
        try Data(repeating: 7, count: size).write(to: url)
        let file = try ChatAttachment.read(from: url)
        XCTAssertEqual(file.data.count, size)
        XCTAssertEqual(file.name, url.lastPathComponent)
        try Data(repeating: 7, count: size + 1).write(to: url)
        XCTAssertThrowsError(try ChatAttachment.read(from: url)) {
            XCTAssertEqual($0.localizedDescription, "附件最大 24 MiB")
        }
    }

    func testFindSameTitleByProjectAndReadHostMilliseconds() throws {
        let raw = #"""
        {"SessionID":"","Offline":false,"Error":"","CanControl":true,"Projects":[
          {"ID":"a","Title":"Alpha","Project":"","Status":"","Archived":false,"Pinned":false},
          {"ID":"b","Title":"乙项目","Project":"","Status":"","Archived":false,"Pinned":false}],
         "Sessions":[
          {"ID":"1","Title":"检查","Project":"a","Status":"working","Archived":false,"Pinned":true,"TopLevel":true,"UpdatedAt":1767182400123},
          {"ID":"2","Title":"检查","Project":"b","Status":"awaitingInput","Archived":false,"Pinned":false,"TopLevel":true},
          {"ID":"3","Title":"检查","Project":"a","Status":"idle","Archived":true,"Pinned":false,"TopLevel":true},
          {"ID":"4","Title":"检查","Project":"a","Status":"idle","Archived":false,"Pinned":false,"TopLevel":false},
          {"ID":"5","Title":"","Project":"","Status":"idle","Archived":false,"Pinned":false,"TopLevel":true,"UpdatedAt":-62135596800000}]}
        """#
        let frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        let matches = frame.threads(archived: false, query: "检查")
        XCTAssertEqual(matches.map(\.project), ["Alpha", "乙项目"])
        XCTAssertEqual(try XCTUnwrap(matches.first?.row.updated).timeIntervalSince1970, 1767182400.123, accuracy: 0.0001)
        XCTAssertNil(matches.last?.row.updated)
        XCTAssertEqual(frame.threads(archived: false, query: "  ALph ").map(\.id), ["1"])
        XCTAssertEqual(frame.threads(archived: false, query: "乙").map(\.id), ["2"])
        XCTAssertEqual(frame.threads(archived: true, query: "Alpha").map(\.id), ["3"])
        let unnamed = try XCTUnwrap(frame.threads(archived: false, query: "新对话").first)
        XCTAssertEqual(unnamed.project, "默认项目")
        XCTAssertNil(unnamed.row.updated)
    }

    func testInvitationNamesUseFormEncodingAndNeverFallBackToTheLink() {
        XCTAssertEqual(invitationName("gcode://connect?host=local&name=Dev+%2B+Laptop"), "Dev + Laptop")
        XCTAssertEqual(invitationName(" gcode://connect?name=%20%E7%94%B5%E8%84%91%20&host=local "), "电脑")
        XCTAssertNil(invitationName("gcode://connect?host=local&name=+%20"))
        XCTAssertNil(invitationName("gcode://connect?host=local"))
        XCTAssertNil(invitationName("https://example.invalid/?name=Ignored"))
        XCTAssertEqual(invitationName("gcode://connect?host=local&name=" + String(repeating: "x", count: 90))?.count, 80)
    }

    func testDraftAndUnconfirmedCommandBelongToOneComputerAndSession() {
        let first = ChatDrafts<UUID>(), second = ChatDrafts<UUID>()
        let page = first.session("same")
        page.draft = "未发送"
        page.followUp = true
        page.attachment = ChatAttachment(name: "a.txt", data: Data([1, 2]))
        let command = UUID()
        page.unconfirmed = PreparedSend(intent: page.intent, modelID: "model", submission: command)

        XCTAssertFalse(second.hasDraft(in: "same"))
        XCTAssertFalse(first.hasDraft(in: "other"))
        XCTAssertNil(second.session("same").attachment)
        XCTAssertNil(first.session("other").retry)
        first.open(project: "same")
        XCTAssertFalse(first.current.hasDraft)
        let reopened = first.session("same")
        XCTAssertTrue(first.hasDraft(in: "same"))
        XCTAssertEqual(reopened.draft, "未发送")
        XCTAssertEqual(reopened.intent.delivery, "follow-up")
        XCTAssertEqual(reopened.attachment?.data, Data([1, 2]))
        XCTAssertEqual(reopened.retry?.submission, command)
        XCTAssertEqual(reopened.action(in: nil), .retry)
        XCTAssertFalse(second.session("same").confirm(page.intent))
        first.removeSession("same")
        XCTAssertFalse(first.hasDraft(in: "same"))
        XCTAssertFalse(first.session("same") === reopened)
    }

    func testProjectSwipesKeepIndependentDraftsAndManualSelectionCarriesInput() {
        let book = ChatDrafts<UUID>()
        let original = book.current
        original.draft = "从默认项目开始写"
        original.model = "global"
        original.attachment = ChatAttachment(name: "a", data: Data([1]))
        let attachment = original.attachment?.id
        XCTAssertTrue(book.selectProject("a", for: original))
        XCTAssertEqual(original.model, "")
        XCTAssertEqual(original.attachment?.id, attachment)
        original.model = "a/model"
        XCTAssertTrue(book.selectProject("a", for: original))
        XCTAssertEqual(original.model, "a/model")

        book.open(project: "b")
        XCTAssertFalse(book.current.hasDraft)
        let other = book.current
        other.attachment = ChatAttachment(name: "b", data: Data([2]))
        XCTAssertFalse(book.selectProject("a", for: other))
        XCTAssertTrue(book.current === other)
        book.open(project: "a")
        XCTAssertTrue(book.current === original)
        XCTAssertEqual(book.current.draft, "从默认项目开始写")
        XCTAssertEqual(book.current.attachment?.id, attachment)
        XCTAssertFalse(book.selectProject("wrong", for: other))
        book.open(project: "b")
        XCTAssertEqual(book.current.attachment?.name, "b")
        book.open(project: "")
        XCTAssertFalse(book.current.hasDraft)
    }

    func testLateFileAndSendResultsStayOnTheOriginatingPage() {
        let book = ChatDrafts<UUID>()
        book.open(project: "a")
        let first = book.current
        first.readingFile = true
        XCTAssertFalse(book.selectProject("b", for: first))
        book.open(project: "b")
        let second = book.current
        second.draft = "新草稿"
        first.attachment = ChatAttachment(name: "导入", data: Data([3]))
        first.readingFile = false
        let sent = first.intent
        let command = UUID()
        first.unconfirmed = PreparedSend(intent: sent, modelID: "a/model", submission: command)
        XCTAssertNil(second.attachment)
        XCTAssertNil(second.retry)
        XCTAssertFalse(second.confirm(sent))
        book.open(project: "a")
        XCTAssertEqual(book.current.retry?.submission, command)
        XCTAssertFalse(book.selectProject("c", for: first))
        book.open(project: "b")
        XCTAssertTrue(first.confirm(sent))
        XCTAssertFalse(first.hasDraft)
        XCTAssertTrue(book.current === second)
        XCTAssertEqual(second.draft, "新草稿")
    }

    func testSuccessDoesNotEraseEditsOrANewAttachment() {
        let book = ChatDrafts<UUID>()
        let page = book.session("s")
        page.draft = "发送"
        let sent = page.intent
        page.draft += "后继续编辑"
        XCTAssertFalse(page.confirm(sent))
        XCTAssertEqual(page.draft, "发送后继续编辑")
        let next = page.intent
        page.attachment = ChatAttachment(name: "新附件", data: Data([4]))
        XCTAssertFalse(page.confirm(next))
        XCTAssertNotNil(page.attachment)
        XCTAssertTrue(page.confirm(page.intent))
        XCTAssertFalse(book.hasDraft(in: "s"))
    }

    func testChangedDeliveryAndEmptyDraftStillOfferTheUnconfirmedSend() throws {
        let book = ChatDrafts<UUID>()
        let page = book.session("s")
        page.draft = "追加输入"
        page.followUp = true
        let original = PreparedSend(intent: page.intent, modelID: "", submission: UUID())
        page.unconfirmed = original
        page.followUp = false
        XCTAssertEqual(page.action(in: nil), .retry)
        page.draft = ""
        XCTAssertTrue(book.hasDraft(in: "s"))
        let reopened = book.page("s").input
        XCTAssertEqual(reopened.action(in: nil), .retry)
        XCTAssertEqual(reopened.unconfirmed?.id, original.id)
        XCTAssertTrue(original.reviewText.contains("追加输入"))
        reopened.draft = "新内容"
        XCTAssertFalse(reopened.confirm(original.intent))
        XCTAssertEqual(reopened.draft, "新内容")
        XCTAssertNil(reopened.unconfirmed)
    }

    func testSendingWhileEditingConsumesTheSentFileOnly() {
        let page = ChatDrafts<UUID>().current
        page.draft = "原文"
        page.attachment = ChatAttachment(name: "note.txt", data: Data([1]))
        let sent = page.intent
        page.draft = "下一份"
        XCTAssertFalse(page.confirm(sent))
        XCTAssertNil(page.attachment)
        XCTAssertEqual(page.draft, "下一份")
        page.attachment = ChatAttachment(name: "note.txt", data: Data([2]))
        XCTAssertFalse(page.confirm(sent))
        XCTAssertEqual(page.attachment?.data, Data([2]))
    }

    func testReopenedPageRetainsPendingSendButOwnsItsOwnNavigation() throws {
        let book = ChatDrafts<UUID>()
        let first = book.page("")
        first.input.draft = "首条消息"
        let sent = first.input.intent
        let raw = #"""
        {"SessionID":"","Offline":false,"Error":"","CanControl":true,
         "Catalog":{"Models":[{"ID":"m","Title":"模型"}],"Preferred":"m","Error":""}}
        """#
        let frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        let shown = first.input.action(in: frame)
        XCTAssertEqual(shown, .send(sent, model: "m", run: nil))
        var changed = frame
        changed.Catalog = .unavailable
        XCTAssertFalse(first.input.begin(shown, in: changed))
        XCTAssertTrue(first.input.begin(shown, in: frame))
        let reopened = book.page("")
        XCTAssertTrue(first.input === reopened.input)
        XCTAssertFalse(reopened.input.begin(shown, in: frame))
        XCTAssertTrue(first.input.confirm(sent))
        XCTAssertTrue(reopened.input.draft.isEmpty)
        XCTAssertNotEqual(first.id, reopened.id)
    }

    func testResumeUsesOnlyCurrentProjectedTargetAndPreventsDuplicateActions() throws {
        let raw = #"""
        {"SessionID":"s","Offline":false,"Error":"","CanControl":true,"Sessions":[
          {"ID":"s","Title":"","Project":"","Status":"errored","Archived":false,"Pinned":false,"CanSend":true,"RetryableRunID":"failed","QueuePauseID":"queue"},
          {"ID":"p","Title":"","Project":"","Status":"idle","Archived":false,"Pinned":false,"CanSend":true,"QueuePauseID":"queue"},
          {"ID":"a","Title":"","Project":"","Status":"idle","Archived":true,"Pinned":false,"CanSend":true,"RetryableRunID":"old"},
          {"ID":"r","Title":"","Project":"","Status":"idle","Archived":false,"Pinned":false,"CanSend":false,"RetryableRunID":"old"},
          {"ID":"q","Title":"","Project":"","Status":"awaitingInput","Archived":false,"Pinned":false,"CanSend":true,"RetryableRunID":"old"}]}
        """#
        var frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        let input = ChatDrafts<UUID>().session("s")
        let displayed = input.action(in: frame)
        XCTAssertEqual(displayed, .resume("failed"))
        XCTAssertFalse(input.begin(.resume("expired"), in: frame))
        input.readingFile = true
        XCTAssertFalse(input.begin(displayed, in: frame))
        input.readingFile = false
        input.draft = "新内容"
        XCTAssertEqual(input.action(in: frame), .send(input.intent, model: "", run: nil))
        XCTAssertFalse(input.begin(displayed, in: frame))
        input.draft = ""
        input.attachment = ChatAttachment(name: "附件", data: Data([1]))
        XCTAssertEqual(input.action(in: frame), .send(input.intent, model: "", run: nil))
        input.attachment = nil
        frame.Offline = true
        XCTAssertNil(frame.resumeTarget(in: "s"))
        XCTAssertFalse(input.begin(displayed, in: frame))
        frame.Offline = false
        for id in ["p", "a", "r", "q", ""] {
            frame.SessionID = id
            XCTAssertNil(frame.resumeTarget(in: id))
            XCTAssertFalse(input.begin(displayed, in: frame))
        }
        frame.SessionID = "s"
        XCTAssertTrue(input.begin(displayed, in: frame))
        XCTAssertFalse(input.begin(displayed, in: frame))
    }

    func testWorkingChatAlwaysKeepsStopSeparateFromDelivery() throws {
        let raw = #"""
        {"SessionID":"s","Offline":false,"Error":"","CanControl":true,"Sessions":[
          {"ID":"s","Title":"","Project":"","Status":"working","Archived":false,"Pinned":false,"CanSend":true,"RunID":"live","RetryableRunID":"stale"}]}
        """#
        var frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        let input = ChatDrafts<UUID>().session("s")
        XCTAssertEqual(input.stopTarget(in: frame), "live")
        XCTAssertNil(frame.resumeTarget(in: "s"))
        XCTAssertFalse(input.begin(input.action(in: frame), in: frame))
        input.draft = "补充"
        XCTAssertEqual(input.intent.delivery, "steer")
        XCTAssertEqual(input.stopTarget(in: frame), "live")
        input.followUp = true
        input.attachment = ChatAttachment(name: "报告", data: Data([1]))
        XCTAssertEqual(input.intent.delivery, "follow-up")
        let shown = input.action(in: frame)
        XCTAssertEqual(shown, .send(input.intent, model: "", run: "live"))
        let ended = try JSONDecoder().decode(Frame.self, from: Data(
            raw.replacingOccurrences(of: "working", with: "idle").utf8
        ))
        XCTAssertFalse(input.begin(shown, in: ended))
        let replaced = try JSONDecoder().decode(Frame.self, from: Data(
            raw.replacingOccurrences(of: "live", with: "next").utf8
        ))
        XCTAssertFalse(input.begin(shown, in: replaced))
        input.followUp = false
        XCTAssertFalse(input.begin(shown, in: frame))
        input.followUp = true
        XCTAssertTrue(input.begin(shown, in: frame))
        XCTAssertFalse(input.begin(input.action(in: frame), in: frame))
        XCTAssertNil(input.stopTarget(in: frame))
        input.pending = false
        XCTAssertEqual(input.stopTarget(in: frame), "live")
        input.stopping = true
        XCTAssertFalse(input.begin(input.action(in: frame), in: frame))
        XCTAssertNil(input.stopTarget(in: frame))
        input.stopping = false
        frame.Offline = true
        XCTAssertNil(input.stopTarget(in: frame))
        XCTAssertEqual(input.draft, "补充")
        XCTAssertNotNil(input.attachment)
    }
}
