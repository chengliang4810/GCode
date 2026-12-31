import XCTest

final class DesktopRotationTests: XCTestCase {
    func testWideDesktopInBothOrientations() {
        let portrait = CGSize(width: 360, height: 800)
        let landscape = CGSize(width: 800, height: 360)
        let display = CGSize(width: 1440, height: 810)
        func size(_ mode: ScreenScaleMode, _ room: CGSize) -> CGSize {
            mode.contentSize(aspect: 16.0 / 9.0, in: room, displaySize: display)
        }
        XCTAssertEqual(size(.fit, portrait), CGSize(width: 360, height: 202.5))
        XCTAssertEqual(size(.fit, landscape), CGSize(width: 640, height: 360))
        XCTAssertEqual(size(.fill, landscape), CGSize(width: 800, height: 450))
        XCTAssertEqual(size(.original, landscape), display)
    }
}
