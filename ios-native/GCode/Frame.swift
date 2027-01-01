import CryptoKit
import Foundation
import Observation

struct ComputerSelection: Identifiable {
    let id = UUID()
    let computer: UUID?
}

struct Entry: Decodable, Identifiable {
    let ID, Title, Project, Status: String
    let Archived, Pinned: Bool
    let TopLevel, CanSend: Bool?
    let RunID, RetryableRunID, QueuePauseID: String?
    let UpdatedAt: Int64?
    let Catalog: ModelCatalog?
    var id: String { self.ID }

    var updated: Date? {
        guard let UpdatedAt, UpdatedAt > 0 else { return nil }
        return Date(timeIntervalSince1970: Double(UpdatedAt) / 1000)
    }
}

struct ThreadSummary: Identifiable {
    let row: Entry
    let project: String
    var id: String { row.id }
    var title: String { row.Title.isEmpty ? "新对话" : row.Title }
}

func invitationName(_ raw: String) -> String? {
    let link = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    guard link.hasPrefix("gcode://connect?"),
          let items = URLComponents(string: link.replacingOccurrences(of: "+", with: "%20"))?.queryItems,
          let name = items.first(where: { $0.name == "name" })?.value else { return nil }
    let label = name.trimmingCharacters(in: .whitespacesAndNewlines)
    return label.isEmpty ? nil : String(label.prefix(80))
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
    let attachment: ChatAttachment.Identity?
}

struct PreparedSend<Submission> {
    let id = UUID()
    let intent: SendIntent
    let modelID: String
    let submission: Submission

    func retry(for current: SendIntent) -> Self? { current == intent ? self : nil }

    var reviewText: String {
        let text = intent.text.trimmingCharacters(in: .whitespacesAndNewlines)
        return [text.isEmpty ? nil : String(text.prefix(160)), intent.attachment?.name,
                "电脑未收到时才会重试原消息。当前修改会保留。"].compactMap { $0 }.joined(separator: "\n")
    }
}

struct ChatAttachment {
    enum ReadFailure: LocalizedError {
        case empty, tooLarge

        var errorDescription: String? {
            switch self {
            case .empty: "附件为空"
            case .tooLarge: "附件最大 24 MiB"
            }
        }
    }

    static func read(from url: URL) throws -> Self {
        let access = url.startAccessingSecurityScopedResource()
        defer { if access { url.stopAccessingSecurityScopedResource() } }
        let handle = try FileHandle(forReadingFrom: url)
        defer { try? handle.close() }
        let limit = 24 * 1024 * 1024
        var data = Data()
        while let part = try handle.read(upToCount: min(256 * 1024, limit + 1 - data.count)), !part.isEmpty {
            guard data.count + part.count <= limit else { throw ReadFailure.tooLarge }
            data.append(part)
        }
        guard !data.isEmpty else { throw ReadFailure.empty }
        return Self(name: url.lastPathComponent, data: data)
    }

    struct Identity: Equatable {
        let name: String
        let digest: SHA256.Digest
    }

    let id: Identity
    let data: Data
    var name: String { id.name }

    init(name: String, data: Data) {
        id = Identity(name: name, digest: SHA256.hash(data: data))
        self.data = data
    }
}

enum ComposerAction: Equatable {
    case send(SendIntent, model: String, run: String?)
    case retry, resume(String)
}

enum ReadingAnchor: Hashable {
    case message(String)
    case end(String)
}

@Observable
final class ChatInput<Submission> {
    let composerID = UUID()
    let session: String
    fileprivate(set) var project: String
    var model = ""
    var draft = ""
    var followUp = false
    var attachment: ChatAttachment?
    private var readingID: String?
    var unconfirmed: PreparedSend<Submission>?
    var readingFile = false
    var pending = false
    var stopping = false
    var problem = ""

    fileprivate init(session: String, project: String) {
        self.session = session
        self.project = project
    }

    var hasInput: Bool { attachment != nil || !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    var busy: Bool { pending || stopping || readingFile }
    var hasDraft: Bool { hasInput || unconfirmed != nil }

    func readingTarget(in messages: [Message]) -> ReadingAnchor? {
        if let readingID, messages.contains(where: { $0.id == readingID }) { return .message(readingID) }
        return messages.last.map { .end($0.id) }
    }

    func recordReading(_ anchor: ReadingAnchor?, in messages: [Message]) {
        guard let anchor else { return }
        switch anchor {
        case .end(let id):
            if messages.last?.id == id { readLatest() }
        case .message(let id):
            if id != readingID, messages.contains(where: { $0.id == id }) { readingID = id }
        }
    }

    func readLatest() {
        if readingID != nil { readingID = nil }
    }

    var intent: SendIntent {
        SendIntent(composer: composerID, session: session, project: project, model: model, text: draft,
                   delivery: followUp ? "follow-up" : "steer", attachment: attachment?.id)
    }
    var retry: PreparedSend<Submission>? { unconfirmed?.retry(for: intent) }

    func action(in frame: Frame?) -> ComposerAction {
        if unconfirmed != nil { return .retry }
        if !hasInput, let runID = frame?.resumeTarget(in: session) { return .resume(runID) }
        let modelID = session.isEmpty ? frame?.catalog(project).selection(model) ?? "" : ""
        let row = frame?.Sessions?.first { $0.id == session }
        let run = row?.Status == "working" ? row?.RunID ?? "" : nil
        return .send(intent, model: modelID, run: run)
    }

    func begin(_ displayed: ComposerAction, in frame: Frame?) -> Bool {
        guard !busy, let frame, frame.SessionID == session, !frame.Offline, frame.Error.isEmpty,
              frame.canCompose(session), frame.pendingQuestion(in: session) == nil,
              displayed == action(in: frame) else { return false }
        if case .send(_, let model, let run) = displayed {
            guard hasInput, !session.isEmpty || !model.isEmpty, run != "" else { return false }
        }
        pending = true
        return true
    }

    func stopTarget(in frame: Frame?) -> String? {
        guard !pending, !stopping, let frame, frame.CanControl, !frame.Offline, frame.SessionID == session,
              let row = frame.Sessions?.first(where: { $0.id == session }),
              row.CanSend == true, row.Status == "working", let runID = row.RunID, !runID.isEmpty else { return nil }
        return runID
    }

    func confirm(_ sent: SendIntent) -> Bool {
        guard sent.composer == composerID, sent.session == session, sent.project == project else { return false }
        unconfirmed = nil
        guard !readingFile, attachment?.id == sent.attachment else { return false }
        attachment = nil
        guard draft == sent.text else { return false }
        draft = ""
        return true
    }
}

final class ChatDrafts<Submission> {
    struct Page: Identifiable {
        let id = UUID()
        let input: ChatInput<Submission>
    }

    private var sessions: [String: ChatInput<Submission>] = [:]
    private var projects: [String: ChatInput<Submission>] = [:]
    private(set) var current = ChatInput<Submission>(session: "", project: "")

    func page(_ id: String) -> Page {
        Page(input: id.isEmpty ? current : session(id))
    }

    func session(_ id: String) -> ChatInput<Submission> {
        if let existing = sessions[id] { return existing }
        let input = ChatInput<Submission>(session: id, project: "")
        sessions[id] = input
        return input
    }

    func hasDraft(in id: String) -> Bool { sessions[id]?.hasDraft == true }
    func removeSession(_ id: String) { sessions.removeValue(forKey: id) }

    func receiveList(_ frame: Frame) {
        guard !sessions.isEmpty, MobileSubscription.session("").accepts(frame), let rows = frame.Sessions else { return }
        var missing = Set(sessions.keys)
        for row in rows {
            guard !row.id.isEmpty else { return }
            missing.remove(row.id)
            if missing.isEmpty { return }
        }
        for id in missing {
            guard let input = sessions[id], !input.busy, input.unconfirmed == nil else { continue }
            sessions.removeValue(forKey: id)
        }
    }

    func open(project: String) {
        guard current.project != project else { return }
        if current.hasDraft || current.busy || !current.model.isEmpty {
            projects[current.project] = current
        }
        current = projects.removeValue(forKey: project) ?? ChatInput(session: "", project: project)
    }

    // 滑入新建页按项目取回原稿，手动更改项目则尽量让输入随用户移动。
    func selectProject(_ project: String, for input: ChatInput<Submission>) -> Bool {
        guard input === current, !input.busy else { return false }
        guard input.project != project else { return true }
        guard input.unconfirmed == nil, projects[project]?.hasDraft != true,
              projects[project]?.busy != true else { return false }
        projects.removeValue(forKey: project)
        input.project = project
        input.model = ""
        return true
    }
}

struct WorkAgent: Decodable, Identifiable {
    let ID, Title: String
    let ReadOnly: Bool
    var id: String { self.ID }
    var title: String { Title.isEmpty ? self.ID : Title }

    func supports(role: String?) -> Bool { role != "engineer" || !ReadOnly }
}

struct HistoryPages {
    struct Page: Decodable {
        let Messages: [Message]
        let Next: String
    }

    enum Phase: Equatable {
        case loading(String)
        case more(String)
        case failed(String, String)
        case complete
    }

    private(set) var rows: [Message] = []
    private(set) var phase: Phase = .loading("")

    mutating func requestNext() {
        switch phase {
        case .more(let after), .failed(let after, _): phase = .loading(after)
        case .loading, .complete: break
        }
    }

    mutating func append(_ page: Page, after: String) {
        guard phase == .loading(after) else { return }
        rows.append(contentsOf: page.Messages)
        phase = page.Next.isEmpty ? .complete : .more(page.Next)
    }

    mutating func fail(_ message: String, after: String) {
        guard phase == .loading(after) else { return }
        phase = .failed(after, message)
    }
}

struct MessagePicture: Decodable {
    let Ref: String
    let Width, Height: Int
}

struct Message: Decodable, Identifiable {
    let Picture: MessagePicture?
    let AttachmentNames: [String]?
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

    var readingAnchor: ReadingAnchor { .message(id) }

    var imagePreview: MessagePicture? {
        guard Role == "attachment", let Picture, !Picture.Ref.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
              Picture.Width > 0, Picture.Height > 0 else { return nil }
        return Picture
    }

    func canSaveQueuedText(_ draft: String) -> Bool {
        AttachmentNames?.isEmpty == false || !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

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
        struct Option: Decodable {
            let label, description: String
            let preview: String?
        }
        let header, question: String
        let options: [Option]?
        let multiSelect: Bool
    }
    let id: String
    let stopRunId: String?
    let resolved: Bool?
    let pages: [Page]

    struct Answer: Encodable {
        let text: String?
        let options: [String]?
    }

    struct Field {
        let page: Page
        var selected = Set<Int>()
        var text = ""
        var custom: String { text.trimmingCharacters(in: .whitespacesAndNewlines) }

        mutating func choose(_ index: Int) {
            guard custom.isEmpty, page.options?.indices.contains(index) == true else { return }
            if !page.multiSelect { selected = [index] }
            else if selected.contains(index) { selected.remove(index) }
            else { selected.insert(index) }
        }

        var answer: Answer? {
            let value = custom
            if !value.isEmpty { return Answer(text: value, options: nil) }
            guard let options = page.options, !selected.isEmpty, page.multiSelect || selected.count == 1 else { return nil }
            let labels = options.indices.filter { selected.contains($0) }.map { options[$0].label }
            guard Set(labels.map { Data($0.utf8) }).count == selected.count else { return nil }
            return Answer(text: nil, options: labels)
        }
    }

    @Observable
    final class Draft {
        let id: String
        var fields: [Field]

        init(_ prompt: Prompt) {
            id = prompt.id
            fields = prompt.pages.map { Field(page: $0) }
        }

        var payload: String? {
            let answers = fields.compactMap(\.answer)
            guard !fields.isEmpty, answers.count == fields.count,
                  let data = try? JSONEncoder().encode(answers) else { return nil }
            return String(decoding: data, as: UTF8.self)
        }
    }

    @Observable
    final class Drafts {
        private var sessions: [String: Draft] = [:]
        private var closed: [String: String] = [:]

        subscript(session: String) -> Draft? { sessions[session] }

        func receive(_ frame: Frame) {
            guard !frame.Offline, frame.Error.isEmpty, frame.CanControl else { return }
            let session = frame.SessionID
            let prompt = frame.pendingQuestion(in: session)
            if prompt == nil && sessions.isEmpty { return }
            if let prompt, closed[session] == prompt.id { return }
            var ended = false
            for row in frame.Sessions ?? [] where !row.Status.isEmpty && row.Status != "awaitingInput" {
                retire(row.id)
                if row.id == session { ended = true }
            }
            guard !ended, let prompt, prompt.resolved != true else {
                retire(session)
                return
            }
            if sessions[session]?.id == prompt.id { return }
            retire(session)
            sessions[session] = Draft(prompt)
        }

        func finish(_ session: String, id: String) {
            if sessions[session]?.id == id { retire(session) }
        }

        private func retire(_ session: String) {
            guard let draft = sessions[session] else { return }
            sessions[session] = nil
            closed[session] = draft.id
        }
    }
}

struct Frame: Decodable {
    var Alerts: [HostAlert]?
    var CanControl: Bool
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

    func threads(archived: Bool, query: String) -> [ThreadSummary] {
        let search = query.trimmingCharacters(in: .whitespacesAndNewlines)
        var names = ["": "默认项目"]
        for project in Projects ?? [] where !project.Title.isEmpty { names[project.id] = project.Title }
        return (Sessions ?? []).compactMap { row in
            guard row.TopLevel == true, row.Archived == archived else { return nil }
            let item = ThreadSummary(row: row, project: names[row.Project] ?? row.Project)
            guard search.isEmpty || item.title.localizedCaseInsensitiveContains(search)
                    || item.project.localizedCaseInsensitiveContains(search) else { return nil }
            return item
        }
    }

    func resumeTarget(in id: String) -> String? {
        guard CanControl, !id.isEmpty, SessionID == id, !Offline, Error.isEmpty, Question == nil,
              let row = Sessions?.first(where: { $0.id == id }), row.CanSend == true, !row.Archived,
              row.Status != "working", row.Status != "awaitingInput",
              let runID = row.RetryableRunID, !runID.isEmpty else { return nil }
        return runID
    }

    func swipeTarget(id: String, project: String, left: Bool) -> String? {
        guard !project.isEmpty else { return nil }
        let ids = mainThreads.filter { $0.Project == project && !$0.Archived }.map(\.id)
        if id.isEmpty { return left ? nil : ids.first }
        guard let index = ids.firstIndex(of: id) else { return nil }
        if left { return index == 0 ? (CanControl ? "" : nil) : ids[index - 1] }
        return index + 1 < ids.count ? ids[index + 1] : nil
    }

    func pendingQuestion(in id: String) -> Prompt? {
        guard CanControl, !id.isEmpty, SessionID == id, let prompt = Question, !prompt.id.isEmpty else { return nil }
        return prompt
    }

    func answerTargets(in id: String) -> [Entry] {
        CanControl && !id.isEmpty && SessionID == id ? AnswerTargets ?? [] : []
    }

    func canCompose(_ id: String) -> Bool {
        CanControl && (id.isEmpty || (SessionID == id && Sessions?.contains { $0.id == id && $0.CanSend == true } == true))
    }

    func queuedMessage(_ id: String, in session: String) -> Message? {
        guard SessionID == session else { return nil }
        return Messages?.first { $0.Role == "queue" && $0.id == id }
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
    var id: String { self.ID }

    var destination: WorkRoute {
        if !OperationID.isEmpty { return .operation(OperationID) }
        if !BoardID.isEmpty { return CardID.isEmpty ? .board(BoardID) : .card(BoardID, CardID) }
        return .conversation(SessionID)
    }

    static let kinds = ["completed", "failed", "interrupted", "question", "approval", "review", "changes", "acceptance"]
    static func label(_ kind: String) -> String {
        switch kind {
        case "completed": "任务完成"
        case "question": "等待回答"
        case "approval": "待确认计划"
        case "acceptance": "军团待验收"
        case "review": "看板待验收"
        case "failed": "执行失败"
        case "interrupted": "执行中断"
        case "changes": "需要修改"
        default: "工作动态"
        }
    }

    static func prioritized(_ lhs: Self, _ rhs: Self) -> Bool {
        if lhs.Pending != rhs.Pending { return lhs.Pending }
        return lhs.At == rhs.At ? lhs.id < rhs.id : lhs.At > rhs.At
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
        items = (pending + history.prefix(64)).sorted(by: HostAlert.prioritized)
        return fresh
    }
}
