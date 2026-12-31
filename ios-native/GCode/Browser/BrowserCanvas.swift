import SwiftUI

struct BrowserCanvas: UIViewRepresentable {
    let image: UIImage
    let revision: UInt64
    let canInteract: Bool
    let input: (BrowserInput) -> Void

    func makeUIView(context: Context) -> Canvas { Canvas(revision: revision) }

    static func dismantleUIView(_ view: Canvas, coordinator: Void) { view.input = nil }

    func updateUIView(_ view: Canvas, context: Context) {
        view.input = input
        view.picture.image = image
        view.tap.isEnabled = canInteract
        view.setNeedsLayout()
    }

    final class Canvas: ZoomableImageView {
        lazy var tap = UITapGestureRecognizer(target: self, action: #selector(click))
        var input: ((BrowserInput) -> Void)?
        private let revision: UInt64
        private var origin = CGPoint.zero
        private var previous = CGPoint.zero
        private var scrollingPage = false

        init(revision: UInt64) {
            self.revision = revision
            super.init(frame: .zero)
            panGestureRecognizer.minimumNumberOfTouches = 2
            let drag = UIPanGestureRecognizer(target: self, action: #selector(scrollPage))
            drag.maximumNumberOfTouches = 1
            addGestureRecognizer(drag)
            tap.require(toFail: doubleTap)
            addGestureRecognizer(tap)
        }

        required init?(coder: NSCoder) { return nil }

        @objc private func click(_ gesture: UITapGestureRecognizer) {
            if let event = BrowserInput.gesture(from: gesture.location(in: picture), in: picture.bounds.size, revision: revision) {
                input?(event)
            }
        }

        @objc private func scrollPage(_ gesture: UIPanGestureRecognizer) {
            if gesture.state == .began { scrollingPage = tap.isEnabled && !isZooming }
            guard scrollingPage, !isZooming,
                  gesture.state == .began || gesture.state == .changed || gesture.state == .ended else { return }
            let delta = gesture.translation(in: picture)
            if gesture.state == .began {
                let point = gesture.location(in: picture)
                origin = CGPoint(x: point.x - delta.x, y: point.y - delta.y)
                previous = .zero
            }
            let end = CGPoint(x: origin.x + delta.x - previous.x, y: origin.y + delta.y - previous.y)
            previous = delta
            if let event = BrowserInput.gesture(from: origin, to: end, in: picture.bounds.size, revision: revision) {
                input?(event)
            }
        }
    }
}
