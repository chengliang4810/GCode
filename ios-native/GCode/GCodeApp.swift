import SwiftUI
import UIKit
import Hostkit
import Network
import UniformTypeIdentifiers

@main
struct GCodeApp: App {
    var body: some Scene {
        WindowGroup { HostView().tint(Theme.Palette.primary) }
    }
}

@MainActor
final class Connection: ObservableObject {
    @Published var client: HostkitClient?
    private let monitor = NWPathMonitor()
    private var lastPath: NWPath?
    init() {
        monitor.pathUpdateHandler = { [weak self] path in
            Task { @MainActor [weak self] in
                guard let self else { return }
                defer { self.lastPath = path }
                guard path.status == .satisfied, let previous = self.lastPath, previous != path else { return }
                self.client?.networkChanged()
            }
        }
        monitor.start(queue: DispatchQueue(label: "dev.gcode.route"))
    }
    deinit { monitor.cancel() }
    @Published var frame: Frame?
    @Published var workFrame: Frame?
    @Published var problem = ""
    @Published var busy = false
    private var revision: Int64 = 0

    func connect(_ address: String, _ code: String, _ password: String, saved: String = "", onRejected: (() -> Void)? = nil) {
        guard !busy else { return }
        busy = true
        problem = ""
        let deviceName = UIDevice.current.model
        Task {
            defer { busy = false }
            do {
                let host = try await Task.detached {
                    var failure: NSError?
                    guard let result = HostkitConnect(address, code, password, deviceName, saved, &failure) else {
                        throw failure ?? NSError(domain: "GCode", code: 1)
                    }
                    do { try Keychain.set(result.credential(), for: "device") }
                    catch { result.close(); throw error }
                    return result
                }.value
                client = host
                subscribe(.session(""))
            } catch {
                if error.localizedDescription != "pairing-code-invalid" { problem = error.localizedDescription }
                else if let onRejected, !HostkitIsPairingQR(address) { onRejected() }
                else { problem = "配对邀请已失效，请重新扫码。" }
            }
        }
    }

    private var showingWork = false
    var current: Frame? { showingWork ? workFrame : frame }

    func subscribe(_ target: MobileSubscription) {
        guard let host = client else { return }
        if target != .memory { workFrame?.Memory = nil }
        let token: Int64
        switch target {
        case .session(let id): token = host.watch(id)
        case .work, .memory: token = host.watchWork()
        }
        problem = ""
        revision = token
        Task {
            while revision == token && client === host {
                do {
                    let value = try await Task.detached { () throws -> Frame? in
                        let raw = host.next(token)
                        guard !raw.isEmpty else { return nil }
                        return try JSONDecoder().decode(Frame.self, from: Data(raw.utf8))
                    }.value
                    guard revision == token, client === host else { return }
                    guard var value else { problem = "连接已断开"; return }
                    if !value.Error.isEmpty { problem = value.Error; return }
                    if target != .memory { value.Memory = nil }
                    switch target {
                    case .session:
                        showingWork = false
                        frame = value
                    case .work, .memory:
                        showingWork = true
                        workFrame = value
                    }
                } catch {
                    guard revision == token, client === host else { return }
                    problem = error.localizedDescription
                    return
                }
            }
        }
    }

    func forget() {
        client?.close()
        client = nil
        frame = nil
        workFrame = nil
        problem = ""
        Keychain.remove("device")
    }
}

struct HostView: View {
    @StateObject private var host = Connection()
    @State private var scanning = false
    @State private var manual = false
    @State private var address = ""
    @State private var code = ""
    @State private var password = ""
    @State private var selected: String?
    @State private var newChatPage = UUID()
    @State private var drafts: [String: ChatInput] = [:]
    @State private var newDraft = ChatInput()
    @State private var tab = MobileTab.chats
    @State private var workPath: [WorkRoute] = []
    @State private var memory = false

    private var subscription: MobileSubscription {
        tab.subscription(chat: selected, path: workPath, memory: memory)
    }

    @State private var screen = false
    @State private var confirmForget = false
    @State private var query = ""
    @State private var archived = false
    @State private var renaming: Entry?
    @State private var deleting: Entry?
    @State private var pendingPins: [String: (value: Bool, token: UUID)] = [:]
    @State private var rejectedCode: CGFloat = 0
    @Environment(\.accessibilityReduceMotion) private var reduced
    @State private var title = ""
    private func pin(_ row: Entry, on client: HostkitClient) {
        guard pendingPins[row.id] == nil else { return }
        let value = !row.Pinned, token = UUID()
        pendingPins[row.id] = (value, token)
        Task {
            do {
                try await Task.detached { try client.pin(row.id, enabled: value) }.value
                try await Task.sleep(for: .seconds(5))
            } catch {
                if host.client === client { host.problem = error.localizedDescription }
            }
            if pendingPins[row.id]?.token == token { pendingPins.removeValue(forKey: row.id) }
        }
    }

    private func change(_ operation: @escaping () throws -> Void) {
        Task {
            do { try await Task.detached { try operation() }.value }
            catch { host.problem = error.localizedDescription }
        }
    }
    @Environment(\.scenePhase) private var scenePhase

    var body: some View {
        Group {
            if let client = host.client {
                TabView(selection: $tab) {
                    NavigationStack {
                        List((host.frame?.mainThreads ?? []).filter { $0.Archived == archived && (query.isEmpty || $0.Title.localizedCaseInsensitiveContains(query)) }) { row in
                            let pinned = pendingPins[row.id]?.value ?? row.Pinned
                            Button { selected = row.id } label: {
                                HStack {
                                    if pinned { Image(systemName: "pin.fill").transition(.scale.combined(with: .opacity)) }
                                    Text(row.Title.isEmpty ? "新对话" : row.Title).lineLimit(2)
                                    Spacer()
                                    if row.Status == "working" {
                                        BreathingDot(color: .primary, size: 9, breathing: true)
                                    }
                                }
                            }.foregroundStyle(.primary)
                            .animation(reduced ? nil : Motion.feedback, value: pinned)
                            .swipeActions(edge: .trailing, allowsFullSwipe: false) {
                                Button { deleting = row } label: {
                                    Label("删除", systemImage: "trash")
                                }.tint(Theme.Text.destructive)
                                Button { change { try client.archive(row.id, enabled: !row.Archived) } } label: {
                                    Label(row.Archived ? "恢复" : "归档", systemImage: row.Archived ? "tray.and.arrow.up" : "archivebox")
                                }.tint(Theme.accent)
                            }
                            .contextMenu {
                                Button("重命名") { title = row.Title; renaming = row }
                                Button(pinned ? "取消置顶" : "置顶") { pin(row, on: client) }
                                    .disabled(pendingPins[row.id] != nil)
                                Button(row.Archived ? "恢复" : "归档") { change { try client.archive(row.id, enabled: !row.Archived) } }
                                Button("删除", role: .destructive) { deleting = row }
                            }
                        }
                        .animation(reduced ? nil : Motion.reveal, value: host.frame?.mainThreads.map(\.id))
                        .onReceive(host.$frame) { frame in
                            guard !pendingPins.isEmpty else { return }
                            pendingPins = pendingPins.filter { id, intent in
                                guard let row = frame?.mainThreads.first(where: { $0.id == id }) else { return false }
                                return row.Pinned != intent.value
                            }
                        }
                        .searchable(text: $query, prompt: "搜索会话")
                        .confirmDeletion("永久删除「" + (deleting?.Title ?? "") + "」？", isPresented: Binding(
                            get: { deleting != nil }, set: { if !$0 { deleting = nil } }
                        ), message: "会话及其消息将被永久删除，此操作无法撤销。") { [deleting] in
                            guard let id = deleting?.id, host.frame?.mainThreads.contains(where: { $0.id == id }) == true else { return }
                            change { try client.deleteSession(id) }
                        }
                        .alert("重命名", isPresented: Binding(get: { renaming != nil }, set: { if !$0 { renaming = nil } }), presenting: renaming) { row in
                            TextField("会话标题", text: $title)
                            Button("保存") { let name = title; change { try client.rename(row.id, title: name) } }
                            Button("取消", role: .cancel) {}
                        }
                        .navigationTitle(archived ? "已归档" : "对话")
                        .toolbar {
                            ToolbarItem(placement: .topBarLeading) {
                                Button(archived ? "当前会话" : "已归档") { archived.toggle() }
                            }
                            ToolbarItem(placement: .topBarTrailing) {
                                Button { newChatPage = UUID(); selected = "" } label: {
                                    Label("新对话", systemImage: "square.and.pencil")
                                }
                            }
                        }
                        .navigationDestination(isPresented: Binding(
                            get: { selected != nil }, set: { if !$0 { selected = nil } }
                        )) {
                            let id = selected ?? ""
                            let input = id.isEmpty ? newDraft : (drafts[id] ?? ChatInput())
                            Chat(host: host, client: client, id: id,
                                 input: input,
                                 swipe: { target, project, current in
                                    guard selected == id else { return }
                                    if id.isEmpty { newDraft = current }
                                    else { drafts[id] = current }
                                    if target.isEmpty {
                                        newChatPage = UUID()
                                        if newDraft.project != project { newDraft = ChatInput(project: project) }
                                    }
                                    selected = target
                                 }) { [page = newChatPage] in
                                if selected == id && page == newChatPage { selected = nil }
                            }
                                .browserLinks(client, session: id)
                                .id(id.isEmpty ? newChatPage.uuidString : id)
                                .toolbar(id.isEmpty ? .hidden : .visible, for: .tabBar)
                                .toolbar {
                                    if !id.isEmpty {
                                        ToolbarItem(placement: .topBarTrailing) {
                                            NavigationLink("历史") { MessageHistory(client: client, session: id).browserLinks(client, session: id) }
                                        }
                                    }
                                }
                        }
                    }
                    .tabItem { Label("对话", systemImage: "bubble.left.and.bubble.right") }
                    .tag(MobileTab.chats)

                    WorkCenter(host: host, client: client, path: $workPath)
                        .tabItem { Label("工作台", systemImage: "square.grid.2x2") }
                        .badge(host.current?.WorkPending == true ? Text("•") : nil)
                        .tag(MobileTab.work)

                    NavigationStack {
                        List(host.frame?.Projects ?? []) { project in
                            NavigationLink(project.Title) { ProjectFiles(client: client, project: project.id) }
                        }
                        .navigationTitle("文件")
                        .overlay {
                            if (host.frame?.Projects ?? []).isEmpty {
                                ContentUnavailableView("暂无项目", systemImage: "folder")
                            }
                        }
                    }
                    .tabItem { Label("文件", systemImage: "folder") }
                    .tag(MobileTab.files)

                    NavigationStack { Terminals(host: host, client: client) }
                        .tabItem { Label("终端", systemImage: "terminal") }
                        .tag(MobileTab.terminals)

                    profile(client)
                        .tabItem { Label("我的", systemImage: "person.circle") }
                        .tag(MobileTab.profile)
                }
                .fullScreenCover(isPresented: $screen) { RemoteDesktop(client: client) }
                .onChange(of: subscription) { _, target in host.subscribe(target) }
                .onChange(of: host.current?.CanManageMemory) { _, allowed in
                    if allowed == false { memory = false }
                }
                .onChange(of: selected) { _, id in
                    if id == nil {
                        drafts.removeAll()
                        newDraft = ChatInput()
                    }
                }
                .safeAreaInset(edge: .top) {
                    if !host.problem.isEmpty || host.current?.Offline == true {
                        Button(host.problem.isEmpty ? "连接中断 · 重试" : host.problem + " · 重试") {
                            client.wake()
                            host.subscribe(subscription)
                        }
                    }
                }
            } else {
                NavigationStack { pairing }
                    .alert("连接失败", isPresented: Binding(
                        get: { !scanning && !host.problem.isEmpty },
                        set: { if !$0 { host.problem = "" } }
                    )) {
                        Button("好") { host.problem = "" }
                    } message: {
                        Text(host.problem)
                    }
            }
        }
        .fullScreenCover(isPresented: $scanning) {
            QRScannerView(onCode: { raw in
                scanning = false
                guard HostkitIsPairingQR(raw) else {
                    host.problem = "未识别到 GCode 配对邀请，请扫描电脑上的配对二维码。"
                    return
                }
                address = raw
                code = ""
                password = ""
                host.connect(raw, "", "")
            },onCancel: { scanning = false })
        }
        .task {
            if address.isEmpty, let saved = Keychain.get("device") { host.connect("", "", "", saved: saved) }
        }
        .onOpenURL { url in
            if url.scheme == "gcode", url.host == "connect", host.client == nil { address = url.absoluteString; manual = true }
        }
        .onChange(of: scenePhase) { _, phase in if phase == .active { host.client?.wake() } }
        .onChange(of: host.client != nil) { _, connected in
            if connected { manual = false; scanning = false; address = ""; code = ""; password = "" }
            else { pendingPins.removeAll(); deleting = nil }
        }
    }

    private func profile(_ client: HostkitClient) -> some View {
        NavigationStack {
            List {
                Section {
                    NavigationLink {
                        List {
                            let deviceID = client.deviceID()
                            if !deviceID.isEmpty {
                                LabeledContent("本机配对编号", value: deviceID)
                            }
                            Section {
                                Button("解除本机配对", role: .destructive) { confirmForget = true }
                                    .confirmationDialog("解除配对？", isPresented: $confirmForget, titleVisibility: .visible) {
                                        Button("解除配对", role: .destructive) {
                                            selected = nil
                                            workPath = []
                                            tab = .chats
                                            drafts.removeAll()
                                            newDraft = ChatInput()
                                            host.forget()
                                        }
                                        Button("取消", role: .cancel) {}
                                    }
                            }
                        }.navigationTitle("设备管理")
                    } label: {
                        LabeledContent {
                            Text(host.current?.Offline == false && host.problem.isEmpty ? "已连接" : "离线")
                        } label: {
                            Label("当前电脑", systemImage: "desktopcomputer")
                        }
                    }
                    Button { screen = true } label: {
                        Label("远程桌面", systemImage: "display.2")
                    }
                }
                if host.current?.CanManageMemory == true {
                    Section("偏好设置") {
                        Button { memory = true } label: { Label("记忆", systemImage: "brain") }
                    }
                }
            }
            .navigationTitle("我的")
            .navigationDestination(isPresented: $memory) {
                if let frame = host.workFrame, let state = frame.visibleMemory {
                    MemoriesPage(memory: state, frame: frame).environmentObject(host)
                } else {
                    ProgressView("正在加载记忆…")
                }
            }
        }
    }

    private var validCodeLength: Bool {
        code.trimmingCharacters(in: .whitespacesAndNewlines).filter { !"- _".contains($0) }.count == 8
    }

    private func rejectCode() {
        withAnimation(reduced ? nil : .linear(duration: 0.28)) { rejectedCode += 1 }
    }

    @ViewBuilder private var pairing: some View {
        if manual {
            Form {
                Button("返回扫码") { manual = false; rejectedCode = 0; host.problem = "" }.disabled(host.busy)
                TextField("邀请链接或宿主地址", text: $address).textInputAutocapitalization(.never).autocorrectionDisabled()
                VStack(alignment: .leading, spacing: 4) {
                    SecureField("配对码", text: $code)
                        .modifier(PairingShake(animatableData: rejectedCode))
                    Text(validCodeLength ? "配对码错误或已过期" : "请输入 8 位配对码").font(.footnote).foregroundStyle(Theme.Text.destructive)
                        .opacity(rejectedCode > 0 ? 1 : 0).accessibilityHidden(rejectedCode == 0)
                }
                .onChange(of: code) { rejectedCode = 0 }
                .onChange(of: address) { rejectedCode = 0 }
                SecureField("中继密码（可选）", text: $password)
                Button(host.busy ? "正在连接…" : "连接") {
                    guard HostkitIsPairingQR(address) || validCodeLength else { rejectCode(); return }
                    let target = address, submitted = code
                    host.connect(target, submitted, password) {
                        if manual, address == target, code == submitted { rejectCode() }
                    }
                }
                    .disabled(host.busy || address.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }.navigationTitle("连接 GCode")
        } else {
            ViewThatFits(in: .vertical) {
                pairingLanding
                ScrollView { pairingLanding }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Theme.Surface.background)
            .disabled(host.busy)
        }
    }

    private var pairingLanding: some View {
        VStack(spacing: 12) {
            Spacer()
            Image("PairingMark").resizable().scaledToFit().frame(width: 88, height: 88).padding(.bottom, 16).accessibilityHidden(true)
            Text("GCode").font(.largeTitle.bold())
            Text("连接你的电脑").foregroundStyle(.secondary)
            Spacer()
            ZStack {
                Text("正在连接…").hidden()
                if host.busy { ProgressView("正在连接…") }
            }
            Button { host.problem = ""; scanning = true } label: {
                Label("扫描二维码",systemImage: "qrcode.viewfinder").font(.headline)
                    .frame(maxWidth: .infinity, minHeight: 44).foregroundStyle(Theme.Palette.primaryForeground)
            }.buttonStyle(.borderedProminent).buttonBorderShape(.roundedRectangle(radius: 14))
            Button("粘贴配对链接或手动连接") { manual = true; host.problem = "" }
            Text("电脑端打开「设置 → 设备 → 显示配对二维码」").font(.footnote).foregroundStyle(.secondary)
                .multilineTextAlignment(.center).padding(.bottom,24)
        }.padding(.horizontal, 24)
    }
}

struct ChatInput {
    var project = ""
    var model = ""
    var draft = ""
    var followUp = false
    var attachment: Data?
    var attachmentID: UUID?
    var fileName = ""
    var composerID = UUID()
    var unconfirmed: PreparedSend<HostkitSubmission>?
}

struct Chat: View {
    @ObservedObject var host: Connection
    let client: HostkitClient
    let id: String
    @State var input = ChatInput()
    var swipe: ((String, String, ChatInput) -> Void)? = nil
    let back: () -> Void
    @State private var importing = false
    @State private var readingFile = false
    @State private var pending = false
    @State private var answering: Entry?
    @FocusState private var editing: Bool
    @Environment(\.accessibilityReduceMotion) private var reduced
    @Environment(\.computerBrowser) private var browser
    @State private var hiddenPreview: String?
    private var session: Entry? { host.frame?.Sessions?.first { $0.id == id } }
    private var catalog: ModelCatalog { host.frame?.catalog(input.project) ?? .unavailable }
    private var intent: SendIntent {
        SendIntent(composer: input.composerID, session: id, project: input.project, model: input.model, text: input.draft,
                   delivery: input.followUp ? "follow-up" : "steer", attachment: input.attachmentID)
    }
    private var retry: PreparedSend<HostkitSubmission>? { input.unconfirmed?.retry(for: intent) }
    private var selectedModel: String { retry?.modelID ?? (id.isEmpty ? catalog.selection(input.model) : "") }
    private var messages: [Message] { host.frame?.SessionID == id ? host.frame?.Messages ?? [] : [] }

    var body: some View {
        VStack(spacing: 6) {
            ScrollView {
                LazyVStack(spacing: Theme.Spacing.messageGap) {
                    ForEach(messages) { item in
                        if item.Role == "queue" {
                            QueueCard(host: host, client: client, session: id, runID: session?.RunID, pauseID: session?.QueuePauseID, item: item, queue: messages.filter { $0.Role == "queue" })
                        } else if item.Role == "user" {
                            LinkedText(item.Text)
                                .font(.message).foregroundStyle(Theme.Bubble.userText).textSelection(.enabled)
                                .padding(12).background(Theme.Bubble.user, in: RoundedRectangle(cornerRadius: Theme.Radius.bubble, style: .continuous))
                                .containerRelativeFrame(.horizontal, alignment: .trailing) { width, _ in
                                    max(0, min(width, Theme.Spacing.readable) - Theme.Spacing.gutter * 2) * 0.85
                                }
                                .frame(maxWidth: .infinity, alignment: .trailing)
                        } else {
                            MessageContent(client: client, item: item).textSelection(.enabled)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                    }
                }.padding(Theme.Spacing.gutter).readableColumn()
            }
            .defaultScrollAnchor(.bottom)
            .overlay {
                if messages.isEmpty && (id.isEmpty || host.frame?.SessionID == id) {
                    ViewThatFits(in: .vertical) {
                        HStack(spacing: 10) {
                            Image("PairingMark").resizable().frame(width: 36, height: 36).accessibilityHidden(true)
                            Text("GCode").font(.title2.weight(.semibold)).foregroundStyle(Theme.Text.primary)
                        }.padding(.vertical, 20).fixedSize(horizontal: false, vertical: true)
                        Color.clear
                    }.allowsHitTesting(false)
                }
            }
            .contentShape(Rectangle())
            .simultaneousGesture(DragGesture(minimumDistance: 24).onEnded { value in
                let delta = value.translation
                guard value.startLocation.x >= 24, abs(delta.width) >= 64,
                      abs(delta.width) > abs(delta.height) * 1.5,
                      !pending, !readingFile, !importing, answering == nil, let swipe else { return }
                let project = session?.Project ?? input.project
                guard let target = host.frame?.swipeTarget(id: id, project: project, left: delta.width < 0) else { return }
                swipe(target, project, input)
            }, including: swipe == nil ? .subviews : .all)
            .overlay(alignment: .topTrailing) {
                if let turn = host.frame?.browserPreviewTurn(in: id), turn != hiddenPreview, let browser {
                    BrowserPIP(client: client, session: id, open: browser) { hiddenPreview = turn }
                        .id(turn).padding(8)
                }
            }
            if let targets = host.frame?.answerTargets(in: id), !targets.isEmpty {
                ScrollView(.horizontal) {
                    HStack {
                        ForEach(targets) { child in
                            Button("回答 · " + child.Title) {
                                answering = child
                                host.subscribe(.session(child.id))
                            }.disabled(pending || host.frame?.Offline == true)
                        }
                    }.padding(.horizontal, Theme.Spacing.gutter)
                }.buttonStyle(.bordered)
            }
            if let question = host.frame?.pendingQuestion(in: id) {
                QuestionForm(prompt: question) { decision in
                    guard !pending, host.frame?.Offline == false else { return }
                    let target = id, connection = client
                    pending = true
                    Task {
                        defer { pending = false }
                        do {
                            try await Task.detached {
                                switch decision {
                                case .answer(let answers):
                                    try connection.answer(target, questionID: question.id, answers: answers)
                                case .stop(let runID):
                                    try connection.stop(target, runID: runID, questionID: question.id)
                                }
                            }.value
                            if host.client === connection { host.problem = "" }
                        } catch {
                            if host.client === connection { host.problem = error.localizedDescription }
                        }
                    }
                }.id(question.id).disabled(pending || host.frame?.Offline != false)
            } else if host.frame?.canCompose(id) == true {
                composer
            }
        }
        .background(Theme.Surface.background)
        .sheet(item: $answering, onDismiss: { host.subscribe(.session(id)) }) { child in
            NavigationStack {
                Group {
                    if host.frame?.SessionID == child.id {
                        Chat(host: host, client: client, id: child.id) { answering = nil }
                            .id(child.id)
                            .browserLinks(client, session: child.id)
                    } else if host.problem.isEmpty {
                        ProgressView("正在打开对话…")
                    }
                }
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) { Button("完成") { answering = nil } }
                }
                .safeAreaInset(edge: .top) {
                    if !host.problem.isEmpty || host.frame?.Offline == true {
                        Button(host.problem.isEmpty ? "连接中断 · 重试" : host.problem + " · 重试") {
                            client.wake()
                            host.subscribe(.session(child.id))
                        }
                    }
                }
            }
        }
        .fileImporter(isPresented: $importing, allowedContentTypes: [.data]) { result in
            readingFile = true
            Task {
                defer { readingFile = false }
                do {
                    let url = try result.get()
                    input.attachment = nil
                    input.attachmentID = nil
                    input.fileName = ""
                    input.attachment = try await Task.detached {
                        let access = url.startAccessingSecurityScopedResource()
                        defer { if access { url.stopAccessingSecurityScopedResource() } }
                        let handle = try FileHandle(forReadingFrom: url)
                        defer { try? handle.close() }
                        let limit = 24 * 1024 * 1024
                        let content = try handle.read(upToCount: limit + 1) ?? Data()
                        guard !content.isEmpty, content.count <= limit else { throw CocoaError(.fileReadTooLarge) }
                        return content
                    }.value
                    input.attachmentID = UUID()
                    input.fileName = url.lastPathComponent
                } catch { host.problem = error.localizedDescription }
            }
        }
        .navigationTitle(session?.Title ?? "新对话")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let browser {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("电脑浏览器", systemImage: "globe") { browser(.current) }
                }
            }
        }
    }
    @ViewBuilder private var conversationPickers: some View {
        Picker("项目", selection: $input.project) {
            Text("默认项目").tag("")
            ForEach(host.frame?.Projects ?? []) { Text($0.Title).tag($0.id) }
        }.onChange(of: input.project) { _, _ in input.model = "" }
        if retry != nil && !catalog.allowsOverride(selectedModel) {
            Text(selectedModel)
        } else if !catalog.Error.isEmpty {
            Text("模型加载失败").foregroundStyle(Theme.Text.destructive)
        } else if catalog.options.isEmpty {
            Text("暂无可用模型")
        } else {
            Picker("模型", selection: Binding(get: { selectedModel }, set: { input.model = $0 })) {
                if selectedModel.isEmpty { Text("选择模型").tag("").disabled(true) }
                ForEach(catalog.options) { Text($0.Title).tag($0.id) }
            }
        }
    }

    private func send(stop: Bool) {
        guard !pending && (stop || !readingFile) else { return }
        let sent = intent, mid = selectedModel, connection = client
        let runID = session?.RunID ?? ""
        let delivery = session?.Status == "working" ? sent.delivery : ""
        let data = input.attachment, name = input.fileName, returnToList = back
        let previous = retry
        pending = true
        Task {
            defer { pending = false }
            var operation = previous
            do {
                if stop {
                    try await Task.detached { try connection.stop(sent.session, runID: runID, questionID: "") }.value
                } else {
                    if operation == nil {
                        let command: HostkitSubmission? = try await Task.detached {
                            try connection.prepareSend(sent.session, projectID: sent.project, modelID: mid,
                                                       text: sent.text, delivery: delivery, runID: runID, name: name, file: data)
                        }.value
                        guard let command else { throw CocoaError(.coderInvalidValue) }
                        operation = PreparedSend(intent: sent, modelID: mid, submission: command)
                    }
                    guard let command = operation?.submission else { return }
                    try await Task.detached { try command.submit() }.value
                    input.unconfirmed = nil
                    if intent == sent && !readingFile && !importing {
                        input.draft = ""
                        input.attachment = nil
                        input.attachmentID = nil
                        input.fileName = ""
                        if sent.session.isEmpty { returnToList() }
                    }
                }
                if host.client === connection { host.problem = "" }
            } catch {
                if !stop { input.unconfirmed = operation?.submission.pending() == true ? operation : nil }
                if host.client === connection { host.problem = error.localizedDescription }
            }
        }
    }

    private var composer: some View {
        let stop = session?.Status == "working" && input.draft.isEmpty && input.attachment == nil
        return VStack(alignment: .leading, spacing: 6) {
            if id.isEmpty {
                ViewThatFits(in: .horizontal) {
                    HStack { conversationPickers }
                    VStack(alignment: .leading, spacing: 4) { conversationPickers }
                }.lineLimit(1).font(.subheadline)
            }
            if input.attachment != nil || session?.Status == "working" {
                HStack {
                    if input.attachment != nil {
                        Button { input.attachment = nil; input.attachmentID = nil; input.fileName = "" } label: {
                            Label(input.fileName, systemImage: "xmark.circle.fill").lineLimit(1)
                        }.disabled(readingFile).accessibilityLabel("移除 " + input.fileName)
                    }
                    if session?.Status == "working" {
                        Button(input.followUp ? "排队" : "插话") { input.followUp.toggle() }.fixedSize()
                    }
                }.font(.subheadline).buttonStyle(.bordered)
            }
            HStack(alignment: .bottom, spacing: 2) {
                Button("附件", systemImage: "plus") { importing = true }
                    .disabled(readingFile)
                    .labelStyle(.iconOnly).buttonStyle(ComposerPressStyle())
                LocalDictation(draft: $input.draft, editing: $editing).id(id)
                Button {
                    send(stop: stop)
                } label: {
                    Image(systemName: stop ? "stop.circle.fill" : retry != nil ? "arrow.clockwise.circle" : "arrow.up.circle.fill")
                        .font(.system(size: 30, weight: .medium))
                        .foregroundStyle(stop ? Theme.Text.primary : Theme.accent)
                        .id(stop).transition(.opacity)
                        .animation(reduced ? nil : Motion.feedback, value: stop)
                }
                .buttonStyle(ComposerPressStyle())
                .accessibilityLabel(stop ? "停止" : retry != nil ? "核对并重试发送" : "发送")
                .disabled(pending || host.frame?.Offline == true || (id.isEmpty && selectedModel.isEmpty) ||
                          (stop ? session?.RunID?.isEmpty != false : readingFile || (input.draft.isEmpty && input.attachment == nil)))
            }
            .modifier(ComposerSurface(focused: editing))
        }
        .padding(.horizontal, Theme.Spacing.gutter)
        .padding(.bottom, 8)
        .readableColumn()
    }
}

struct QuestionForm: View {
    enum Decision {
        case answer(String)
        case stop(String)
    }

    let prompt: Prompt
    let submit: (Decision) -> Void
    @State private var selected: [Int: Set<String>] = [:]
    @State private var notes: [Int: String] = [:]
    var body: some View {
        VStack {
            ScrollView {
                ForEach(prompt.pages.indices, id: \.self) { i in
                    let page = prompt.pages[i]
                    Text(page.question)
                    ForEach(page.options ?? [], id: \.label) { option in
                        let label = option.label
                        let choices = selected[i] ?? []
                        Button((choices.contains(label) ? "✓ " : "") + label) {
                            if choices.contains(label) { selected[i] = choices.subtracting([label]) }
                            else { selected[i] = page.multiSelect ? choices.union([label]) : [label] }
                        }
                    }
                    TextField("补充回答", text: Binding(get: { notes[i] ?? "" }, set: { notes[i] = $0 }))
                }
            }
            HStack {
                if let runID = prompt.stopRunId, !runID.isEmpty {
                    Button { submit(.stop(runID)) } label: {
                        Image(systemName: "stop.circle.fill")
                            .font(.system(size: 30, weight: .medium))
                            .foregroundStyle(Theme.Text.primary)
                            .frame(minWidth: 44, minHeight: 44)
                    }
                    .buttonStyle(ComposerPressStyle())
                    .accessibilityLabel("停止当前任务")
                }
                Button("提交回答") {
                    let payload: [[String: Any]] = prompt.pages.indices.map {
                        ["options": Array(selected[$0] ?? []), "text": notes[$0] ?? ""]
                    }
                    if let data = try? JSONSerialization.data(withJSONObject: payload) {
                        submit(.answer(String(decoding: data, as: UTF8.self)))
                    }
                }.disabled(prompt.pages.indices.contains { (selected[$0] ?? []).isEmpty && (notes[$0] ?? "").isEmpty })
            }
        }.padding().frame(maxHeight: 300)
    }
}
