import SwiftUI
import WebKit
import Hostkit

struct PhoneBrowser: View {
    let url: URL
    let client: HostkitClient
    let session: String
    let choices: [Entry]
    @Environment(\.dismiss) private var dismiss
    @StateObject private var page = PhonePage()
    @State private var destination: BrowserStart?
    @State private var target = ""
    @Binding var recent: BrowserHistory
    @State private var choiceHistory = BrowserHistory()
    @State private var choosing: URL?

    var body: some View {
        let current = page.web.url.flatMap { WebAddress.parse($0.absoluteString) } ?? url
        VStack(spacing: 0) {
            if let failure = page.failure {
                ContentUnavailableView {
                    Label("网页加载失败", systemImage: "wifi.exclamationmark")
                } description: { Text(failure) } actions: {
                    Button("重新加载") { page.load(page.retry ?? current) }
                }
            } else {
                WebSurface(web: page.web)
            }
            ProgressView(value: page.web.estimatedProgress).opacity(page.web.isLoading ? 1 : 0)
            HStack {
                Button("完成") { dismiss() }
                Button("后退", systemImage: "chevron.left") { page.web.goBack() }
                    .labelStyle(.iconOnly).disabled(!page.web.canGoBack)
                Button("前进", systemImage: "chevron.right") { page.web.goForward() }
                    .labelStyle(.iconOnly).disabled(!page.web.canGoForward)
                Menu {
                    Text(current.absoluteString)
                    Button("复制链接", systemImage: "doc.on.doc") { UIPasteboard.general.url = current }
                    Button("在外部浏览器打开", systemImage: "safari") { UIApplication.shared.open(current) }
                    if canSend {
                        Button("在电脑打开", systemImage: "desktopcomputer") { send(current) }
                    }
                } label: {
                    Text(current.host ?? current.absoluteString).lineLimit(1).frame(maxWidth: .infinity)
                }
                Button(page.web.isLoading ? "停止" : "刷新", systemImage: page.web.isLoading ? "xmark" : "arrow.clockwise") {
                    if page.web.isLoading { page.web.stopLoading() }
                    else if page.failure != nil { page.load(page.retry ?? current) }
                    else { page.web.reload() }
                }.labelStyle(.iconOnly)
            }.padding(.horizontal).frame(minHeight: 48)
        }
        .onAppear {
            page.send = canSend ? send : nil
            if page.web.url == nil && !page.web.isLoading { page.load(url) }
        }
        .onChange(of: canSend ? session : nil) { page.send = canSend ? send : nil }
        .onDisappear { page.send = nil }
        .confirmationDialog("选择电脑上的对话", isPresented: Binding(get: { choosing != nil }, set: {
            if !$0 { choosing = nil }
        }), presenting: choosing) { link in
            ForEach(choices) { row in
                Button(row.Title.isEmpty ? row.id : row.Title) {
                    if target != row.id { choiceHistory = BrowserHistory() }
                    target = row.id
                    destination = .open(link)
                }
            }
        }
        .fullScreenCover(item: $destination) { start in
            ComputerBrowser(client: client, session: target, start: start, recent: session.isEmpty ? $choiceHistory : $recent)
        }
    }

    private var canSend: Bool { !session.isEmpty || !choices.isEmpty }

    private func send(_ link: URL) {
        if session.isEmpty { choosing = link }
        else { target = session; destination = .open(link) }
    }
}

private struct WebSurface: UIViewRepresentable {
    let web: WKWebView
    func makeUIView(context: Context) -> WKWebView { web }
    func updateUIView(_ view: WKWebView, context: Context) {}
}

@MainActor
private final class PhonePage: NSObject, ObservableObject, WKNavigationDelegate, WKUIDelegate {
    let web: WKWebView
    @Published var failure: String?
    var retry: URL?
    var send: ((URL) -> Void)?
    private var observations = [NSKeyValueObservation]()

    override init() {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.allowsInlineMediaPlayback = true
        web = WKWebView(frame: .zero, configuration: config)
        super.init()
        web.navigationDelegate = self
        web.uiDelegate = self
        web.allowsBackForwardNavigationGestures = true
        let changed: (WKWebView) -> Void = { [weak self] _ in
            Task { @MainActor in self?.objectWillChange.send() }
        }
        observations = [
            web.observe(\.url) { w, _ in changed(w) },
            web.observe(\.canGoBack) { w, _ in changed(w) },
            web.observe(\.canGoForward) { w, _ in changed(w) },
            web.observe(\.estimatedProgress) { w, _ in changed(w) },
            web.observe(\.isLoading) { w, _ in changed(w) }
        ]
    }

    func load(_ url: URL) {
        failure = nil
        retry = url
        web.load(URLRequest(url: url))
    }

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping @MainActor (WKNavigationActionPolicy) -> Void) {
        guard let url = action.request.url, WebAddress.parse(url.absoluteString) != nil else {
            decisionHandler(.cancel)
            return
        }
        if action.targetFrame == nil {
            decisionHandler(.cancel)
            if action.navigationType == .linkActivated { webView.load(action.request) }
            return
        }
        if action.targetFrame?.isMainFrame == true { failure = nil; retry = url }
        decisionHandler(.allow)
    }

    func webView(_ webView: WKWebView, contextMenuConfigurationForElement elementInfo: WKContextMenuElementInfo,
                 completionHandler: @escaping @MainActor @Sendable (UIContextMenuConfiguration?) -> Void) {
        guard let raw = elementInfo.linkURL, let url = WebAddress.parse(raw.absoluteString) else {
            completionHandler(nil)
            return
        }
        completionHandler(UIContextMenuConfiguration(identifier: nil, previewProvider: nil) { [weak self] _ in
            var items = [UIAction(title: "在手机打开") { [weak self] _ in self?.load(url) }]
            if self?.send != nil {
                items.append(UIAction(title: "在电脑打开") { [weak self] _ in self?.send?(url) })
            }
            items.append(UIAction(title: "在外部浏览器打开") { _ in UIApplication.shared.open(url) })
            items.append(UIAction(title: "复制链接") { _ in UIPasteboard.general.url = url })
            return UIMenu(title: url.absoluteString, children: items)
        })
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
        if (error as NSError).code != NSURLErrorCancelled { failure = "请检查网址和网络连接后重试" }
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        self.webView(webView, didFail: navigation, withError: error)
    }

    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) { failure = "网页进程已退出" }
}

struct HTMLPreview: UIViewRepresentable {
    let html: String
    func makeCoordinator() -> Policy { Policy() }
    func makeUIView(context: Context) -> WKWebView {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.defaultWebpagePreferences.allowsContentJavaScript = false
        let web = WKWebView(frame: .zero, configuration: config)
        web.navigationDelegate = context.coordinator
        web.allowsLinkPreview = false
        return web
    }
    func updateUIView(_ web: WKWebView, context: Context) {
        guard context.coordinator.source != html else { return }
        context.coordinator.source = html
        web.loadHTMLString(WebAddress.preview(html), baseURL: nil)
    }

    final class Policy: NSObject, WKNavigationDelegate {
        var source: String?
        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                     decisionHandler: @escaping @MainActor (WKNavigationActionPolicy) -> Void) {
            let url = action.request.url?.absoluteString ?? ""
            decisionHandler(["about:blank", "about:srcdoc"].contains(url) ? .allow : .cancel)
        }
    }
}
