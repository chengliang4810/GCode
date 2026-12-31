import Foundation

enum MobileTab: Hashable {
    case chats, work, files, terminals, profile

    func subscription(chat: String?, path: [WorkRoute], memory: Bool) -> MobileSubscription {
        switch self {
        case .work: path.last?.sessionID.map(MobileSubscription.session) ?? .work
        case .profile where memory: .memory
        default: .session(chat ?? "")
        }
    }
}

enum MobileSubscription: Equatable {
    case session(String), work, memory, alerts

    func accepts(_ frame: Frame) -> Bool {
        guard !frame.Offline, frame.Error.isEmpty else { return false }
        switch self {
        case .session(let id): return frame.SessionID == id
        case .work, .memory: return frame.SessionID.isEmpty
        case .alerts: return false
        }
    }
}

struct AnswerPath {
    struct Page: Identifiable {
        let tab: MobileTab
        let parent: Frame
        let id: String
    }

    private var pages: [Page] = []

    func sheet(in tab: MobileTab, for parent: String) -> Page? {
        pages.first { $0.tab == tab && $0.parent.SessionID == parent }
    }

    func subscription(in tab: MobileTab, over base: MobileSubscription) -> MobileSubscription {
        guard let first = pages.first, first.tab == tab, base == .session(first.parent.SessionID),
              let child = pages.last else { return base }
        return .session(child.id)
    }

    mutating func open(_ child: String, in tab: MobileTab, from parent: Frame) {
        let id = parent.SessionID
        guard !parent.Offline, parent.Error.isEmpty, !child.isEmpty, id != child,
              parent.answerTargets(in: id).contains(where: { $0.id == child }),
              pages.isEmpty || (pages.last?.id == id && pages.last?.tab == tab),
              sheet(in: tab, for: child) == nil else { return }
        pages.append(Page(tab: tab, parent: parent, id: child))
    }

    mutating func close(in tab: MobileTab, for parent: String) -> Frame? {
        guard let index = pages.firstIndex(where: { $0.tab == tab && $0.parent.SessionID == parent }) else { return nil }
        let frame = pages[index].parent
        pages.removeSubrange(index...)
        return frame
    }
}

enum WorkRoute: Hashable {
    case board(String), card(String, String)
    case squad(String), operation(String)
    case conversation(String)

    var sessionID: String? {
        if case .conversation(let id) = self { return id }
        return nil
    }
}

extension Frame {
    var canEditWork: Bool { CanControl && !Offline && Error.isEmpty }
}

struct Board: Decodable, Identifiable {
    let id, projectId, name: String
    let agent, modelId, pause: String?
    let autoRun: Bool
    let parallel: Int
    let cards: [BoardCard]?

    var running: Int { (cards ?? []).filter { $0.column == .doing }.count }
}

enum BoardColumn: String, Codable, CaseIterable {
    case todo, doing, review, done
}

struct BoardCard: Decodable, Identifiable {
    struct Event: Decodable {
        let column: BoardColumn
        let note, sessionId: String?
    }
    let id, title: String
    let body, agent, modelId, reasoningLevel: String?
    let column: BoardColumn
    let sessionId, result, error, feedback: String?
    let needsYou: Bool?
    let history: [Event]?
}

struct EditBoard: Encodable {
    enum Action: String, Encodable {
        case saveBoard, deleteBoard, saveCard, deleteCard, moveCard, startCard, acceptCard, rejectCard
    }
    struct Settings: Encodable {
        var id, projectId, name, agent, modelId: String
        var autoRun: Bool
        var parallel: Int
        var pause: String

        init(board: Board?, defaultProjectId: String) {
            id = board?.id ?? ""
            projectId = board?.projectId ?? defaultProjectId
            name = board?.name ?? ""
            agent = board?.agent ?? ""
            modelId = board?.modelId ?? ""
            autoRun = board?.autoRun ?? false
            parallel = board?.parallel ?? 5
            pause = board?.pause ?? ""
        }
    }
    struct Card: Encodable {
        var id, title, body, agent, modelId, reasoningLevel: String

        init(card: BoardCard?) {
            id = card?.id ?? ""
            title = card?.title ?? ""
            body = card?.body ?? ""
            agent = card?.agent ?? ""
            modelId = card?.modelId ?? ""
            reasoningLevel = card?.reasoningLevel ?? ""
        }
    }
    let action: Action
    var boardId, cardId: String?
    var board: Settings?
    var card: Card?
    var column: BoardColumn?
    var index: Int?
    var feedback: String?
}

struct LegionState: Decodable {
    let squads: [LegionSquad]?
    let operations: [LegionOperation]?
}

enum LegionTemplate: String, Codable, CaseIterable {
    case light, standard, assault
}

struct LegionMember: Codable, Identifiable {
    let id, role: String
    var name: String
    var agent, modelId, reasoning, area, instructions: String?
}

struct LegionSquad: Decodable, Identifiable {
    let id, projectId, name: String
    let template: LegionTemplate
    let members: [LegionMember]
    let orders, objectives: String?
}

enum LegionStage: String, Decodable {
    case scouting, planning, implementing, reviewing, finalizing, accepted, failed, stopping, stopped
    case awaitingPlan = "awaiting_plan"
    case changesRequested = "changes_requested"
    case awaitingAcceptance = "awaiting_acceptance"

    var active: Bool { self != .accepted && self != .stopped }
    var allowsRework: Bool { self == .awaitingPlan || self == .changesRequested || self == .awaitingAcceptance }
}

struct LegionOperation: Decodable, Identifiable {
    struct Assignment: Decodable {
        let memberId, task: String
        let paths: [String]?
    }
    struct Job: Decodable, Identifiable {
        let id, memberId, status, task: String
        let stage: LegionStage
        let round: Int
        let paths: [String]?
        let feedback, sessionId, worktreePath, branch, output, error: String?
    }
    let id, projectId, squadId, squadName, task: String
    let template: LegionTemplate
    let members: [LegionMember]
    let stage: LegionStage
    let round: Int
    let orders, objectives, plan, review, feedback, winnerId, summary, error: String?
    let assignments: [Assignment]?
    let jobs: [Job]?

    func memberName(_ id: String) -> String { members.first { $0.id == id }?.name ?? id }

    var canRetry: Bool {
        stage == .failed && !(jobs ?? []).contains { $0.status == "starting" || $0.status == "running" }
    }
}

struct EditLegion: Encodable {
    enum Action: String, Encodable {
        case createSquad = "create_squad"
        case updateSquad = "update_squad"
        case deleteSquad = "delete_squad"
        case deploy, confirm, rework, accept, retry, stop
    }
    let action: Action
    var projectId, squadId, operationId, name: String?
    var template: LegionTemplate?
    var members: [LegionMember]?
    var orders, objectives, task, feedback, memberId: String?
}

struct MemoryState: Decodable {
    let restricted: Bool?
    let enabled, autoCapture: Bool
    let entries: [MemoryEntry]?

    func entries(in scope: String?, matching query: String = "") -> [MemoryEntry] {
        (entries ?? []).filter { entry in
            (scope == nil || scope == (entry.projectId ?? "")) &&
                (query.isEmpty || entry.content.localizedCaseInsensitiveContains(query))
        }
    }
}

struct MemoryEntry: Decodable, Identifiable, Equatable {
    let id, content, source, updatedAt: String
    let projectId, sessionId: String?
    var revision: String { id + "@" + updatedAt }
}

struct EditMemory: Encodable {
    enum Action: String, Encodable {
        case save, delete, clear, toggle
        case clearAll = "clear_all"
        case toggleCapture = "toggle_capture"
    }
    let action: Action
    var id, projectId, content, expected: String?
    var enabled = false

    static func clear(scope: String?, entries: [MemoryEntry]) -> EditMemory {
        EditMemory(action: scope == nil ? .clearAll : .clear, projectId: scope,
                   expected: entries.map(\.revision).joined(separator: "\n"))
    }

    static func validContent(_ text: String) -> Bool {
        !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && text.unicodeScalars.count <= 500
    }
}

struct MemoryRemoval {
    let title: String
    let message: String
    let command: EditMemory
    let entries: [MemoryEntry]

    func matches(_ state: MemoryState) -> Bool {
        if command.action == .delete {
            return state.entries?.first { $0.id == command.id } == entries.first
        }
        return state.entries(in: command.projectId) == entries
    }
}
