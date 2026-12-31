package dev.gcode.mobile

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.*
import androidx.compose.foundation.selection.toggleable
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.foundation.layout.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.*

object Appearance {
    var mode by mutableIntStateOf(mobilePrefs.getInt("mode",0).coerceIn(0,2))
        private set
    fun select(value:Int){
        mode=value
        mobilePrefs.edit().putInt("mode",value).apply()
    }
}

private enum class SettingsPage { Home, Devices, Appearance, Notifications }

@Composable
fun SettingsView(
    offline: Boolean, deviceID: String, computers: List<Computer>, switch: (Computer?) -> Unit,
    desktop: () -> Unit, forget: () -> Unit, openMemory: (() -> Unit)?
) {
    var page by rememberSaveable { mutableStateOf(SettingsPage.Home) }
    BackHandler(page != SettingsPage.Home) { page = SettingsPage.Home }
    val homeScroll = rememberScrollState()
    val active = computers.find { it.key == Computers.active }
    Column(Modifier.fillMaxSize().background(Theme.Surface.grouped)) {
        when (page) {
            SettingsPage.Home -> NavBar(title = { NavTitle("我的") })
            SettingsPage.Devices -> WorkHeader("设备管理", { page = SettingsPage.Home })
            SettingsPage.Notifications -> WorkHeader("通知与后台", { page = SettingsPage.Home })
            SettingsPage.Appearance -> WorkHeader("外观与文字", { page = SettingsPage.Home })
        }
        key(page) {
            val scroll = if (page == SettingsPage.Home) homeScroll else rememberScrollState()
            Column(Modifier.fillMaxWidth().verticalScroll(scroll).padding(vertical = SettingsGrid.rootTop)) {
                when (page) {
                    SettingsPage.Home -> {
                        IosSection {
                            IosRow(onClick = { page = SettingsPage.Devices }) {
                                Sym("desktopcomputer", SettingsGrid.iconWidth + SettingsGrid.rowGapX, Theme.accent)
                                Column(Modifier.weight(1f).padding(horizontal = SettingsGrid.rowGapX),
                                    verticalArrangement = Arrangement.spacedBy(SettingsGrid.sampleGapY)) {
                                    T(active?.name ?: "当前电脑", IosFont.title2, maxLines = 2)
                                    Row(verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(SettingsGrid.plainRowGapX)) {
                                        Sym(if (offline) "xmark.circle" else "checkmark.circle.fill", IosFont.footnote,
                                            if (offline) Theme.Status.failed else Theme.Status.done,
                                            contentDescription = if (offline) "离线" else "已连接")
                                        T("设备管理", IosFont.footnote, Sys.secondaryLabel)
                                    }
                                }
                                Disclosure()
                            }
                            WorkLink("远程桌面", "display", "", separator = false, onClick = desktop)
                        }
                        IosSection("偏好设置") {
                            WorkLink("通知与后台", "bell", "") { page = SettingsPage.Notifications }
                            WorkLink("外观与文字", "paintbrush", "", separator = openMemory != null) {
                                page = SettingsPage.Appearance
                            }
                            if (openMemory != null) WorkLink("记忆", "brain", "", separator = false, onClick = openMemory)
                        }
                        AppUpdateSection()
                    }
                    SettingsPage.Devices -> DeviceSettings(active, deviceID, computers, switch, forget)
                    SettingsPage.Appearance -> AppearanceSettings()
                    SettingsPage.Notifications -> NotificationPreferences(computers)
                }
            }
        }
    }
}

@Composable
private fun DeviceSettings(
    active: Computer?, deviceID: String, computers: List<Computer>, switch: (Computer?) -> Unit, forget: () -> Unit
) {
    var confirm by remember { mutableStateOf(false) }
    IosSection("当前电脑") {
        IosRow(separator = false) {
            Column(verticalArrangement = Arrangement.spacedBy(SettingsGrid.subtitleGapY)) {
                T(active?.name ?: "当前电脑", IosFont.headline)
                if (deviceID.isNotBlank()) T("本机配对编号 $deviceID", IosFont.footnote, Sys.secondaryLabel)
            }
        }
    }
    IosSection("其他电脑") {
        computers.filterNot { it.key == Computers.active }.forEach { pc ->
            WorkLink(pc.name, "desktopcomputer", "") { switch(pc) }
        }
        WorkLink("添加电脑", "plus", "", separator = false) { switch(null) }
    }
    IosSection {
        IosRow(onClick = { confirm = true }, separator = false) {
            T("解除本机配对", color = Theme.Palette.destructive)
        }
    }
    if (confirm) IosAlert("解除配对？", "此手机将删除连接凭据，重新连接需要扫码。", listOf(
        AlertButton("取消", AlertButton.Role.Cancel) { confirm = false },
        AlertButton("解除配对", AlertButton.Role.Destructive) { confirm = false; forget() }
    ), onDismiss = { confirm = false })
}

@Composable
private fun AppearanceSettings() {
    IosSection("主题") {
        IosRow(separator = false, contentPadding = SettingsGrid.pickerRowPadding) {
            SegmentedPicker(listOf(0, 1, 2), Appearance.mode, { listOf("跟随系统", "浅色", "深色")[it] },
                Appearance::select, Modifier.fillMaxWidth())
        }
    }
    IosSection("文字大小") {
        IosRow(contentPadding = SettingsGrid.pickerRowPadding) {
            SegmentedPicker(TextSize.entries, TextSizePref.current, { listOf("小", "标准", "大", "特大")[it.ordinal] },
                TextSizePref::set, Modifier.fillMaxWidth())
        }
        IosRow { T("你好，GCode", IosFont.body) }
        Preference("系统字体", SystemFont.on, SystemFont::set, separator = false)
    }
    IosSection {
        Preference("视觉效果", VisualEffects.on, VisualEffects::set, separator = VisualEffects.on)
        if (VisualEffects.on) Preference("聊天水波纹", ChatWater.on, ChatWater::set, separator = false)
    }
}

@Composable
private fun Preference(title: String, value: Boolean, set: (Boolean) -> Unit, separator: Boolean) {
    IosRow(Modifier.toggleable(value, role = Role.Switch, onValueChange = set),
        separator = separator, contentPadding = SettingsGrid.controlRowPadding) {
        T(title, modifier = Modifier.weight(1f))
        Box(Modifier.clearAndSetSemantics {}) { IosToggle(value, set) }
    }
}

@Composable
private fun NotificationPreferences(computers: List<Computer>) {
    val notifications = rememberNotificationSettings()
    IosSection("通知") {
        Preference("应用内提醒", MobileNotifications.inApp, MobileNotifications::setInApp, separator = true)
        Preference("系统通知", notifications.enabled, { notifications.setEnabled(it) }, separator = true)
        Preference("显示通知预览", notifications.preview, { notifications.setPreview(it) }, separator = !notifications.allowed)
        if (!notifications.allowed) {
            WorkLink("允许系统通知", "bell.slash", "系统通知权限未开启", separator = false) {
                notifications.requestPermission()
            }
        }
    }
    IosSection("后台", footer = "接收后台提醒需允许系统通知并开启后台连接。运行时会显示常驻通知，可能增加耗电量。") {
        Preference("后台保持连接", notifications.background, { notifications.setBackground(it) }, separator = false)
    }
    if (computers.size > 1) IosSection("设备通知") {
        computers.forEachIndexed { index, pc ->
            Preference(pc.name, MobileNotifications.enabledDevice(pc.key),
                { MobileNotifications.setDevice(pc.key, it) }, separator = index < computers.lastIndex)
        }
    }
    IosSection("通知类型") {
        noticeKinds.entries.forEachIndexed { index, (kind, title) ->
            Preference(title, notifications.enabledKind(kind), { notifications.setKind(kind, it) },
                separator = index < noticeKinds.size - 1)
        }
    }
}
