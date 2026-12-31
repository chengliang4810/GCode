package dev.gcode.mobile

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.IconButton
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Modifier

@Composable
internal fun ComputerBar(
    computers: List<Computer>, active: String, online: Set<String>, select: (String) -> Unit,
    add: () -> Unit, forget: (String) -> Unit,
) {
    var expanded by rememberSaveable { mutableStateOf(false) }
    val current = computers.find { it.key == active }
    var center by rememberSaveable { mutableStateOf(false) }
    Box(Modifier.fillMaxWidth()) {
        IosRow(onClick = { expanded = true }, separator = false, contentPadding = SettingsGrid.controlRowPadding) {
            if (current == null) Sym("desktopcomputer", SettingsGrid.iconWidth, Theme.accent)
            else ComputerStatus(active in online)
            T(current?.name ?: "选择电脑", IosFont.headline,
                modifier = Modifier.weight(1f).padding(horizontal = SettingsGrid.rowGapX), maxLines = 1)
            Sym("chevron.up.chevron.down", IosFont.body, Sys.secondaryLabel, contentDescription = "切换电脑")
            val unread = MobileNotifications.items.count { !it.read }
            IconButton(onClick = { center = true }) {
                Sym(if (unread > 0) "envelope" else "bell", SettingsGrid.iconWidth, Theme.accent,
                    contentDescription = "通知中心，${unread} 条未读")
            }
        }
        MobileNotifications.banner?.let { item ->
            if (center || expanded) LaunchedEffect(item) {
                if (MobileNotifications.banner == item) MobileNotifications.dismiss()
            } else ForegroundNotice(item)
        }
    }
    if (center) NotificationCenterSheet { center = false }
    if (!expanded) return
    var removing by remember { mutableStateOf<String?>(null) }
    IosSheet(onDismiss = { expanded = false }, background = Theme.Surface.grouped) {
        NavBar(title = { NavTitle("切换电脑") }, inSheet = true, trailing = {
            NavTextButton("完成", onClick = { expanded = false })
        })
        Column(Modifier.verticalScroll(rememberScrollState()).iosBottomSafeArea()) {
            IosSection {
                computers.forEach { computer ->
                    key(computer.key) {
                        val selected = computer.key == active
                        IosRow(onClick = {
                            expanded = false
                            if (!selected) select(computer.key)
                        }, contentPadding = SettingsGrid.controlRowPadding) {
                            ComputerStatus(computer.key in online)
                            T(computer.name, modifier = Modifier.weight(1f).padding(horizontal = SettingsGrid.rowGapX))
                            if (selected) Sym("checkmark", IosFont.body, Theme.accent, contentDescription = "当前电脑")
                            IconButton(onClick = { removing = computer.key }) {
                                Sym("trash", IosFont.body, Theme.Palette.destructive, contentDescription = "解除与${computer.name}的配对")
                            }
                        }
                    }
                }
                WorkLink("添加电脑", "plus", "", separator = false) {
                    expanded = false
                    add()
                }
            }
        }
        computers.find { it.key == removing }?.let { computer ->
            IosAlert("解除与${computer.name}的配对？", "此手机将删除连接凭据，重新连接需要扫码。", listOf(
                AlertButton("取消", AlertButton.Role.Cancel) { removing = null },
                AlertButton("解除配对", AlertButton.Role.Destructive) {
                    removing = null
                    expanded = false
                    forget(computer.key)
                }
            ), onDismiss = { removing = null })
        }
    }
}

@Composable
private fun ComputerStatus(online: Boolean) {
    Sym(if (online) "checkmark.circle.fill" else "xmark.circle", SettingsGrid.iconWidth,
        if (online) Theme.Status.done else Theme.Status.failed,
        contentDescription = if (online) "已连接" else "离线")
}
