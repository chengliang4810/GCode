import SwiftUI

private extension LegionStage {
    var title: String {
        switch self {
        case .scouting: "侦察中"
        case .planning: "制定计划"
        case .awaitingPlan: "等待确认计划"
        case .implementing: "实现中"
        case .reviewing: "审查中"
        case .changesRequested: "审查未通过，等待打回"
        case .finalizing: "汇总中"
        case .awaitingAcceptance: "待验收"
        case .accepted: "已验收"
        case .failed: "执行失败"
        case .stopping: "正在停止"
        case .stopped: "已停止"
        }
    }

    var jobTitle: String {
        switch self {
        case .scouting: "侦察"
        case .implementing: "实施"
        case .reviewing: "审查"
        case .finalizing: "汇总结果"
        default: title
        }
    }

    var symbol: String {
        switch self {
        case .scouting: "magnifyingglass"
        case .planning: "list.bullet.clipboard"
        case .awaitingPlan: "doc.badge.clock"
        case .implementing: "hammer"
        case .reviewing: "doc.text.magnifyingglass"
        case .changesRequested: "arrow.uturn.backward.circle"
        case .finalizing: "doc.on.doc"
        case .awaitingAcceptance: "checklist"
        case .accepted: "checkmark.circle.fill"
        case .failed: "exclamationmark.triangle"
        case .stopping, .stopped: "stop.circle"
        }
    }

    var color: Color {
        switch self {
        case .awaitingPlan, .changesRequested, .awaitingAcceptance: Theme.Status.waiting
        case .failed: Theme.Status.failed
        case .accepted: Theme.Status.done
        default: Theme.Text.primary
        }
    }
}

struct StageLabel: View {
    let stage: LegionStage
    var body: some View { Label(stage.title, systemImage: stage.symbol).foregroundStyle(stage.color) }
}

struct OperationPage: View {
    let operation: LegionOperation
    let frame: Frame
    @EnvironmentObject private var host: Connection
    @StateObject private var submit = WorkSubmit()
    @State private var reworking = false
    @State private var stopping = false

    var body: some View {
        List {
            Section {
                StageLabel(stage: operation.stage)
                Text(verbatim: operation.task).textSelection(.enabled)
                if let error = operation.error, !error.isEmpty {
                    Label(error, systemImage: "exclamationmark.triangle")
                        .foregroundStyle(Theme.Status.failed).textSelection(.enabled)
                }
            } header: {
                Text("\(frame.projectTitle(operation.projectId)) · \(operation.template.title) · 第 \(operation.round) 轮")
            }
            WorkReport(title: "行动总结", text: operation.summary)
            if let winner = operation.winnerId, !winner.isEmpty {
                Section("入选方案") {
                    Text(operation.memberName(winner)).font(.headline)
                    if let job = operation.jobs?.last(where: {
                        $0.memberId == winner && $0.stage == .implementing && $0.status == "done"
                    }) {
                        JobLocation(job: job)
                        WorkConversation(sessionId: job.sessionId)
                    }
                }
            }
            WorkReport(title: "审查意见", text: operation.review)
            WorkReport(title: "打回意见", text: operation.feedback)
            if operation.stage == .awaitingPlan { plan }
            if host.canEditWork { controls }
            if let jobs = operation.jobs, !jobs.isEmpty {
                Section("成员报告") {
                    ForEach(jobs.reversed()) { job in
                        MemberReport(job: job, member: operation.memberName(job.memberId))
                    }
                }
            }
            if operation.stage != .awaitingPlan { plan }
            WorkReport(title: "常驻指令", text: operation.orders)
            WorkReport(title: "验收标准", text: operation.objectives)
            if host.canEditWork && operation.stage.active && operation.stage != .stopping {
                Button("停止行动", role: .destructive) { stopping = true }
            }
        }
        .navigationTitle(operation.squadName)
        .sheet(isPresented: $reworking) { ReworkForm(operation: operation) }
        .alert("停止本次行动？", isPresented: $stopping) {
            Button("停止行动", role: .destructive) { run(.stop) }
            Button("取消", role: .cancel) {}
        } message: { Text("正在执行的成员任务将被停止，已产生的修改会保留。") }
        .onChange(of: frame.CanControl) { _, allowed in
            if !allowed {
                reworking = false
                stopping = false
            }
        }
        .workStatus(submit)
    }

    @ViewBuilder private var plan: some View {
        WorkReport(title: "执行计划", text: operation.plan)
        if let assignments = operation.assignments, !assignments.isEmpty {
            Section("分工") {
                ForEach(assignments, id: \.memberId) { assignment in
                    VStack(alignment: .leading, spacing: 4) {
                        Text(operation.memberName(assignment.memberId)).font(.headline)
                        Text(verbatim: assignment.task)
                        if let paths = assignment.paths, !paths.isEmpty {
                            Text(verbatim: paths.joined(separator: "\n")).font(.code).foregroundStyle(.secondary)
                        }
                    }.textSelection(.enabled)
                }
            }
        }
    }

    @ViewBuilder private var controls: some View {
        let stage = operation.stage
        if stage.allowsRework || stage == .failed {
            Section {
                if stage == .awaitingPlan {
                    Button { run(.confirm) } label: { Label("确认计划并开始实现", systemImage: "play.circle") }
                }
                if stage == .awaitingAcceptance {
                    Button { run(.accept) } label: { Label("验收通过", systemImage: "checkmark.circle") }
                }
                if stage == .failed {
                    Button { run(.retry) } label: {
                        Label(operation.canRetry ? "重试失败任务" : "等待其他成员结束", systemImage: "arrow.clockwise")
                    }.disabled(!operation.canRetry)
                }
                if stage.allowsRework {
                    Button { reworking = true } label: {
                        Label(stage == .awaitingPlan ? "打回计划" : "打回修改", systemImage: "arrow.uturn.backward")
                    }
                }
            }
        }
    }

    private func run(_ action: EditLegion.Action) {
        submit.run(.legion(EditLegion(action: action, operationId: operation.id)), on: host)
    }
}

private struct MemberReport: View {
    let job: LegionOperation.Job
    let member: String

    @ViewBuilder private var status: some View {
        switch job.status {
        case "pending": Label("等待中", systemImage: "clock")
        case "starting": Label("启动中", systemImage: "play.circle")
        case "running": Label("执行中", systemImage: "play.circle.fill")
        case "done": Label("已完成", systemImage: "checkmark.circle").foregroundStyle(Theme.Status.done)
        case "failed": Label("失败", systemImage: "exclamationmark.triangle").foregroundStyle(Theme.Status.failed)
        case "stopping": Label("正在停止", systemImage: "stop.circle")
        case "stopped": Label("已停止", systemImage: "stop.circle.fill")
        default: Text(job.status)
        }
    }

    var body: some View {
        ActivityDisclosure(automaticallyExpanded: false) {
            Text(verbatim: job.task).textSelection(.enabled)
            if let paths = job.paths, !paths.isEmpty {
                Text(verbatim: paths.joined(separator: "\n")).font(.code).textSelection(.enabled)
            }
            JobLocation(job: job)
            WorkConversation(sessionId: job.sessionId)
            if let feedback = job.feedback, !feedback.isEmpty {
                LabeledContent("打回意见", value: feedback).textSelection(.enabled)
            }
            if let error = job.error, !error.isEmpty {
                Label(error, systemImage: "exclamationmark.triangle")
                    .foregroundStyle(Theme.Status.failed).textSelection(.enabled)
            }
            if let output = job.output, !output.isEmpty {
                MarkdownMessage(source: output).textSelection(.enabled)
            }
        } label: {
            VStack(alignment: .leading, spacing: 4) {
                Text("\(member) · \(job.stage.jobTitle) · 第 \(job.round) 轮")
                status.font(.caption)
            }
        }
    }
}

private struct JobLocation: View {
    let job: LegionOperation.Job

    var body: some View {
        if let branch = job.branch, !branch.isEmpty { LabeledContent("分支", value: branch).textSelection(.enabled) }
        if let path = job.worktreePath, !path.isEmpty { Text(verbatim: path).font(.code).textSelection(.enabled) }
    }
}

private struct ReworkForm: View {
    let operation: LegionOperation
    @State private var member = ""
    @State private var feedback = ""

    var body: some View {
        let planning = operation.stage == .awaitingPlan
        let command = EditLegion(action: .rework, operationId: operation.id, feedback: feedback.workTrimmed,
                                 memberId: planning || member.isEmpty ? nil : member)
        let valid = operation.stage.allowsRework && !feedback.workTrimmed.isEmpty
        WorkForm(title: planning ? "打回计划" : "打回修改", confirm: "打回", command: valid ? .legion(command) : nil) {
            if planning {
                LabeledContent("修改人", value: "指挥官")
            } else {
                Picker("修改人", selection: $member) {
                    Text("全部已分配的工程师").tag("")
                    ForEach(operation.assignments ?? [], id: \.memberId) { assignment in
                        Text(operation.memberName(assignment.memberId)).tag(assignment.memberId)
                    }
                }
            }
            TextField("请填写需要修改的地方", text: $feedback, axis: .vertical).lineLimit(4...15)
        }
    }
}
