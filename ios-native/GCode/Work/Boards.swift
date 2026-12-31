import SwiftUI

private extension BoardColumn {
    var title: String {
        switch self {
        case .todo: "待办"
        case .doing: "执行中"
        case .review: "待验收"
        case .done: "已完成"
        }
    }

    var symbol: String {
        switch self {
        case .todo: "circle"
        case .doing: "play.circle"
        case .review: "checklist"
        case .done: "checkmark.circle.fill"
        }
    }
}

struct BoardsPage: View {
    let frame: Frame
    let active: Bool
    @EnvironmentObject private var host: Connection
    @State private var creating = false

    var body: some View {
        List(frame.Boards ?? []) { board in
            NavigationLink(value: WorkRoute.board(board.id)) {
                VStack(alignment: .leading, spacing: 5) {
                    Text(board.name).font(.headline)
                    Text(frame.projectTitle(board.projectId)).font(.subheadline).foregroundStyle(.secondary)
                    HStack {
                        ForEach(BoardColumn.allCases, id: \.self) { column in
                            let count = (board.cards ?? []).filter { $0.column == column }.count
                            Label("\(count)", systemImage: column.symbol)
                                .numberMotion(count)
                                .accessibilityLabel("\(column.title) \(count)")
                                .foregroundStyle(column == .review && count > 0 ? Theme.Status.waiting : Theme.Text.secondary)
                        }
                    }.font(.caption.monospacedDigit())
                }
            }
        }
        .overlay {
            if host.canEditWork && (frame.Projects ?? []).isEmpty && (frame.Boards ?? []).isEmpty {
                ContentUnavailableView("请先在电脑上添加项目", systemImage: "folder")
            } else if (frame.Boards ?? []).isEmpty {
                ContentUnavailableView("暂无看板", systemImage: "rectangle.split.3x1")
            }
        }
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                if active && host.canEditWork {
                    Button { creating = true } label: { Label("新建看板", systemImage: "plus") }
                        .disabled((frame.Projects ?? []).isEmpty)
                }
            }
        }
        .sheet(isPresented: $creating) {
            BoardEditor(frame: frame, board: nil)
        }
        .onChange(of: frame.CanControl) { _, allowed in
            if !allowed { creating = false }
        }
    }
}

struct BoardPage: View {
    let board: Board
    let frame: Frame
    @EnvironmentObject private var host: Connection
    @Environment(\.dismiss) private var dismiss
    @StateObject private var submit = WorkSubmit()
    @State private var adding = false
    @State private var editing = false
    @State private var deleting = false

    var body: some View {
        List {
            Section {
                LabeledContent("项目", value: frame.projectTitle(board.projectId))
                LabeledContent(board.autoRun ? "自动投放" : "手动投放", value: "执行中 \(board.running) / \(board.parallel)")
                    .numberMotion(board.running)
                if board.autoRun, let pause = board.pause, !pause.isEmpty {
                    LabeledContent("暂停时段", value: pause)
                }
            }
            ForEach(BoardColumn.allCases, id: \.self) { column in
                let cards = (board.cards ?? []).filter { $0.column == column }
                Section {
                    if cards.isEmpty {
                        if column == .todo && host.canEditWork {
                            Button("添加任务卡") { adding = true }
                        } else {
                            Text("暂无任务").foregroundStyle(.secondary)
                        }
                    }
                    ForEach(cards) { card in
                        NavigationLink(value: WorkRoute.card(board.id, card.id)) {
                            CardRow(card: card)
                        }
                        .contextMenu {
                            if host.canEditWork, let index = cards.firstIndex(where: { $0.id == card.id }) {
                                if index > 0 { Button("上移") { reorder(card, index - 1) } }
                                if index + 1 < cards.count { Button("下移") { reorder(card, index + 1) } }
                            }
                        }
                    }
                } header: {
                    Label("\(column.title) · \(cards.count)", systemImage: column.symbol).numberMotion(cards.count)
                }
            }
        }
        .navigationTitle(board.name)
        .toolbar {
            if host.canEditWork {
                Menu {
                    Button("编辑看板") { editing = true }
                    Button("删除看板", role: .destructive) { deleting = true }.disabled(board.running > 0)
                } label: { Label("看板设置", systemImage: "ellipsis.circle") }
                Button { adding = true } label: { Label("添加任务卡", systemImage: "plus") }
            }
        }
        .sheet(isPresented: $editing) { BoardEditor(frame: frame, board: board) }
        .sheet(isPresented: $adding) { CardEditor(frame: frame, board: board, card: nil) }
        .confirmDeletion("删除「\(board.name)」及其所有任务卡？", isPresented: $deleting, message: "已有对话会保留。") {
            submit.run(.board(EditBoard(action: .deleteBoard, boardId: board.id)), on: host) { dismiss() }
        }
        .onChange(of: frame.CanControl) { _, allowed in
            if !allowed {
                editing = false
                adding = false
                deleting = false
            }
        }
        .workStatus(submit)
    }

    private func reorder(_ card: BoardCard, _ index: Int) {
        submit.run(.board(EditBoard(action: .moveCard, boardId: board.id, cardId: card.id,
                                   column: card.column, index: index)), on: host)
    }
}

private struct CardRow: View {
    let card: BoardCard

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(card.title).font(.headline).lineLimit(2)
            if card.needsYou == true {
                Label("等待你回复", systemImage: "questionmark.bubble").foregroundStyle(Theme.Status.waiting)
            }
            if let error = card.error, !error.isEmpty {
                Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(Theme.Status.failed).lineLimit(3)
            } else if let detail = card.column == .todo ? (card.feedback ?? card.body) : (card.result ?? card.body) {
                Text(verbatim: detail).font(.subheadline).foregroundStyle(.secondary).lineLimit(3)
            }
        }
    }
}

struct CardPage: View {
    let board: Board
    let card: BoardCard
    let frame: Frame
    @EnvironmentObject private var host: Connection
    @Environment(\.dismiss) private var dismiss
    @StateObject private var submit = WorkSubmit()
    @State private var editing = false
    @State private var deleting = false
    @State private var rejecting = false

    var body: some View {
        List {
            Section {
                Text(verbatim: card.title).font(.headline).textSelection(.enabled)
                if let body = card.body, !body.isEmpty { Text(verbatim: body).textSelection(.enabled) }
                if let error = card.error, !error.isEmpty {
                    Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(Theme.Status.failed)
                        .textSelection(.enabled)
                }
                WorkConversation(sessionId: card.sessionId, title: host.canEditWork && card.needsYou == true ? "打开对话并回复" : "打开对话")
            } header: { Label(card.column.title, systemImage: card.column.symbol) }
            WorkReport(title: "执行结果", text: card.result)
            WorkReport(title: "验收反馈", text: card.feedback)
            if host.canEditWork { actions }
            if let history = card.history, !history.isEmpty {
                Section("任务记录") {
                    ForEach(history.indices.reversed(), id: \.self) { index in
                        let event = history[index]
                        let label = event.note ?? event.column.title
                        if let session = event.sessionId, !session.isEmpty {
                            WorkConversation(sessionId: session, title: label)
                        } else {
                            Label(label, systemImage: event.column.symbol)
                        }
                    }
                }
            }
        }
        .navigationTitle("任务卡")
        .toolbar {
            if host.canEditWork && card.column != .doing {
                Menu {
                    Button("编辑任务卡") { editing = true }
                    Button("删除任务卡", role: .destructive) { deleting = true }
                } label: { Label("任务卡设置", systemImage: "ellipsis.circle") }
            }
        }
        .sheet(isPresented: $editing) { CardEditor(frame: frame, board: board, card: card) }
        .sheet(isPresented: $rejecting) { CardFeedback(board: board, card: card) }
        .confirmDeletion("删除任务卡「\(card.title)」？", isPresented: $deleting, message: "已有对话会保留。") {
            submit.run(.board(EditBoard(action: .deleteCard, boardId: board.id, cardId: card.id)), on: host) {
                dismiss()
            }
        }
        .onChange(of: frame.CanControl) { _, allowed in
            if !allowed {
                editing = false
                rejecting = false
                deleting = false
            }
        }
        .workStatus(submit)
    }

    @ViewBuilder private var actions: some View {
        switch card.column {
        case .todo:
            Section {
                Button { run(.startCard) } label: {
                    Label(board.running < board.parallel ? "开始执行" : "执行名额已满", systemImage: "play")
                }.disabled(board.running >= board.parallel)
            }
        case .doing: EmptyView()
        case .review:
            Section {
                Button { run(.acceptCard) } label: { Label("验收通过", systemImage: "checkmark.circle") }
                Button { rejecting = true } label: { Label("打回修改", systemImage: "arrow.uturn.backward") }
            }
        case .done:
            Section {
                Button("重新验收") { run(.moveCard, to: .review) }
                Button("移回待办") { run(.moveCard, to: .todo) }
            }
        }
    }

    private func run(_ action: EditBoard.Action, to column: BoardColumn? = nil) {
        submit.run(.board(EditBoard(action: action, boardId: board.id, cardId: card.id, column: column)), on: host)
    }
}

private struct BoardEditor: View {
    let frame: Frame
    @State private var draft: EditBoard.Settings

    init(frame: Frame, board: Board?) {
        self.frame = frame
        _draft = State(initialValue: EditBoard.Settings(board: board, defaultProjectId: frame.Projects?.first?.id ?? ""))
    }

    var body: some View {
        let catalog = frame.catalog(draft.projectId)
        let valid = !draft.name.workTrimmed.isEmpty && frame.Projects?.contains(where: { $0.id == draft.projectId }) == true &&
            catalog.allowsOverride(draft.modelId)
        WorkForm(title: draft.id.isEmpty ? "新建看板" : "编辑看板",
                 command: valid ? .board(EditBoard(action: .saveBoard, board: draft)) : nil) {
            Section {
                TextField("看板名称", text: $draft.name)
                WorkProjectPicker(projects: frame.Projects ?? [], project: $draft.projectId)
                    .disabled(!draft.id.isEmpty)
                    .onChange(of: draft.projectId) { _, project in
                        if !frame.catalog(project).allowsOverride(draft.modelId) { draft.modelId = "" }
                    }
                WorkAgentPicker(frame: frame, agent: $draft.agent, inherit: "主智能体")
                WorkModelPicker(catalog: catalog, model: $draft.modelId)
            }
            Section {
                Stepper("最多同时执行 \(draft.parallel) 张卡", value: $draft.parallel, in: 1...20)
                    .numberMotion(draft.parallel)
                Toggle("自动投放待办任务", isOn: $draft.autoRun)
                if draft.autoRun {
                    TextField("暂停时段（如 22:00-08:00）", text: $draft.pause)
                        .textInputAutocapitalization(.never).autocorrectionDisabled()
                }
            } footer: {
                if draft.autoRun { Text("每张卡由一个智能体独立执行，完成后等待验收。暂停时段按宿主时间计算。") }
            }
        }
    }
}

private struct CardEditor: View {
    let frame: Frame
    let board: Board
    @State private var draft: EditBoard.Card

    init(frame: Frame, board: Board, card: BoardCard?) {
        self.frame = frame
        self.board = board
        _draft = State(initialValue: EditBoard.Card(card: card))
    }

    var body: some View {
        let catalog = frame.catalog(board.projectId)
        let valid = !draft.title.workTrimmed.isEmpty && catalog.allowsOverride(draft.modelId)
        WorkForm(title: draft.id.isEmpty ? "添加任务卡" : "编辑任务卡",
                 command: valid ? .board(EditBoard(action: .saveCard, boardId: board.id, card: draft)) : nil) {
            Section(board.name) {
                TextField("任务标题", text: $draft.title)
                TextField("任务描述", text: $draft.body, axis: .vertical).lineLimit(3...12)
            }
            Section {
                WorkAgentPicker(frame: frame, agent: $draft.agent, inherit: "跟随看板")
                WorkModelPicker(catalog: catalog, model: $draft.modelId, inherit: "跟随看板")
                    .onChange(of: draft.modelId) { _, _ in draft.reasoningLevel = "" }
                WorkReasoningPicker(level: $draft.reasoningLevel)
            } footer: {
                if draft.id.isEmpty && board.autoRun { Text("保存后将按看板设置自动投放。") }
            }
        }
    }
}

private struct CardFeedback: View {
    let board: Board
    let card: BoardCard
    @State private var feedback = ""

    var body: some View {
        let edit = EditBoard(action: .rejectCard, boardId: board.id, cardId: card.id, feedback: feedback.workTrimmed)
        WorkForm(title: "打回修改", confirm: "打回", command: card.column == .review ? .board(edit) : nil) {
            Section {
                Text(verbatim: card.title)
                TextField("需要修改的地方", text: $feedback, axis: .vertical).lineLimit(3...12)
            } footer: {
                Text(board.autoRun ? "打回待办后将按看板设置自动投放。" : "打回后任务会回到待办。")
            }
        }
    }
}
