import Foundation
import XCTest

final class QuestionDraftTests: XCTestCase {
    private let raw = #"""
    {"SessionID":"a","Offline":false,"Error":"","CanControl":true,
     "Question":{"id":"q","stopRunId":"run","resolved":false,"pages":[
      {"header":"方案","question":"选择方案","multiSelect":false,"options":[
       {"label":"A","description":"快速","preview":"示例 A"},{"label":"B","description":"完整"}]},
      {"header":"特性","question":"选择特性","multiSelect":true,"options":[
       {"label":"X","description":"特性 X"},{"label":"Y","description":"特性 Y"}]},
      {"header":"说明","question":"备注","multiSelect":false,"options":null}]}}
    """#

    func testCustomTextWinsAndClearingItRestoresChoicesInPromptOrder() throws {
        let frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        let draft = Prompt.Draft(try XCTUnwrap(frame.pendingQuestion(in: "a")))
        let first = draft.fields[0].page
        XCTAssertEqual(first.header, "方案")
        XCTAssertEqual(first.options?.first?.description, "快速")
        XCTAssertEqual(first.options?.first?.preview, "示例 A")
        XCTAssertNil(first.options?.last?.preview)
        XCTAssertNil(draft.fields[2].page.options)
        draft.fields[0].choose(1)
        draft.fields[0].choose(0)
        draft.fields[0].choose(0)
        draft.fields[0].text = "　另一个方案  "
        draft.fields[1].choose(1)
        draft.fields[1].choose(0)
        draft.fields[1].text = "\u{85}\u{a0}"
        XCTAssertNil(draft.payload)
        draft.fields[2].text = " \n\t　"
        XCTAssertNil(draft.payload)
        draft.fields[2].text = "  备注  "
        XCTAssertEqual(draft.payload, #"[{"text":"另一个方案"},{"options":["X","Y"]},{"text":"备注"}]"#)
        draft.fields[0].text = " \r"
        draft.fields[1].choose(0)
        XCTAssertEqual(draft.payload, #"[{"options":["A"]},{"options":["Y"]},{"text":"备注"}]"#)
        draft.fields[1].choose(1)
        XCTAssertNil(draft.payload)
    }

    func testInvalidSelectionsAndEscapedFreeText() throws {
        let frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        let draft = Prompt.Draft(try XCTUnwrap(frame.Question))
        draft.fields[0].selected = [0, 1]
        XCTAssertNil(draft.fields[0].answer)
        draft.fields[0].selected = [-1]
        XCTAssertNil(draft.fields[0].answer)
        let text = "换行\n\"引号\"与\\路径"
        draft.fields[0].text = "\u{85}" + text + "　"
        let answer = try XCTUnwrap(draft.fields[0].answer)
        let json = try JSONDecoder().decode([String: String].self, from: JSONEncoder().encode(answer))
        XCTAssertEqual(json, ["text": text])
        let empty = try JSONDecoder().decode(Prompt.self, from: Data(#"{"id":"q","pages":[]}"#.utf8))
        XCTAssertNil(Prompt.Draft(empty).payload)
    }

    func testWorkAndConversationSwitchesPreserveOnlyTheMatchingDraft() throws {
        let parent = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        let drafts = Prompt.Drafts()
        drafts.receive(parent)
        let draft = try XCTUnwrap(drafts["a"])
        draft.fields[0].choose(1)
        draft.fields[2].text = " 草稿 "
        let other = Prompt.Drafts()
        other.receive(parent)
        XCTAssertTrue(try XCTUnwrap(other["a"]).fields[0].selected.isEmpty)
        var child = parent
        child.SessionID = "b"
        drafts.receive(child)
        drafts["b"]?.fields[0].choose(0)
        var work = parent
        work.SessionID = ""
        work.Question = nil
        drafts.receive(work)
        work.SessionID = "a"
        work.Offline = true
        drafts.receive(work)
        work.Offline = false
        work.Error = "中断"
        drafts.receive(work)
        work.Error = ""
        work.CanControl = false
        drafts.receive(work)
        drafts.receive(parent)
        XCTAssertTrue(drafts["a"] === draft)
        XCTAssertEqual(drafts["a"]?.fields[0].selected, [1])
        XCTAssertEqual(drafts["a"]?.fields[2].text, " 草稿 ")
        XCTAssertEqual(drafts["b"]?.fields[0].selected, [0])
    }

    func testLateFramesAndReceiptsCannotReopenOrOverwriteAQuestion() throws {
        let drafts = Prompt.Drafts()
        let first = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        drafts.receive(first)
        drafts["a"]?.fields[0].choose(1)
        let next = raw.replacingOccurrences(of: #""id":"q""#, with: #""id":"next""#)
        let second = try JSONDecoder().decode(Frame.self, from: Data(next.utf8))
        drafts.receive(second)
        drafts.finish("a", id: "q")
        let draft = try XCTUnwrap(drafts["a"])
        XCTAssertTrue(draft.fields[0].selected.isEmpty)
        draft.fields[0].choose(1)
        drafts.receive(first)
        XCTAssertTrue(drafts["a"] === draft)
        drafts.finish("a", id: "next")
        XCTAssertNil(drafts["a"])
        drafts.receive(second)
        XCTAssertNil(drafts["a"])
    }

    func testHostResolutionStopAndOtherSessionUpdatesRetireThePrompt() throws {
        let first = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        let stopped = #"{"SessionID":"a","Offline":false,"Error":"","CanControl":true,"Question":null}"#
        let work = #"{"SessionID":"","Offline":false,"Error":"","CanControl":true,"Sessions":[{"ID":"a","Title":"","Project":"","Status":"working","Pinned":false,"Archived":false}]}"#
        let resolved = raw.replacingOccurrences(of: #""resolved":false"#, with: #""resolved":true"#)
        for closed in [stopped, work, resolved] {
            let drafts = Prompt.Drafts()
            drafts.receive(first)
            drafts["a"]?.fields[0].choose(1)
            drafts.receive(try JSONDecoder().decode(Frame.self, from: Data(closed.utf8)))
            XCTAssertNil(drafts["a"])
            drafts.receive(first)
            XCTAssertNil(drafts["a"])
        }
    }
}
