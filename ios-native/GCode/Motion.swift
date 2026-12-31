import SwiftUI

enum Motion {
    static let feedback = Animation.timingCurve(0.16, 1, 0.3, 1, duration: 0.12)
    static let reveal = Animation.timingCurve(0.16, 1, 0.3, 1, duration: 0.18)
    static let release = Animation.spring(response: 0.3, dampingFraction: 0.86)
}

struct ComposerSurface: ViewModifier {
    let focused: Bool
    @Environment(\.accessibilityReduceMotion) private var reduced
    @Environment(\.colorScheme) private var scheme

    func body(content: Content) -> some View {
        let shape = RoundedRectangle(cornerRadius: Theme.Radius.composer, style: .continuous)
        content
            .padding(6)
            .background(Theme.Surface.composer, in: shape)
            .overlay { shape.strokeBorder(focused ? Theme.accent : Theme.Palette.border, lineWidth: 1).allowsHitTesting(false) }
            .shadow(color: .black.opacity(scheme == .dark ? 0.16 : 0.065), radius: 10, y: 3)
            .animation(reduced ? nil : Motion.feedback, value: focused)
    }
}

struct ComposerPressStyle: ButtonStyle {
    @Environment(\.accessibilityReduceMotion) private var reduced
    @Environment(\.isEnabled) private var enabled

    func makeBody(configuration: Configuration) -> some View {
        let down = configuration.isPressed && enabled
        let compress = down && !reduced
        configuration.label
            .foregroundStyle(.tint)
            .scaleEffect(compress ? 0.94 : 1)
            .offset(y: compress ? 1 : 0)
            .opacity(enabled ? (down ? 0.78 : 1) : 0.4)
            .animation(reduced ? nil : (down ? Motion.feedback : Motion.release), value: down)
            .frame(minWidth: 44, minHeight: 44)
            .contentShape(Rectangle())
    }
}

struct ScrollToLatestButton: View {
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: "arrow.down").font(.title3.weight(.semibold))
        }
        .buttonStyle(ComposerPressStyle())
        .background(.regularMaterial, in: Circle())
        .accessibilityLabel("回到最新消息")
    }
}

struct ComposerButton: View {
    let title: String
    let symbol: String
    let action: () -> Void
    @Environment(\.accessibilityReduceMotion) private var reduced

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: 30, weight: .medium))
                .id(symbol).transition(.opacity)
                .animation(reduced ? nil : Motion.feedback, value: symbol)
        }
        .buttonStyle(ComposerPressStyle())
        .accessibilityLabel(title)
        .help(title)
    }
}

struct ActivityDisclosure<Content: View, Label: View>: View {
    let automaticallyExpanded: Bool
    @ViewBuilder let content: () -> Content
    @ViewBuilder let label: () -> Label
    @State private var manual: Bool?
    @Environment(\.accessibilityReduceMotion) private var reduced

    var body: some View {
        let expanded = manual ?? automaticallyExpanded
        DisclosureGroup(isExpanded: Binding(get: { manual ?? automaticallyExpanded },
                                             set: { manual = $0 })) {
            content()
        } label: {
            label()
        }
        .transaction { transaction in
            if reduced {
                transaction.disablesAnimations = true
                transaction.animation = nil
            }
        }
        .animation(reduced ? nil : (expanded ? Motion.reveal : Motion.feedback), value: expanded)
    }
}
