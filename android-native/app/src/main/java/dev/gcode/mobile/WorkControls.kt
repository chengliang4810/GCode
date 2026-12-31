package dev.gcode.mobile

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyItemScope
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.OutlinedTextField
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp

@Composable
internal fun LazyItemScope.workRowMotion() =
    if (plainEffects) Modifier else Modifier.animateItem(fadeInSpec = null)

@Composable
internal fun WorkLink(
    title: String, symbol: String, detail: String, separator: Boolean = true, enabled: Boolean = true,
    onClick: () -> Unit,
) {
    IosRow(onClick = onClick.takeIf { enabled }, separator = separator) {
        Sym(symbol, SettingsGrid.iconWidth, if (enabled) Theme.accent else Sys.secondaryLabel)
        Column(Modifier.weight(1f).padding(horizontal = SettingsGrid.rowGapX),
            verticalArrangement = Arrangement.spacedBy(SettingsGrid.subtitleGapY)) {
            T(title, IosFont.body.medium, if (enabled) Sys.label else Sys.secondaryLabel, maxLines = 2)
            if (detail.isNotBlank()) T(detail, IosFont.footnote, Sys.secondaryLabel, maxLines = 3)
        }
        Disclosure()
    }
}

internal val LocalWorkReadOnly = compositionLocalOf { false }
private val LocalFormSaving = compositionLocalOf { false }

@Composable
internal fun WorkForm(
    title: String, actions: WorkActions, valid: Boolean, cancel: () -> Unit, save: () -> Unit,
    submit: String = "保存", content: @Composable ColumnScope.() -> Unit,
) = EditorSheet(title, actions.busy, actions.ready, valid, cancel, save, submit, content)

@Composable
internal fun EditorSheet(
    title: String, busy: Boolean, ready: Boolean, valid: Boolean, cancel: () -> Unit, save: () -> Unit,
    submit: String, content: @Composable ColumnScope.() -> Unit,
) {
    IosSheet(
        onDismiss = { if (!busy) cancel() },
        state = rememberSheetState(mayClose = { !busy }),
        background = Theme.Surface.grouped,
    ) {
        val window = LocalWindowInfo.current.containerSize
        val keyboard = WindowInsets.ime
        val inline = with(LocalDensity.current) {
            window.width.toDp() >= 480.dp && (window.height - keyboard.getBottom(this)).toDp() < 200.dp
        }
        val cancelButton = @Composable { NavTextButton("取消", enabled = !busy, onClick = cancel) }
        val saveButton = @Composable {
            when {
                busy -> Spinner()
                inline && !ready -> Sym("wifi.exclamationmark", 18.dp, Theme.Status.failed, contentDescription = "连接中断，恢复连接后可提交")
                else -> NavTextButton(submit, prominent = true, enabled = valid && ready, onClick = save)
            }
        }
        if (!inline) NavBar(title = {
            if (!ready && !busy) Sym("wifi.exclamationmark", 18.dp, Theme.Status.failed, contentDescription = "连接中断，恢复连接后可提交")
            else NavTitle(title)
        }, inSheet = true, leading = { cancelButton() }, trailing = { saveButton() })
        Row(Modifier.fillMaxWidth().padding(horizontal = if (inline) SettingsGrid.pagePadX else 0.dp),
            verticalAlignment = Alignment.CenterVertically) {
            if (inline) cancelButton()
            Column(Modifier.weight(1f).verticalScroll(rememberScrollState()).iosBottomSafeArea().imePadding()
                .padding(horizontal = SettingsGrid.pagePadX, vertical = if (inline) 0.dp else SettingsGrid.rowPadY),
                verticalArrangement = Arrangement.spacedBy(SettingsGrid.rowGapX)) {
                CompositionLocalProvider(LocalFormSaving provides busy) { content() }
            }
            if (inline) saveButton()
        }
    }
}

@Composable
internal fun WorkCodeField(text: String, change: (String) -> Unit) {
    OutlinedTextField(
        text, change, Modifier.fillMaxWidth().semantics { contentDescription = "文件内容" }, enabled = !LocalFormSaving.current,
        textStyle = IosFont.code, minLines = 6, maxLines = 15,
    )
}

@Composable
internal fun WorkField(
    label: String, text: String, lines: Int = 1, placeholder: String = "", change: (String) -> Unit,
) {
    OutlinedTextField(
        text, change, Modifier.fillMaxWidth(), enabled = !LocalFormSaving.current, label = { T(label) },
        singleLine = lines == 1, minLines = lines, maxLines = if (lines == 1) 1 else 12,
        placeholder = { if (placeholder.isNotEmpty()) T(placeholder, color = Sys.secondaryLabel) },
    )
}

@Composable
internal fun <K> WorkPicker(
    label: String, selected: K, options: Map<K, String>, enabled: Boolean = true,
    separator: Boolean = false, choose: (K) -> Unit,
) {
    var show by remember { mutableStateOf(false) }
    val canPick = enabled && !LocalFormSaving.current && options.isNotEmpty()
    Box {
        IosRow(onClick = if (canPick) ({ show = true }) else null, separator = separator) {
            T(label, IosFont.body)
            T(options[selected] ?: selected?.toString().orEmpty().ifBlank { "暂无可选项" }, IosFont.subheadline,
                Sys.secondaryLabel, Modifier.weight(1f).padding(horizontal = SettingsGrid.accessoryGapX), maxLines = 2,
                align = androidx.compose.ui.text.style.TextAlign.End)
            if (canPick) Sym("chevron.down", 14.dp, Sys.secondaryLabel)
        }
        if (show && canPick) IosMenu(true, { show = false }, options.map { (value, title) ->
            MenuItem(title, checked = selected == value) { choose(value) }
        }, alignment = Alignment.TopEnd)
    }
}

@Composable
internal fun WorkModelPicker(catalog: ModelCatalog, selected: String, inherit: String, choose: (String) -> Unit) {
    val label = when {
        catalog.failed -> "模型加载失败"
        !catalog.allowsOverride(selected) -> "请重新选择模型"
        else -> "模型"
    }
    WorkPicker(label, selected, mapOf("" to inherit) + catalog.names, choose = choose)
}

@Composable
internal fun WorkSwitch(label: String, value: Boolean, enabled: Boolean, separator: Boolean = false, set: (Boolean) -> Unit) {
    IosRow(separator = separator) {
        T(label, modifier = Modifier.weight(1f))
        IosToggle(value, set, enabled && !LocalFormSaving.current)
    }
}

@Composable
internal fun WorkAction(
    title: String, symbol: String, enabled: Boolean, destructive: Boolean = false,
    separator: Boolean = false, requiresControl: Boolean = true, run: () -> Unit,
) {
    if (requiresControl && LocalWorkReadOnly.current) return
    val tint = when {
        !enabled -> Sys.tertiaryLabel
        destructive -> Theme.Palette.destructive
        else -> Theme.accent
    }
    IosRow(onClick = if (enabled) run else null, separator = separator) {
        IosLabel(title, symbol, color = tint, listRow = true)
    }
}

@Composable
internal fun WorkSession(data: WorkData, actions: WorkActions, session: String, title: String = "打开对话") {
    if (session.isBlank()) return
    val available = session in data.sessions
    WorkAction(if (available) title else "对话已不可用", "text.bubble", available && actions.ready, requiresControl = false) {
        actions.openSession(session)
    }
}

@Composable
internal fun WorkReport(title: String, body: String) {
    if (body.isBlank()) return
    IosSection(title) {
        IosRow(separator = false) { MarkdownMessage(body) }
    }
}

@Composable
internal fun WorkConfirm(
    title: String, detail: String, dismiss: () -> Unit, verb: String = "删除", confirm: () -> Unit,
) {
    IosAlert(title, detail, listOf(
        AlertButton("取消", AlertButton.Role.Cancel),
        AlertButton(verb, AlertButton.Role.Destructive, confirm),
    ), onDismiss = dismiss)
}
