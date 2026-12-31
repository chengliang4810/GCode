import Foundation

struct Entry: Decodable, Identifiable {
    let ID, Title, Project, Status: String
    let Archived, Pinned: Bool
    let TopLevel, CanSend: Bool?
    let RunID, QueuePauseID: String?
    let Catalog: ModelCatalog?
    var id: String { self.ID }
}

struct ModelOption: Decodable, Identifiable {
    let ID, Title: String
    var id: String { self.ID }
}

struct ModelCatalog: Decodable {
    let Models: [ModelOption]
    let Preferred, Error: String

    static let unavailable = ModelCatalog(Models: [], Preferred: "", Error: "模型加载失败")
    var options: [ModelOption] { Error.isEmpty ? Models : [] }

    func selection(_ model: String) -> String {
        let id = model.isEmpty ? Preferred : model
        return options.contains { $0.id == id } ? id : ""
    }

    func allowsOverride(_ model: String) -> Bool {
        model.isEmpty || options.contains { $0.id == model }
    }
}

struct SendIntent: Equatable {
    let composer: UUID
    let session, project, model, text, delivery: String
    let attachment: UUID?
}

struct PreparedSend<Submission> {
    let intent: SendIntent
    let modelID: String
    let submission: Submission

    func retry(for current: SendIntent) -> Self? { current == intent ? self : nil }
}

struct WorkAgent: Decodable, Identifiable {
    let ID, Title: String
    let ReadOnly: Bool
    var id: String { self.ID }
    var title: String { Title.isEmpty ? self.ID : Title }

    func supports(role: String?) -> Bool { role != "engineer" || !ReadOnly }
}

struct Message: Decodable, Identifiable {
    let VisualRef: String?
    let VisualHeight: Int?
    let Activity: [Message]?
    let Expanded: Bool?
    let Browser: Bool?
    let Status: String?
    let Caption, Glyph: String?
    let ID, Role, Text: String
    let Detail: String?
    var id: String { self.ID }

    var toolSymbol: String {
        if Browser == true { return "globe" }
        if Role == "agent" { return "person.2" }
        switch Glyph {
        case "magnifer": return "magnifyingglass"
        case "document-add": return "doc.badge.plus"
        case "pen": return "pencil"
        case "trash-bin-minimalistic": return "trash"
        case "brain": return "brain"
        default: return "terminal"
        }
    }
}

struct Prompt: Decodable {
    struct Page: Decodable {
        struct Option: Decodable { let label: String }
        let question: String
        let options: [Option]?
        let multiSelect: Bool
    }
    let id: String
    let stopRunId: String?
    let pages: [Page]
}

struct Frame: Decodable {
    var Alerts: [HostAlert]?
    var WorkPending, CanManageMemory: Bool?
    var Question: Prompt?
    var AnswerTargets: [Entry]?
    var Agents: [WorkAgent]?
    var Boards: [Board]?
    var Legion: LegionState?
    var Memory: MemoryState?
    var SessionID: String
    var Sessions, Projects, Terminals: [Entry]?
    var Catalog: ModelCatalog?
    var Messages: [Message]?
    var Offline: Bool
    var Error: String
}

extension Frame {
    var mainThreads: [Entry] { (Sessions ?? []).filter { $0.TopLevel == true } }

    func swipeTarget(id: String, project: String, left: Bool) -> String? {
        guard !project.isEmpty else { return nil }
        let ids = mainThreads.filter { $0.Project == project && !$0.Archived }.map(\.id)
        if id.isEmpty { return left ? nil : ids.first }
        guard let index = ids.firstIndex(of: id) else { return nil }
        if left { return index == 0 ? "" : ids[index - 1] }
        return index + 1 < ids.count ? ids[index + 1] : nil
    }

    func pendingQuestion(in id: String) -> Prompt? {
        guard !id.isEmpty, SessionID == id, let prompt = Question, !prompt.id.isEmpty else { return nil }
        return prompt
    }

    func answerTargets(in id: String) -> [Entry] {
        !id.isEmpty && SessionID == id ? AnswerTargets ?? [] : []
    }

    func canCompose(_ id: String) -> Bool {
        id.isEmpty || (SessionID == id && Sessions?.contains { $0.id == id && $0.CanSend == true } == true)
    }

    func catalog(_ project: String) -> ModelCatalog {
        if project.isEmpty { return Catalog ?? .unavailable }
        guard let entry = Projects?.first(where: { $0.id == project }) else { return .unavailable }
        return entry.Catalog ?? Catalog ?? .unavailable
    }

    func liveBrowser(in session: String) -> String? {
        guard !session.isEmpty, SessionID == session, !Offline,
              Sessions?.first(where: { $0.id == session })?.Status == "working" else { return nil }
        for item in (Messages ?? []).reversed() {
            if item.Role == "user" { break }
            if let step = item.Activity?.last(where: { $0.Browser == true }) {
                return step.Status == "running" ? step.id : nil
            }
            if item.Browser == true { return item.Status == "running" ? item.id : nil }
        }
        return nil
    }

    var visibleMemory: MemoryState? { Memory?.restricted == true ? nil : Memory }

    func projectTitle(_ id: String) -> String {
        if id.isEmpty { return "全局" }
        return Projects?.first { $0.id == id }?.Title ?? id
    }

    func board(_ id: String) -> Board? { Boards?.first { $0.id == id } }

    func agent(_ id: String?) -> WorkAgent? { Agents?.first { $0.id == id } }

    func agentChoices(for role: String?) -> [WorkAgent] {
        (Agents ?? []).filter { $0.supports(role: role) }
    }
}

struct HostAlert: Decodable, Equatable, Identifiable {
    let ID, Kind, Title, SessionID, BoardID, CardID, OperationID: String
    let At: Int64
    let Pending: Bool
    var id: String { ID }

    var destination: WorkRoute {
        if !OperationID.isEmpty { return .operation(OperationID) }
        if !BoardID.isEmpty { return CardID.isEmpty ? .board(BoardID) : .card(BoardID, CardID) }
        return .conversation(SessionID)
    }

    static let kinds = ["completed", "question", "approval", "acceptance", "review", "failed", "interrupted", "changes"]
    static func label(_ kind: String) -> String {
        switch kind {
        case "completed": "已完成"
        case "question": "需要回答"
        case "approval": "等待确认"
        case "acceptance": "等待验收"
        case "review": "等待审核"
        case "failed": "执行失败"
        case "interrupted": "执行中断"
        case "changes": "需要修改"
        default: "工作动态"
        }
    }
}

struct AlertSnapshot: Decodable {
    let Alerts: [HostAlert]?
    let Offline: Bool
    let Error: String
    var frame: Frame?
    enum CodingKeys: String, CodingKey { case Alerts, Offline, Error }

    static func decode(_ data: Data, lightweight: Bool) throws -> Self {
        if lightweight { return try JSONDecoder().decode(Self.self, from: data) }
        let value = try JSONDecoder().decode(Frame.self, from: data)
        return Self(Alerts: value.Alerts, Offline: value.Offline, Error: value.Error, frame: value)
    }
}

struct AlertInbox {
    private(set) var items: [HostAlert] = []
    private(set) var seen: [String] = []
    private var initialized = false

    init(receipts: [String]? = nil) {
        seen = receipts ?? []
        initialized = receipts != nil
    }

    mutating func update(_ snapshot: [HostAlert]) -> [HostAlert] {
        let current = Set(snapshot.map(\.id))
        items.removeAll { $0.Pending && !current.contains($0.id) }
        var known = Set(seen)
        let fresh = snapshot.filter { !$0.id.isEmpty && known.insert($0.id).inserted && (initialized || $0.Pending) }
        let pending = snapshot.filter(\.Pending)
        let history = (fresh + items).filter { !$0.Pending }
        initialized = true
        seen = Array(seen.filter { !current.contains($0) }.suffix(512)) + current.sorted()
        items = (pending + history.prefix(64)).sorted { $0.At > $1.At }
        return fresh
    }
}
