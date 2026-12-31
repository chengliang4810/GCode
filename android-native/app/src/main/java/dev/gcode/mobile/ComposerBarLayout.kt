package dev.gcode.mobile

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.IconButton
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.layoutId
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import kotlin.math.roundToInt

internal object ComposerBarLayout {
    const val LEADING = "composerBar.leading"
    const val prompt = "轻点输入，按住说话"
    val actionSize = Theme.Spacing.action
    val gap = 2.dp
    val cardRadius = Theme.Radius.composer
    fun <T> spec(reduce: Boolean) = tween<T>(if (reduce) 0 else 200, easing = Motion.enter)
}

@Composable
internal fun ComposerSurface(draft: String, editing: Boolean, running: Boolean, content: @Composable () -> Unit) {
    val measure = rememberTextMeasurer()
    val density = LocalDensity.current
    val style = IosFont.body
    val shape = RoundedCornerShape(ComposerBarLayout.cardRadius)
    BoxWithConstraints(
        Modifier.fillMaxWidth().padding(bottom = Theme.Spacing.inline, top = Theme.Spacing.compact)
            .softShadow(shape, if (LocalDark.current) .16f else .065f, 12.dp, 3.dp)
            .floatingChrome(shape).fieldFocus(editing, shape).padding(Theme.Spacing.inline),
    ) {
        val inline = maxWidth - (ComposerBarLayout.actionSize + ComposerBarLayout.gap) * 3 - Theme.Spacing.inline * 2
        val card = running || draft.length > 40 || '\n' in draft || with(density) {
            val text = draft.ifEmpty { ComposerBarLayout.prompt }
            measure.measure(text, style, softWrap = false).size.width + 2.dp.roundToPx() > inline.roundToPx()
        }
        ComposerBar(card, maxHeight < ComposerBarLayout.actionSize * 2 + Theme.Spacing.group, content)
    }
}

@Composable
internal fun MessageAttachments(names: List<String>, user: Boolean) {
    if (names.isEmpty()) return
    val color = if (user) Theme.Palette.chatUserForeground else Theme.Text.primary
    Column(
        Modifier.padding(horizontal = 12.dp, vertical = Theme.Spacing.compact),
        verticalArrangement = Arrangement.spacedBy(Theme.Spacing.compact),
    ) {
        for (name in names) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Sym("paperclip", 17.dp, color, contentDescription = "附件")
                T(name, IosFont.subheadline.medium, color,
                    Modifier.padding(start = Theme.Spacing.inline).weight(1f, fill = false), maxLines = 1)
            }
        }
    }
}

@Composable
internal fun ComposerAttachment(name: String, enabled: Boolean, remove: () -> Unit) {
    Row(
        Modifier.background(Theme.Surface.card, RoundedCornerShape(Theme.Radius.composer))
            .padding(start = Theme.Spacing.gutter),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Sym("paperclip", 17.dp, Theme.Text.detail)
        T(name, IosFont.subheadline.medium, Theme.Text.primary,
            Modifier.weight(1f, fill = false).padding(start = Theme.Spacing.inline), maxLines = 1)
        IconButton(onClick = remove, enabled = enabled, modifier = Modifier.size(ComposerBarLayout.actionSize)) {
            Sym("xmark.circle.fill", 19.dp, Theme.Text.detail, contentDescription = "移除 $name")
        }
    }
}

@Composable
internal fun AttachmentButton(compactName: String?, reading: Boolean, busy: Boolean, pick: () -> Unit, remove: () -> Unit) {
    var managing by remember { mutableStateOf<String?>(null) }
    IconButton(
        modifier = Modifier.layoutId(ComposerBarLayout.LEADING).size(ComposerBarLayout.actionSize),
        enabled = !reading && !busy, onClick = { if (compactName == null) pick() else managing = compactName },
    ) {
        when {
            reading -> CircularProgressIndicator(Modifier.size(18.dp))
            compactName != null -> Sym("paperclip", 21.dp, Theme.accent, contentDescription = "管理附件 $compactName")
            else -> Sym("plus", 21.dp, contentDescription = "附件")
        }
    }
    managing?.let { name ->
        IosAlert(name, buttons = listOf(
            AlertButton("替换附件") { managing = null; pick() },
            AlertButton("移除附件", AlertButton.Role.Destructive) { managing = null; remove() },
            AlertButton("取消", AlertButton.Role.Cancel) { managing = null },
        ), onDismiss = { managing = null })
    }
}

@Composable
internal fun DeliveryButton(followUp: Boolean, enabled: Boolean, change: () -> Unit) {
    Box(
        Modifier.layoutId(ComposerBarLayout.LEADING).sizeIn(
            minWidth = ComposerBarLayout.actionSize, minHeight = ComposerBarLayout.actionSize
        ).semantics { role = Role.Button }.pressable(enabled = enabled, onClick = change),
        contentAlignment = Alignment.Center,
    ) {
        T(if (followUp) "排队" else "插话", IosFont.subheadline.semibold, Theme.accent, maxLines = 1)
    }
}

@Composable
internal fun ComposerButton(action: ComposerAction, enabled: Boolean, ripple: SendRipple?, onClick: () -> Unit) {
    val press = remember { MutableInteractionSource() }
    IconButton(
        interactionSource = press, enabled = enabled, onClick = onClick,
        colors = IconButtonDefaults.iconButtonColors(
            contentColor = if (action == ComposerAction.Stop) Theme.Text.primary else Theme.accent,
        ),
        modifier = Modifier.size(ComposerBarLayout.actionSize)
            .then(if (ripple == null) Modifier else Modifier.sendRippleSource(ripple)),
    ) {
        Sym(action.symbol, 32.dp, modifier = Modifier.actionPressure(press), contentDescription = action.label)
    }
}

internal fun composerScrollOffset(offset: Int, height: Int, top: Int, bottom: Int): Int {
    val last = top.coerceAtLeast(0)
    val first = (bottom - height).coerceIn(0, last)
    return offset.coerceIn(first, last)
}

private fun lerp(a: Int, b: Int, t: Float) = (a + (b - a) * t).roundToInt()

// 单行和多行共用同一个输入框，切换布局时保留输入法的组合文本和光标。
@Composable
private fun ComposerBar(card: Boolean, compact: Boolean, content: @Composable () -> Unit) {
    val reduce = LocalReduceMotion.current
    val expansion = remember { Animatable(if (card) 1f else 0f) }
    LaunchedEffect(card, reduce) {
        expansion.animateTo(if (card) 1f else 0f, ComposerBarLayout.spec(reduce))
    }
    Layout(content) { children, constraints ->
        val width = constraints.maxWidth
        val gap = ComposerBarLayout.gap.roundToPx()
        val (start, end) = children.drop(1).partition { it.layoutId == ComposerBarLayout.LEADING }
        val trailing = end.map { it.measure(Constraints()) }
        var room = (width - trailing.sumOf { it.width + gap }).coerceAtLeast(0)
        val leading = start.map {
            it.measure(Constraints(maxWidth = room)).also { button ->
                room = (room - button.width - gap).coerceAtLeast(0)
            }
        }
        val buttonHeight = (leading + trailing).maxOf { it.height }
        val t = when {
            compact && room >= ComposerBarLayout.actionSize.roundToPx() -> 0f
            card && room < ComposerBarLayout.actionSize.roundToPx() -> 1f
            else -> expansion.value
        }
        val fieldWidth = lerp(room, width, t)
        val reserve = lerp(0, gap + buttonHeight, t)
        val field = children.first().measure(Constraints(
            minWidth = fieldWidth, maxWidth = fieldWidth,
            maxHeight = (constraints.maxHeight - reserve).coerceAtLeast(0),
        ))
        val height = (field.height + reserve).coerceAtLeast(buttonHeight)
            .coerceIn(constraints.minHeight, constraints.maxHeight)
        val lead = leading.sumOf { it.width + gap }
        layout(width, height) {
            field.placeRelative(lerp(lead, 0, t), 0)
            var left = 0
            for (button in leading) {
                button.placeRelative(left, height - (buttonHeight + button.height) / 2)
                left += button.width + gap
            }
            var right = width
            for (button in trailing.asReversed()) {
                right -= button.width
                button.placeRelative(right, height - (buttonHeight + button.height) / 2)
                right -= gap
            }
        }
    }
}
