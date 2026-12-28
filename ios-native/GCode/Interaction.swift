import SwiftUI

private struct DeleteConfirmation: View {
    let title: String
    let message: String
    let confirm: () -> Void
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scene
    @Environment(\.accessibilityReduceMotion) private var reduced
    @State private var progress: CGFloat = 0
    @State private var cancelled = false
    @State private var submitted = false

    var body: some View {
        VStack(spacing: 18) {
            ScrollView {
                VStack(spacing: 12) {
                    Image(systemName: "trash").font(.title).foregroundStyle(Theme.Text.destructive)
                    Text(verbatim: title).font(.headline)
                    if !message.isEmpty {
                        Text(verbatim: message).foregroundStyle(Theme.Text.secondary)
                    }
                }
                .multilineTextAlignment(.center)
                .frame(maxWidth: .infinity)
            }
            Text("按住 2 秒删除")
                .font(.headline)
                .foregroundStyle(Theme.Text.destructive)
                .padding(.horizontal)
                .frame(maxWidth: .infinity, minHeight: 52)
                .background {
                    GeometryReader { proxy in
                        Theme.Text.destructive.opacity(0.22)
                            .frame(width: proxy.size.width * progress)
                    }
                }
                .background(Theme.Text.destructive.opacity(0.09), in: Capsule())
                .clipShape(Capsule())
                .contentShape(Capsule())
                .accessibilityAddTraits(.isButton)
                .accessibilityHint("双击并按住两秒，提前松开可取消")
                .onLongPressGesture(minimumDuration: 2, maximumDistance: 22, perform: {
                    guard !submitted, !cancelled, scene == .active else { return }
                    submitted = true
                    confirm()
                    dismiss()
                }, onPressingChanged: { down in
                    if down {
                        cancelled = scene != .active
                        progress = 0
                    }
                    withAnimation(down ? .linear(duration: 2) : (reduced ? nil : .easeOut(duration: 0.2))) {
                        progress = down ? 1 : 0
                    }
                })
            Button("取消", role: .cancel) { dismiss() }.frame(minHeight: 44)
        }
        .padding(24)
        .presentationDetents([.medium, .large])
        .onChange(of: scene) { _, phase in
            if phase != .active { cancelled = true; progress = 0 }
        }
        .onDisappear { cancelled = true }
    }
}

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
        sheet(isPresented: isPresented) {
            DeleteConfirmation(title: title, message: message, confirm: perform)
        }
    }
}
