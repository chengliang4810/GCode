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

    final class Canvas: UIScrollView, UIScrollViewDelegate {
        let picture = UIImageView()
        lazy var tap = UITapGestureRecognizer(target: self, action: #selector(click))
        var input: ((BrowserInput) -> Void)?
        private var fitted = CGSize.zero
        private let revision: UInt64
        private var origin = CGPoint.zero
        private var previous = CGPoint.zero
        private var scrollingPage = false

        init(revision: UInt64) {
            self.revision = revision
            super.init(frame: .zero)
            addSubview(picture)
            delegate = self
            contentInsetAdjustmentBehavior = .never
            maximumZoomScale = 6
            panGestureRecognizer.minimumNumberOfTouches = 2
            let drag = UIPanGestureRecognizer(target: self, action: #selector(scrollPage))
            drag.maximumNumberOfTouches = 1
            addGestureRecognizer(drag)
            let twice = UITapGestureRecognizer(target: self, action: #selector(zoomAtTap))
            twice.numberOfTapsRequired = 2
            tap.require(toFail: twice)
            addGestureRecognizer(tap)
            addGestureRecognizer(twice)
        }

        required init?(coder: NSCoder) { return nil }

        override func layoutSubviews() {
            super.layoutSubviews()
            guard let size = picture.image?.size, size.height > 0 else { return }
            let fit = ScreenScaleMode.fit.contentSize(aspect: size.width / size.height, in: bounds.size, displaySize: size)
            guard fitted != fit else { centerPage(); return }
            fitted = fit
            zoomScale = 1
            picture.frame = CGRect(origin: .zero, size: fit)
            contentSize = fit
            centerPage()
        }

        func viewForZooming(in scrollView: UIScrollView) -> UIView? { picture }
        func scrollViewDidZoom(_ scrollView: UIScrollView) { centerPage() }

        private func centerPage() {
            let center = CGPoint(x: max(bounds.width, picture.frame.width) / 2,
                                 y: max(bounds.height, picture.frame.height) / 2)
            if picture.center != center { picture.center = center }
        }

        @objc private func click(_ gesture: UITapGestureRecognizer) {
            if let event = BrowserInput.gesture(from: gesture.location(in: picture), in: picture.bounds.size, revision: revision) {
                input?(event)
            }
        }

        @objc private func zoomAtTap(_ gesture: UITapGestureRecognizer) {
            let point = gesture.location(in: picture)
            guard picture.bounds.contains(point) else { return }
            if zoomScale > 1 {
                setZoomScale(1, animated: true)
            } else {
                let w = bounds.width / 2.5, h = bounds.height / 2.5
                zoom(to: CGRect(x: point.x - w / 2, y: point.y - h / 2, width: w, height: h), animated: true)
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
