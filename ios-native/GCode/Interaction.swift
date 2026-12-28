import SwiftUI

struct PairingShake: GeometryEffect {
    var animatableData: CGFloat

    func effectValue(size: CGSize) -> ProjectionTransform {
        let dx = 5 * sin(animatableData * .pi * 4)
        return ProjectionTransform(CGAffineTransform(translationX: dx, y: 0))
    }
}

private struct NumberMotion: ViewModifier {
    let value: Int
    @Environment(\.accessibilityReduceMotion) private var reduced

    func body(content: Content) -> some View {
        content.monospacedDigit()
            .contentTransition(reduced ? .identity : .numericText(value: Double(value)))
            .animation(reduced ? nil : Motion.reveal, value: value)
    }
}

extension View {
    func numberMotion(_ value: Int) -> some View { modifier(NumberMotion(value: value)) }

    func confirmDeletion(_ title: String, isPresented: Binding<Bool>, message: String = "",
                         perform: @escaping () -> Void) -> some View {
        alert(title, isPresented: isPresented) {
            Button("删除", role: .destructive, action: perform)
            Button("取消", role: .cancel) {}
        } message: {
            if !message.isEmpty { Text(verbatim: message) }
        }
    }
}
