import SwiftUI
import Hostkit

struct BrowserSnapshot {
    let session: String
    let key: BrowserTab.Key
    let tag: String
    let image: UIImage

    func matches(_ key: BrowserTab.Key, in session: String) -> Bool {
        self.session == session && self.key == key
    }
}

struct BrowserHost {
    let client: HostkitClient
    let session: String

    private func request<T>(_ body: @escaping () throws -> T) async throws -> T {
        try Task.checkCancellation()
        let work = Task.detached {
            try Task.checkCancellation()
            return try body()
        }
        return try await withTaskCancellationHandler {
            let result = try await work.value
            try Task.checkCancellation()
            return result
        } onCancel: { work.cancel() }
    }

    func tabs() async throws -> [BrowserTab] {
        try await request {
            guard !session.isEmpty else { throw URLError(.badURL) }
            var error: NSError?
            let raw = client.browserTabs(session, error: &error)
            if let error { throw error }
            return try JSONDecoder().decode([BrowserTab].self, from: Data(raw.utf8))
        }
    }

    func frame(_ tab: BrowserTab, cached: BrowserSnapshot?) async throws -> BrowserSnapshot {
        try await request {
            guard !session.isEmpty, !tab.id.isEmpty, tab.ready else { throw URLError(.badURL) }
            let reusable = cached?.matches(tab.key, in: session) == true ? cached : nil
            let previous = reusable?.tag ?? ""
            let frame: HostkitBrowserFrame? = try client.browserFrame(session, tabID: tab.id, previous: previous)
            try Task.checkCancellation()
            guard let tag = frame?.tag, !tag.isEmpty else { throw URLError(.badServerResponse) }
            let data = frame?.data
            if tag == previous {
                guard let reusable, data?.isEmpty ?? true else { throw URLError(.badServerResponse) }
                return reusable
            }
            guard let data, !data.isEmpty, let image = UIImage(data: data) else { throw CocoaError(.fileReadCorruptFile) }
            return BrowserSnapshot(session: session, key: tab.key, tag: tag, image: image.preparingForDisplay() ?? image)
        }
    }

    enum Command {
        case open(URL), navigate(String), input(BrowserInput)
    }

    func perform(_ command: Command, on tab: BrowserTab?) async throws -> BrowserTab? {
        try await request { () throws -> BrowserTab? in
            let id = tab?.id ?? ""
            guard !session.isEmpty else { throw URLError(.badURL) }
            if id.isEmpty {
                guard case .open = command, tab == nil else { throw URLError(.badURL) }
            }
            var error: NSError?
            try Task.checkCancellation()
            let raw: String
            switch command {
            case .open(let url):
                guard WebAddress.parse(url.absoluteString) != nil else { throw URLError(.badURL) }
                raw = client.browserOpen(session, tabID: id, address: url.absoluteString, error: &error)
            case .navigate(let action):
                raw = client.browserNavigate(session, tabID: id, action: action, error: &error)
            case .input(let input):
                guard let tab, tab.ready, input.revision == tab.revision else { throw URLError(.badServerResponse) }
                let json = String(decoding: try JSONEncoder().encode(input), as: UTF8.self)
                try Task.checkCancellation()
                raw = client.browserInput(session, tabID: id, inputJSON: json, error: &error)
            }
            if let error { throw error }
            if case .navigate("close") = command { return nil }
            let result = try JSONDecoder().decode(BrowserTab.self, from: Data(raw.utf8))
            guard !result.id.isEmpty, id.isEmpty || result.id == id else { throw URLError(.badServerResponse) }
            return result
        }
    }
}

struct BrowserPIP: View {
    let client: HostkitClient
    let session: String
    let open: (BrowserStart) -> Void
    let hide: () -> Void

    var body: some View {
        BrowserPreview(host: BrowserHost(client: client, session: session), open: open, hide: hide)
            .id(session)
    }
}

private struct BrowserPreview: View {
    let host: BrowserHost
    let open: (BrowserStart) -> Void
    let hide: () -> Void
    @Environment(\.scenePhase) private var phase
    @State private var frame: BrowserSnapshot?
    @State private var key: BrowserTab.Key?

    var body: some View {
        ZStack {
            if phase == .active, let key {
                Button { open(.agent(key.id)) } label: {
                    Group {
                        if let frame, frame.matches(key, in: host.session) {
                            Image(uiImage: frame.image).resizable().scaledToFit()
                        } else { ProgressView() }
                    }.frame(width: 152, height: 98).background(Theme.Surface.card)
                        .clipShape(RoundedRectangle(cornerRadius: Theme.Radius.bubble))
                }
                .accessibilityLabel("查看智能体浏览器")
                .overlay(alignment: .topTrailing) {
                    Button(action: hide) { Image(systemName: "xmark.circle.fill").padding(8).background(.thinMaterial, in: Circle()) }
                        .accessibilityLabel("隐藏浏览器预览")
                }
            }
        }
        .onDisappear { frame = nil; key = nil }
        .task(id: phase) {
            frame = nil
            key = nil
            guard phase == .active else { return }
            while !Task.isCancelled {
                do {
                    let tabs = try await host.tabs()
                    try Task.checkCancellation()
                    let agent = BrowserTab.agent(in: tabs)
                    if agent?.key != key || agent?.ready != true { frame = nil }
                    key = agent?.key
                    if let agent, agent.ready {
                        let next = try await host.frame(agent, cached: frame)
                        let latest = BrowserTab.agent(in: try await host.tabs())
                        try Task.checkCancellation()
                        frame = latest?.key == agent.key && latest?.ready == true ? next : nil
                        key = latest?.key
                    }
                } catch {
                    guard !Task.isCancelled else { return }
                    key = nil
                    frame = nil
                    try? await Task.sleep(for: .milliseconds(2500))
                    continue
                }
                try? await Task.sleep(for: .milliseconds(850))
            }
        }
    }
}
