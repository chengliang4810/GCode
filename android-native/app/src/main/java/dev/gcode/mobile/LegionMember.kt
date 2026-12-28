package dev.gcode.mobile

import androidx.compose.foundation.layout.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import org.json.JSONObject

internal class MemberDraft(source: JSONObject) {
    private val id = source.getString("id")
    val role = source.getString("role")
    var name by mutableStateOf(source.getString("name"))
    var agent by mutableStateOf(source.optString("agent"))
    var model by mutableStateOf(source.optString("modelId"))
    var reasoning by mutableStateOf(source.optString("reasoning"))
    var area by mutableStateOf(source.optString("area"))
    var instructions by mutableStateOf(source.optString("instructions"))

    fun toJson() = JSONObject().put("id", id).put("role", role).put("name", name.trim())
        .put("agent", agent).put("modelId", model).put("reasoning", reasoning)
        .put("area", area.trim()).put("instructions", instructions.trim())
}

private val efforts = linkedMapOf(
    "" to "默认", "none" to "无", "minimal" to "最低", "low" to "低",
    "medium" to "中", "high" to "高", "xhigh" to "极高", "max" to "最大",
)

@Composable
internal fun MemberEditor(data: WorkData, member: MemberDraft, template: String, catalog: ModelCatalog) {
    var expanded by remember { mutableStateOf(false) }
    val role = legionRoles[member.role].orEmpty()
    IosRow(onClick = { expanded = !expanded }, separator = false) {
        T(listOf(member.name, role).distinct().filter { it.isNotBlank() }.joinToString(" · "),
            IosFont.body.medium, modifier = Modifier.weight(1f), maxLines = 2)
        if (!data.canAssign(member.role, member.agent)) {
            T("需选择可写智能体", IosFont.footnote, Theme.Status.failed)
        }
        Sym(if (expanded) "chevron.up" else "chevron.down", 14.dp, Sys.secondaryLabel)
    }
    if (!expanded) return
    WorkField("成员名称", member.name) { member.name = it }
    WorkPicker("智能体", member.agent, data.memberAgents(member.role)) { member.agent = it }
    WorkModelPicker(catalog, member.model, "默认") {
        if (it != member.model) {
            member.model = it
            member.reasoning = ""
        }
    }
    WorkPicker("推理强度", member.reasoning, efforts) { member.reasoning = it }
    if (member.role != "engineer" || template != "assault") {
        WorkField("负责目录（项目相对路径）", member.area) { member.area = it }
    }
    WorkField("成员指令", member.instructions, lines = 2) { member.instructions = it }
}
