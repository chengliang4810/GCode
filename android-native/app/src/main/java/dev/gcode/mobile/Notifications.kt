package dev.gcode.mobile

import android.content.Context
import android.content.Intent
import androidx.compose.runtime.*
import org.json.JSONArray
import org.json.JSONObject
import java.util.UUID

internal val noticePrefs get() = Platform.context.getSharedPreferences("notifications", Context.MODE_PRIVATE)

internal data class MobileNotice(
    val key: String, val deviceName: String, val id: String, val kind: String, val title: String,
    val sessionID: String, val boardID: String, val cardID: String, val operationID: String,
    val at: Long, val pending: Boolean, val read: Boolean,
) {
    fun same(other: MobileNotice?) = key == other?.key && id == other.id
}

private fun JSONObject.notice(computer: Computer, read: Boolean) = MobileNotice(
    computer.key, computer.name, optString("ID"), optString("Kind"), optString("Title"),
    optString("SessionID"), optString("BoardID"), optString("CardID"), optString("OperationID"),
    optLong("At"), optBoolean("Pending"), read,
)

private data class Receipt(val token: String, val item: MobileNotice) {
    fun json() = JSONObject().put("token", token).put("key", item.key).put("ID", item.id)
        .put("Kind", item.kind).put("SessionID", item.sessionID).put("BoardID", item.boardID)
        .put("CardID", item.cardID).put("OperationID", item.operationID).put("At", item.at)
        .put("Pending", item.pending).put("read", item.read)
}

internal val noticeOrder = compareByDescending<MobileNotice> { it.pending }.thenByDescending { it.at }

internal enum class Delivery { Silent, Banner, System }

internal fun MobileNotice.delivery(
    foreground: Boolean, currentKey: String, session: String?, inApp: Boolean, system: Boolean
): Delivery = when {
    read -> Delivery.Silent
    !foreground -> if (system) Delivery.System else Delivery.Silent
    !inApp || (key == currentKey && sessionID.isNotBlank() && session == sessionID) -> Delivery.Silent
    else -> Delivery.Banner
}

internal object MobileNotifications {
    private val options = mutableStateMapOf<String, Boolean>()
    private fun option(name: String, default: Boolean) = options[name] ?: noticePrefs.getBoolean(name, default)
    private fun save(name: String, value: Boolean) {
        options[name] = value
        noticePrefs.edit().putBoolean(name, value).apply()
    }
    val inApp get() = option("inApp", true)
    fun setInApp(value: Boolean) {
        save("inApp", value)
        if (!value) dismiss()
    }
    val enabled get() = option("enabled", true)
    val background get() = option("background", false)
    val preview get() = option("preview", false)
    fun enabledDevice(key: String) = option("device:$key", true)
    fun setDevice(key: String, enabled: Boolean) {
        save("device:$key", enabled)
        if (!enabled) silence { it.key == key }
    }
    fun enabledKind(kind: String) = option("kind:$kind", true)
    fun setKind(kind: String, enabled: Boolean) {
        save("kind:$kind", enabled)
        if (!enabled) silence { it.kind == kind }
    }
    fun setEnabled(value: Boolean) {
        save("enabled", value)
        if (!value) receipts.values.forEach { cancelNotice(it.token) }
    }
    fun setBackground(value: Boolean) = save("background", value)
    fun setPreview(value: Boolean) {
        save("preview", value)
        if (!value) silence { true }
    }
    var allowed by mutableStateOf(false)
        private set
    fun refreshPermission() { allowed = noticesAllowed() }
    var foreground by mutableStateOf(false)
        private set
    fun transition(active: Boolean) {
        foreground = active
        if (active) visible(currentKey, currentSession) else dismiss()
    }
    var items by mutableStateOf(emptyList<MobileNotice>())
        private set
    var banner by mutableStateOf<MobileNotice?>(null)
        private set
    var target by mutableStateOf<MobileNotice?>(null)
        private set
    private var currentKey = ""
    private var currentSession: String? = null
    private val receipts by lazy {
        val result = linkedMapOf<Pair<String, String>, Receipt>()
        val data = JSONArray(noticePrefs.getString("receipts", "[]")!!)
        for (i in 0 until data.length()) {
            val entry = data.getJSONObject(i)
            val item = entry.notice(Computer(entry.getString("key"), ""), entry.getBoolean("read"))
            result[item.key to item.id] = Receipt(entry.getString("token"), item)
        }
        result
    }

    private fun persist() {
        val data = JSONArray()
        receipts.values.forEach { data.put(it.json()) }
        noticePrefs.edit().putString("receipts", data.toString()).apply()
    }

    private fun visible(item: MobileNotice) = foreground && currentKey == item.key &&
        item.sessionID.isNotBlank() && currentSession == item.sessionID

    fun visible(key: String, sessionID: String?) {
        currentKey = key
        currentSession = sessionID
        if (foreground && !sessionID.isNullOrBlank()) markRead { visible(it) }
    }

    private fun silence(matches: (MobileNotice) -> Boolean) {
        if (banner?.let(matches) == true) dismiss()
        receipts.values.filter { !it.item.read && matches(it.item) }.forEach { cancelNotice(it.token) }
    }

    private fun markRead(matches: (MobileNotice) -> Boolean) {
        silence(matches)
        var changed = false
        for (entry in receipts.entries) {
            val receipt = entry.value
            if (!receipt.item.read && matches(receipt.item)) {
                entry.setValue(receipt.copy(item = receipt.item.copy(read = true)))
                changed = true
            }
        }
        if (!changed) return
        items = items.map { if (matches(it)) it.copy(read = true) else it }
        persist()
    }

    fun readAll() = markRead { true }
    fun dismiss() { banner = null }
    fun consumed() { target = null }
    fun open(item: MobileNotice) {
        markRead(item::same)
        target = item
    }

    fun accept(intent: Intent) {
        val token = noticeToken(intent) ?: return
        val receipt = receipts.values.firstOrNull { it.token == token } ?: return
        intent.action = null
        open(items.firstOrNull { it.same(receipt.item) } ?: receipt.item)
    }

    fun forget(key: String) {
        silence { it.key == key }
        if (target?.key == key) consumed()
        items = items.filterNot { it.key == key }
        receipts.keys.removeAll { it.first == key }
        options.remove("device:$key")
        noticePrefs.edit().remove("initialized:$key").remove("device:$key").apply()
        persist()
    }

    fun update(computer: Computer, snapshot: JSONObject) {
        if (snapshot.optBoolean("Offline") || snapshot.optString("Error").isNotBlank() || !snapshot.has("Alerts")) return
        val key = computer.key
        val alerts = snapshot.optJSONArray("Alerts") ?: JSONArray()
        val initial = !noticePrefs.getBoolean("initialized:$key", false)
        val incoming = linkedMapOf<String, MobileNotice>()
        var changed = false
        for (i in 0 until alerts.length()) {
            val json = alerts.optJSONObject(i) ?: continue
            val id = json.optString("ID")
            if (id.isBlank() || id in incoming) continue
            val previous = receipts[key to id]
            val item = json.notice(computer, previous?.item?.read ?: (initial && !json.optBoolean("Pending")))
            val notice = if (visible(item)) item.copy(read = true) else item
            incoming[id] = notice
            val receipt = Receipt(previous?.token ?: UUID.randomUUID().toString(), notice.copy(deviceName = "", title = ""))
            if (receipt == previous) continue
            receipts[key to id] = receipt
            changed = true
            if (previous != null) {
                if (notice.read || previous.item.pending && !notice.pending) cancelNotice(previous.token)
            } else if (enabledDevice(key) && enabledKind(notice.kind)) {
                when (notice.delivery(foreground, currentKey, currentSession, inApp, enabled && background && allowed)) {
                    Delivery.Silent -> Unit
                    Delivery.Banner -> if (banner == null || notice.pending && banner?.pending == false ||
                        notice.pending == banner?.pending && notice.at >= (banner?.at ?: 0)) banner = notice
                    Delivery.System -> postNotice(receipt.token, notice, preview)
                }
            }
        }
        val expired = receipts.values.filter { it.item.key == key && it.item.id !in incoming }
        for (receipt in expired.filter { it.item.pending }) {
            cancelNotice(receipt.token)
            if (receipt.item.same(banner)) dismiss()
            val item = receipt.item.copy(pending = false, read = true)
            receipts[key to item.id] = Receipt(UUID.randomUUID().toString(), item)
            changed = true
        }
        for (receipt in expired.sortedByDescending { it.item.at }.drop(256)) {
            cancelNotice(receipt.token)
            receipts.remove(key to receipt.item.id)
            changed = true
        }
        items = (items.filterNot { it.key == key } + incoming.values).sortedWith(noticeOrder)
        if (changed) persist()
        if (initial) noticePrefs.edit().putBoolean("initialized:$key", true).apply()
    }
}
