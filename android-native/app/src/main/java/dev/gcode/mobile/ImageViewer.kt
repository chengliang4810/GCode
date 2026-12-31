package dev.gcode.mobile

import android.graphics.Bitmap
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.AnimationSpec
import androidx.compose.foundation.Image
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChanged
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import kotlin.math.abs
import kotlin.math.max
import kotlin.math.min
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.launch

internal fun decodePicture(bytes: ByteArray): Bitmap {
    val options = android.graphics.BitmapFactory.Options().apply { inJustDecodeBounds = true }
    android.graphics.BitmapFactory.decodeByteArray(bytes, 0, bytes.size, options)
    require(options.outWidth > 0 && options.outHeight > 0) { "无法识别图片" }
    options.inJustDecodeBounds = false
    options.inSampleSize = 1
    while (options.outWidth / options.inSampleSize > 4096 || options.outHeight / options.inSampleSize > 4096) {
        options.inSampleSize *= 2
    }
    return requireNotNull(android.graphics.BitmapFactory.decodeByteArray(bytes, 0, bytes.size, options)) { "无法读取图片" }
}

@Composable
internal fun ImageViewer(bitmap: Bitmap, description: String, close: () -> Unit) {
    var room by remember { mutableStateOf(IntSize.Zero) }
    val zoom = remember(bitmap, room) { Zoom() }
    val dragX = remember(zoom) { Animatable(0f) }
    val dragY = remember(zoom) { Animatable(0f) }
    val scope = rememberCoroutineScope()
    Box(
        Modifier.fillMaxSize().clipToBounds().onSizeChanged { room = it }
            .pictureGestures(zoom, Motion.settle(), bitmap, onDrag = { x, y ->
                scope.launch { dragX.snapTo(x) }
                scope.launch { dragY.snapTo(y) }
            }, onDragReset = {
                scope.launch { dragX.animateTo(0f, Motion.settle()) }
                scope.launch { dragY.animateTo(0f, Motion.settle()) }
            }, dismiss = close)
            .graphicsLayer {
                translationX = dragX.value
                translationY = dragY.value
            },
        contentAlignment = Alignment.Center,
    ) {
        if (room != IntSize.Zero) Picture(bitmap, room, zoom, description)
    }
}

private const val projection = 0.998f / (1 - 0.998f) / 1000f
private const val ZOOM_MAX = 4f

/** How far the open picture is zoomed in, where, and what it was when the last gesture ended. */
@Stable
private class Zoom {
    val scale = Animatable(1f)
    val panX = Animatable(0f)
    val panY = Animatable(0f)
    /** The point of the picture it grows about, [0, 1] of its sides. */
    val anchorX = Animatable(0.5f)
    val anchorY = Animatable(0.5f)
    var lastScale = 1f
    var lastPan = Offset.Zero
}

/** A page's picture at its fitted size, the open page's with its [zoom]. */
@Composable
private fun Picture(image: Bitmap, room: IntSize, zoom: Zoom, description: String) {
    val density = LocalDensity.current
    val fitted = fitted(image, room.width.toFloat(), room.height.toFloat())
    Image(
        remember(image) { image.asImageBitmap() },
        contentDescription = description,
        contentScale = ContentScale.Fit,
        modifier = Modifier
            .size(with(density) { fitted.width.toDp() }, with(density) { fitted.height.toDp() })
            .graphicsLayer {
                scaleX = zoom.scale.value
                scaleY = zoom.scale.value
                transformOrigin = TransformOrigin(zoom.anchorX.value, zoom.anchorY.value)
                translationX = zoom.panX.value
                translationY = zoom.panY.value
            },
    )
}

private fun fitted(image: Bitmap, w: Float, h: Float): Size {
    if (image.width <= 0 || image.height <= 0) return Size(w, h)
    val ratio = min(w / image.width, h / image.height)
    return Size(image.width * ratio, image.height * ratio)
}

@Composable
private fun Modifier.pictureGestures(
    zoom: Zoom,
    settle: AnimationSpec<Float>,
    picture: Bitmap,
    onDrag: (Float, Float) -> Unit,
    onDragReset: () -> Unit,
    dismiss: () -> Unit,
): Modifier {
    val feedback = androidx.compose.ui.platform.LocalHapticFeedback.current
    val scope = rememberCoroutineScope()
    val onDrag by rememberUpdatedState(onDrag)
    val onDragReset by rememberUpdatedState(onDragReset)
    val dismiss by rememberUpdatedState(dismiss)

    fun PointerInputScope.anchorAt(location: Offset): Pair<Float, Float> {
        val f = fitted(picture, size.width.toFloat(), size.height.toFloat())
        return ((location.x - (size.width - f.width) / 2) / f.width).coerceIn(0f, 1f) to
            ((location.y - (size.height - f.height) / 2) / f.height).coerceIn(0f, 1f)
    }

    /** Keep the scaled image covering the viewport; never let it drift off into empty space. */
    fun PointerInputScope.clampedPan(p: Offset, s: Float): Offset {
        val bw = size.width.toFloat()
        val bh = size.height.toFloat()
        val f = fitted(picture, bw, bh)
        val scaledW = f.width * s
        val scaledH = f.height * s
        // The anchor shifts where the scaled image sits; account for it.
        val left = (bw - f.width) / 2 - (zoom.anchorX.value * f.width) * (s - 1)
        val top = (bh - f.height) / 2 - (zoom.anchorY.value * f.height) * (s - 1)
        val x = if (scaledW <= bw) (bw - scaledW) / 2 - left else p.x.coerceIn(bw - scaledW - left, -left)
        val y = if (scaledH <= bh) (bh - scaledH) / 2 - top else p.y.coerceIn(bh - scaledH - top, -top)
        return Offset(x, y)
    }

    fun animateAll(s: Float, pan: Offset, anchor: Pair<Float, Float>? = null) {
        scope.launch { zoom.scale.animateTo(s, settle) }
        scope.launch { zoom.panX.animateTo(pan.x, settle) }
        scope.launch { zoom.panY.animateTo(pan.y, settle) }
        if (anchor != null) {
            scope.launch { zoom.anchorX.animateTo(anchor.first, settle) }
            scope.launch { zoom.anchorY.animateTo(anchor.second, settle) }
        }
        zoom.lastScale = s
        zoom.lastPan = pan
    }

    return pointerInput(zoom) {
        detectTapGestures(onDoubleTap = { location ->

            feedback.performHapticFeedback(androidx.compose.ui.hapticfeedback.HapticFeedbackType.LongPress)
            if (zoom.scale.value > 1) {
                animateAll(1f, Offset.Zero, 0.5f to 0.5f)
            } else {
                val a = anchorAt(location)
                scope.launch(start = CoroutineStart.UNDISPATCHED) { zoom.anchorX.snapTo(a.first); zoom.anchorY.snapTo(a.second) }
                animateAll(2.5f, clampedPan(Offset.Zero, 2.5f))
            }
        })
    }.pointerInput(zoom) {
        val minDrag = 6.dp.toPx()
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false)
            val start = down.position
            val tracker = VelocityTracker()
            tracker.addPosition(down.uptimeMillis, start)
            var dragging = false
            var translation = Offset.Zero
            var pinching = false
            var pinchStartDistance = 0f
            while (true) {
                val event = awaitPointerEvent()
                val pressed = event.changes.filter { it.pressed }
                if (pressed.isEmpty()) break
                if (pressed.size >= 2) {
                    // MagnifyGesture: two fingers zoom about where they first met.
                    val a = pressed[0].position
                    val b = pressed[1].position
                    val dist = (a - b).getDistance()
                    if (!pinching) {
                        pinching = true
                        pinchStartDistance = max(dist, 1f)
                        if (zoom.lastScale == 1f && zoom.scale.value == 1f) {
                            val an = anchorAt((a + b) / 2f)
                            scope.launch(start = CoroutineStart.UNDISPATCHED) { zoom.anchorX.snapTo(an.first); zoom.anchorY.snapTo(an.second) }
                        }
                    }
                    val magnification = dist / pinchStartDistance
                    val s = (zoom.lastScale * magnification).coerceIn(0.7f, ZOOM_MAX * 1.3f)
                    scope.launch(start = CoroutineStart.UNDISPATCHED) { zoom.scale.snapTo(s) }
                    event.changes.forEach { if (it.positionChanged()) it.consume() }
                    continue
                }
                if (pinching) continue
                val c = pressed.firstOrNull { it.id == down.id } ?: pressed[0]
                tracker.addPosition(c.uptimeMillis, c.position)
                translation = c.position - start
                if (!dragging) {
                    if (translation.getDistance() < minDrag) continue
                    dragging = true
                }
                c.consume()
                if (zoom.scale.value > 1) {
                    scope.launch(start = CoroutineStart.UNDISPATCHED) { zoom.panX.snapTo(zoom.lastPan.x + translation.x); zoom.panY.snapTo(zoom.lastPan.y + translation.y) }
                } else {
                    onDrag(translation.x * 0.4f, translation.y)
                }
            }

            if (pinching) {
                // Magnify ended.
                val s = zoom.scale.value.coerceIn(1f, ZOOM_MAX)
                if (dragging) onDragReset()
                if (s <= 1.02f) animateAll(1f, Offset.Zero, 0.5f to 0.5f)
                else animateAll(s, clampedPan(Offset(zoom.panX.value, zoom.panY.value), s))
                return@awaitEachGesture
            }
            if (!dragging) return@awaitEachGesture
            val v = tracker.calculateVelocity()
            val predicted = translation + Offset(v.x * projection, v.y * projection)
            if (zoom.scale.value > 1) {
                animateAll(zoom.scale.value, clampedPan(Offset(zoom.panX.value, zoom.panY.value), zoom.scale.value))
            } else {
                // Where the finger is heading matters more than where it is.
                if (abs(translation.y).toDp() > 120.dp || abs(predicted.y).toDp() > 260.dp) {
                    feedback.performHapticFeedback(androidx.compose.ui.hapticfeedback.HapticFeedbackType.LongPress)
                    dismiss()
                } else {
                    onDragReset()
                }
            }
        }
    }
}
