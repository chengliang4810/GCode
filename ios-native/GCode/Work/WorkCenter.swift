import SwiftUI
import Hostkit

enum WorkEdit {
    case board(EditBoard)
    case legion(EditLegion)
    case memory(EditMemory)

    func send(to client: HostkitClient) throws {
        func json<T: Encodable>(_ value: T) throws -> String {
            String(decoding: try JSONEncoder().encode(value), as: UTF8.self)
        }
        switch self {
        case .board(let command): try client.editBoard(json(command))
        case .legion(let command): try client.editLegion(json(command))
        case .memory(let command): try client.editMemory(json(command))
        }
    }
}

struct WorkCenter: View {
    @ObservedObject var host: Connection
    let client: HostkitClient
    @Environment(\.dismiss) private var dismiss
    @State private var path: [WorkRoute] = []

    private var session: String? { path.last?.sessionID }
    private var offline: Bool { (session == nil ? host.workFrame : host.frame)?.Offline == true }

    var body: some View {
        NavigationStack(path: $path) {
            Group {
                if let frame = host.workFrame {
                    List {
                        NavigationLink(value: WorkRoute.boards) {
                            Label("看板", systemImage: "rectangle.split.3x1")
                        }
                        NavigationLink(value: WorkRoute.legion) {
                            Label("军团", systemImage: "person.3")
                        }
                        if frame.visibleMemory != nil {
                            NavigationLink(value: WorkRoute.memory) {
                                Label("记忆", systemImage: "brain")
                            }
                        }
                    }
                } else if host.problem.isEmpty {
                    ProgressView("正在加载工作台…")
                } else {
                    ContentUnavailableView("无法加载工作台", systemImage: "wifi.exclamationmark")
                }
            }
            .navigationTitle("工作台")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("完成") { dismiss() } }
            }
            .navigationDestination(for: WorkRoute.self) { route in
                WorkPage(route: route, client: client)
            }
        }
        .environmentObject(host)
        .browserLinks(client)
        .safeAreaInset(edge: .top) {
            if !host.problem.isEmpty || offline {
                Button(host.problem.isEmpty ? "连接中断 · 重试" : host.problem + " · 重试") {
                    client.wake()
                    subscribe()
                }
            }
        }
        .onChange(of: session) { _, _ in
            if host.workFrame != nil { subscribe() }
        }
        .onChange(of: host.workFrame?.Memory?.restricted) { _, restricted in
            if restricted == true, path.last == .memory { path.removeLast() }
        }
    }

    private func subscribe() {
        if let session {
            host.workFrame?.Memory = nil
            host.watch(session)
        } else {
            host.watchWork()
        }
    }
}

private struct WorkPage: View {
    let route: WorkRoute
    let client: HostkitClient
    @Environment(\.dismiss) private var dismiss
    @EnvironmentObject private var host: Connection

    var body: some View {
        Group {
            if let frame = host.workFrame {
                switch route {
                case .boards:
                    BoardsPage(frame: frame)
                case .board(let id):
                    if let board = frame.board(id) {
                        BoardPage(board: board, frame: frame)
                    } else { missing }
                case .card(let boardId, let cardId):
                    if let board = frame.board(boardId), let card = board.cards?.first(where: { $0.id == cardId }) {
                        CardPage(board: board, card: card, frame: frame)
                    } else { missing }
                case .legion:
                    LegionPage(frame: frame)
                case .squad(let id):
                    if let squad = frame.Legion?.squads?.first(where: { $0.id == id }) {
                        SquadPage(squad: squad, frame: frame)
                    } else { missing }
                case .operation(let id):
                    if let operation = frame.Legion?.operations?.first(where: { $0.id == id }) {
                        OperationPage(operation: operation, frame: frame)
                    } else { missing }
                case .memory:
                    if let memory = frame.visibleMemory {
                        MemoriesPage(memory: memory, frame: frame)
                    } else if frame.Memory == nil {
                        ProgressView("正在加载记忆…")
                    }
                case .conversation(let id):
                    conversation(id)
                }
            } else if host.problem.isEmpty {
                ProgressView()
            }
        }
        .navigationBarTitleDisplayMode(.inline)
    }

    private var missing: some View {
        ContentUnavailableView("内容已被移除", systemImage: "tray")
    }

    @ViewBuilder private func conversation(_ id: String) -> some View {
        if host.frame?.SessionID != id {
            ProgressView("正在打开对话…")
        } else if host.frame?.Sessions?.contains(where: { $0.id == id }) != true {
            ContentUnavailableView("对话已不可用", systemImage: "bubble.left")
        } else {
            Chat(host: host, client: client, id: id) { dismiss() }
                .browserLinks(client, session: id)
                .id(id)
                .toolbar {
                    ToolbarItem(placement: .topBarTrailing) {
                        NavigationLink("历史") { MessageHistory(client: client, session: id).browserLinks(client, session: id) }
                    }
                }
        }
    }
}

@MainActor
final class WorkSubmit: ObservableObject {
    @Published var busy = false
    @Published var error = ""

    func run(_ command: WorkEdit, on host: Connection, success: @escaping () -> Void = {}) {
        guard !busy else { return }
        guard let client = host.client, host.workFrame?.Offline == false, host.problem.isEmpty else {
            error = "请先重新连接宿主"
            return
        }
        if case .memory = command, host.workFrame?.visibleMemory == nil { return }
        busy = true
        Task {
            defer { busy = false }
            do {
                try await Task.detached { try command.send(to: client) }.value
                if host.client === client { success() }
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}

extension View {
    func workStatus(_ submit: WorkSubmit) -> some View {
        modifier(WorkStatus(submit: submit))
    }
}

private struct WorkStatus: ViewModifier {
    @ObservedObject var submit: WorkSubmit

    func body(content: Content) -> some View {
        content.disabled(submit.busy)
            .overlay {
                if submit.busy {
                    ProgressView("提交中…").padding()
                        .background(Theme.Surface.cell, in: RoundedRectangle(cornerRadius: Theme.Radius.chip))
                }
            }
            .alert("操作失败", isPresented: Binding(
                get: { !submit.error.isEmpty },
                set: { if !$0 { submit.error = "" } }
            )) { Button("好", role: .cancel) {} } message: { Text(submit.error) }
    }
}

struct WorkForm<Content: View>: View {
    let title: String
    var confirm = "保存"
    let command: WorkEdit?
    var saved: () -> Void = {}
    @ViewBuilder let content: () -> Content
    @Environment(\.dismiss) private var dismiss
    @EnvironmentObject private var host: Connection
    @StateObject private var submit = WorkSubmit()

    var body: some View {
        NavigationStack {
            Form { content() }
                .navigationTitle(title)
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                    ToolbarItem(placement: .confirmationAction) {
                        Button(confirm) {
                            if let command { submit.run(command, on: host) { saved(); dismiss() } }
                        }.disabled(command == nil)
                    }
                }
        }
        .workStatus(submit)
        .interactiveDismissDisabled(submit.busy)
    }
}

struct WorkProjectPicker: View {
    let projects: [Entry]
    @Binding var project: String
    var global = false

    var body: some View {
        Picker("项目", selection: $project) {
            if global { Text("全局").tag("") }
            else if project.isEmpty { Text("请选择项目").tag("") }
            ForEach(projects) { row in Text(row.Title).tag(row.id) }
            if !project.isEmpty, !projects.contains(where: { $0.id == project }) {
                Text(project).tag(project)
            }
        }
    }
}

struct WorkAgentPicker: View {
    let frame: Frame
    @Binding var agent: String
    var inherit: String?
    var role: String?

    var body: some View {
        let current = frame.agent(agent)
        Picker("智能体", selection: $agent) {
            if let inherit { Text(inherit).tag("") }
            else if agent.isEmpty { Text("角色默认").tag("").disabled(true) }
            ForEach(frame.agentChoices(for: role)) { row in Text(row.title).tag(row.id) }
            if !agent.isEmpty, current == nil {
                Text(agent).tag(agent)
            } else if current?.supports(role: role) == false {
                Text("请选择可写智能体").tag(agent).disabled(true)
            }
        }
    }
}

struct WorkModelPicker: View {
    let catalog: ModelCatalog
    @Binding var model: String
    var inherit = "默认模型"

    var body: some View {
        Picker(catalog.Error.isEmpty ? "模型" : "模型加载失败", selection: $model) {
            Text(inherit).tag("")
            ForEach(catalog.options) { row in Text(row.Title).tag(row.id) }
            if !catalog.allowsOverride(model) {
                Text("请重新选择模型").tag(model).disabled(true)
            }
        }
    }
}

struct WorkReasoningPicker: View {
    @Binding var level: String

    var body: some View {
        Picker("推理强度", selection: $level) {
            Text("模型默认").tag("")
            Text("关闭").tag("none")
            Text("最低").tag("minimal")
            Text("低").tag("low")
            Text("中").tag("medium")
            Text("高").tag("high")
            Text("超高").tag("xhigh")
            Text("最高").tag("max")
        }
    }
}

struct WorkConversation: View {
    let sessionId: String?
    var title = "打开对话"

    var body: some View {
        if let sessionId, !sessionId.isEmpty {
            NavigationLink(value: WorkRoute.conversation(sessionId)) {
                Label(title, systemImage: "bubble.left.and.bubble.right")
            }
        }
    }
}

struct WorkReport: View {
    let title: String
    let text: String?

    var body: some View {
        if let text, !text.isEmpty {
            Section(title) {
                MarkdownMessage(source: text).textSelection(.enabled)
            }
        }
    }
}

extension String {
    var workTrimmed: String { trimmingCharacters(in: .whitespacesAndNewlines) }
}
