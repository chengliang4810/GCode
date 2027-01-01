import Foundation
import XCTest

final class AlertTests: XCTestCase {
    func testEventLabelsAndPendingFailuresPrecedeNewerHistory() {
        XCTAssertEqual(HostAlert.kinds.map(HostAlert.label), [
            "任务完成", "执行失败", "执行中断", "等待回答", "待确认计划", "看板待验收", "需要修改", "军团待验收"
        ])
        XCTAssertEqual(HostAlert.label("review"), "看板待验收")
        XCTAssertEqual(HostAlert.label("acceptance"), "军团待验收")
        let failed = HostAlert(ID: "f", Kind: "failed", Title: "", SessionID: "", BoardID: "b", CardID: "c", OperationID: "", At: 1, Pending: true)
        let plan = HostAlert(ID: "p", Kind: "approval", Title: "", SessionID: "", BoardID: "", CardID: "", OperationID: "op", At: 2, Pending: true)
        let result = HostAlert(ID: "s", Kind: "failed", Title: "", SessionID: "chat", BoardID: "", CardID: "", OperationID: "", At: 3, Pending: false)
        var inbox = AlertInbox(receipts: [])
        let fresh = inbox.update([result, failed, plan])
        XCTAssertEqual(inbox.items, [plan, failed, result])
        XCTAssertEqual(fresh.sorted(by: HostAlert.prioritized).first, plan)
        XCTAssertTrue(inbox.update([result, failed]).isEmpty)
        XCTAssertEqual(inbox.items, [failed, result])
        XCTAssertTrue(inbox.update([]).isEmpty)
        XCTAssertEqual(inbox.items, [result])
    }

    func testFullAndLightweightSnapshotsShareEvents() throws {
        let alert = #"{"ID":"q","Kind":"question","Title":"回答","SessionID":"s","BoardID":"","CardID":"","OperationID":"","At":17,"Pending":true}"#
        let lightweight = "{\"Alerts\":[\(alert)],\"Offline\":false,\"Error\":\"\"}"
        let full = "{\"SessionID\":\"s\",\"CanControl\":false," + lightweight.dropFirst()
        let a = try AlertSnapshot.decode(Data(lightweight.utf8), lightweight: true)
        let b = try AlertSnapshot.decode(Data(full.utf8), lightweight: false)
        XCTAssertNil(a.frame)
        XCTAssertEqual(b.frame?.SessionID, "s")
        XCTAssertFalse(b.frame?.canCompose("") ?? true)
        XCTAssertEqual(a.Alerts, b.Alerts)
        XCTAssertEqual(a.Alerts?.first?.id, "q")
        XCTAssertEqual(a.Alerts?.first?.destination, .conversation("s"))
    }

    func testIndependentReceiptsAndResolvedItems() {
        let result = HostAlert(ID: "done", Kind: "completed", Title: "", SessionID: "s", BoardID: "", CardID: "", OperationID: "", At: 10, Pending: false)
        let card = HostAlert(ID: "review", Kind: "review", Title: "", SessionID: "", BoardID: "b", CardID: "c", OperationID: "", At: 11, Pending: true)
        let operation = HostAlert(ID: "accept", Kind: "acceptance", Title: "", SessionID: "", BoardID: "", CardID: "", OperationID: "op", At: 12, Pending: true)
        XCTAssertEqual(card.destination, .card("b", "c"))
        XCTAssertEqual(operation.destination, .operation("op"))
        var first = AlertInbox(), second = AlertInbox()
        XCTAssertEqual(first.update([result, card]), [card])
        XCTAssertTrue(first.update([result, card]).isEmpty)
        XCTAssertEqual(second.update([card]), [card])
        var restored = AlertInbox(receipts: first.seen)
        XCTAssertEqual(restored.update([card, operation]), [operation])
        XCTAssertEqual(restored.items, [operation, card])
        XCTAssertTrue(restored.update([]).isEmpty)
        XCTAssertTrue(restored.items.isEmpty)
        XCTAssertEqual(second.items, [card])
        XCTAssertEqual(second.update([result]), [result])
    }
}
