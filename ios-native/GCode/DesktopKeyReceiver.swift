import SwiftUI
import UIKit

// Keep the system's marked range for multistage keyboards. The desktop owns
// the visible caret, selection and all committed text.
struct DesktopKeyReceiver: UIViewRepresentable {
    let send: (String, String) -> Void

    func makeUIView(context: Context) -> Receiver {
        let receiver = Receiver()
        receiver.backgroundColor = .clear
        receiver.tintColor = .clear
        receiver.textColor = .clear
        receiver.isScrollEnabled = false
        receiver.autocorrectionType = .no
        receiver.autocapitalizationType = .none
        receiver.smartQuotesType = .no
        receiver.smartDashesType = .no
        receiver.smartInsertDeleteType = .no
        receiver.spellCheckingType = .no
        receiver.delegate = receiver
        receiver.send = send
        return receiver
    }

    func updateUIView(_ view: Receiver, context: Context) { view.send = send }

    static func dismantleUIView(_ view: Receiver, coordinator: Void) {
        view.send = nil
        view.delegate = nil
        view.resignFirstResponder()
    }

    final class Receiver: UITextView, UITextViewDelegate {
        var send: ((String, String) -> Void)?

        override func didMoveToWindow() {
            super.didMoveToWindow()
            if window != nil { becomeFirstResponder() }
        }

        override func deleteBackward() {
            if markedTextRange != nil || hasText { super.deleteBackward() }
            else { send?("backspace", "") }
        }

        override func unmarkText() {
            super.unmarkText()
            commit()
        }

        func textViewDidChange(_ textView: UITextView) { commit() }

        private func commit() {
            guard markedTextRange == nil, let value = text, !value.isEmpty else { return }
            text = ""
            send?("text", value)
        }
    }
}
