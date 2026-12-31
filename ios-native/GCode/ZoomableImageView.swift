import SwiftUI

class ZoomableImageView: UIScrollView, UIScrollViewDelegate {
    let picture = UIImageView()
    private(set) lazy var doubleTap = UITapGestureRecognizer(target: self, action: #selector(zoomAtTap))
    private var fitted = CGSize.zero

    override init(frame: CGRect) {
        super.init(frame: frame)
        addSubview(picture)
        delegate = self
        contentInsetAdjustmentBehavior = .never
        maximumZoomScale = 6
        doubleTap.numberOfTapsRequired = 2
        addGestureRecognizer(doubleTap)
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
}
