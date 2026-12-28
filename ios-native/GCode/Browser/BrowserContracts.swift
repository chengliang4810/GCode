import Foundation

let browserPermissionDenied = "此设备未获浏览器访问权限"

func browserMessage(_ detail: String, fallback: String) -> String {
    let messages = [
        "页面已变化，请刷新画面后再操作", "浏览器操作结果未知，请先核对当前页面，避免重复提交",
        "请先取消固定标签页", "此标签页已由用户接管", browserPermissionDenied,
        "宿主没有桌面浏览器", "会话或标签页不存在", "浏览器操作过于频繁"
    ]
    return messages.first { detail.contains($0) } ?? fallback
}

enum WebAddress {
    static func parse(_ raw: String, complete: Bool = false) -> URL? {
        var value = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !value.isEmpty, !value.contains("\\"), !value.contains(where: \.isWhitespace),
              value.rangeOfCharacter(from: .controlCharacters) == nil else { return nil }
        if complete && !value.contains("://") {
            let local = value.lowercased().hasPrefix("localhost:") || value.hasPrefix("127.0.0.1:")
            value = (local ? "http://" : "https://") + value
        }
        guard let url = URL(string: value), ["http", "https"].contains(url.scheme?.lowercased() ?? ""),
              url.host?.isEmpty == false, url.user == nil, url.password == nil,
              url.absoluteString.utf8.count <= 8192,
              (1...65535).contains(url.port ?? 443) else { return nil }
        return url
    }

    static func preview(_ html: String) -> String {
        let source = html.replacingOccurrences(of: "&", with: "&amp;")
            .replacingOccurrences(of: "\"", with: "&quot;").replacingOccurrences(of: "<", with: "&lt;")
        return """
        <!doctype html><meta http-equiv="Content-Security-Policy"
        content="default-src 'none'; frame-src about:; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'">
        <meta name="viewport" content="width=device-width,initial-scale=1">
        <style>body{margin:0}iframe{border:0;width:100%;height:100vh;display:block}</style>
        <iframe sandbox srcdoc="\(source)"></iframe>
        """
    }
}

struct BrowserTab: Decodable, Identifiable, Equatable {
    struct Key: Hashable {
        let id: String
        let revision: UInt64
    }

    let id, url, title: String
    let revision: UInt64
    let loading, canGoBack, canGoForward, active, automated, paused, pinned: Bool
    let error: String?
    var key: Key { Key(id: id, revision: revision) }
    var ready: Bool { revision != 0 && !loading && error?.isEmpty != false }

    static func agent(in tabs: [Self], id: String? = nil) -> Self? {
        let agents = tabs.filter { $0.automated && !$0.paused }
        if let id { return agents.first { $0.id == id } }
        return agents.first(where: \.active) ?? agents.first
    }
}

extension Frame {
    func browserPreviewTurn(in session: String) -> String? {
        guard liveBrowser(in: session) != nil else { return nil }
        return Messages?.last(where: { $0.Role == "user" })?.id
    }
}

struct BrowserPageInput {
    private(set) var key: BrowserTab.Key?
    private(set) var draft = ""
    private(set) var version = 0
    private var displayed: Int?

    var ready: Bool { key != nil && displayed == version }

    mutating func show(_ tab: BrowserTab?) {
        let next = tab?.ready == true ? tab?.key : nil
        guard key != next else { return }
        key = next
        draft = ""
        displayed = nil
    }

    mutating func edit(_ text: String, on page: BrowserTab.Key) {
        guard key == page else { return }
        draft = text
    }

    // 滚动、输入不一定改变 revision，只有操作返回后发起的取图才能恢复输入。
    mutating func invalidateFrame() { version += 1 }

    mutating func display(_ page: BrowserTab.Key, version: Int) {
        guard key == page, self.version == version else { return }
        displayed = version
    }
}

struct BrowserOpenLink {
    let url: URL
    private let target: BrowserTab.Key?
    private(set) var pending = true
    private var retried = false

    init(_ url: URL, on tab: BrowserTab?) {
        self.url = url
        target = tab?.key
    }

    mutating func take(on tab: BrowserTab?) -> Bool {
        guard pending else { return false }
        pending = false
        return target == nil || target == tab?.key
    }

    mutating func failed(_ detail: String) {
        // hostkit 只在写请求下发前返回这些连接错误，下发后的断线会标为结果未知。
        guard !retried else { return }
        pending = detail == "浏览器连接失败" || detail == "context deadline exceeded" || detail == "context canceled"
        retried = pending
    }
}

struct BrowserHistory {
    struct Visit: Equatable, Identifiable {
        let url, title: String
        var id: String { url }
    }
    private(set) var visits = [Visit]()

    mutating func note(_ tab: BrowserTab) {
        guard !tab.automated, tab.ready, WebAddress.parse(tab.url) != nil else { return }
        let visit = Visit(url: tab.url, title: tab.title)
        guard visits.first != visit else { return }
        forget(tab.url)
        visits.insert(visit, at: 0)
        if visits.count > 300 { visits.removeLast() }
    }

    mutating func forget(_ url: String) { visits.removeAll { $0.url == url } }

    func suggestions(_ query: String, current: String) -> [Visit] {
        func bare(_ url: String) -> String {
            var value = url.lowercased()
            if let scheme = value.range(of: "://") { value = String(value[scheme.upperBound...]) }
            if value.hasPrefix("www.") { value.removeFirst(4) }
            if value.hasSuffix("/") { value.removeLast() }
            return value
        }
        let term = query.trimmingCharacters(in: .whitespacesAndNewlines)
        let needle = bare(term)
        let candidates = visits.filter { $0.url != current }
        if needle.isEmpty || term == current { return Array(candidates.prefix(8)) }
        var first = [Visit](), rest = [Visit]()
        for item in candidates {
            let url = bare(item.url)
            if url.hasPrefix(needle) { first.append(item) }
            else if url.contains(needle) || item.title.localizedCaseInsensitiveContains(term) { rest.append(item) }
            if first.count == 8 { break }
        }
        return Array((first + rest).prefix(8))
    }
}

struct BrowserInput: Encodable {
    let kind: String
    let revision: UInt64
    var text: String?
    var key: String?
    var x, y, dx, dy: Double?

    static func gesture(from start: CGPoint, to end: CGPoint? = nil, in size: CGSize, revision: UInt64) -> Self? {
        guard size.width > 0, size.height > 0,
              (0...size.width).contains(start.x), (0...size.height).contains(start.y) else { return nil }
        var input = Self(kind: end == nil ? "click" : "scroll", revision: revision,
                         x: Double(start.x / size.width), y: Double(start.y / size.height))
        if let end {
            guard end != start else { return nil }
            input.dx = Double((start.x - end.x) / size.width)
            input.dy = Double((start.y - end.y) / size.height)
        }
        return input
    }
}
