import SwiftUI
import Hostkit

enum BrowserStart: Identifiable {
    case current, agent(String?), open(URL)
    var id: String {
        switch self {
        case .current: "current"
        case .agent(let tab): "agent:" + (tab ?? "")
        case .open(let url): url.absoluteString
        }
    }
}

private struct ComputerKey: EnvironmentKey {
    static let defaultValue: ((BrowserStart) -> Void)? = nil
}

extension EnvironmentValues {
    var computerBrowser: ((BrowserStart) -> Void)? {
        get { self[ComputerKey.self] }
        set { self[ComputerKey.self] = newValue }
    }
}

private struct BrowserLinks: ViewModifier {
    @Environment(\.canControlComputer) private var canControl
    let client: HostkitClient
    let session: String
    let choices: [Entry]
    @State private var phone: URL?
    @State private var computer: BrowserStart?
    @State private var recent = BrowserHistory()

    func body(content: Content) -> some View {
        content
            .environment(\.openURL, OpenURLAction { url in
                guard let link = WebAddress.parse(url.absoluteString) else { return .discarded }
                phone = link
                return .handled
            })
            .environment(\.computerBrowser, !canControl || session.isEmpty ? nil : { computer = $0 })
            .fullScreenCover(isPresented: Binding(get: { phone != nil }, set: { if !$0 { phone = nil } })) {
                if let phone {
                    PhoneBrowser(url: phone, client: client, session: canControl ? session : "",
                                 choices: canControl ? choices : [], recent: $recent)
                }
            }
            .fullScreenCover(item: $computer) { start in
                ComputerBrowser(client: client, session: session, start: start, recent: $recent)
            }
    }
}

extension View {
    func browserLinks(_ client: HostkitClient, session: String = "", choices: [Entry] = []) -> some View {
        modifier(BrowserLinks(client: client, session: session, choices: choices))
    }

    @ViewBuilder func linkMenu(_ text: String) -> some View {
        let links = WebLinks.detect(text).map(\.url)
        if links.isEmpty { self }
        else { contextMenu { WebLinks(urls: links) } }
    }
}

struct WebLinks: View {
    let urls: [URL]
    @Environment(\.openURL) private var open
    @Environment(\.computerBrowser) private var computer
    private static let detector = try? NSDataDetector(types: NSTextCheckingResult.CheckingType.link.rawValue)

    static func detect(_ text: String) -> [(range: NSRange, url: URL)] {
        guard text.localizedCaseInsensitiveContains("http"), let detector else { return [] }
        return detector.matches(in: text, range: NSRange(text.startIndex..., in: text)).compactMap { match in
            guard let range = Range(match.range, in: text),
                  let url = WebAddress.parse(String(text[range])) else { return nil }
            return (match.range, url)
        }
    }

    var body: some View {
        if urls.count == 1, let url = urls.first {
            actions(url)
        } else {
            ForEach(Array(urls.enumerated()), id: \.offset) { _, url in
                Menu(url.absoluteString) { actions(url) }
            }
        }
    }

    @ViewBuilder private func actions(_ url: URL) -> some View {
        Button("在手机打开", systemImage: "iphone") { open(url) }
        if let computer {
            Button("在电脑打开", systemImage: "desktopcomputer") { computer(.open(url)) }
        }
        Button("在外部浏览器打开", systemImage: "safari") { UIApplication.shared.open(url) }
        Button("复制链接", systemImage: "doc.on.doc") { UIPasteboard.general.url = url }
    }
}

struct LinkedText: View {
    let value: String
    init(_ value: String) { self.value = value }

    var body: some View {
        let links = WebLinks.detect(value)
        if links.isEmpty { Text(verbatim: value) }
        else {
            let text = NSMutableAttributedString(string: value)
            let _ = links.forEach { text.addAttribute(.link, value: $0.url, range: $0.range) }
            Text(AttributedString(text)).contextMenu { WebLinks(urls: links.map(\.url)) }
        }
    }
}
