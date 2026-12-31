package dev.gcode.mobile

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.background
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.animation.animateColorAsState
import androidx.compose.ui.Alignment
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.animation.core.tween
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.runtime.remember
import androidx.compose.ui.graphics.graphicsLayer
import kotlin.math.abs
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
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

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun HostTabBar(current: HostTab, workPending: Boolean, select: (HostTab) -> Unit) {
    if (WindowInsets.isImeVisible) return
    val tabs = HostTab.entries
    val position = selectionPosition(current.ordinal)
    val reduced = plainEffects
    Box(
        Modifier.fillMaxWidth().padding(horizontal = 17.dp)
            .padding(top = 3.dp, bottom = 9.dp)
            .softShadow(CircleShape, if (LocalDark.current) 0.16f else 0.075f, 10.dp)
            .floatingChrome(CircleShape).padding(5.dp)
    ) {
        Box(Modifier.matchParentSize()) {
            Box(Modifier.fillMaxHeight().fillMaxWidth(1f / tabs.size)
                .selectionTrack(tabs.size, position).background(Theme.accent.copy(alpha = .11f), CircleShape))
        }
        Row(Modifier.fillMaxWidth().selectableGroup(), verticalAlignment = Alignment.CenterVertically) {
            tabs.forEach { tab ->
                val active = current == tab
                val target = if (active) Theme.accent else Theme.Text.secondary
                val ink = if (reduced) target else animateColorAsState(target, tween(Motion.feedbackMillis, easing = Motion.enter), label = "tab ink").value
                val source = remember { MutableInteractionSource() }
                Column(
                    Modifier.weight(1f).clip(CircleShape)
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
                    T(tab.title, IosFont.caption.semibold, ink, maxLines = 1)
                }
            }
        }
    }
}
