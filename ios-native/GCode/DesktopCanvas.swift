import SwiftUI
import Hostkit

struct DesktopCanvas: UIViewRepresentable {
    let image: UIImage
    let pad: HostkitScreenPad
    let mode: ScreenScaleMode
    let pointer: Bool
    let reset: Int
    let padHeight: CGFloat
    let flush: () -> Void

    func makeUIView(context: Context) -> Stage { Stage(pad: pad) }

    func updateUIView(_ view: Stage, context: Context) {
        view.flush = flush
        view.picture.image = image
        view.mode = mode
        view.pointer = pointer
        view.reset = reset
        view.padHeight = padHeight
        view.setNeedsLayout()
    }

    static func dismantleUIView(_ view: Stage, coordinator: Void) {
        view.cancel()
        view.flush = nil
    }

    final class Stage: UIView {
        let pad: HostkitScreenPad
        let picture = UIImageView()
        var flush: (() -> Void)?
        var mode = ScreenScaleMode.fit
        var pointer = true
        var reset = 0
        var padHeight: CGFloat = 0
        private let viewport = UIView()
        private var layoutKey: Layout?
        private let cursor = UIView()
        private let dot = UIView()
        private let mark = UIView()
        private var contacts = Set<UITouch>()

        private struct Layout: Equatable {
            let room: CGSize
            let base: CGSize
            let pointer: Bool
            let reset: Int
        }

        init(pad: HostkitScreenPad) {
            self.pad = pad
            super.init(frame: .zero)
            clipsToBounds = true
            isMultipleTouchEnabled = true
            viewport.clipsToBounds = true
            viewport.isUserInteractionEnabled = false
            addSubview(viewport)
            viewport.addSubview(picture)
            for ring in [cursor, mark] {
                ring.isUserInteractionEnabled = false
                ring.layer.borderColor = UIColor.white.cgColor
                ring.layer.borderWidth = 2
                ring.layer.shadowColor = UIColor.black.cgColor
                ring.layer.shadowRadius = 1
                ring.layer.shadowOpacity = 1
                ring.layer.shadowOffset = .zero
                ring.isHidden = true
                viewport.addSubview(ring)
            }
            dot.frame = CGRect(x: 0, y: 0, width: 5, height: 5)
            dot.backgroundColor = .white
            dot.layer.cornerRadius = 2.5
            dot.layer.borderWidth = 1
            cursor.addSubview(dot)
        }

        required init?(coder: NSCoder) { nil }

        override func layoutSubviews() {
            super.layoutSubviews()
            guard let size = picture.image?.size, size.height > 0, !bounds.isEmpty else { return }
            let scale = window?.screen.scale ?? 1
            let pixels = CGSize(width: size.width / scale, height: size.height / scale)
            let room = CGSize(width: bounds.width, height: max(1, bounds.height - padHeight))
            let base = mode.contentSize(aspect: size.width / size.height, in: room, displaySize: pixels)
            let key = Layout(room: room, base: base, pointer: pointer, reset: reset)
            guard key != layoutKey else { return }
            layoutKey = key
            cancel()
            viewport.frame = CGRect(origin: .zero, size: room)
            pad.layout(room.width, h: room.height, baseW: base.width, baseH: base.height, pointer: pointer, reset: reset)
            redraw()
        }

        private func redraw() {
            picture.frame = CGRect(x: pad.left, y: pad.top, width: pad.width, height: pad.height)
            cursor.isHidden = !pointer && !pad.dragging
            let radius: CGFloat = pad.dragging ? 14 : 9
            cursor.bounds.size = CGSize(width: 2 * radius, height: 2 * radius)
            cursor.layer.cornerRadius = radius
            cursor.center = CGPoint(x: pad.cursorX, y: pad.cursorY)
            dot.center = CGPoint(x: radius, y: radius)
            if !pad.tap.isEmpty {
                let r: CGFloat = pad.tap == "right" ? 22 : 15
                mark.bounds.size = CGSize(width: 2 * r, height: 2 * r)
                mark.center = cursor.center
                mark.layer.cornerRadius = r
                mark.isHidden = false
                NSObject.cancelPreviousPerformRequests(withTarget: self, selector: #selector(clearMark), object: nil)
                perform(#selector(clearMark), with: nil, afterDelay: 0.32)
            }
        }

        @objc private func clearMark() { mark.isHidden = true }

        func cancel() {
            contacts.removeAll()
            pad.touch(-1, x: 0, y: 0, span: 0, ms: 0)
            clearMark()
            flush?()
        }

        private func update(_ event: UIEvent?) {
            let points = contacts.map { $0.location(in: self) }
            let a = points.first ?? .zero, b = points.last ?? a
            let time = Int64((event?.timestamp ?? ProcessInfo.processInfo.systemUptime) * 1000)
            pad.touch(points.count, x: (a.x + b.x) / 2, y: (a.y + b.y) / 2,
                      span: hypot(a.x - b.x, a.y - b.y), ms: time)
            redraw()
            flush?()
        }

        override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
            contacts.formUnion(touches)
            update(event)
        }

        override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent?) {
            update(event)
        }

        override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) {
            contacts.subtract(touches)
            update(event)
        }

        override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent?) {
            cancel()
            redraw()
        }
    }
}
