import SwiftUI
import Hostkit

struct ComputerBrowser: View {
    let client: HostkitClient
    let session: String
    let start: BrowserStart
    @Binding var recent: BrowserHistory

    var body: some View {
        ComputerBrowserPage(host: BrowserHost(client: client, session: session), start: start, recent: $recent)
            .id(session)
    }
}

private struct ComputerBrowserPage: View {
    let host: BrowserHost
    let start: BrowserStart
    @Binding var recent: BrowserHistory
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var phase
    @FocusState private var editing: Bool
    @State private var tabs = [BrowserTab]()
    @State private var selected: String?
    @State private var frame: BrowserSnapshot?
    @State private var visible = false
    @State private var operation: Task<Void, Never>?
    @State private var pendingScroll: BrowserInput?
    @State private var scrolling = false
    @State private var started = false
    @State private var ready = false
    @State private var busy = false
    @State private var disconnected = ""
    @State private var failure = ""
    @State private var address = ""
    @State private var link: BrowserOpenLink?
    @State private var newTab = false
    @State private var typing = false
    @State private var pageInput = BrowserPageInput()

    private var current: BrowserTab? { tabs.first { $0.id == selected } }
    private var active: Bool { visible && phase == .active }
    private var polling: Bool { active && !busy }
    private var canInteract: Bool { polling && !scrolling && pageInput.ready && picture != nil }
    private var picture: UIImage? {
        guard active, let tab = current, tab.ready, let frame, frame.matches(tab.key, in: host.session) else { return nil }
        return frame.image
    }

    var body: some View {
        VStack(spacing: 6) {
            HStack {
                Button("完成") { stop(); dismiss() }
                tabList.disabled(busy || scrolling)
                Spacer()
                if let tab = current, tab.automated {
                    Button(tab.paused ? "交还智能体" : "接管", systemImage: tab.paused ? "play.circle" : "hand.raised") {
                        run(.navigate(tab.paused ? "release" : "takeover"), tab)
                    }.disabled(busy || scrolling)
                }
                Button("新标签", systemImage: "plus") {
                    link = nil
                    newTab = true
                    address = ""
                    editing = true
                }.labelStyle(.iconOnly).disabled(busy || scrolling || disconnected == browserPermissionDenied)
            }.padding(.horizontal)
            addressBar.disabled(busy || scrolling || disconnected == browserPermissionDenied)
            ZStack(alignment: .top) {
                Theme.Surface.grouped
                page
                if !failure.isEmpty {
                    HStack {
                        Text(failure).font(.footnote).lineLimit(4)
                        Button("关闭", systemImage: "xmark") { failure = "" }.labelStyle(.iconOnly)
                    }.padding(10).background(.regularMaterial, in: RoundedRectangle(cornerRadius: 12))
                }
                if scrolling { ProgressView().progressViewStyle(.linear).allowsHitTesting(false) }
                else if busy || current?.loading == true { ProgressView().padding(8).background(.regularMaterial, in: Circle()) }
            }.clipped()
            if let tab = current {
                controls(tab).padding(.horizontal).disabled(busy || scrolling)
            }
        }
        .padding(.vertical, 6)
        .onAppear { visible = true }
        .onDisappear { stop() }
        .onChange(of: phase) { _, value in
            if value == .active { visible = true } else { stop() }
        }
        .task(id: polling ? pageInput.version : -1) {
            guard polling else { return }
            if !started {
                started = true
                if case .open(let url) = start { prepareLink(url, on: nil) }
            }
            await refresh()
        }
        .onChange(of: editing) { _, focused in
            if focused { link = nil }
            else if link == nil { newTab = false; address = current?.url ?? "" }
        }
    }

    private var tabList: some View {
        Menu {
            ForEach(tabs) { tab in
                Button {
                    run(.navigate("select"), tab)
                } label: {
                    Label(tab.title.isEmpty ? tab.url : tab.title,
                          systemImage: tab.id == selected ? "checkmark" : tab.automated ? "sparkles" : "globe")
                }
            }
            if let tab = current {
                Button("关闭当前标签", systemImage: "xmark", role: .destructive) {
                    run(.navigate("close"), tab)
                }.disabled(tab.pinned)
            }
        } label: { Label("\(tabs.count)", systemImage: "square.on.square") }
        .accessibilityLabel("电脑浏览器，\(tabs.count) 个标签")
        .disabled(tabs.isEmpty)
    }

    private var addressBar: some View {
        HStack {
            TextField(newTab ? "在新标签中打开" : "输入网址", text: $address)
                .keyboardType(.URL).autocorrectionDisabled().textInputAutocapitalization(.never)
                .textFieldStyle(.roundedBorder).focused($editing).submitLabel(.go)
                .onSubmit { visit(address) }
            if editing {
                Button("取消") { editing = false }
            } else if let link {
                if !link.pending {
                    Button("打开") { visit(address) }
                }
                Button("取消") {
                    self.link = nil
                    newTab = false
                    address = current?.url ?? ""
                }
            } else if let tab = current {
                Button(tab.loading ? "停止" : "刷新", systemImage: tab.loading ? "xmark" : "arrow.clockwise") {
                    run(.navigate(tab.loading ? "stop" : "reload"), tab)
                }.labelStyle(.iconOnly)
            }
            Menu {
                if let url = WebAddress.parse(current?.url ?? "") {
                    Button("复制链接", systemImage: "doc.on.doc") { UIPasteboard.general.url = url }
                    Button("在外部浏览器打开", systemImage: "safari") { UIApplication.shared.open(url) }
                }
                let matches = recent.suggestions(editing ? address : "", current: current?.url ?? "")
                if !matches.isEmpty {
                    Section("最近访问") {
                        ForEach(matches) { item in
                            Button(item.title.isEmpty ? item.url : item.title) { visit(item.url) }
                        }
                        Menu("移除记录") {
                            ForEach(matches) { item in
                                Button(item.url, role: .destructive) { recent.forget(item.url) }
                            }
                        }
                    }
                }
            } label: { Image(systemName: "clock.arrow.circlepath") }
                .accessibilityLabel("地址与历史").disabled(recent.visits.isEmpty && current == nil)
        }.padding(.horizontal)
    }

    @ViewBuilder private var page: some View {
        if !disconnected.isEmpty {
            ContentUnavailableView {
                Label("无法连接电脑浏览器", systemImage: "wifi.exclamationmark")
            } description: {
                Text(disconnected)
                if link?.pending == true { Text("重连后将打开地址栏中的网址") }
            } actions: {
                Button("重连") { host.client.wake(); pageInput.invalidateFrame() }
            }
        } else if let tab = current, let error = tab.error, !error.isEmpty {
            ContentUnavailableView {
                Label("网页加载失败", systemImage: "exclamationmark.triangle")
            } description: { Text("请检查网址和电脑网络后重试") } actions: {
                Button("重试") { run(.navigate("reload"), tab) }
            }
        } else if let tab = current, let picture {
            BrowserCanvas(image: picture, revision: tab.revision, canInteract: canInteract) { input in
                if input.kind == "scroll" { scroll(input, on: tab) }
                else { run(.input(input), tab) }
            }
                .id(tab.key).allowsHitTesting(!busy)
                .accessibilityLabel("电脑网页，单指滚动，双击缩放，双指移动或缩放")
        } else if ready && current == nil {
            ContentUnavailableView(emptyMessage, systemImage: "globe")
        } else if !busy { ProgressView("连接电脑浏览器…").frame(maxHeight: .infinity) }
    }

    private var emptyMessage: String {
        if selected != nil { return "标签已关闭" }
        if case .agent = start { return "没有可查看的智能体页面" }
        return "输入网址打开网页"
    }

    @ViewBuilder private func controls(_ tab: BrowserTab) -> some View {
        let draft = pageInput.draft
        if typing {
            HStack {
                TextField("输入到网页焦点", text: Binding(
                    get: { pageInput.key == tab.key ? pageInput.draft : "" },
                    set: { pageInput.edit($0, on: tab.key) }
                ), axis: .vertical)
                    .id(tab.key).lineLimit(1...3).textFieldStyle(.roundedBorder)
                Button("插入") { run(.input(BrowserInput(kind: "type", revision: tab.revision, text: draft)), tab) }
                    .disabled(draft.isEmpty || !canInteract)
            }.disabled(!canInteract)
        }
        HStack {
            Button("后退", systemImage: "chevron.left") { run(.navigate("back"), tab) }.disabled(!tab.canGoBack)
            Spacer()
            Button("前进", systemImage: "chevron.right") { run(.navigate("forward"), tab) }.disabled(!tab.canGoForward)
            Spacer()
            Button("文字输入", systemImage: typing ? "keyboard.chevron.compact.down" : "keyboard") { typing.toggle() }
                .disabled(!canInteract && !typing)
            Spacer()
            Menu {
                ForEach(["Tab", "Backspace", "Escape", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight",
                         "PageUp", "PageDown", "Home", "End", "Delete"], id: \.self) { key in
                    Button(key) { run(.input(BrowserInput(kind: "key", revision: tab.revision, key: key)), tab) }
                }
            } label: { Label("按键", systemImage: "command") }.disabled(!canInteract)
            Spacer()
            Button("回车", systemImage: "return") { run(.input(BrowserInput(kind: "key", revision: tab.revision, key: "Enter")), tab) }
                .disabled(!canInteract)
        }.labelStyle(.iconOnly).frame(minHeight: 40)
    }

    private func visit(_ value: String) {
        guard polling, !scrolling, disconnected != browserPermissionDenied else { return }
        guard let url = WebAddress.parse(value, complete: true) else {
            failure = "请输入有效的 HTTP 或 HTTPS 网址"
            return
        }
        prepareLink(url, on: newTab ? nil : current)
        editing = false
        if ready && disconnected.isEmpty { openPendingLink() }
        else { pageInput.invalidateFrame() }
    }

    private func prepareLink(_ url: URL, on tab: BrowserTab?) {
        address = url.absoluteString
        newTab = tab == nil
        link = BrowserOpenLink(url, on: tab)
        failure = ""
    }

    private func openPendingLink() {
        guard polling, !scrolling, let url = link?.url, link?.pending == true else { return }
        guard link?.take(on: current) == true else {
            newTab = true
            failure = "原页面已变化，请确认后在新标签中打开"
            return
        }
        run(.open(url), newTab ? nil : current)
    }

    private func clearPage() {
        if scrolling {
            operation?.cancel()
            operation = nil
            scrolling = false
        }
        pendingScroll = nil
        frame = nil
        pageInput.show(nil)
        typing = false
    }

    private func stop() {
        visible = false
        operation?.cancel()
        operation = nil
        busy = false
        clearPage()
        pageInput.invalidateFrame()
    }

    private func revoke() {
        if scrolling { pageInput.invalidateFrame() }
        disconnected = browserPermissionDenied
        failure = ""
        link = nil
        address = ""
        newTab = false
        editing = false
        tabs = []
        show(nil)
        recent = BrowserHistory()
    }

    private func show(_ tab: BrowserTab?) {
        if pageInput.key != tab?.key || tab?.ready != true { clearPage() }
        pageInput.show(tab)
        selected = tab?.id
        if !editing && link == nil { address = tab?.url ?? "" }
        if let tab, !tab.automated, tab.ready,
           recent.visits.first?.url != tab.url || recent.visits.first?.title != tab.title {
            recent.note(tab)
        }
    }

    private func scroll(_ input: BrowserInput, on tab: BrowserTab) {
        guard polling, current?.key == tab.key, input.revision == tab.revision, picture != nil else { return }
        if var pending = pendingScroll {
            pending.dx = (pending.dx ?? 0) + (input.dx ?? 0)
            pending.dy = (pending.dy ?? 0) + (input.dy ?? 0)
            pendingScroll = pending
        } else { pendingScroll = input }
        guard !scrolling else { return }
        scrolling = true
        failure = ""
        operation = Task {
            defer {
                if !Task.isCancelled {
                    scrolling = false
                    pendingScroll = nil
                    operation = nil
                    pageInput.invalidateFrame()
                }
            }
            do {
                while pendingScroll != nil {
                    try await Task.sleep(for: .milliseconds(32))
                    guard polling, current?.key == tab.key, picture != nil, let delta = pendingScroll else { return }
                    pendingScroll = nil
                    if delta.dx == 0 && delta.dy == 0 { continue }
                    let result = try await host.perform(.input(delta), on: tab)
                    try Task.checkCancellation()
                    guard current?.key == tab.key else { return }
                    if result?.key != tab.key || result?.ready != true {
                        frame = nil
                        pageInput.show(nil)
                        typing = false
                        return
                    }
                }
            } catch {
                guard !Task.isCancelled, current?.key == tab.key else { return }
                frame = nil
                failure = browserMessage(error.localizedDescription, fallback: "滚动失败，请等待页面更新")
                if failure == browserPermissionDenied { revoke() }
            }
        }
    }

    private func run(_ command: BrowserHost.Command, _ tab: BrowserTab?) {
        guard polling, !scrolling else { return }
        if case .input(let event) = command {
            guard canInteract, let tab, tab.key == current?.key, event.revision == tab.revision else { return }
            if event.kind == "type" && event.text != pageInput.draft { return }
        } else { frame = nil }
        busy = true
        failure = ""
        operation = Task {
            defer {
                if !Task.isCancelled {
                    busy = false
                    operation = nil
                    pageInput.invalidateFrame()
                }
            }
            do {
                let result = try await host.perform(command, on: tab)
                try Task.checkCancellation()
                guard active else { return }
                if case .open = command {
                    link = nil
                    newTab = false
                }
                if let result {
                    if let index = tabs.firstIndex(where: { $0.id == result.id }) { tabs[index] = result }
                    else { tabs.append(result) }
                    if case .input(let event) = command, event.kind == "type", event.text == pageInput.draft {
                        pageInput.edit("", on: result.key)
                    }
                } else if let tab {
                    tabs.removeAll { $0.id == tab.id }
                }
                show(result ?? tabs.first(where: \.active) ?? tabs.first)
                disconnected = ""
            } catch {
                guard !Task.isCancelled else { return }
                frame = nil
                let message: String
                switch command {
                case .open:
                    link?.failed(error.localizedDescription)
                    if link?.pending == true {
                        disconnected = "请检查电脑连接"
                        return
                    }
                    message = "打开结果未确认，请核对页面后再打开"
                case .input: message = "输入未确认，请核对页面后重试"
                case .navigate: message = "操作失败，请检查电脑连接和浏览器权限"
                }
                failure = browserMessage(error.localizedDescription, fallback: message)
                if failure == browserPermissionDenied { revoke() }
            }
        }
    }

    private func refresh() async {
        let version = pageInput.version
        var target: BrowserTab?
        while !Task.isCancelled && polling && version == pageInput.version {
            do {
                var next: BrowserSnapshot?
                var frameError: Error?
                if let target, target.ready {
                    do { next = try await host.frame(target, cached: frame) }
                    catch {
                        guard !Task.isCancelled, polling, version == pageInput.version else { return }
                        if browserMessage(error.localizedDescription, fallback: "") == browserPermissionDenied { throw error }
                        clearPage()
                        frameError = error
                    }
                }
                try Task.checkCancellation()
                guard polling, version == pageInput.version else { return }
                let rows = try await host.tabs()
                try Task.checkCancellation()
                guard polling, version == pageInput.version else { return }
                tabs = rows
                if selected == nil {
                    switch start {
                    case .agent(let id): show(BrowserTab.agent(in: rows, id: id))
                    case .current, .open: show(rows.first(where: \.active) ?? rows.first)
                    }
                } else if let tab = current {
                    show(tab)
                } else {
                    clearPage()
                    if !editing && link == nil { address = "" }
                }
                ready = true
                disconnected = ""
                if link?.pending == true {
                    openPendingLink()
                    if busy { return }
                }
                if let tab = current, tab.ready, target?.key == tab.key {
                    if let frameError { throw frameError }
                    if let next {
                        frame = next
                        pageInput.display(tab.key, version: version)
                    }
                }
                target = current
                if target?.ready == true && (next == nil || frame == nil) { continue }
            } catch {
                guard !Task.isCancelled, polling, version == pageInput.version else { return }
                clearPage()
                target = nil
                disconnected = browserMessage(error.localizedDescription, fallback: "请检查电脑连接和浏览器权限")
                if disconnected == browserPermissionDenied { revoke() }
            }
            let interval = !disconnected.isEmpty ? 2000 : current == nil ? 900 : scrolling ? 32 : 150
            try? await Task.sleep(for: .milliseconds(interval))
        }
    }
}
