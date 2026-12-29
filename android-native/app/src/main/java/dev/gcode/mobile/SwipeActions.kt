package dev.gcode.mobile

import androidx.compose.animation.core.*
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.*
import androidx.compose.foundation.layout.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.*
import kotlin.math.abs
import kotlin.math.roundToInt

// Leave the leading half to the page gesture. A swipe never executes an action.
internal fun canRevealActions(x: Float, width: Int, rtl: Boolean) = if (rtl) x <= width / 2f else x >= width / 2f

@Composable
internal fun SwipeActions(
    enabled: Boolean, expanded: Boolean, expand: (Boolean) -> Unit,
    archive: SwipeAction, delete: SwipeAction, modifier: Modifier = Modifier, content: @Composable () -> Unit,
) {
    val width = 144.dp
    val distance = with(LocalDensity.current) { width.toPx() }
    val rtl = LocalLayoutDirection.current == LayoutDirection.Rtl
    val direction = if (rtl) -1f else 1f
    val toggle by rememberUpdatedState(expand)
    var drag by remember { mutableStateOf<Float?>(null) }
    val current = animateFloatAsState(
        drag ?: if (expanded) -distance else 0f,
        if (drag != null || plainEffects) snap() else tween(180, easing = Motion.enter), label = "thread reveal",
    )
    Box(modifier.pointerInput(enabled, expanded, distance, rtl) {
        if (!enabled) return@pointerInput
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false)
            if (!expanded && !canRevealActions(down.position.x, size.width, rtl)) return@awaitEachGesture
            try {
                val slop = awaitHorizontalTouchSlopOrCancellation(down.id) { change, extra ->
                    if (expanded || extra * direction < 0f) {
                        change.consume()
                        drag = (current.value + extra * direction).coerceIn(-distance, 0f)
                    }
                } ?: return@awaitEachGesture
                val ended = horizontalDrag(slop.id) { change ->
                    drag = ((drag ?: 0f) + change.positionChange().x * direction).coerceIn(-distance, 0f)
                    change.consume()
                }
                if (ended) toggle((drag ?: 0f) < -distance * .5f)
            } finally { drag = null }
        }
    }) {
        if (enabled && (expanded || drag != null || current.value < 0f)) {
            Box(Modifier.matchParentSize(), contentAlignment = Alignment.CenterEnd) {
                Row(Modifier.width(width).fillMaxHeight().then(if (expanded) Modifier else Modifier.clearAndSetSemantics { })) {
                    for (item in listOf(archive, delete)) {
                        Column(
                            Modifier.weight(1f).fillMaxHeight().background(item.color).clickable(enabled = expanded) {
                                toggle(false)
                                item.action()
                            },
                            horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center,
                        ) {
                            Sym(item.symbol, 18.dp, Color.White)
                            T(item.title, IosFont.caption, Color.White, maxLines = 1)
                        }
                    }
                }
            }
        }
        Box(Modifier.offset { IntOffset(current.value.roundToInt(), 0) }) { content() }
    }
}

@Composable
internal fun projectSwipe(id: String, enabled: Boolean, switch: (Boolean) -> Unit): Modifier {
    val onSwipe by rememberUpdatedState(switch)
    if (!enabled) return Modifier
    return Modifier.pointerInput(id) {
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false)
            val edge = 24.dp.toPx()
            if (down.position.x !in edge..(size.width - edge)) return@awaitEachGesture
            val slop = awaitHorizontalTouchSlopOrCancellation(down.id) { change, _ ->
                val delta = change.position - down.position
                if (abs(delta.x) > 1.5f * abs(delta.y)) change.consume()
            } ?: return@awaitEachGesture
            var delta = slop.position - down.position
            val ended = horizontalDrag(slop.id) { change ->
                delta = change.position - down.position
                change.consume()
            }
            if (ended && abs(delta.x) >= 64.dp.toPx() && abs(delta.x) > 1.5f * abs(delta.y)) {
                onSwipe(delta.x < 0)
            }
        }
    }
}
