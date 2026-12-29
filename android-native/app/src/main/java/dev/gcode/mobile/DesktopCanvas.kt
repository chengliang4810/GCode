package dev.gcode.mobile

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.*
import hostkit.ScreenPad
import kotlinx.coroutines.delay
import kotlin.math.roundToInt

@Composable
internal fun DesktopCanvas(
    picture: ImageBitmap, pad: ScreenPad, mode: ScreenScaleMode, pointer: Boolean,
    reset: Int, padHeight: Dp, flush: () -> Unit, modifier: Modifier,
) {
    val density = LocalDensity.current.density
    val send by rememberUpdatedState(flush)
    var viewport by remember { mutableStateOf(Size.Zero) }
    val room = Size(viewport.width, (viewport.height - padHeight.value * density).coerceAtLeast(0f))
    val pixels = Size(picture.width.toFloat(), picture.height.toFloat())
    val base = mode.contentSize(pixels.width / pixels.height, room, pixels)
    var revision by remember { mutableIntStateOf(0) }
    var mark by remember { mutableStateOf<ScreenTapMark?>(null) }
    LaunchedEffect(mark) {
        if (mark != null) { delay(ScreenTapMark.LIFE_MS); mark = null }
    }
    LaunchedEffect(pad, room, base, density, pointer, reset) {
        if (!base.isEmpty()) {
            pad.layout((room.width / density).toDouble(), (room.height / density).toDouble(),
                (base.width / density).toDouble(), (base.height / density).toDouble(), pointer, reset.toLong())
            revision++
            mark = null
            send()
        }
    }
    Box(modifier.onSizeChanged { viewport = Size(it.width.toFloat(), it.height.toFloat()) }
        .semantics { contentDescription = if (pointer) "远程桌面，指针模式" else "远程桌面，触控模式" }
        .pointerInput(pad, room, base, density, pointer, reset) {
            if (base.isEmpty()) return@pointerInput
            fun touch(count: Int, point: Offset, span: Float, time: Long) {
                pad.touch(count.toLong(), (point.x / density).toDouble(), (point.y / density).toDouble(), (span / density).toDouble(), time)
                if (pad.tap.isNotEmpty()) {
                    mark = ScreenTapMark(Offset(((pad.cursorX - pad.left) / pad.width).toFloat(),
                        ((pad.cursorY - pad.top) / pad.height).toFloat()), pad.tap == "right")
                }
                revision++
                send()
            }
            awaitEachGesture {
                val down = awaitFirstDown()
                down.consume()
                touch(1, down.position, 0f, down.uptimeMillis)
                try {
                    while (true) {
                        val event = awaitPointerEvent()
                        if (event.changes.any { it.isConsumed }) break
                        val points = event.changes.filter { it.pressed }
                        val a = points.firstOrNull()?.position ?: Offset.Zero
                        val b = points.getOrNull(1)?.position ?: a
                        touch(points.size, (a + b) / 2f, (a - b).getDistance(), event.changes.first().uptimeMillis)
                        event.changes.forEach { it.consume() }
                        if (points.isEmpty()) break
                    }
                } finally {
                    touch(-1, Offset.Zero, 0f, 0)
                }
            }
        }) {
        Canvas(Modifier.fillMaxSize().padding(bottom = padHeight).clipToBounds()) {
            revision
            if (pad.width <= 0 || pad.height <= 0) return@Canvas
            drawImage(picture,
                dstOffset = IntOffset((pad.left * density).roundToInt(), (pad.top * density).roundToInt()),
                dstSize = IntSize((pad.width * density).roundToInt(), (pad.height * density).roundToInt()))
            if (pointer || pad.dragging) {
                val center = Offset(pad.cursorX.toFloat(), pad.cursorY.toFloat()) * density
                val radius = if (pad.dragging) 14.dp.toPx() else 9.dp.toPx()
                drawCircle(Color.Black, radius, center, style = Stroke(4.dp.toPx()))
                drawCircle(Color.White, radius, center, style = Stroke(2.dp.toPx()))
                drawCircle(Color.Black, 3.dp.toPx(), center)
                drawCircle(Color.White, 2.dp.toPx(), center)
            }
        }
        mark?.let {
            ScreenTapMarks(listOf(it), pad.width.toFloat(), Offset(pad.left.toFloat(), pad.top.toFloat()), perPointDown = pad.height.toFloat())
        }
    }
}
