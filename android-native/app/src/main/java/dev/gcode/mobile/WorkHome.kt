package dev.gcode.mobile

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import hostkit.Client
import kotlinx.coroutines.*
import org.json.JSONObject

internal class WorkActions(
    private val host: Client,
    private val scope: CoroutineScope,
    private val online: State<Boolean>,
    val openSession: (String) -> Unit,
) {
    var busy by mutableStateOf(false)
        private set
    var failure by mutableStateOf("")
    val ready get() = online.value && !busy

    fun board(input: JSONObject, done: () -> Unit = {}) = submit(input, host::editBoard, done)
    fun legion(input: JSONObject, done: () -> Unit = {}) = submit(input, host::editLegion, done)
    fun memory(input: JSONObject, done: () -> Unit = {}) = submit(input, host::editMemory, done)

    private fun submit(input: JSONObject, send: (String) -> Unit, done: () -> Unit) {
        if (!ready) return
        busy = true
        scope.launch {
            try {
                withContext(Dispatchers.IO) { send(input.toString()) }
                done()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                failure = e.message.orEmpty().ifBlank { "电脑未能完成操作，请重试。" }
            } finally {
                busy = false
            }
        }
    }
}

private enum class WorkArea { Home, Boards, Legion, Memory }

@Composable
internal fun ColumnScope.WorkHome(
    host: Client, snapshot: JSONObject?, error: String, selectedProject: String,
    retry: () -> Unit, exit: () -> Unit, openSession: (String) -> Unit,
) {
    val data = remember(snapshot, selectedProject) { snapshot?.let { WorkData(it, selectedProject) } }
    val offline = error.isNotBlank() || snapshot?.optBoolean("Offline") == true
    val online = rememberUpdatedState(data != null && !offline)
    val tasks = rememberCoroutineScope()
    val actions = remember(host) { WorkActions(host, tasks, online, openSession) }
    var area by rememberSaveable { mutableStateOf(WorkArea.Home) }
    val home = { area = WorkArea.Home }
    val memory = data?.memory
    if (area == WorkArea.Memory && data != null && memory == null) LaunchedEffect(Unit) { home() }

    if (offline) {
        IosRow(onClick = retry, separator = false) {
            Sym("wifi.exclamationmark", 18.dp, Theme.Status.failed)
            T(error.ifBlank { "与电脑的连接已中断" }, IosFont.footnote, Sys.secondaryLabel,
                Modifier.weight(1f).padding(horizontal = SettingsGrid.inlineGapX), maxLines = 2)
            T("重试", IosFont.body.medium, Theme.accent)
        }
    }
    when {
        data == null -> {
            WorkHeader("工作台", exit)
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                if (!offline) Spinner()
            }
        }
        area == WorkArea.Boards -> BoardsPage(data, actions, home)
        area == WorkArea.Legion -> LegionPage(data, actions, home)
        area == WorkArea.Memory && memory != null -> MemoryPage(data, memory, actions, home)
        else -> {
            WorkHeader("工作台", exit)
            val review = data.boards.sumOf { board -> board.rows("cards").count { it.optString("column") == "review" } }
            val active = data.operations.count { it.activeOperation() }
            Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState())) {
                IosSection {
                    WorkLink("看板", "checklist", "${data.boards.size} 个看板 · $review 张卡片待验收") {
                        area = WorkArea.Boards
                    }
                    WorkLink("军团", "person.2", "${data.squads.size} 支小队 · $active 个行动未结束", memory != null) {
                        area = WorkArea.Legion
                    }
                    if (memory != null) {
                        val detail = if (memory.optBoolean("enabled")) "${memory.rows("entries").size} 条跨对话记忆" else "已关闭"
                        WorkLink("记忆", "brain", detail, false) { area = WorkArea.Memory }
                    }
                }
            }
        }
    }
    if (actions.failure.isNotBlank()) {
        IosAlert("操作失败", actions.failure, listOf(AlertButton("好")), onDismiss = { actions.failure = "" })
    }
}

@Composable
internal fun WorkHeader(title: String, back: () -> Unit, trailing: @Composable RowScope.() -> Unit = {}) {
    BackHandler(onBack = back)
    NavBar(title = { NavTitle(title) }, leading = {
        NavCircleButton("chevron.left", "返回", onClick = back)
    }, trailing = trailing)
}
