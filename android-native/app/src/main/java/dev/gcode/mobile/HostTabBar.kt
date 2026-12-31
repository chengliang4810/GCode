package dev.gcode.mobile

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.background
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.animation.animateColorAsState
import androidx.compose.ui.Alignment
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.animation.core.tween
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.runtime.remember
import androidx.compose.ui.graphics.graphicsLayer
import kotlin.math.abs
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.dp

internal enum class HostTab(val title: String, val glyph: String) {
    Chat("对话", "bubble.left.and.bubble.right"),
    Work("工作台", "circle.grid.2x2"),
    Files("文件", "folder"),
    Terminal("终端", "terminal"),
    Me("我的", "person.circle");

    fun watchesWork(memoryOpen: Boolean, workSession: String?) =
        workSession == null && (this == Work || (this == Me && memoryOpen))
}

@Composable
internal fun BottomBar(modifier: Modifier, content: @Composable BoxWithConstraintsScope.() -> Unit) {
    BoxWithConstraints(
        modifier.fillMaxWidth()
            .padding(top = 3.dp, bottom = 9.dp)
            .softShadow(CircleShape, if (LocalDark.current) 0.16f else 0.075f, 10.dp)
            .floatingChrome(CircleShape).padding(5.dp),
        content = content,
    )
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun HostTabBar(current: HostTab, workPending: Boolean, select: (HostTab) -> Unit) {
    if (WindowInsets.isImeVisible) return
    val tabs = HostTab.entries
    val position = selectionPosition(current.ordinal)
    val reduced = plainEffects
    val measure = rememberTextMeasurer()
    val density = LocalDensity.current
    val largeText = density.fontScale > 1.5f
    val labelStyle = if (largeText) IosFont.caption2.semibold else IosFont.caption.semibold
    val widths = remember(measure, labelStyle, density) {
        tabs.map { with(density) { measure.measure(it.title, labelStyle).size.width.toDp() } }
    }
    BottomBar(Modifier.padding(horizontal = if (largeText) Theme.Spacing.inline else Theme.Spacing.gutter)) {
        val slot = maxWidth / tabs.size
        val proportional = widths.any { it + Theme.Spacing.compact > slot }
        val weights = if (proportional) tabs.map { it.title.length / 2f } else null
        val unit = maxWidth / (weights?.sum() ?: tabs.size.toFloat())
        val labels = tabs.all { tab ->
            widths[tab.ordinal] + Theme.Spacing.compact <= unit * (weights?.get(tab.ordinal) ?: 1f) && unit >= Theme.Spacing.action
        }
        val track = weights.takeIf { labels }
        Box(Modifier.matchParentSize()) {
            Box(Modifier.fillMaxHeight().width(if (track == null) slot else unit)
                .selectionTrack(tabs.size, position, track).background(Theme.accent.copy(alpha = .11f), CircleShape))
        }
        Row(Modifier.fillMaxWidth().selectableGroup(), verticalAlignment = Alignment.CenterVertically) {
            tabs.forEach { tab ->
                val active = current == tab
                val target = if (active) Theme.Text.primary else Theme.Text.detail
                val ink = if (reduced) target else animateColorAsState(target, tween(Motion.feedbackMillis, easing = Motion.enter), label = "tab ink").value
                val source = remember { MutableInteractionSource() }
                Column(
                    Modifier.weight(track?.get(tab.ordinal) ?: 1f)
                        .semantics { if (!labels) contentDescription = tab.title }
                        .selectable(active, source, indication = null, role = Role.Tab) { select(tab) }
                        .heightIn(min = 50.dp).padding(vertical = 4.dp),
                    verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
                    horizontalAlignment = Alignment.CenterHorizontally
                ) {
                    Box {
                        Sym(tab.glyph, 21.dp, ink, Modifier.actionPressure(source).graphicsLayer {
                            val distance = abs(position() - tab.ordinal).coerceAtMost(1f)
                            translationY = if (active && !reduced) -1.8.dp.toPx() * 4f * distance * (1f - distance) else 0f
                        })
                        if (tab == HostTab.Work && workPending) {
                            Box(Modifier.align(Alignment.TopEnd).offset(x = 4.dp).size(8.dp)
                                .background(Theme.Status.failed, CircleShape)
                                .semantics { stateDescription = "有待处理事项" })
                        }
                    }
                    if (labels) T(tab.title, labelStyle, ink, maxLines = 1)
                }
            }
        }
    }
}
