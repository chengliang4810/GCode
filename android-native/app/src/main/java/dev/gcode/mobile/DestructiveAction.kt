package dev.gcode.mobile

import android.os.SystemClock
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.input.key.*
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.semantics.*
import androidx.compose.ui.unit.dp

internal const val DeleteHoldMillis = 2_000L
internal const val DeleteResetMillis = 200L

internal fun holdFill(elapsed: Long) = (elapsed.toFloat() / DeleteHoldMillis).coerceIn(0f, 1f)

@Composable
internal fun HoldDeleteButton(
    modifier: Modifier = Modifier, verb: String = "删除", enabled: Boolean = true, confirm: () -> Unit,
) {
    val submit by rememberUpdatedState(confirm)
    val window = LocalWindowInfo.current
    val reduced = plainEffects
    val fill = remember { mutableFloatStateOf(0f) }
    var start by remember { mutableStateOf<Long?>(null) }
    var keyboard by remember { mutableStateOf<Key?>(null) }
    val label = "按住 2 秒$verb"
    fun release() { start = null; keyboard = null }
    LaunchedEffect(start, enabled, window.isWindowFocused) {
        val down = start
        if (!enabled || !window.isWindowFocused) {
            release()
            fill.floatValue = 0f
        } else if (down != null) {
            while (true) {
                withFrameNanos { }
                if (start != down || !window.isWindowFocused) break
                val elapsed = SystemClock.uptimeMillis() - down
                fill.floatValue = holdFill(elapsed)
                if (elapsed >= DeleteHoldMillis) {
                    release()
                    submit()
                    break
                }
            }
        } else {
            val initial = fill.floatValue
            val at = SystemClock.uptimeMillis()
            while (!reduced && fill.floatValue > 0f) {
                withFrameNanos { }
                val left = 1f - (SystemClock.uptimeMillis() - at).toFloat() / DeleteResetMillis
                fill.floatValue = initial * left.coerceIn(0f, 1f)
            }
            fill.floatValue = 0f
        }
    }
    val ink = if (enabled) Sys.red else Sys.secondaryLabel
    Box(
        modifier.heightIn(min = 48.dp).clip(CircleShape).background(Sys.fill)
            .drawBehind {
                drawRect(ink.copy(alpha = .21f), size = Size(size.width * fill.floatValue, size.height))
            }
            .semantics(mergeDescendants = true) {
                role = Role.Button
                if (!enabled) disabled()
            }
            .onFocusChanged { if (!it.hasFocus && keyboard != null) release() }
            .onKeyEvent {
                if (!enabled || it.key != Key.Enter && it.key != Key.Spacebar && it.key != Key.DirectionCenter) false
                else {
                    if (it.type == KeyEventType.KeyDown && it.nativeKeyEvent.repeatCount == 0 && start == null) {
                        keyboard = it.key
                        start = SystemClock.uptimeMillis()
                    } else if (it.type == KeyEventType.KeyUp && keyboard == it.key) release()
                    true
                }
            }
            .focusable(enabled)
            .pointerInput(enabled) {
                if (!enabled) return@pointerInput
                awaitEachGesture {
                    val down = awaitFirstDown()
                    if (start != null) return@awaitEachGesture
                    down.consume()
                    start = SystemClock.uptimeMillis()
                    try {
                        while (true) {
                            val change = awaitPointerEvent().changes.singleOrNull() ?: break
                            val point = change.position
                            if (change.id != down.id || change.isConsumed || !change.pressed ||
                                point.x < 0 || point.x >= size.width || point.y < 0 || point.y >= size.height) break
                            change.consume()
                        }
                    } finally { if (keyboard == null) release() }
                }
            }
            .padding(horizontal = 16.dp, vertical = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        T(label, IosFont.body.semibold, ink)
    }
}
