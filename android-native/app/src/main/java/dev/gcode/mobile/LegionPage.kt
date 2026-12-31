package dev.gcode.mobile

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Modifier
import org.json.JSONObject

private val templates = linkedMapOf("light" to "轻量", "standard" to "标准", "assault" to "突击")
internal val legionRoles = mapOf("commander" to "指挥官", "scout" to "侦察员", "engineer" to "工程师", "reviewer" to "审查员")

internal val legionStages = mapOf(
    "scouting" to ("侦察中" to "magnifyingglass"),
    "planning" to ("制定计划" to "pencil"),
    "awaiting_plan" to ("等待确认计划" to "checklist"),
    "implementing" to ("执行中" to "play.fill"),
    "reviewing" to ("审查中" to "doc.text"),
    "changes_requested" to ("审查要求修改" to "arrow.counterclockwise"),
    "finalizing" to ("汇总结果" to "doc.on.clipboard"),
    "awaiting_acceptance" to ("等待验收" to "clock"),
    "accepted" to ("已验收" to "checkmark.circle"),
    "failed" to ("执行失败" to "exclamationmark.triangle"),
    "stopping" to ("正在停止" to "pause.circle"),
    "stopped" to ("已停止" to "stop.circle"),
)

@Composable
internal fun ColumnScope.LegionPage(data: WorkData, actions: WorkActions, picker: @Composable () -> Unit,
    route: WorkTarget?, routed: () -> Unit
) {
    var squadId by rememberSaveable { mutableStateOf("") }
    var operationId by rememberSaveable { mutableStateOf("") }
    if (route != null) LaunchedEffect(route) {
        squadId = ""
        operationId = route.operationID
        routed()
    }
    var creating by remember(data.canControl) { mutableStateOf(false) }
    val list = rememberLazyListState()
    val operation = data.operations.find { it.optString("id") == operationId }
    val squad = data.squads.find { it.optString("id") == squadId }
    if (operation != null) {
        key(operationId) { LegionOperationPage(data, actions, operation) { operationId = "" } }
        return
    }
    if (squad != null) {
        key(squadId) { SquadPage(data, actions, squad, { squadId = "" }, { operationId = it }) }
        return
    }
    val canCreate = data.projects.isNotEmpty() && actions.canEdit
    NavBar(title = picker, principal = true, trailing = {
        if (data.canControl) NavCircleButton("plus", "新建小队", enabled = canCreate) { creating = true }
    })
    val (active, past) = remember(data.operations) { data.operations.partition { it.activeOperation() } }
    LazyColumn(Modifier.weight(1f), state = list) {
        operations("当前行动", active, data) { operationId = it }
        if (data.squads.isEmpty()) item {
            ContentUnavailable("暂无小队", "person.2", if (data.canControl && data.projects.isEmpty()) "请先在电脑上添加项目。" else null) {
                if (canCreate) BorderedButton("新建小队") { creating = true }
            }
        }
        itemsIndexed(data.squads, key = { _, row -> row.getString("id") }) { i, row ->
            val id = row.getString("id")
            val op = active.find { it.optString("squadId") == id }
            val status = if (op != null) "行动中" else "${row.rows("members").size} 名成员"
            IosSection(if (i == 0) "小队" else null, modifier = workRowMotion()) {
                WorkLink(row.getString("name"), "person.2", squadSummary(data, row) + " · " + status, false) {
                    squadId = id
                }
            }
        }
        operations("历史行动", past, data) { operationId = it }
    }
    if (creating) SquadForm(data, actions, null) { creating = false }
}

private fun LazyListScope.operations(title: String, rows: List<JSONObject>, data: WorkData, open: (String) -> Unit) {
    itemsIndexed(rows, key = { _, row -> row.getString("id") }) { i, op ->
        val stage = op.getString("stage")
        val (status, symbol) = legionStages[stage] ?: (stage to "clock")
        val project = data.projectName(op.getString("projectId"))
        IosSection(if (i == 0) title else null, modifier = workRowMotion()) {
            WorkLink(op.getString("task"), symbol, "${op.getString("squadName")} · $project · $status", false) {
                open(op.getString("id"))
            }
        }
    }
}

private fun squadSummary(data: WorkData, squad: JSONObject): String {
    val template = squad.getString("template")
    return data.projectName(squad.getString("projectId")) + " · " + (templates[template] ?: template)
}

@Composable
private fun ColumnScope.SquadPage(
    data: WorkData, actions: WorkActions, squad: JSONObject, back: () -> Unit, open: (String) -> Unit,
) {
    val id = squad.getString("id")
    val project = squad.getString("projectId")
    val catalog = data.catalog(project)
    val name = squad.getString("name")
    val occupied = data.operations.find { it.optString("projectId") == project && it.activeOperation() }
    val inUse = occupied?.optString("squadId") == id
    val canDeploy = occupied == null && project in data.projects
    var edit by remember(inUse, data.canControl) { mutableStateOf(false) }
    var delete by remember(inUse, data.canControl) { mutableStateOf(false) }
    var deploy by remember(canDeploy, data.canControl) { mutableStateOf(false) }
    WorkHeader(name, back) {
        if (!inUse) NavCircleButton("pencil", "编辑小队", enabled = actions.canEdit) { edit = true }
    }
    Column(Modifier.weight(1f).verticalScroll(rememberScrollState())) {
        val summary = squadSummary(data, squad)
        val showOperation = occupied != null || data.canControl
        if (showOperation) IosSection(summary) {
            if (occupied != null) {
                WorkLink(if (inUse) "查看当前行动" else "项目已有行动", "flag", occupied.getString("task"), false) {
                    open(occupied.getString("id"))
                }
            } else {
                WorkAction(if (canDeploy) "部署任务" else "项目已不可用", "play.fill", canDeploy && actions.canEdit) { deploy = true }
            }
        }
        val members = squad.rows("members")
        IosSection("小队成员", footer = if (showOperation) null else summary) {
            members.forEachIndexed { i, member ->
                val agent = member.optString("agent")
                val model = member.optString("modelId")
                val role = legionRoles[member.getString("role")].orEmpty()
                val person = member.getString("name")
                IosRow(separator = i < members.lastIndex) {
                    Column(verticalArrangement = Arrangement.spacedBy(SettingsGrid.subtitleGapY)) {
                        T(if (person == role) person else "$person · $role", IosFont.headline)
                        val detail = listOf(data.agents[agent] ?: agent, catalog.names[model] ?: model,
                            member.optString("reasoning"), member.optString("area")).filter { it.isNotBlank() }
                        if (detail.isNotEmpty()) T(detail.joinToString(" · "), IosFont.footnote, Sys.secondaryLabel)
                        if (member.optString("instructions").isNotBlank()) T(member.getString("instructions"), IosFont.subheadline)
                    }
                }
            }
        }
        WorkReport("常驻指令", squad.optString("orders"))
        WorkReport("验收标准", squad.optString("objectives"))
        if (data.canControl && !inUse) IosSection {
            WorkAction("删除小队", "trash", actions.canEdit, destructive = true) { delete = true }
        }
    }
    if (deploy && canDeploy) {
        var task by remember { mutableStateOf("") }
        WorkForm("部署任务", actions, task.isNotBlank(), { deploy = false }, {
            actions.legion(LegionEdit.deploy(id, task)) { deploy = false }
        }, "部署") {
            T("$name · ${data.projectName(project)}", IosFont.headline)
            WorkField("交给小队的任务", task, lines = 5) { task = it }
        }
    }
    if (edit && !inUse) SquadForm(data, actions, squad) { edit = false }
    if (delete && !inUse) WorkConfirm("删除小队？", "将删除「${name.take(40)}」及成员配置。", { delete = false }) {
        actions.legion(LegionEdit.delete(id), back)
    }
}

@Composable
private fun SquadForm(data: WorkData, actions: WorkActions, squad: JSONObject?, dismiss: () -> Unit) {
    var name by remember { mutableStateOf(squad?.optString("name").orEmpty()) }
    var project by remember { mutableStateOf(squad?.getString("projectId") ?: data.defaultProject) }
    var template by remember { mutableStateOf(squad?.getString("template") ?: "standard") }
    var orders by remember { mutableStateOf(squad?.optString("orders").orEmpty()) }
    var objectives by remember { mutableStateOf(squad?.optString("objectives").orEmpty()) }
    val members = remember { squad?.rows("members").orEmpty().map { MemberDraft(it) } }
    val catalog = data.catalog(project)
    val valid = project in data.projects && (squad == null || name.isNotBlank()) &&
        members.all { it.name.isNotBlank() && data.canAssign(it.role, it.agent) && catalog.allowsOverride(it.model) }
    WorkForm(if (squad == null) "新建小队" else "编辑小队", actions, valid, dismiss, {
        actions.legion(LegionEdit.squad(squad?.getString("id").orEmpty(), project, name, template,
            orders, objectives, members.map { it.toJson() }), dismiss)
    }) {
        WorkField("小队名称", name, placeholder = "${templates[template]}小队") { name = it }
        WorkPicker("项目", project, data.projects, enabled = squad == null) { project = it }
        if (squad == null) {
            SegmentedPicker(templates.keys.toList(), template, { templates.getValue(it) }, { if (!actions.busy) template = it })
            val description = when (template) {
                "light" -> "指挥官制定计划，一名工程师实现，审查员检查结果。"
                "assault" -> "三名工程师在独立工作树中尝试同一个任务，审查员选出方案。"
                else -> "侦察员先调查，指挥官制定计划，两名工程师分工并行，最后由审查员检查。"
            }
            T(description, IosFont.footnote, Sys.secondaryLabel)
        } else {
            members.forEach { member -> MemberEditor(data, member, template, catalog) }
        }
        WorkField("常驻指令", orders, lines = 2) { orders = it }
        WorkField("验收标准", objectives, lines = 2) { objectives = it }
    }
}
