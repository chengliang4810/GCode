package dev.gcode.mobile

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import hostkit.Client
import kotlinx.coroutines.*
import org.json.JSONObject

internal class WorkActions(
    private val host: Client,
    private val scope: CoroutineScope,
    private val current: State<WorkData?>,
    val openSession: (String) -> Unit,
) {
    var busy by mutableStateOf(false)
        private set
    var failure by mutableStateOf("")
    val ready get() = current.value?.offline == false && !busy
    val canEdit get() = current.value?.canEdit == true && !busy

    fun board(input: JSONObject, done: () -> Unit = {}) {
        if (canEdit) submit(input, host::editBoard, done)
    }

    fun legion(input: JSONObject, done: () -> Unit = {}) {
        if (canEdit) submit(input, host::editLegion, done)
    }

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

internal enum class WorkArea(val title: String) {
    Boards("看板"), Legion("军团");

    companion object {
        fun restore(name: String?) = entries.find { it.name == name } ?: Boards
    }
}

internal data class WorkTarget(val boardID: String, val cardID: String, val operationID: String) {
    fun area(data: WorkData): WorkArea? {
        if (operationID.isNotBlank()) {
            return WorkArea.Legion.takeIf { data.operations.any { it.optString("id") == operationID } }
        }
        val board = data.boards.find { it.getString("id") == boardID } ?: return null
        return WorkArea.Boards.takeIf { cardID.isBlank() || board.rows("cards").any { it.getString("id") == cardID } }
    }
}

@Composable
internal fun ColumnScope.WorkHome(
    host: Client, snapshot: JSONObject?, live: Boolean, error: String, selectedProject: String,
    route: WorkTarget?, routed: () -> Unit, memoryOnly: Boolean, retry: () -> Unit, exit: () -> Unit, openSession: (String) -> Unit,
) {
    val data = remember(snapshot, selectedProject) { snapshot?.let { WorkData(it, selectedProject) } }
    val offline = error.isNotEmpty() || data?.offline == true
    val current = rememberUpdatedState(data.takeIf { live && error.isEmpty() })
    val tasks = rememberCoroutineScope()
    val actions = remember(host) { WorkActions(host, tasks, current, openSession) }
    val pages = rememberSaveableStateHolder()
    val areaKey = "workArea:${Computers.active}"
    var area by remember(areaKey) { mutableStateOf(WorkArea.restore(mobilePrefs.getString(areaKey, null))) }
    fun select(value: WorkArea) {
        area = value
        mobilePrefs.edit().putString(areaKey, value.name).apply()
    }
    val destination = if (route != null && data != null && !memoryOnly && live) route.area(data) else null
    if (route != null && data != null && !memoryOnly && live && destination != area) {
        LaunchedEffect(route, destination) {
            if (destination != null) select(destination) else {
                actions.failure = "通知对应的任务已不存在或不可访问。"
                routed()
            }
        }
    }
    val memory = data?.memory
    if (memoryOnly && live && data != null && memory == null) LaunchedEffect(Unit) { exit() }

    if (offline) {
        IosRow(onClick = retry, separator = false) {
            Sym("wifi.exclamationmark", 18.dp, Theme.Status.failed)
            T(error.ifBlank { data?.error.orEmpty() }.ifBlank { "与电脑的连接已中断" }, IosFont.footnote, Sys.secondaryLabel,
                Modifier.weight(1f).padding(horizontal = SettingsGrid.inlineGapX), maxLines = 2)
            T("重试", IosFont.body.medium, Theme.accent)
        }
    }
    when {
        data == null -> {
            if (memoryOnly) WorkHeader("记忆", exit) else NavBar(title = { NavTitle("工作台") })
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                if (!offline) Spinner()
            }
        }
        memoryOnly -> if (memory != null) MemoryPage(data, memory, actions, exit)
        else -> pages.SaveableStateProvider(area.name) {
            val picker: @Composable () -> Unit = {
                SegmentedPicker(WorkArea.entries, area, { it.title }, ::select)
            }
            val target = route.takeIf { destination == area }
            CompositionLocalProvider(LocalWorkReadOnly provides !data.canControl) {
                when (area) {
                    WorkArea.Boards -> BoardsPage(data, actions, picker, target, routed)
                    WorkArea.Legion -> LegionPage(data, actions, picker, target, routed)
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
    }, trailing = { if (!LocalWorkReadOnly.current) trailing() })
}
