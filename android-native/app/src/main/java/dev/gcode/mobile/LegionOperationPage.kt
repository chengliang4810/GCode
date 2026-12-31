package dev.gcode.mobile

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import org.json.JSONObject

private val jobStates = mapOf(
    "pending" to "排队中", "starting" to "正在启动", "running" to "执行中", "done" to "已完成",
    "failed" to "失败", "stopping" to "正在停止", "stopped" to "已停止",
)

@Composable
internal fun ColumnScope.LegionOperationPage(
    data: WorkData, actions: WorkActions, operation: JSONObject, back: () -> Unit,
) {
    val op = operation
    val id = op.getString("id")
    val stage = op.getString("stage")
    val (status, symbol) = legionStages[stage] ?: (stage to "clock")
    val members = op.rows("members").associateBy { it.getString("id") }
    fun name(member: String) = members[member]?.optString("name") ?: member
    val winner = op.optString("winnerId")
    val jobs = op.rows("jobs").asReversed()
    val assignments = op.rows("assignments")
    val commands = if (data.canControl) op.operationActions() else emptyList()
    var expanded by rememberSaveable { mutableStateOf("") }
    var stopping by remember(stage, data.canControl) { mutableStateOf(false) }
    var rework by remember(stage, data.canControl) { mutableStateOf(false) }
    WorkHeader(op.getString("squadName"), back)
    LazyColumn(Modifier.weight(1f)) {
        item("overview") {
            IosSection(data.projectName(op.getString("projectId"))) {
                IosRow(separator = commands.isNotEmpty()) {
                    Column(verticalArrangement = Arrangement.spacedBy(SettingsGrid.stackGapY)) {
                        IosLabel("$status · 第 ${op.optInt("round")} 轮", symbol, IosFont.headline)
                        SelectionContainer { T(op.getString("task")) }
                        if (op.optString("error").isNotBlank()) T(op.getString("error"), IosFont.subheadline, Theme.Status.failed)
                        if (winner.isNotBlank()) IosLabel("已选用 ${name(winner)} 的方案", "checkmark.circle", IosFont.subheadline)
                    }
                }
                commands.forEachIndexed { i, action ->
                    val line = i < commands.lastIndex
                    when (action) {
                        "confirm" -> WorkAction("确认计划", "checklist", actions.canEdit, separator = line) {
                            actions.legion(LegionEdit.operation(action, id))
                        }
                        "accept" -> WorkAction("验收通过", "checkmark.circle", actions.canEdit, separator = line) {
                            actions.legion(LegionEdit.operation(action, id))
                        }
                        "retry" -> WorkAction("重试失败任务", "arrow.clockwise", actions.canEdit, separator = line) {
                            actions.legion(LegionEdit.operation(action, id))
                        }
                        "rework" -> WorkAction(if (stage == "awaiting_plan") "打回计划" else "打回修改",
                            "arrow.counterclockwise", actions.canEdit, separator = line) { rework = true }
                        "stop" -> WorkAction("停止行动", "stop.circle", actions.canEdit, destructive = true) { stopping = true }
                    }
                }
            }
        }
        item("results") {
            WorkReport("行动结果", op.optString("summary"))
            WorkReport("审查意见", op.optString("review"))
            WorkReport("打回意见", op.optString("feedback"))
        }
        if (stage == "awaiting_plan") item("plan") { Plan(op, assignments, ::name) }
        itemsIndexed(jobs, key = { _, job -> job.getString("id") }) { i, job ->
            val jobId = job.getString("id")
            val memberId = job.getString("memberId")
            val role = legionRoles[members[memberId]?.optString("role").orEmpty()].orEmpty()
            val person = name(memberId)
            val label = if (role.isEmpty() || role == person) person else "$person · $role"
            val jobStage = job.getString("stage")
            val state = job.getString("status")
            val show = expanded == jobId
            IosSection(if (i == 0) "成员报告" else null) {
                IosRow(onClick = { expanded = if (show) "" else jobId }, separator = show) {
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(SettingsGrid.subtitleGapY)) {
                        T(label, IosFont.body.medium)
                        val stageName = when (jobStage) {
                            "scouting" -> "侦察"
                            "implementing" -> "实施"
                            "reviewing" -> "审查"
                            else -> legionStages[jobStage]?.first ?: jobStage
                        }
                        T("第 ${job.optInt("round")} 轮 · $stageName · ${jobStates[state] ?: state}", IosFont.footnote,
                            if (state == "failed") Theme.Status.failed else Sys.secondaryLabel)
                    }
                    if (state == "running" || state == "starting") Spinner()
                    Sym(if (show) "chevron.up" else "chevron.down", 14.dp, Sys.secondaryLabel,
                        Modifier.padding(start = SettingsGrid.accessoryGapX))
                }
                if (show) {
                    WorkSession(data, actions, job.optString("sessionId"))
                    IosRow(separator = false) {
                        Column(verticalArrangement = Arrangement.spacedBy(SettingsGrid.stackGapY)) {
                            TaskDescription(job)
                            if (job.optString("feedback").isNotBlank()) T("打回意见 · ${job.getString("feedback")}", IosFont.subheadline)
                            if (job.optString("error").isNotBlank()) T(job.getString("error"), IosFont.subheadline, Theme.Status.failed)
                            if (job.optString("output").isNotBlank()) MarkdownMessage(job.getString("output"))
                        }
                    }
                }
            }
        }
        if (stage != "awaiting_plan") item("plan") { Plan(op, assignments, ::name) }
        item("instructions") {
            WorkReport("常驻指令", op.optString("orders"))
            WorkReport("验收标准", op.optString("objectives"))
        }
    }
    if (stopping && "stop" in commands) {
        WorkConfirm("停止行动？", "将停止「${op.getString("squadName").take(40)}」的本次行动及正在执行的成员任务。", { stopping = false }, "停止") {
            actions.legion(LegionEdit.operation("stop", id))
        }
    }
    if (rework && "rework" in commands) {
        val plan = stage == "awaiting_plan"
        var feedback by remember { mutableStateOf("") }
        var target by remember(stage) { mutableStateOf("") }
        val targets = mapOf("" to "所有已分工的工程师") + assignments.associate {
            val member = it.getString("memberId")
            member to name(member)
        }
        WorkForm(if (plan) "打回计划" else "打回修改", actions, feedback.isNotBlank() && target in targets, { rework = false }, {
            actions.legion(LegionEdit.rework(id, feedback, target)) { rework = false }
        }, "打回") {
            if (plan) T("由指挥官修改计划", IosFont.subheadline, Sys.secondaryLabel)
            else WorkPicker("返工成员", target, targets) { target = it }
            WorkField("修改要求", feedback, lines = 4) { feedback = it }
        }
    }
}

@Composable
private fun Plan(op: JSONObject, assignments: List<JSONObject>, name: (String) -> String) {
    WorkReport("行动计划", op.optString("plan"))
    if (assignments.isNotEmpty()) IosSection("任务分工") {
        assignments.forEachIndexed { i, row ->
            IosRow(separator = i < assignments.lastIndex) {
                Column(verticalArrangement = Arrangement.spacedBy(SettingsGrid.subtitleGapY)) {
                    T(name(row.getString("memberId")), IosFont.headline)
                    TaskDescription(row)
                }
            }
        }
    }
}

@Composable
private fun TaskDescription(row: JSONObject) {
    val paths = row.optJSONArray("paths")
    val locations = buildList {
        if (paths != null) for (i in 0 until paths.length()) add(paths.getString(i))
        if (row.optString("branch").isNotBlank()) add("分支 · ${row.getString("branch")}")
        if (row.optString("worktreePath").isNotBlank()) add(row.getString("worktreePath"))
    }
    SelectionContainer {
        Column(verticalArrangement = Arrangement.spacedBy(SettingsGrid.subtitleGapY)) {
            T(row.getString("task"), IosFont.subheadline)
            if (locations.isNotEmpty()) T(locations.joinToString("\n"), IosFont.footnote, Sys.secondaryLabel)
        }
    }
}
