import SwiftUI
import UIKit

/// A status dot that breathes on the render server. A SwiftUI
/// `repeatForever` animation re-renders the view 60–120 times a second for
/// as long as it is on screen; a row of "running" dots that stay up for
/// hours kept the phone busy (and warm) doing nothing. Core Animation runs
/// this one without waking the app.
struct BreathingDot: UIViewRepresentable {
    var color: Color
    var size: CGFloat
    var breathing: Bool
    /// Opacity at the bottom of a breath.
    var low: Float = 0.35
    /// Opacity at the top of a breath.
    var high: Float = 1
    /// Seconds from top to bottom; a breath is twice this.
    var period: Double = 0.9
    /// Seconds into a breath at the start: 0 is the top, `period` the bottom.
    var phase: Double = 0

    func makeUIView(context: Context) -> DotView { DotView() }

    func updateUIView(_ view: DotView, context: Context) {
        view.backgroundColor = UIColor(Color(color.resolve(in: context.environment)))
        view.layer.cornerRadius = size / 2
        let active = context.environment.scenePhase == .active && !context.environment.accessibilityReduceMotion
        view.set(breathing: breathing && active, low: low, high: high, period: period, phase: phase)
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView: DotView, context: Context) -> CGSize? {
        CGSize(width: size, height: size)
    }

    final class DotView: UIView {
        private var breathing = false
        private var low: Float = 0.35
        private var high: Float = 1
        private var period: Double = 0.9
        private var phase: Double = 0
        static let key = "breathe"

        func set(breathing: Bool, low: Float, high: Float = 1, period: Double = 0.9, phase: Double = 0) {
            guard breathing != self.breathing || low != self.low || high != self.high || period != self.period || phase != self.phase else { return }
            self.breathing = breathing
            self.low = low
            self.high = high
            self.period = period
            self.phase = phase
            sync()
        }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            sync()
        }

        private func sync() {
            layer.removeAnimation(forKey: Self.key)
            guard breathing, window != nil else { return }
            let a = CABasicAnimation(keyPath: "opacity")
            a.fromValue = high
            a.toValue = low
            a.duration = period
            a.autoreverses = true
            a.timeOffset = phase
            a.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
            a.repeatCount = .infinity
            layer.add(a, forKey: Self.key)
        }

        #if DEBUG
        var isBreathing: Bool { layer.animation(forKey: Self.key) != nil }
        #endif
    }
}
