import Foundation
import XCTest

final class BrowserContractsTests: XCTestCase {
    func testTransportDetailsNeverReachThePage() {
        XCTAssertEqual(browserMessage("HTTP 403: 此设备未获浏览器访问权限", fallback: "连接失败"), "此设备未获浏览器访问权限")
        XCTAssertEqual(browserMessage("HTTP 502: network exception", fallback: "连接失败"), "连接失败")
    }

    func testLiveToolIsScopedToWorkingSessionAndLatestTurn() throws {
        let raw = #"""
        {"SessionID":"chat","Offline":false,"Error":"","CanControl":true,
         "Sessions":[{"ID":"chat","Title":"","Project":"","Status":"working","Pinned":false,"Archived":false}],
         "Messages":[{"ID":"u","Role":"user","Text":"打开页面"},
         {"ID":"a","Role":"activity","Text":"","Browser":true,"Activity":[
           {"ID":"t","Role":"tool","Text":"","Status":"running","Browser":true}]}]}
        """#
        var frame = try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
        XCTAssertEqual(frame.liveBrowser(in: "chat"), "t")
        let hidden = try XCTUnwrap(frame.browserPreviewTurn(in: "chat"))
        XCTAssertEqual(hidden, "u")
        let sameTurn = raw.replacingOccurrences(of: #""ID":"t""#, with: #""ID":"t2""#)
        let later = try JSONDecoder().decode(Frame.self, from: Data(sameTurn.utf8))
        XCTAssertEqual(later.liveBrowser(in: "chat"), "t2")
        XCTAssertEqual(later.browserPreviewTurn(in: "chat"), hidden)
        let nextTurn = sameTurn.replacingOccurrences(of: #""ID":"u""#, with: #""ID":"u2""#)
        XCTAssertEqual(try JSONDecoder().decode(Frame.self, from: Data(nextTurn.utf8)).browserPreviewTurn(in: "chat"), "u2")
        XCTAssertNil(frame.liveBrowser(in: "other"))
        XCTAssertNil(frame.browserPreviewTurn(in: "other"))
        frame.Offline = true
        XCTAssertNil(frame.liveBrowser(in: "chat"))
        XCTAssertNil(frame.browserPreviewTurn(in: "chat"))
        frame.Offline = false
        let next = try XCTUnwrap(frame.Messages?.first)
        frame.Messages?.append(next)
        XCTAssertNil(frame.liveBrowser(in: "chat"))
        XCTAssertNil(frame.browserPreviewTurn(in: "chat"))
        for value in [raw.replacingOccurrences(of: "running", with: "done"),
                      raw.replacingOccurrences(of: "working", with: "idle"),
                      raw.replacingOccurrences(of: "Browser", with: "browser")] {
            XCTAssertNil(try JSONDecoder().decode(Frame.self, from: Data(value.utf8)).liveBrowser(in: "chat"))
        }
    }

    func testPreviewNeverSelectsUserTab() throws {
        let tab = #"""
        {"id":"p","revision":18446744073709551615,"title":"","url":"https://example.test/","active":true,"automated":false,
        "paused":false,"pinned":true,"loading":false,"canGoBack":true,"canGoForward":false}
        """#
        let user = try JSONDecoder().decode(BrowserTab.self, from: Data(tab.utf8))
        XCTAssertEqual(user.revision, UInt64.max)
        XCTAssertNotEqual(user.key, BrowserTab.Key(id: "p", revision: 1))
        XCTAssertNil(BrowserTab.agent(in: [user]))
        let agent = try JSONDecoder().decode(BrowserTab.self, from: Data(tab.replacingOccurrences(
            of: #""automated":false"#, with: #""automated":true"#).utf8))
        XCTAssertEqual(BrowserTab.agent(in: [user, agent]), agent)
        XCTAssertNil(BrowserTab.agent(in: [agent], id: "closed"))
    }

    func testTakeoverRemovesPreviewEvenWithoutRevisionChange() {
        let live = page(automated: true)
        let paused = page(automated: true, paused: true)
        let other = page("other", active: false, automated: true)
        XCTAssertEqual(live.key, paused.key)
        XCTAssertEqual(BrowserTab.agent(in: [other, live]), live)
        XCTAssertNil(BrowserTab.agent(in: [paused]))
        XCTAssertNil(BrowserTab.agent(in: [paused, other], id: live.id))
        XCTAssertEqual(BrowserTab.agent(in: [paused, other]), other)
    }

    func testDraftAndDisplayedFrameBelongOnlyToTheCurrentReadyPage() {
        let first = page()
        var input = BrowserPageInput()
        for next: BrowserTab? in [page(revision: 2), page("other"), page(loading: true), nil] {
            input.show(first)
            let version = input.version
            input.display(first.key, version: version)
            input.edit("仅供当前页", on: first.key)
            input.show(first)
            XCTAssertTrue(input.ready)
            XCTAssertEqual(input.draft, "仅供当前页")
            input.show(next)
            input.display(first.key, version: version)
            input.edit("旧输入框回调", on: first.key)
            XCTAssertTrue(input.draft.isEmpty)
            XCTAssertFalse(input.ready)
            input.show(first)
            XCTAssertTrue(input.draft.isEmpty)
            XCTAssertFalse(input.ready)
        }
    }

    func testUnchangedPageAfterScrollRequiresFreshFrameConfirmation() {
        let tab = page()
        var input = BrowserPageInput()
        input.show(tab)
        let beforeScroll = input.version
        input.display(tab.key, version: beforeScroll)
        XCTAssertTrue(input.ready)

        input.invalidateFrame()
        let afterScroll = input.version
        input.show(tab)
        XCTAssertFalse(input.ready)
        input.display(tab.key, version: beforeScroll)
        XCTAssertFalse(input.ready)
        input.display(tab.key, version: afterScroll)
        XCTAssertTrue(input.ready)
    }

    func testOnlyFramesRequestedAfterLastOperationEnableInput() {
        let first = page()
        var input = BrowserPageInput()
        input.show(first)
        XCTAssertFalse(input.ready)
        let initial = input.version
        input.display(first.key, version: initial)
        XCTAssertTrue(input.ready)
        input.invalidateFrame()
        let afterScroll = input.version
        input.display(first.key, version: initial)
        XCTAssertFalse(input.ready)
        input.invalidateFrame()
        input.display(first.key, version: afterScroll)
        XCTAssertFalse(input.ready)
        let latest = input.version
        input.display(page(revision: 2).key, version: latest)
        XCTAssertFalse(input.ready)
        input.display(first.key, version: latest)
        XCTAssertTrue(input.ready)
        input.show(page(loading: true))
        input.display(first.key, version: latest)
        XCTAssertFalse(input.ready)
    }

    func testReconnectConsumesOnlyUnsentLinks() throws {
        let url = try XCTUnwrap(WebAddress.parse("https://example.test/"))
        var link = BrowserOpenLink(url, on: nil)
        XCTAssertTrue(link.take(on: page()))
        XCTAssertFalse(link.take(on: page()))
        for detail in ["浏览器连接失败", "context deadline exceeded", "context canceled"] {
            var unsent = BrowserOpenLink(url, on: page())
            XCTAssertTrue(unsent.take(on: page()))
            unsent.failed(detail)
            XCTAssertTrue(unsent.take(on: page()))
            unsent.failed(detail)
            XCTAssertFalse(unsent.take(on: page()))
        }
        for detail in ["浏览器操作结果未知，请先核对当前页面，避免重复提交", "浏览器响应无效",
                       "HTTP 502: 浏览器连接失败", "浏览器操作过于频繁"] {
            var sent = BrowserOpenLink(url, on: nil)
            XCTAssertTrue(sent.take(on: nil))
            sent.failed(detail)
            XCTAssertFalse(sent.take(on: nil))
            XCTAssertEqual(sent.url, url)
        }
        for changed: BrowserTab? in [page(revision: 2), page("other"), nil] {
            var targeted = BrowserOpenLink(url, on: page())
            XCTAssertFalse(targeted.take(on: changed))
            XCTAssertFalse(targeted.take(on: page()))
        }
    }

    private func page(_ id: String = "page", revision: UInt64 = 1, loading: Bool = false,
                      active: Bool = true, automated: Bool = false, paused: Bool = false) -> BrowserTab {
        BrowserTab(id: id, url: "https://example.test", title: "", revision: revision, loading: loading,
                   canGoBack: false, canGoForward: false, active: active, automated: automated,
                   paused: paused, pinned: false, error: nil)
    }

    func testRecentAddressesAreBoundedAndExcludeAgent() {
        var history = BrowserHistory()
        func note(_ url: String, title: String = "", automated: Bool = false) {
            history.note(BrowserTab(id: "page", url: url, title: title, revision: 1, loading: false,
                                    canGoBack: false, canGoForward: false, active: true, automated: automated,
                                    paused: false, pinned: false, error: nil))
        }
        for i in 1...301 { note("https://site.test/\(i)") }
        XCTAssertEqual(history.visits.count, 300)
        let url = "https://www.example.org"
        note(url)
        note(url, title: "页面")
        note("https://site.test/example")
        note("https://agent.test", automated: true)
        XCTAssertEqual(history.visits.count, 300)
        XCTAssertEqual(history.visits.filter { $0.url == url }.count, 1)
        XCTAssertEqual(history.suggestions("example", current: "").first?.title, "页面")
        XCTAssertEqual(history.suggestions("", current: url).count, 8)
        XCTAssertFalse(history.suggestions("", current: url).contains { $0.url == url })
        XCTAssertTrue(history.suggestions("agent", current: "").isEmpty)
        history.forget(url)
        XCTAssertFalse(history.visits.contains { $0.url == url })
    }

    func testInputUsesPageSizeAndOmitsUnrelatedKeys() throws {
        let size = CGSize(width: 800, height: 400)
        let point = CGPoint(x: 200, y: 300)
        XCTAssertNil(BrowserInput.gesture(from: CGPoint(x: 801, y: 100), in: size, revision: 7))
        XCTAssertNil(BrowserInput.gesture(from: point, in: .zero, revision: 7))
        let scroll = try XCTUnwrap(BrowserInput.gesture(from: point, to: CGPoint(x: 600, y: 200), in: size, revision: 7))
        XCTAssertEqual(scroll.revision, 7)
        XCTAssertEqual(scroll.x, 0.25)
        XCTAssertEqual(scroll.y, 0.75)
        XCTAssertEqual(scroll.dx, -0.5)
        XCTAssertEqual(scroll.dy, 0.25)
        let text = try JSONEncoder().encode(BrowserInput(kind: "type", revision: 7, text: "中文"))
        let typed = try XCTUnwrap(JSONSerialization.jsonObject(with: text) as? [String: Any])
        XCTAssertEqual(typed["revision"] as? Int, 7)
        XCTAssertEqual(typed["text"] as? String, "中文")
        XCTAssertEqual(Set(typed.keys), ["kind", "revision", "text"])
        let key = try JSONEncoder().encode(BrowserInput(kind: "key", revision: .max, key: "Enter"))
        XCTAssertTrue(String(decoding: key, as: UTF8.self).contains(#""revision":18446744073709551615"#))
        let click = try JSONEncoder().encode(BrowserInput.gesture(from: .zero, in: size, revision: 7))
        let keys = try XCTUnwrap(JSONSerialization.jsonObject(with: click) as? [String: Any])
        XCTAssertEqual(Set(keys.keys), ["kind", "x", "y", "revision"])
    }

    func testOnlyWebAddressesAndSandboxedMarkup() {
        for invalid in ["", "file:///tmp/a", "javascript:alert(1)", "gcode://connect", "https://u:p@example.test",
                        "http://", "http://example.test:0", "https://example.test:65536"] {
            XCTAssertNil(WebAddress.parse(invalid))
        }
        XCTAssertEqual(WebAddress.parse("localhost:8080", complete: true)?.absoluteString, "http://localhost:8080")
        XCTAssertNotNil(WebAddress.parse("http://example.test/a?q=1"))
        let html = WebAddress.preview(#""></iframe><script>alert(1)</script>&quot;"#)
        XCTAssertFalse(html.contains("<script>"))
        XCTAssertTrue(html.contains("iframe sandbox srcdoc="))
        XCTAssertTrue(html.contains("default-src 'none'"))
        XCTAssertTrue(html.contains("&amp;quot;"))
    }
}
