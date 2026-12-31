import SwiftUI
import UIKit
import Hostkit
import Network
import UniformTypeIdentifiers

@main
struct GCodeApp: App {
    @StateObject private var devices = Devices()
    var body: some Scene {
        WindowGroup { DeviceRoot().environmentObject(devices).tint(Theme.Palette.primary) }
    }
}

@MainActor
final class Connection: ObservableObject, Identifiable {
    let id: UUID
    var key: String { "device." + id.uuidString }
    @Published var name: String
    @Published var online = false
    @Published var route: HostAlert?
    weak var devices: Devices?
    var alerts = AlertInbox()
    private(set) var drafts = ChatDrafts<HostkitSubmission>()
    @Published private(set) var watchedSession: String?
    @Published var answers = AnswerPath()
    private(set) var questionDrafts = Prompt.Drafts()
    var visibleSession: String?

    @Published var client: HostkitClient?
    private let monitor = NWPathMonitor()
    private var lastPath: NWPath?
    init(id: UUID, name: String, devices: Devices) {
        self.id = id
        self.name = name
        self.devices = devices
        alerts = AlertInbox(receipts: UserDefaults.standard.stringArray(forKey: key + ".receipts"))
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
        let deviceName = UIDevice.current.model, account = key
        Task {
            defer { busy = false }
            do {
                let host = try await Task.detached {
                    var failure: NSError?
                    guard let result = HostkitConnect(address, code, password, deviceName, saved, &failure) else {
                        throw failure ?? NSError(domain: "GCode", code: 1)
                    }
                    do { if saved.isEmpty { try Keychain.set(result.credential(), for: account) } }
                    catch { result.close(); throw error }
                    return result
                }.value
                if saved.isEmpty, let label = invitationName(address) { name = label }
                client = host
                devices?.paired(self)
            } catch {
                if error.localizedDescription != "pairing-code-invalid" { problem = error.localizedDescription }
                else if let onRejected, !HostkitIsPairingQR(address) { onRejected() }
                else { problem = "配对邀请已失效，请重新扫码。" }
            }
        }
    }

    private var showingWork = false
    private var subscription: MobileSubscription = .alerts
    @Published private(set) var liveSubscription: MobileSubscription?
    var current: Frame? { showingWork ? workFrame : frame }

    func reconnect() {
        client?.wake()
        subscribe(subscription)
    }

    func subscribe(_ target: MobileSubscription) {
        guard let host = client else { return }
        subscription = target
        liveSubscription = nil
        watchedSession = nil
        if target != .memory && target != .alerts { workFrame?.Memory = nil }
        let token: Int64
        switch target {
        case .alerts: token = host.watchAlerts()
        case .session(let id): token = host.watch(id)
        case .work, .memory: token = host.watchWork()
        }
        problem = ""
        revision = token
        Task {
            while revision == token && client === host {
                do {
                    let value = try await Task.detached { () throws -> AlertSnapshot? in
                        let raw = host.next(token)
                        guard !raw.isEmpty else { return nil }
                        return try AlertSnapshot.decode(Data(raw.utf8), lightweight: target == .alerts)
                    }.value
                    guard revision == token, client === host else { return }
                    guard let value else { liveSubscription = nil; online = false; problem = "连接已断开"; return }
                    online = !value.Offline && value.Error.isEmpty
                    if !online { liveSubscription = nil }
                    if !value.Error.isEmpty { problem = value.Error; return }
                    if online { devices?.receive(value.Alerts ?? [], on: self) }
                    guard var value = value.frame else { continue }
                    questionDrafts.receive(value)
                    if target != .memory { value.Memory = nil }
                    switch target {
                    case .alerts: continue
                    case .session(let id):
                        showingWork = false
                        if id.isEmpty { drafts.receiveList(value) }
                        frame = value
                        if watchedSession != id { watchedSession = id }
                    case .work, .memory:
                        showingWork = true
                        workFrame = value
                    }
                    let live = target.accepts(value) ? target : nil
                    if liveSubscription != live { liveSubscription = live }
                } catch {
                    guard revision == token, client === host else { return }
                    liveSubscription = nil
                    online = false
                    problem = error.localizedDescription
                    return
                }
            }
        }
    }

    func forget() {
        client?.close()
        client = nil
        liveSubscription = nil
        frame = nil
        workFrame = nil
        watchedSession = nil
        answers = AnswerPath()
        questionDrafts = Prompt.Drafts()
        visibleSession = nil
        drafts = ChatDrafts()
        problem = ""
        Keychain.remove(key)
        UserDefaults.standard.removeObject(forKey: key + ".receipts")
    }
}

private struct ComputerControlKey: EnvironmentKey {
    static let defaultValue = false
}

extension EnvironmentValues {
    var canControlComputer: Bool {
        get { self[ComputerControlKey.self] }
        set { self[ComputerControlKey.self] = newValue }
    }
}

struct HostView: View {
    @ObservedObject var host: Connection
    @EnvironmentObject private var devices: Devices
    @State private var legion = false
    @State private var scanning = false
    @State private var manual = false
    @State private var address = ""
    @State private var code = ""
    @State private var password = ""
    @State private var selected: ChatDrafts<HostkitSubmission>.Page?
    @State private var showingHistory = false
    @Binding var tab: MobileTab
    @State private var workPath: [WorkRoute] = []
    @State private var memory = false

    private var baseSubscription: MobileSubscription {
        if devices.active != host.id || scenePhase == .background { return .alerts }
        return tab.subscription(chat: selected?.input.session, path: workPath, memory: memory)
    }

    private var subscription: MobileSubscription {
        host.answers.subscription(in: tab, over: baseSubscription)
    }

    private var visibleSession: String? {
        if !screen, tab == .chats || tab == .work, case .session(let id) = subscription { return id }
        return nil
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
    private var canEditThreads: Bool {
        devices.active == host.id && host.liveSubscription == .session("") && host.frame?.CanControl == true
    }

    private func pin(_ row: Entry, on client: HostkitClient) {
        guard canEditThreads, pendingPins[row.id] == nil else { return }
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
        guard canEditThreads else { return }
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
                        let threads = host.frame?.threads(archived: archived, query: query) ?? []
                        List(threads) { item in
                            let row = item.row
                            let pinned = pendingPins[row.id]?.value ?? row.Pinned
                            Button { selected = host.drafts.page(row.id) } label: {
                                ThreadRow(item: item, pinned: pinned, draft: host.drafts.hasDraft(in: row.id))
                            }.foregroundStyle(.primary)
                            .animation(reduced ? nil : Motion.feedback, value: pinned)
                            .swipeActions(edge: .trailing, allowsFullSwipe: false) {
                                if canEditThreads {
                                    Button { deleting = row } label: {
                                        Label("删除", systemImage: "trash")
                                    }.tint(Theme.Text.destructive)
                                    Button { change { try client.archive(row.id, enabled: !row.Archived) } } label: {
                                        Label(row.Archived ? "恢复" : "归档", systemImage: row.Archived ? "tray.and.arrow.up" : "archivebox")
                                    }.tint(Theme.accent)
                                }
                            }
                            .contextMenu {
                                if canEditThreads {
                                    Button("重命名") { title = row.Title; renaming = row }
                                    Button(pinned ? "取消置顶" : "置顶") { pin(row, on: client) }
                                        .disabled(pendingPins[row.id] != nil)
                                    Button(row.Archived ? "恢复" : "归档") { change { try client.archive(row.id, enabled: !row.Archived) } }
                                    Button("删除", role: .destructive) { deleting = row }
                                }
                            }
                        }
                        .animation(reduced ? nil : Motion.reveal, value: threads.map(\.id))
                        .onReceive(host.$frame) { frame in
                            guard !pendingPins.isEmpty else { return }
                            pendingPins = pendingPins.filter { id, intent in
                                guard let row = frame?.mainThreads.first(where: { $0.id == id }) else { return false }
                                return row.Pinned != intent.value
                            }
                        }
                        .searchable(text: $query, prompt: archived ? "搜索已归档会话或项目" : "搜索会话或项目")
                        .overlay {
                            if threads.isEmpty, !query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                                ContentUnavailableView.search(text: query)
                            }
                        }
                        .confirmDeletion("永久删除「" + (deleting?.Title ?? "") + "」？", isPresented: Binding(
                            get: { deleting != nil }, set: { if !$0 { deleting = nil } }
                        ), message: "会话及其消息将被永久删除，此操作无法撤销。") { [deleting] in
                            guard canEditThreads, let id = deleting?.id, host.frame?.mainThreads.contains(where: { $0.id == id }) == true else { return }
                            Task {
                                do {
                                    try await Task.detached { try client.deleteSession(id) }.value
                                    if host.client === client { host.drafts.removeSession(id) }
                                } catch {
                                    if host.client === client { host.problem = error.localizedDescription }
                                }
                            }
                        }
                        .alert("重命名", isPresented: Binding(get: { renaming != nil }, set: { if !$0 { renaming = nil } }), presenting: renaming) { row in
                            TextField("会话标题", text: $title)
                            Button("保存") { let name = title; change { try client.rename(row.id, title: name) } }
                                .disabled(!canEditThreads || title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                            Button("取消", role: .cancel) {}
                        }
                        .navigationTitle(archived ? "已归档" : "对话")
                        .navigationBarTitleDisplayMode(.inline)
                        .toolbar {
                            ToolbarItem(placement: .principal) { DeviceBar(host: host) }
                            ToolbarItem(placement: .topBarLeading) {
                                Button(archived ? "返回当前会话" : "已归档", systemImage: archived ? "archivebox.fill" : "archivebox") {
                                    archived.toggle()
                                }.labelStyle(.iconOnly)
                                    .accessibilityValue(archived ? "已归档" : "当前会话")
                            }
                            if host.frame?.CanControl == true {
                                ToolbarItem(placement: .topBarTrailing) {
                                    Button { selected = host.drafts.page("") } label: {
                                        Label("新对话", systemImage: "square.and.pencil")
                                    }
                                }
                            }
                        }
                        .navigationDestination(isPresented: Binding(
                            get: { selected != nil }, set: { if !$0 { selected = nil } }
                        )) {
                            if let page = selected {
                                let id = page.input.session
                                Chat(host: host, client: client, tab: .chats, input: page.input, swipe: { target, project in
                                    guard selected?.id == page.id else { return }
                                    if target.isEmpty { host.drafts.open(project: project) }
                                    selected = host.drafts.page(target)
                                }) {
                                    if selected?.id == page.id { selected = nil }
                                }
                                .browserLinks(client, session: id)
                                .id(page.id)
                                .toolbar(id.isEmpty ? .hidden : .visible, for: .tabBar)
                                .toolbar {
                                    if !id.isEmpty {
                                        ToolbarItem(placement: .topBarTrailing) {
                                            Button("历史") { showingHistory = true }
                                        }
                                    }
                                }
                                .navigationDestination(isPresented: $showingHistory) {
                                    MessageHistory(client: client, session: id).browserLinks(client, session: id)
                                }
                            }
                        }
                    }
                    .tabItem { Label("对话", systemImage: "bubble.left.and.bubble.right") }
                    .tag(MobileTab.chats)

                    WorkCenter(host: host, client: client, path: $workPath, legion: $legion)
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

                    NavigationStack {
                        if host.frame?.CanControl == true {
                            Terminals(host: host, client: client)
                        } else if host.frame == nil {
                            ProgressView()
                        } else {
                            ContentUnavailableView("终端不可用", systemImage: "terminal",
                                description: Text("当前设备只有读取权限。"))
                        }
                    }
                        .tabItem { Label("终端", systemImage: "terminal") }
                        .tag(MobileTab.terminals)

                    profile(client)
                        .tabItem { Label("我的", systemImage: "person.circle") }
                        .tag(MobileTab.profile)
                }
                .environment(\.canControlComputer, host.liveSubscription == subscription && host.current?.CanControl == true)
                .fullScreenCover(isPresented: $screen) { RemoteDesktop(client: client) }
                .onChange(of: subscription, initial: true) { _, target in host.subscribe(target) }
                .onChange(of: visibleSession, initial: true) { _, id in host.visibleSession = id }
                .onChange(of: host.route, initial: true) { _, alert in
                    guard let alert else { return }
                    host.route = nil
                    host.answers = AnswerPath()
                    screen = false
                    showingHistory = false
                    switch alert.destination {
                    case .conversation(let id):
                        tab = .chats
                        if selected?.input.session != id { selected = host.drafts.page(id) }
                        selected?.input.readLatest()
                    case .operation: tab = .work; legion = true; workPath = [alert.destination]
                    default: tab = .work; legion = false; workPath = [alert.destination]
                    }
                }
                .onChange(of: host.current?.CanManageMemory) { _, allowed in
                    if allowed == false { memory = false }
                }
                .onChange(of: host.current?.CanControl) { _, allowed in
                    if allowed == false { screen = false; deleting = nil; renaming = nil }
                }
                .modifier(HostProblem(host: host, active: !screen && baseSubscription != .alerts && subscription == baseSubscription))
            } else {
                NavigationStack {
                    if devices.pairing == host.id { pairing }
                    else if host.busy { ProgressView("正在连接…") }
                    else {
                        Button("重试连接") {
                            guard let saved = Keychain.get(host.key) else { host.problem = "无法读取配对凭据"; return }
                            host.connect("", "", "", saved: saved)
                        }
                    }
                }
                    .alert("连接失败", isPresented: Binding(
                        get: { devices.active == host.id && !scanning && !host.problem.isEmpty },
                        set: { if !$0 { host.problem = "" } }
                    )) {
                        Button("好") { host.problem = "" }
                    } message: {
                        Text(host.problem)
                    }
            }
        }
        .safeAreaInset(edge: .top, spacing: 0) {
            if devices.active == host.id, devices.hosts.count > 1 || devices.pairing == nil,
               host.client == nil || tab != .chats || selected != nil {
                DeviceBar(host: host)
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
        .onChange(of: devices.invitation, initial: true) { _, link in
            guard let link, devices.active == host.id, host.client == nil else { return }
            address = link
            manual = true
            devices.invitation = nil
        }
        .onChange(of: scenePhase) { _, phase in if phase == .active { host.client?.wake() } }
        .onChange(of: devices.active) { _, active in
            if active != host.id { screen = false; scanning = false; host.answers = AnswerPath() }
        }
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
                                            devices.remove(host)
                                        }
                                        Button("取消", role: .cancel) {}
                                    }
                            }
                        }.navigationTitle("设备管理")
                    } label: {
                        LabeledContent {
                            Text(host.online ? "已连接" : "离线")
                        } label: {
                            Label("当前电脑", systemImage: "desktopcomputer")
                        }
                    }
                    NavigationLink { NotificationSettings() } label: { Label("通知", systemImage: "bell") }
                    if host.current?.CanControl == true {
                        Button { if host.liveSubscription == subscription { screen = true } } label: {
                            Label("远程桌面", systemImage: "display.2")
                        }.disabled(host.liveSubscription != subscription)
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
            Text("连接电脑").font(.largeTitle.bold())
            Text("在电脑端 GCode 打开「设置 → 设备」，点「配对新设备」。")
                .foregroundStyle(Theme.Palette.foreground2)
                .multilineTextAlignment(.center)
                .fixedSize(horizontal: false, vertical: true)
            Spacer()
            ZStack {
                Text("正在连接…").hidden()
                if host.busy { ProgressView("正在连接…") }
            }
            Button { host.problem = ""; scanning = true } label: {
                Label("扫描二维码",systemImage: "qrcode.viewfinder").font(.headline)
                    .frame(maxWidth: .infinity, minHeight: 44).foregroundStyle(Theme.Palette.primaryForeground)
            }.buttonStyle(.borderedProminent).buttonBorderShape(.roundedRectangle(radius: Theme.Radius.chip))
            Button("粘贴配对链接或手动连接") { manual = true; host.problem = "" }
                .buttonStyle(ComposerPressStyle())
                .multilineTextAlignment(.center)
                .padding(.bottom, 24)
        }.padding(.horizontal, 24)
    }
}

struct Chat: View {
    @ObservedObject var host: Connection
    @EnvironmentObject private var devices: Devices
    let client: HostkitClient
    let tab: MobileTab
    @Bindable var input: ChatInput<HostkitSubmission>
    var swipe: ((String, String) -> Void)? = nil
    let back: () -> Void
    @State private var importing = false
    @State private var switchingProject: String?
    @State private var reviewing: PreparedSend<HostkitSubmission>?
    @State private var editingQueue: Message?
    @State private var picture: PictureSelection?
    private var answering: AnswerPath.Page? { host.answers.sheet(in: tab, for: id) }
    private var projection: Frame? { answering?.parent ?? host.frame }

    private func closeAnswer() {
        if let parent = host.answers.close(in: tab, for: id) {
            host.frame = parent
        }
    }

    @FocusState private var editing: Bool
    @Environment(\.computerBrowser) private var browser
    @State private var hiddenPreview: String?
    private var id: String { input.session }
    private var session: Entry? { projection?.Sessions?.first { $0.id == id } }
    private var catalog: ModelCatalog { host.frame?.catalog(input.project) ?? .unavailable }
    private var current: Bool {
        devices.active == host.id && host.client === client && host.watchedSession == id
            && devices.tab == tab && answering == nil
            && (!id.isEmpty || host.drafts.current === input)
    }
    private var live: Bool { current && host.liveSubscription == .session(id) && host.frame?.SessionID == id }
    private var selectedModel: String { input.retry?.modelID ?? (id.isEmpty ? catalog.selection(input.model) : "") }
    private var messages: [Message] { projection?.SessionID == id ? projection?.Messages ?? [] : [] }

    var body: some View {
        let rows = messages
        let queued = rows.filter { $0.Role == "queue" }
        VStack(spacing: 6) {
            ScrollView {
                LazyVStack(spacing: Theme.Spacing.messageGap) {
                    ForEach(rows, id: \.readingAnchor) { item in
                        if item.Role == "queue" {
                            QueueCard(host: host, client: client, session: id, runID: session?.RunID, pauseID: session?.QueuePauseID,
                                      item: item, queue: queued, canManage: projection?.canCompose(id) == true,
                                      live: live, edit: { editingQueue = item })
                        } else if item.Role == "user" {
                            VStack(alignment: .leading) {
                                if !item.Text.isEmpty { LinkedText(item.Text) }
                                MessageAttachments(item: item)
                            }
                                .font(.message).foregroundStyle(Theme.Bubble.userText).textSelection(.enabled)
                                .padding(12).background(Theme.Bubble.user, in: RoundedRectangle(cornerRadius: Theme.Radius.bubble, style: .continuous))
                                .containerRelativeFrame(.horizontal, alignment: .trailing) { width, _ in
                                    max(0, min(width, Theme.Spacing.readable) - Theme.Spacing.gutter * 2) * 0.85
                                }
                                .frame(maxWidth: .infinity, alignment: .trailing)
                        } else {
                            MessageContent(client: client, item: item, preview: { picture = $0 }).textSelection(.enabled)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                    }
                    if let latest = rows.last {
                        Color.clear.frame(height: 1).accessibilityHidden(true).id(ReadingAnchor.end(latest.id))
                    }
                }
                .scrollTargetLayout()
                .padding([.horizontal, .top], Theme.Spacing.gutter).readableColumn()
            }
            .defaultScrollAnchor(.bottom)
            .picturePreview($picture, client: client, session: id, rows: rows)
            .scrollPosition(id: Binding<ReadingAnchor?>(
                get: { input.readingTarget(in: rows) },
                set: { row in
                    guard current, host.frame?.SessionID == id else { return }
                    input.recordReading(row, in: rows)
                }
            ), anchor: .bottom)
            .overlay {
                if rows.isEmpty && (id.isEmpty || projection?.SessionID == id) {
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
                      !input.busy, !importing, answering == nil, let swipe else { return }
                let project = session?.Project ?? input.project
                guard let target = host.frame?.swipeTarget(id: id, project: project, left: delta.width < 0) else { return }
                swipe(target, project)
            }, including: swipe == nil ? .subviews : .all)
            .overlay(alignment: .topTrailing) {
                if let turn = host.frame?.browserPreviewTurn(in: id), turn != hiddenPreview, let browser {
                    BrowserPIP(client: client, session: id, open: browser) { hiddenPreview = turn }
                        .id(turn).padding(8)
                }
            }
            .overlay(alignment: .bottomTrailing) {
                if case .message? = input.readingTarget(in: rows) {
                    ScrollToLatestButton { input.readLatest() }.padding(8)
                }
            }
            if let targets = projection?.answerTargets(in: id), !targets.isEmpty {
                ScrollView(.horizontal) {
                    HStack {
                        ForEach(targets) { child in
                            Button("回答 · " + child.Title) {
                                guard live, !input.busy, let frame = host.frame else { return }
                                host.answers.open(child.id, in: tab, from: frame)
                            }.disabled(input.busy || !live)
                        }
                    }.padding(.horizontal, Theme.Spacing.gutter)
                }.buttonStyle(.bordered)
            }
            if let question = projection?.pendingQuestion(in: id) {
                if let draft = host.questionDrafts[id], draft.id == question.id {
                    QuestionForm(draft: draft, stopRunID: question.stopRunId) { decision in
                        guard !input.busy, live, host.questionDrafts[id] === draft,
                              host.frame?.pendingQuestion(in: id)?.id == question.id else { return }
                        let target = id, connection = client, page = input, drafts = host.questionDrafts
                        page.pending = true
                        Task {
                            defer { page.pending = false }
                            do {
                                try await Task.detached {
                                    switch decision {
                                    case .answer(let answers):
                                        try connection.answer(target, questionID: question.id, answers: answers)
                                    case .stop(let runID):
                                        try connection.stop(target, runID: runID, questionID: question.id)
                                    }
                                }.value
                                drafts.finish(target, id: question.id)
                            } catch {
                                page.problem = error.localizedDescription
                            }
                        }
                    }.id(ObjectIdentifier(draft)).disabled(input.busy || !live)
                }
            } else if projection?.canCompose(id) == true {
                composer
            }
        }
        .background(Theme.Surface.background)
        .sheet(item: $editingQueue) { item in
            QueueEditor(host: host, client: client, session: id, item: item)
        }
        .sheet(item: Binding(get: { answering }, set: { if $0 == nil { closeAnswer() } })) { child in
            NavigationStack {
                Group {
                    if host.frame?.SessionID == child.id || host.answers.sheet(in: tab, for: child.id) != nil {
                        Chat(host: host, client: client, tab: tab, input: host.drafts.session(child.id), back: closeAnswer)
                            .id(child.id)
                            .browserLinks(client, session: child.id)
                    } else if host.problem.isEmpty {
                        ProgressView("正在打开对话…")
                    }
                }
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        if !host.online { ReconnectButton(host: host) }
                    }
                    ToolbarItem(placement: .confirmationAction) { Button("完成", action: closeAnswer) }
                }
                .modifier(HostProblem(host: host, active: devices.active == host.id && devices.tab == tab &&
                    host.answers.sheet(in: tab, for: child.id) == nil))
            }
        }
        .fileImporter(isPresented: $importing, allowedContentTypes: [.data]) { [input] result in
            input.readingFile = true
            Task {
                defer { input.readingFile = false }
                do {
                    let url = try result.get()
                    input.attachment = try await Task.detached { try ChatAttachment.read(from: url) }.value
                } catch { input.problem = error.localizedDescription }
            }
        }
        .alert("操作失败", isPresented: Binding(
            get: { current && !input.problem.isEmpty },
            set: { if !$0 { input.problem = "" } }
        )) { Button("好", role: .cancel) {} } message: { Text(input.problem) }
        .alert("发送结果待确认", isPresented: Binding(
            get: { current && reviewing != nil },
            set: { if !$0 { reviewing = nil } }
        ), presenting: reviewing) { original in
            Button("核对并重试") {
                guard input.unconfirmed?.id == original.id else { return }
                submit(.retry)
            }.disabled(!live || input.busy)
            Button("已确认收到", role: .destructive) {
                guard current, !input.busy, input.unconfirmed?.id == original.id else { return }
                _ = input.confirm(original.intent)
            }
            Button("稍后", role: .cancel) {}
        } message: { original in
            Text(original.reviewText)
        }
        .alert("保留当前草稿并切换项目？", isPresented: Binding(
            get: { switchingProject != nil }, set: { if !$0 { switchingProject = nil } }
        ), presenting: switchingProject) { project in
            Button("切换项目") { swipe?("", project) }
            Button("取消", role: .cancel) {}
        } message: { _ in
            Text(input.unconfirmed == nil ? "目标项目已有草稿。切回当前项目可继续编辑这份草稿。" : "发送结果未确认。切回当前项目可核对原稿。")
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
        Picker("项目", selection: Binding(get: { input.project }, set: { project in
            guard !input.busy, !importing, input === host.drafts.current else { return }
            if !host.drafts.selectProject(project, for: input) {
                if input.hasDraft { switchingProject = project }
                else { swipe?("", project) }
            }
        })) {
            Text("默认项目").tag("")
            ForEach(host.frame?.Projects ?? []) { Text($0.Title).tag($0.id) }
        }
        if input.retry != nil && !catalog.allowsOverride(selectedModel) {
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

    private func stop(_ runID: String) {
        guard live, input.stopTarget(in: host.frame) == runID else { return }
        let page = input, target = id, connection = client
        page.stopping = true
        Task {
            defer { page.stopping = false }
            do {
                try await Task.detached { try connection.stop(target, runID: runID, questionID: "") }.value
            } catch { page.problem = error.localizedDescription }
        }
    }

    private func submit(_ action: ComposerAction) {
        guard live, !importing, input.begin(action, in: host.frame) else { return }
        let page = input, target = id, connection = client
        if case .resume(let runID) = action {
            Task {
                defer { page.pending = false }
                do {
                    try await Task.detached { try connection.resume(target, runID: runID) }.value
                } catch { page.problem = error.localizedDescription }
            }
            return
        }

        let previous = input.unconfirmed
        let sent = previous?.intent ?? input.intent, file = input.attachment, returnToList = back
        Task {
            defer { page.pending = false }
            var operation = previous
            do {
                if case .send(_, let mid, let run) = action {
                    let delivery = run == nil ? "" : sent.delivery
                    let command: HostkitSubmission? = try await Task.detached {
                        try connection.prepareSend(sent.session, projectID: sent.project, modelID: mid,
                                                   text: sent.text, delivery: delivery, runID: run ?? "",
                                                   name: file?.name ?? "", file: file?.data)
                    }.value
                    guard let command else { throw CocoaError(.coderInvalidValue) }
                    operation = PreparedSend(intent: sent, modelID: mid, submission: command)
                }
                guard let command = operation?.submission else { return }
                try await Task.detached { try command.submit() }.value
                if page.confirm(sent), sent.session.isEmpty, host.client === connection {
                    returnToList()
                }
            } catch {
                if let operation {
                    page.unconfirmed = operation.submission.pending() ? operation : nil
                }
                if let original = page.unconfirmed, current {
                    editing = false
                    reviewing = original
                } else {
                    page.problem = error.localizedDescription
                }
            }
        }
    }

    @ViewBuilder private func actionButton(_ action: ComposerAction) -> some View {
        switch action {
        case .resume:
            ComposerButton(title: "继续执行", symbol: "play.circle.fill") { submit(action) }
        case .retry:
            ComposerButton(title: "核对并重试发送", symbol: "arrow.clockwise.circle") {
                editing = false
                reviewing = input.unconfirmed
            }
        case .send(_, let model, let run):
            let delivery = input.followUp ? "排队" : "插话"
            ComposerButton(title: run == nil ? "发送" : delivery, symbol: "arrow.up.circle.fill") {
                submit(action)
            }.disabled(!input.hasInput || (id.isEmpty && model.isEmpty) || run == "")
        }
    }

    private func attachmentButton(_ file: ChatAttachment) -> some View {
        Button { input.attachment = nil } label: {
            Label(file.name, systemImage: "xmark.circle.fill").lineLimit(1).truncationMode(.middle)
        }
        .font(.subheadline).buttonStyle(ComposerPressStyle())
        .disabled(input.busy).accessibilityLabel("移除 " + file.name)
    }

    private var deliveryControls: some View {
        let runID = input.stopTarget(in: host.frame)
        return HStack {
            Picker("发送方式", selection: $input.followUp) {
                Text("插话").tag(false)
                Text("排队").tag(true)
            }.pickerStyle(.segmented).disabled(input.pending)
            ComposerButton(title: "停止当前任务", symbol: "stop.circle.fill") {
                if let runID { stop(runID) }
            }.disabled(!live || runID == nil)
        }
    }

    private var composer: some View {
        VStack(alignment: .leading, spacing: 6) {
            if id.isEmpty {
                ViewThatFits(in: .horizontal) {
                    HStack { conversationPickers }
                    VStack(alignment: .leading, spacing: 4) { conversationPickers }
                }.lineLimit(1).font(.subheadline).disabled(input.busy || importing)
            }
            if session?.Status == "working" {
                if let file = input.attachment {
                    ViewThatFits(in: .horizontal) {
                        HStack {
                            attachmentButton(file)
                            Spacer()
                            deliveryControls.fixedSize(horizontal: true, vertical: false)
                        }
                        VStack(alignment: .leading, spacing: 6) {
                            attachmentButton(file)
                            deliveryControls
                        }
                    }
                } else {
                    deliveryControls
                }
            } else if let file = input.attachment {
                attachmentButton(file)
            }
            HStack(alignment: .bottom, spacing: 2) {
                Button("附件", systemImage: "plus") { importing = true }
                    .disabled(input.busy)
                    .labelStyle(.iconOnly).buttonStyle(ComposerPressStyle())
                LocalDictation(draft: $input.draft, editing: $editing).id(id)
                actionButton(input.action(in: live ? host.frame : nil))
                    .disabled(input.busy || importing || !live)
            }
            .modifier(ComposerSurface(focused: editing))
        }
        .padding(.horizontal, Theme.Spacing.gutter)
        .padding(.bottom, 8)
        .readableColumn()
    }
}
