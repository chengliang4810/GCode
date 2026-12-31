import Foundation
import XCTest

final class AlertTests: XCTestCase {
    func testFullAndLightweightSnapshotsShareEvents() throws {
        let alert = #"{"ID":"q","Kind":"question","Title":"回答","SessionID":"s","BoardID":"","CardID":"","OperationID":"","At":17,"Pending":true}"#
        let lightweight = "{\"Alerts\":[\(alert)],\"Offline\":false,\"Error\":\"\"}"
        let full = "{\"SessionID\":\"s\"," + lightweight.dropFirst()
        let a = try AlertSnapshot.decode(Data(lightweight.utf8), lightweight: true)
        let b = try AlertSnapshot.decode(Data(full.utf8), lightweight: false)
        XCTAssertNil(a.frame)
        XCTAssertEqual(b.frame?.SessionID, "s")
        XCTAssertEqual(a.Alerts, b.Alerts)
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
