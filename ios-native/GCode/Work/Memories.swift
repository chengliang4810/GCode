import SwiftUI

private extension MemoryEntry {
    var sourceTitle: String {
        switch source {
        case "manual": "手动添加"
        case "user": "用户指定"
        case "preference": "自动记录偏好"
        case "model": "模型记录"
        default: source
        }
    }
}

private struct MemoryDraft: Identifiable {
    let entry: MemoryEntry?
    let project: String
    var id: String { entry?.id ?? "" }
}

struct MemoriesPage: View {
    let memory: MemoryState
    let frame: Frame
    @EnvironmentObject private var host: Connection
    @StateObject private var submit = WorkSubmit()
    @State private var scope: String?
    @State private var search = ""
    @State private var editing: MemoryDraft?
    @State private var removal: MemoryRemoval?

    private var projectIds: [String] {
        var ids = (frame.Projects ?? []).map(\.id)
        var seen = Set(ids)
        for entry in memory.entries ?? [] {
            if let id = entry.projectId, !id.isEmpty, seen.insert(id).inserted { ids.append(id) }
        }
        if let scope, !scope.isEmpty, !seen.contains(scope) { ids.append(scope) }
        return ids
    }

    private func writable(_ id: String) -> Bool {
        host.liveSubscription == .memory && memory.enabled && (id.isEmpty || frame.Projects?.contains { $0.id == id } == true)
    }

    private var clearTitle: String {
        guard let scope else { return "清除全部记忆" }
        return scope.isEmpty ? "清除全局记忆" : "清除项目记忆"
    }

    var body: some View {
        let entries = memory.entries(in: scope, matching: search.workTrimmed)
        List {
            Section {
                Toggle("跨对话使用记忆", isOn: setting(.toggle, memory.enabled))
                    .disabled(host.liveSubscription != .memory)
                Toggle("自动记录偏好", isOn: setting(.toggleCapture, memory.autoCapture))
                    .disabled(!memory.enabled || host.liveSubscription != .memory)
            } footer: {
                Text("相关记忆可能随对话发送给模型。关闭后保留已有记忆。")
            }
            Section {
                Picker("范围", selection: $scope) {
                    Text("全部").tag(nil as String?)
                    Text("全局").tag(Optional(""))
                    ForEach(projectIds, id: \.self) { id in
                        Text(frame.projectTitle(id)).tag(Optional(id))
                    }
                }
                if entries.isEmpty {
                    Text(search.workTrimmed.isEmpty ? "暂无记忆" : "没有匹配的记忆").foregroundStyle(.secondary)
                }
            } header: { Text("已保存 · \(entries.count)").numberMotion(entries.count) }
            ForEach(entries) { entry in
                memoryRow(entry)
            }
            if !entries.isEmpty && search.workTrimmed.isEmpty {
                Button(clearTitle, role: .destructive) {
                    let target = scope.map { "「\(frame.projectTitle($0))」范围内的" } ?? "全局和所有项目的"
                    removal = MemoryRemoval(title: clearTitle + "？",
                                            message: "将永久删除\(target) \(entries.count) 条记忆，无法撤销。",
                                            command: .clear(scope: scope, entries: entries), entries: entries)
                }
            }
        }
        .navigationTitle("记忆")
        .searchable(text: $search, prompt: "搜索记忆")
        .toolbar {
            Button {
                editing = MemoryDraft(entry: nil, project: scope ?? frame.Projects?.first?.id ?? "")
            } label: { Label("添加记忆", systemImage: "plus") }
            .disabled(!writable(scope ?? ""))
        }
        .sheet(item: $editing) { draft in
            MemoryEditor(draft: draft) { project in
                if scope != nil { scope = project }
                search = ""
            }
        }
        .confirmDeletion(removal?.title ?? "", isPresented: Binding(
            get: { removal != nil }, set: { if !$0 { removal = nil } }
        ), message: removal?.message ?? "") { [removal] in
            guard let target = removal, let current = host.workFrame?.visibleMemory, target.matches(current) else {
                submit.error = "记忆已变更，请检查最新内容后重新操作。"
                return
            }
            submit.run(.memory(target.command), on: host)
        }
        .workStatus(submit)
    }

    private func setting(_ action: EditMemory.Action, _ value: Bool) -> Binding<Bool> {
        Binding(get: { value }, set: { enabled in
            submit.run(.memory(EditMemory(action: action, enabled: enabled)), on: host)
        })
    }

    private func memoryRow(_ entry: MemoryEntry) -> some View {
        let project = entry.projectId ?? ""
        let title = frame.projectTitle(project)
        return Section {
            VStack(alignment: .leading, spacing: 6) {
                HStack {
                    Text("\(title) · \(entry.sourceTitle)").font(.subheadline).foregroundStyle(.secondary)
                    Spacer()
                    Menu {
                        Button("编辑") { editing = MemoryDraft(entry: entry, project: project) }
                            .disabled(!writable(project))
                        Button("删除", role: .destructive) {
                            let command = EditMemory(action: .delete, id: entry.id, projectId: project, expected: entry.revision)
                            removal = MemoryRemoval(title: "删除「\(title)」中的这条记忆？", message: entry.content,
                                                    command: command, entries: [entry])
                        }
                    } label: { Label("管理记忆", systemImage: "ellipsis.circle").labelStyle(.iconOnly) }
                }
                Text(verbatim: entry.content).textSelection(.enabled)
            }
            if let session = entry.sessionId, frame.Sessions?.contains(where: { $0.id == session }) == true {
                WorkConversation(sessionId: session, title: "打开来源对话")
            }
        }
    }
}

private struct MemoryEditor: View {
    let draft: MemoryDraft
    let saved: (String) -> Void
    @EnvironmentObject private var host: Connection
    @State private var project: String
    @State private var content: String

    init(draft: MemoryDraft, saved: @escaping (String) -> Void) {
        self.draft = draft
        self.saved = saved
        _project = State(initialValue: draft.project)
        _content = State(initialValue: draft.entry?.content ?? "")
    }

    private var unavailable: String? {
        guard host.liveSubscription == .memory else { return "连接中断，恢复连接后可提交。" }
        guard let memory = host.workFrame?.visibleMemory, memory.enabled else { return "记忆已关闭" }
        if !project.isEmpty && host.workFrame?.Projects?.contains(where: { $0.id == project }) != true {
            return "项目已被移除"
        }
        if let entry = draft.entry, memory.entries?.contains(entry) != true {
            return "记忆已变更，请核对最新内容后再编辑。"
        }
        return nil
    }

    var body: some View {
        let valid = unavailable == nil && EditMemory.validContent(content)
        let command = EditMemory(action: .save, id: draft.entry?.id, projectId: project,
                                 content: content.workTrimmed, expected: draft.entry?.revision)
        WorkForm(title: draft.entry == nil ? "添加记忆" : "编辑记忆",
                 command: valid ? .memory(command) : nil, saved: { saved(project) }) {
            Section {
                WorkProjectPicker(projects: host.workFrame?.Projects ?? [], project: $project, global: true)
                    .disabled(draft.entry != nil)
                TextField("一条事实或偏好", text: $content, axis: .vertical).lineLimit(4...12)
                Text("\(content.unicodeScalars.count) / 500").numberMotion(content.unicodeScalars.count)
                    .foregroundStyle(content.unicodeScalars.count > 500 ? Theme.Status.failed : Theme.Text.secondary)
            } footer: {
                if let unavailable {
                    Text(unavailable).foregroundStyle(Theme.Status.failed)
                } else {
                    Text(project.isEmpty ? "全局记忆适用于所有项目。请勿包含密钥或密码。" : "仅此项目可以使用。请勿包含密钥或密码。")
                }
            }
        }
    }
}
