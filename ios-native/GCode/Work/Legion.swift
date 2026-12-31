import SwiftUI

extension LegionTemplate {
    var title: String {
        switch self {
        case .light: "轻量"
        case .standard: "标准"
        case .assault: "突击"
        }
    }

    var detail: String {
        switch self {
        case .light: "指挥官拟定计划，一名工程师实现，审查员检查结果。"
        case .standard: "侦察员先调查，指挥官分工，两名工程师并行实现，再由审查员检查。"
        case .assault: "三名工程师在独立工作树中实现同一任务，审查员选出最佳方案。"
        }
    }
}

extension LegionMember {
    var roleTitle: String {
        switch role {
        case "commander": "指挥官"
        case "scout": "侦察员"
        case "engineer": "工程师"
        case "reviewer": "审查员"
        default: role
        }
    }

    var label: String { name == roleTitle ? name : "\(name) · \(roleTitle)" }
}

struct LegionPage: View {
    let frame: Frame
    let active: Bool
    @EnvironmentObject private var host: Connection
    @State private var creating = false

    var body: some View {
        let squads = frame.Legion?.squads ?? []
        let operations = frame.Legion?.operations ?? []
        List {
            operationsSection("进行中", operations.filter { $0.stage.active })
            if !squads.isEmpty {
                Section("小队") {
                    ForEach(squads) { squad in
                        NavigationLink(value: WorkRoute.squad(squad.id)) {
                            VStack(alignment: .leading, spacing: 4) {
                                Text(squad.name).font(.headline)
                                Text("\(frame.projectTitle(squad.projectId)) · \(squad.template.title) · \(squad.members.count) 人")
                                    .font(.subheadline).foregroundStyle(.secondary)
                            }
                        }
                    }
                }
            }
            operationsSection("历史行动", operations.filter { !$0.stage.active })
        }
        .overlay {
            if squads.isEmpty && operations.isEmpty {
                ContentUnavailableView(host.canEditWork && (frame.Projects ?? []).isEmpty ? "请先在电脑上添加项目" : "暂无小队",
                                       systemImage: "person.3")
            }
        }
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                if active && host.canEditWork {
                    Button { creating = true } label: { Label("新建小队", systemImage: "plus") }
                        .disabled((frame.Projects ?? []).isEmpty)
                }
            }
        }
        .sheet(isPresented: $creating) { SquadEditor(frame: frame, squad: nil) }
        .onChange(of: frame.CanControl) { _, allowed in
            if !allowed { creating = false }
        }
    }

    @ViewBuilder private func operationsSection(_ title: String, _ operations: [LegionOperation]) -> some View {
        if !operations.isEmpty {
            Section(title) {
                ForEach(operations.reversed()) { operation in
                    OperationLink(operation: operation, project: frame.projectTitle(operation.projectId))
                }
            }
        }
    }
}

private struct OperationLink: View {
    let operation: LegionOperation
    let project: String

    var body: some View {
        NavigationLink(value: WorkRoute.operation(operation.id)) {
            VStack(alignment: .leading, spacing: 4) {
                Text(verbatim: operation.task).font(.headline).lineLimit(3)
                Text("\(project) · \(operation.squadName) · 第 \(operation.round) 轮")
                    .font(.subheadline).foregroundStyle(.secondary)
                StageLabel(stage: operation.stage).font(.subheadline)
            }
        }
    }
}

struct SquadPage: View {
    let squad: LegionSquad
    let frame: Frame
    @Environment(\.dismiss) private var dismiss
    @EnvironmentObject private var host: Connection
    @StateObject private var submit = WorkSubmit()
    @State private var editing = false
    @State private var deleting = false
    @State private var deploying = false

    private var active: LegionOperation? {
        frame.Legion?.operations?.first { $0.projectId == squad.projectId && $0.stage.active }
    }

    var body: some View {
        let project = frame.projectTitle(squad.projectId)
        List {
            Section {
                LabeledContent("项目", value: project)
                LabeledContent("模板", value: squad.template.title)
                if let active {
                    OperationLink(operation: active, project: project)
                } else if host.canEditWork {
                    Button { deploying = true } label: { Label("部署任务", systemImage: "play.circle") }
                }
            } footer: {
                if host.canEditWork, let active, active.squadId != squad.id {
                    Text("该项目已有小队在执行任务。请先验收或停止上方行动。")
                }
            }
            Section("成员") {
                ForEach(squad.members) { member in
                    DisclosureGroup(member.label) {
                        LabeledContent("智能体", value: frame.agent(member.agent)?.title ?? member.agent ?? "角色默认")
                        let option = frame.catalog(squad.projectId).options.first { $0.id == member.modelId }
                        LabeledContent("模型", value: option?.Title ?? member.modelId ?? "默认")
                        if let area = member.area { LabeledContent("负责范围", value: area) }
                        if let instructions = member.instructions { Text(verbatim: instructions) }
                    }
                }
            }
            WorkReport(title: "常驻指令", text: squad.orders)
            WorkReport(title: "验收标准", text: squad.objectives)
        }
        .navigationTitle(squad.name)
        .toolbar {
            if host.canEditWork && active?.squadId != squad.id {
                Menu {
                    Button("编辑小队") { editing = true }
                    Button("删除小队", role: .destructive) { deleting = true }
                } label: { Label("小队设置", systemImage: "ellipsis.circle") }
            }
        }
        .sheet(isPresented: $editing) { SquadEditor(frame: frame, squad: squad) }
        .sheet(isPresented: $deploying) { DeployForm(squad: squad, project: project, available: active == nil) }
        .confirmDeletion("删除小队「\(squad.name)」？", isPresented: $deleting, message: "已有行动记录会保留。") {
            let command = EditLegion(action: .deleteSquad, squadId: squad.id)
            submit.run(.legion(command), on: host) { dismiss() }
        }
        .onChange(of: frame.CanControl) { _, allowed in
            if !allowed {
                editing = false
                deploying = false
                deleting = false
            }
        }
        .workStatus(submit)
    }
}

private struct DeployForm: View {
    let squad: LegionSquad
    let project: String
    let available: Bool
    @State private var task = ""

    var body: some View {
        let edit = EditLegion(action: .deploy, projectId: squad.projectId, squadId: squad.id, task: task.workTrimmed)
        WorkForm(title: "部署任务", confirm: "部署",
                 command: available && !task.workTrimmed.isEmpty ? .legion(edit) : nil) {
            Section {
                LabeledContent("项目", value: project)
                LabeledContent("小队", value: squad.name)
                TextField("要完成的任务", text: $task, axis: .vertical).lineLimit(4...15)
            } footer: {
                if !available { Text("该项目已有行动在进行。") }
            }
        }
    }
}

private struct SquadEditor: View {
    let frame: Frame
    let squad: LegionSquad?
    @State private var project: String
    @State private var template: LegionTemplate
    @State private var name: String
    @State private var orders: String
    @State private var objectives: String
    @State private var members: [LegionMember]

    init(frame: Frame, squad: LegionSquad?) {
        self.frame = frame
        self.squad = squad
        _project = State(initialValue: squad?.projectId ?? frame.Projects?.first?.id ?? "")
        _template = State(initialValue: squad?.template ?? .standard)
        _name = State(initialValue: squad?.name ?? "")
        _orders = State(initialValue: squad?.orders ?? "")
        _objectives = State(initialValue: squad?.objectives ?? "")
        _members = State(initialValue: squad?.members ?? [])
    }

    private var command: WorkEdit? {
        guard frame.Projects?.contains(where: { $0.id == project }) == true else { return nil }
        let catalog = frame.catalog(project)
        if squad != nil && name.workTrimmed.isEmpty { return nil }
        for member in members {
            if member.name.workTrimmed.isEmpty || !catalog.allowsOverride(member.modelId ?? "") ||
                frame.agent(member.agent)?.supports(role: member.role) == false {
                return nil
            }
        }
        return .legion(EditLegion(
            action: squad == nil ? .createSquad : .updateSquad, projectId: project, squadId: squad?.id,
            name: name.workTrimmed, template: template, members: squad == nil ? nil : members,
            orders: orders.workTrimmed, objectives: objectives.workTrimmed
        ))
    }

    var body: some View {
        WorkForm(title: squad == nil ? "新建小队" : "编辑小队", command: command) {
            Section {
                WorkProjectPicker(projects: frame.Projects ?? [], project: $project).disabled(squad != nil)
                TextField(squad == nil ? "小队名称（可选）" : "小队名称", text: $name)
                if squad == nil {
                    Picker("模板", selection: $template) {
                        ForEach(LegionTemplate.allCases, id: \.self) { value in
                            Text(value.title).tag(value)
                        }
                    }
                }
            } footer: { if squad == nil { Text(template.detail) } }
            Section {
                TextField("常驻指令", text: $orders, axis: .vertical).lineLimit(2...8)
                TextField("验收标准", text: $objectives, axis: .vertical).lineLimit(2...8)
            }
            ForEach($members) { $member in
                Section(member.roleTitle) {
                    TextField("成员名称", text: $member.name)
                    WorkAgentPicker(frame: frame, agent: $member.agent.text, role: member.role)
                    WorkModelPicker(catalog: frame.catalog(project), model: $member.modelId.text)
                        .onChange(of: member.modelId) { _, _ in member.reasoning = nil }
                    WorkReasoningPicker(level: $member.reasoning.text)
                    if template != .assault || member.role != "engineer" {
                        TextField("负责范围（项目相对路径）", text: $member.area.text)
                            .textInputAutocapitalization(.never).autocorrectionDisabled()
                    }
                    TextField("成员指令", text: $member.instructions.text, axis: .vertical).lineLimit(1...8)
                }
            }
        }
    }
}

private extension Binding where Value == String? {
    var text: Binding<String> {
        Binding<String>(get: { wrappedValue ?? "" }, set: { wrappedValue = $0.isEmpty ? nil : $0 })
    }
}
