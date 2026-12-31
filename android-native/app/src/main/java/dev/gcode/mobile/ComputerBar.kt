package dev.gcode.mobile

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.IconButton
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.dp

internal class ComputerMenu(
    val computers: List<Computer>, val active: String, val online: Set<String>,
    val select: (String) -> Unit, val add: () -> Unit, val forget: (String) -> Unit,
    val reconnect: (() -> Unit)?,
)

@Composable
internal fun ColumnScope.ComputerContent(inset: Boolean, showNotice: Boolean, content: @Composable ColumnScope.() -> Unit) {
    Box(Modifier.fillMaxWidth().weight(1f)) {
        Column(
            Modifier.fillMaxSize().padding(horizontal = if (inset) Theme.Spacing.gutter else 0.dp),
            verticalArrangement = Arrangement.spacedBy(Theme.Spacing.compact),
            content = content,
        )
        if (showNotice && MobileNotifications.banner != null) {
            Box(Modifier.matchParentSize().padding(horizontal = Theme.Spacing.gutter)) {
                ForegroundNotice(Alignment.BottomCenter)
            }
        }
    }
}

@Composable
internal fun ComputerBar(
    menu: ComputerMenu, title: String? = null, back: (() -> Unit)? = null,
    actions: List<MenuItem> = emptyList(),
) {
    var expanded by rememberSaveable { mutableStateOf(false) }
    val current = menu.computers.find { it.key == menu.active }
    var center by rememberSaveable { mutableStateOf(false) }
    val unread = MobileNotifications.items.count { !it.read }
    BoxWithConstraints(Modifier.fillMaxWidth().padding(horizontal = Theme.Spacing.inline)) {
        val fontScale = LocalDensity.current.fontScale
        val collapse = title != null && actions.size > 1 &&
            maxWidth < Theme.Spacing.action * (actions.size + 2) + 156.dp * fontScale
        val compactName = title == null && maxWidth < Theme.Spacing.action * (actions.size + 1) + 110.dp * fontScale
        Row(Modifier.fillMaxWidth().heightIn(min = SettingsGrid.navBarH), verticalAlignment = Alignment.CenterVertically) {
            if (back != null) ComputerAction("chevron.left", "返回", back)
            Column(
                Modifier.weight(1f).pressableRow { expanded = true }
                    .heightIn(min = Theme.Spacing.action)
                    .padding(start = if (back == null) Theme.Spacing.inline else 0.dp, end = Theme.Spacing.compact),
                verticalArrangement = Arrangement.Center,
            ) {
                if (title != null) T(title, IosFont.headline, Theme.Text.primary, maxLines = 1)
                Row(verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(Theme.Spacing.compact)) {
                    val detail = title != null
                    if (current == null) Sym("desktopcomputer", 18.dp, Theme.accent)
                    else ComputerStatus(menu.active in menu.online, detail || compactName)
                    val style = when {
                        detail -> IosFont.footnote
                        compactName -> IosFont.footnote.semibold
                        else -> IosFont.headline
                    }
                    T(current?.name ?: "选择电脑", style,
                        if (detail) Theme.Text.detail else Theme.Text.primary, Modifier.weight(1f, false),
                        maxLines = if (detail) 1 else 2)
                    Sym("chevron.down", 12.dp, Theme.Text.detail, contentDescription = "切换电脑")
                }
            }
            ComputerAction(if (unread > 0) "envelope" else "bell", "通知中心，${unread} 条未读") { center = true }
            if (collapse) {
                var more by remember { mutableStateOf(false) }
                Box {
                    ComputerAction("ellipsis", "对话操作") { more = true }
                    IosMenu(more, { more = false }, actions, alignment = Alignment.TopEnd)
                }
            } else {
                for (action in actions) ComputerAction(requireNotNull(action.symbol), action.title, action.action)
            }
        }
        if (center || expanded) MobileNotifications.banner?.let { item ->
            LaunchedEffect(item) {
                if (MobileNotifications.banner == item) MobileNotifications.dismiss()
            }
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
            menu.reconnect?.let { retry ->
                IosSection {
                    WorkLink("重新连接", "arrow.clockwise", current?.name.orEmpty(), separator = false) {
                        expanded = false
                        retry()
                    }
                }
            }
            IosSection {
                menu.computers.forEach { computer ->
                    key(computer.key) {
                        val selected = computer.key == menu.active
                        IosRow(onClick = {
                            expanded = false
                            if (!selected) menu.select(computer.key)
                        }, contentPadding = SettingsGrid.controlRowPadding) {
                            ComputerStatus(computer.key in menu.online, false)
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
                    menu.add()
                }
            }
        }
        menu.computers.find { it.key == removing }?.let { computer ->
            IosAlert("解除与${computer.name}的配对？", "此手机将删除连接凭据，重新连接需要扫码。", listOf(
                AlertButton("取消", AlertButton.Role.Cancel) { removing = null },
                AlertButton("解除配对", AlertButton.Role.Destructive) {
                    removing = null
                    expanded = false
                    menu.forget(computer.key)
                }
            ), onDismiss = { removing = null })
        }
    }
}

@Composable
private fun ComputerAction(symbol: String, label: String, action: () -> Unit) {
    IconButton(onClick = action, modifier = Modifier.size(Theme.Spacing.action)) {
        Sym(symbol, 19.dp, Theme.Text.primary, contentDescription = label)
    }
}

@Composable
private fun ComputerStatus(online: Boolean, detail: Boolean) {
    Sym(if (online) "checkmark.circle.fill" else "xmark.circle", if (detail) 12.dp else 16.dp,
        if (online) Theme.Status.done else Theme.Status.failed,
        contentDescription = if (online) "已连接" else "离线")
}
