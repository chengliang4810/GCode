package dev.gcode.mobile

import android.net.ConnectivityManager
import android.net.Network
import android.os.Build
import androidx.compose.runtime.*
import androidx.lifecycle.ViewModel
import hostkit.Client
import hostkit.Hostkit
import hostkit.Submission
import kotlinx.coroutines.*
import org.json.JSONObject

internal data class ComputerWatch(val visible: Boolean, val work: Boolean, val id: String, val attempt: Int, val navigation: Int) {
    fun accepts(frame: JSONObject): Boolean = visible && !frame.optBoolean("Offline") &&
        frame.optString("Error").isEmpty() && frame.has("CanControl") && frame.optString("SessionID") == id
}

internal class ComputerConnection(val computer: Computer, val host: Client, private val visible: () -> Boolean) {
    val tasks = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    val screen = ComputerScreen()
    var online by mutableStateOf(false)
        private set
    private var confirmed by mutableStateOf<ComputerWatch?>(null)
    val ready get() = online && confirmed == watch()

    private fun watch() = screen.watch(visible() && MobileNotifications.foreground)

    init {
        tasks.launch {
            var reader: Job? = null
            snapshotFlow { watch() }.collect { watch ->
                // 新订阅会解除旧 next 的阻塞，不能先等待旧协程结束。
                reader?.cancel()
                confirmed = null
                reader = launch { read(watch) }
            }
        }
    }

    private suspend fun CoroutineScope.read(watch: ComputerWatch) {
        val (visible, work, id) = watch
        screen.error = ""
        try {
            val version = withContext(Dispatchers.IO) {
                synchronized(host) {
                    ensureActive()
                    when {
                        !visible -> host.watchAlerts()
                        work -> host.watchWork()
                        else -> host.watch(id)
                    }
                }
            }
            while (isActive) {
                val next = withContext(Dispatchers.IO) {
                    host.next(version).takeIf { it.isNotEmpty() }?.let(::JSONObject)
                }
                if (next == null || next.optString("Error").isNotEmpty()) {
                    screen.error = next?.optString("Error") ?: "连接已断开"
                    online = false
                    break
                }
                online = !next.optBoolean("Offline")
                MobileNotifications.update(computer, next)
                if (!visible) continue
                screen.receive(watch, next)
                confirmed = watch.takeIf { it.accepts(next) }
            }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            screen.error = "连接已断开"
            online = false
        }
    }

    fun reconnect() {
        host.wake()
        screen.attempt++
    }

    fun close() {
        tasks.cancel()
        host.close()
    }
}

internal class ComputerScreen {
    val tab = mutableStateOf(HostTab.Chat)
    val desktop = mutableStateOf<String?>(null)
    var selected by mutableStateOf<String?>(null)
    var answering by mutableStateOf<String?>(null)
    var workSession by mutableStateOf<String?>(null)
    var memoryRequested by mutableStateOf(false)
    var workPending by mutableStateOf(false)
    var canManageMemory by mutableStateOf(false)
    var snapshot by mutableStateOf(JSONObject())
    var workSnapshot by mutableStateOf<JSONObject?>(null)
    var error by mutableStateOf("")
    var attempt by mutableIntStateOf(0)
    var busy by mutableStateOf(false)
    val drafts = mutableStateMapOf<String, ChatDraft<Submission>>()
    val reading = mutableMapOf<String, ReadingAnchor>()
    val queueEdits = mutableStateMapOf<String, QueueEdit>()
    val questions = QuestionFrames()
    val projectDrafts = ProjectDrafts<Submission>()
    var fileDraft: FileDraft? = null
    val memoryOpen get() = tab.value == HostTab.Me && memoryRequested
    val watchingWork get() = tab.value.watchesWork(memoryOpen, workSession)
    val sessionID get() = (answering ?: workSession ?: selected).orEmpty()
    var navigation by mutableIntStateOf(0)
    var route by mutableStateOf<WorkTarget?>(null)

    fun watch(visible: Boolean): ComputerWatch {
        val work = visible && watchingWork
        return ComputerWatch(visible, work, if (visible && !work) sessionID else "", attempt, navigation)
    }

    fun receive(target: ComputerWatch, frame: JSONObject) {
        workPending = frame.optBoolean("WorkPending")
        canManageMemory = frame.optBoolean("CanManageMemory")
        if (!canManageMemory) memoryRequested = false
        if (target.work) workSnapshot = frame else snapshot = frame
        if (drafts.isEmpty() && queueEdits.isEmpty() && reading.isEmpty()) return
        if (target.work || target.id.isNotEmpty() || !target.accepts(frame) || target != watch(true)) return
        val sessions = frame.optJSONArray("Sessions") ?: return
        val missing = (drafts.keys + queueEdits.keys + reading.keys).toMutableSet()
        for (index in 0 until sessions.length()) {
            val id = sessions.optJSONObject(index)?.optString("ID")?.takeIf { it.isNotBlank() } ?: return
            missing.remove(id)
            if (missing.isEmpty()) return
        }
        for (id in missing) {
            reading.remove(id)
            if (drafts[id]?.inFlight == false) drafts.remove(id)
            if (queueEdits[id]?.saving == false) queueEdits.remove(id)
        }
    }

    fun switchTab(next: HostTab) {
        if (next != tab.value) {
            workSession = null
            answering = null
            desktop.value = null
            tab.value = next
        }
    }

    fun open(notice: MobileNotice) {
        desktop.value = null
        answering = null
        memoryRequested = false
        workSession = null
        if (notice.cardID.isNotBlank() || notice.boardID.isNotBlank() || notice.operationID.isNotBlank()) {
            tab.value = HostTab.Work
            workSnapshot = null
            route = WorkTarget(notice.boardID, notice.cardID, notice.operationID)
        } else {
            tab.value = HostTab.Chat
            reading.remove(notice.sessionID)
            selected = notice.sessionID.takeIf { it.isNotBlank() }
            route = null
        }
        navigation++
    }
}

internal class ComputerConnections : ViewModel() {
    private val tasks = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    val connections = mutableStateMapOf<String, ComputerConnection>()
    var computers by mutableStateOf(emptyList<Computer>())
        private set
    var adding by mutableStateOf(false)
    var active by mutableStateOf(Computers.active)
        private set
    var ready by mutableStateOf(false)
        private set
    private val network = Platform.context.getSystemService(ConnectivityManager::class.java)
    private val callback = object : ConnectivityManager.NetworkCallback() {
        private var current = network?.activeNetwork
        override fun onAvailable(network: Network) {
            if (network == current) return
            current = network
            tasks.launch { connections.values.forEach { it.host.networkChanged() } }
        }
        override fun onLost(network: Network) {
            if (network == current) current = null
        }
    }

    private val restoring = mutableMapOf<String, Job>()
    val failed = mutableStateMapOf<String, Boolean>()

    init {
        network?.registerDefaultNetworkCallback(callback)
        tasks.launch {
            computers = withContext(Dispatchers.IO) { Computers.list() }
            if (computers.none { it.key == active }) select(computers.firstOrNull()?.key.orEmpty())
            computers.forEach(::restore)
            ready = true
        }
    }

    fun restore(pc: Computer) {
        if (pc.key in connections || pc.key in restoring) return
        failed.remove(pc.key)
        restoring[pc.key] = tasks.launch {
            var opened: Client? = null
            try {
                withContext(Dispatchers.IO) {
                    val saved = requireNotNull(Keychain.get(pc.key))
                    opened = Hostkit.connect("", "", "", Build.MODEL, saved)
                }
                connections[pc.key] = ComputerConnection(pc, requireNotNull(opened)) { !adding && active == pc.key }
                if (active == pc.key) connections[active]?.screen?.switchTab(currentTab)
                opened = null
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                failed[pc.key] = true
            } finally {
                opened?.close()
                restoring.remove(pc.key, coroutineContext.job)
            }
        }
    }

    private var currentTab = HostTab.Chat

    fun select(key: String) {
        if (key == active) return
        currentTab = connections[active]?.screen?.tab?.value ?: currentTab
        connections[key]?.screen?.switchTab(currentTab)
        active = key
        Computers.select(key)
    }

    fun install(pc: Computer, host: Client) {
        restoring.remove(pc.key)?.cancel()
        failed.remove(pc.key)
        connections.put(pc.key, ComputerConnection(pc, host) { !adding && active == pc.key })?.close()
        computers = (computers.filterNot { it.key == pc.key } + pc).sortedBy { it.name }
        select(pc.key)
    }

    fun forget(key: String) {
        restoring.remove(key)?.cancel()
        connections.remove(key)?.close()
        failed.remove(key)
        Computers.forget(key)
        mobilePrefs.edit().remove("workArea:$key").apply()
        computers = computers.filterNot { it.key == key }
        if (key == active) select(computers.firstOrNull()?.key.orEmpty())
    }

    override fun onCleared() {
        network?.unregisterNetworkCallback(callback)
        tasks.cancel()
        connections.values.forEach { it.close() }
    }
}
