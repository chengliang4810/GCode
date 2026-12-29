import SwiftUI
import WebKit
import Hostkit

struct ConversationVisual: View {
    let client: HostkitClient
    let ref: String
    let title: String
    let initialHeight: Int
    @Environment(\.colorScheme) private var scheme
    @State private var revision = 0
    @State private var page: String?
    @State private var failed = false
    @State private var measured: CGFloat?

    private struct Request: Hashable {
        let client: ObjectIdentifier
        let ref: String
        let dark: Bool
        let revision: Int
    }

    var body: some View {
        let request = Request(client: ObjectIdentifier(client), ref: ref, dark: scheme == .dark, revision: revision)
        VStack(spacing: 0) {
            HStack {
                Text(verbatim: title).font(.subheadline.weight(.semibold)).lineLimit(1)
                Spacer()
                Button { revision += 1 } label: {
                    Image(systemName: "arrow.clockwise").frame(width: 44, height: 44)
                }.buttonStyle(.borderless).accessibilityLabel("重新加载页面")
            }
            Group {
                if failed {
                    Text("页面无法加载").foregroundStyle(.secondary)
                } else if let page {
                    VisualDocument(page: page, height: $measured, failed: $failed)
                        .accessibilityLabel(title)
                } else {
                    ProgressView()
                }
            }
            .frame(maxWidth: .infinity)
            .frame(height: measured ?? CGFloat(min(4096, max(80, initialHeight))))
        }
        .task(id: request) {
            page = nil
            measured = nil
            failed = false
            let connection = client
            do {
                let document = try await Task.detached {
                    String(decoding: try connection.visualPage(request.ref, dark: request.dark), as: UTF8.self)
                }.value
                if !Task.isCancelled { page = document }
            } catch {
                if !Task.isCancelled { failed = true }
            }
        }
    }
}

private struct VisualDocument: UIViewRepresentable {
    let page: String
    @Binding var height: CGFloat?
    @Binding var failed: Bool

    func makeCoordinator() -> Policy { Policy() }

    func makeUIView(context: Context) -> WKWebView {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.preferences.javaScriptCanOpenWindowsAutomatically = false
        let web = WKWebView(frame: .zero, configuration: config)
        let policy = context.coordinator
        web.navigationDelegate = policy
        web.allowsLinkPreview = false
        policy.onFailure = { failed = true }
        policy.observation = web.observe(\.title, options: [.new]) { [weak web] _, _ in
            Task { @MainActor in
                guard let title = web?.title else { return }
                let points = HostkitVisualHeight(title)
                if points > 0 { height = CGFloat(points) }
            }
        }
        return web
    }

    func updateUIView(_ web: WKWebView, context: Context) {
        guard context.coordinator.page != page else { return }
        context.coordinator.page = page
        web.loadHTMLString(page, baseURL: nil)
    }

    static func dismantleUIView(_ web: WKWebView, coordinator: Policy) {
        coordinator.observation?.invalidate()
        web.navigationDelegate = nil
        web.stopLoading()
    }

    final class Policy: NSObject, WKNavigationDelegate {
        var page: String?
        var observation: NSKeyValueObservation?
        var onFailure: (() -> Void)?

        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                     decisionHandler: @escaping @MainActor (WKNavigationActionPolicy) -> Void) {
            let url = action.request.url?.absoluteString ?? ""
            decisionHandler(["about:blank", "about:srcdoc"].contains(url) ? .allow : .cancel)
        }

        func webViewWebContentProcessDidTerminate(_ webView: WKWebView) { onFailure?() }
    }
}
