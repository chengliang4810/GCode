package dev.gcode.mobile
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.AnimationSpec
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.Image
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChanged
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import dev.chrisbanes.haze.hazeSource
import java.io.File
import java.util.UUID
import kotlin.math.abs
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

internal fun decodePicture(bytes:ByteArray):Bitmap{
    val options=android.graphics.BitmapFactory.Options().apply{inJustDecodeBounds=true}
    android.graphics.BitmapFactory.decodeByteArray(bytes,0,bytes.size,options)
    require(options.outWidth>0 && options.outHeight>0){"无法识别图片"}
    options.inJustDecodeBounds=false
    while(options.outWidth/options.inSampleSize.coerceAtLeast(1)>4096 || options.outHeight/options.inSampleSize.coerceAtLeast(1)>4096){
        options.inSampleSize=options.inSampleSize.coerceAtLeast(1)*2
    }
    return requireNotNull(android.graphics.BitmapFactory.decodeByteArray(bytes,0,bytes.size,options)){"无法读取图片"}
}

@Composable
internal fun ImageViewer(bitmap:Bitmap,close:()->Unit){
    val zoom=remember(bitmap){Zoom()}
    var room by remember{mutableStateOf(IntSize.Zero)}
    val dragX=remember{Animatable(0f)}
    val dragY=remember{Animatable(0f)}
    val scope=rememberCoroutineScope()
    Box(Modifier.fillMaxSize().onSizeChanged{room=it}.graphicsLayer{
        translationX=dragX.value;translationY=dragY.value
    }.pagesAndZoom(zoom,Motion.settle(),{bitmap},{},{x,y->
        scope.launch{dragX.snapTo(x)}
        scope.launch{dragY.snapTo(y)}
    },{_,_->
        scope.launch{dragX.animateTo(0f,Motion.settle())}
        scope.launch{dragY.animateTo(0f,Motion.settle())}
    },false,{0f},{},{_,_,_->},close),contentAlignment=Alignment.Center){
        if(room!=IntSize.Zero)Picture(bitmap,room,zoom)
    }
}
// MARK: - Zoom + pan + pull-to-dismiss

private const val projection=0.998f/(1-0.998f)/1000f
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
    /** From the second finger's touch until the picture is back at its fitted size. */
    var wanted by mutableStateOf(false)
}

/** A page's picture at its fitted size, the open page's with its [zoom]. */
@Composable
private fun Picture(image: Bitmap, room: IntSize, zoom: Zoom?) {
    val density = LocalDensity.current
    val fitted = fitted(image, room.width.toFloat(), room.height.toFloat())
    Image(
        remember(image) { image.asImageBitmap() },
        contentDescription = if (zoom != null) "Image" else null,
        contentScale = ContentScale.Fit,
        modifier = Modifier
            .size(with(density) { fitted.width.toDp() }, with(density) { fitted.height.toDp() })
            .graphicsLayer {
                zoom ?: return@graphicsLayer
                scaleX = zoom.scale.value
                scaleY = zoom.scale.value
                transformOrigin = TransformOrigin(zoom.anchorX.value, zoom.anchorY.value)
                translationX = zoom.panX.value
                translationY = zoom.panY.value
            },
    )
}

private fun fitted(image: Bitmap?, w: Float, h: Float): Size {
    if (image == null || image.width <= 0 || image.height <= 0) return Size(w, h)
    val ratio = min(w / image.width, h / image.height)
    return Size(image.width * ratio, image.height * ratio)
}

/** Every gesture of the viewer, on the room the pages move in rather than on
 *  a page: it stays put under the finger, and a picture that comes in sharper
 *  halfway through a pinch doesn't end it. */
@Composable
private fun Modifier.pagesAndZoom(
    zoom: Zoom,
    settle: AnimationSpec<Float>,
    /** The open picture, once it is there. */
    picture: () -> Bitmap?,
    onZoomed: (Boolean) -> Unit,
    /** The pull-down offset, (dx × 0.4, dy) in pixels. */
    onDrag: (Float, Float) -> Unit,
    onDragReset: (Float, Float) -> Unit,
    /** A sideways swipe at rest turns [pages] instead of pulling: where they
     *  are as it starts, where it takes them, then where it leaves them, the
     *  projected end, and x velocity. */
    pages: Boolean,
    onPageHold: () -> Float,
    onPageDrag: (Float) -> Unit,
    onPageEnd: (Float, Float, Float) -> Unit,
    dismiss: () -> Unit,
): Modifier {
    val feedback=androidx.compose.ui.platform.LocalHapticFeedback.current
    val scope = rememberCoroutineScope()
    val picture by rememberUpdatedState(picture)
    val onZoomed by rememberUpdatedState(onZoomed)
    val onDrag by rememberUpdatedState(onDrag)
    val onDragReset by rememberUpdatedState(onDragReset)
    val onPageHold by rememberUpdatedState(onPageHold)
    val onPageDrag by rememberUpdatedState(onPageDrag)
    val onPageEnd by rememberUpdatedState(onPageEnd)
    val dismiss by rememberUpdatedState(dismiss)

    fun PointerInputScope.anchorAt(location: Offset): Pair<Float, Float> {
        val f = fitted(picture(), size.width.toFloat(), size.height.toFloat())
        return ((location.x - (size.width - f.width) / 2) / f.width).coerceIn(0f, 1f) to
            ((location.y - (size.height - f.height) / 2) / f.height).coerceIn(0f, 1f)
    }

    /** Keep the scaled image covering the viewport; never let it drift off into empty space. */
    fun PointerInputScope.clampedPan(p: Offset, s: Float): Offset {
        val bw = size.width.toFloat()
        val bh = size.height.toFloat()
        val f = fitted(picture(), bw, bh)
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
        zoom.wanted = s > 1
        onZoomed(s > 1)
    }

    return pointerInput(zoom) {
        detectTapGestures(onDoubleTap = { location ->
            if (picture() == null) return@detectTapGestures
            feedback.performHapticFeedback(androidx.compose.ui.hapticfeedback.HapticFeedbackType.LongPress)
            if (zoom.scale.value > 1) {
                animateAll(1f, Offset.Zero, 0.5f to 0.5f)
            } else {
                val a = anchorAt(location)
                scope.launch(start = CoroutineStart.UNDISPATCHED) { zoom.anchorX.snapTo(a.first); zoom.anchorY.snapTo(a.second) }
                animateAll(2.5f, Offset.Zero)
            }
        })
    }.pointerInput(zoom, pages) {
        val minDrag = 6.dp.toPx()
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false)
            val start = down.position
            val tracker = VelocityTracker()
            tracker.addPosition(down.uptimeMillis, start)
            var dragging = false
            /** Whether the drag under way pages sideways, decided by its first move. */
            var paging: Boolean? = null
            var pageFrom = 0f
            var translation = Offset.Zero
            var pinching = false
            var pinchStartDistance = 0f
            while (true) {
                val event = awaitPointerEvent()
                val pressed = event.changes.filter { it.pressed }
                if (pressed.isEmpty()) break
                if (pressed.size >= 2 && picture() != null) {
                    // MagnifyGesture: two fingers zoom about where they first met.
                    val a = pressed[0].position
                    val b = pressed[1].position
                    val dist = (a - b).getDistance()
                    if (!pinching) {
                        pinching = true
                        zoom.wanted = true
                        pinchStartDistance = max(dist, 1f)
                        if (zoom.lastScale == 1f && zoom.scale.value == 1f) {
                            val an = anchorAt((a + b) / 2f)
                            scope.launch(start = CoroutineStart.UNDISPATCHED) { zoom.anchorX.snapTo(an.first); zoom.anchorY.snapTo(an.second) }
                        }
                    }
                    val magnification = dist / pinchStartDistance
                    val s = (zoom.lastScale * magnification).coerceIn(0.7f, ZOOM_MAX * 1.3f)
                    scope.launch(start = CoroutineStart.UNDISPATCHED) { zoom.scale.snapTo(s) }
                    onZoomed(s > 1.02f)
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
                    val sideways = paging ?: (pages && abs(translation.x) > abs(translation.y)).also {
                        paging = it
                        if (it) pageFrom = onPageHold()
                    }
                    if (sideways) onPageDrag(pageFrom + translation.x)
                    // Pull-down: the image follows the finger, the backdrop thins.
                    else onDrag(translation.x * 0.4f, translation.y)
                }
            }

            if (pinching) {
                // Magnify ended.
                val s = zoom.scale.value.coerceIn(1f, ZOOM_MAX)
                // A swipe the second finger cut short leaves the pages between two.
                if (paging == true) onPageEnd(0f, 0f, 0f)
                if (s <= 1.02f) animateAll(1f, Offset.Zero, 0.5f to 0.5f)
                else animateAll(s, clampedPan(Offset(zoom.panX.value, zoom.panY.value), s))
                return@awaitEachGesture
            }
            if (!dragging) return@awaitEachGesture
            val v = tracker.calculateVelocity()
            val predicted = translation + Offset(v.x * projection, v.y * projection)
            if (zoom.scale.value > 1) {
                animateAll(zoom.scale.value, clampedPan(Offset(zoom.panX.value, zoom.panY.value), zoom.scale.value))
            } else if (paging == true) {
                onPageEnd(pageFrom + translation.x, pageFrom + predicted.x, v.x)
            } else {
                // Where the finger is heading matters more than where it is.
                if (abs(translation.y).toDp() > 120.dp || abs(predicted.y).toDp() > 260.dp) {
                    feedback.performHapticFeedback(androidx.compose.ui.hapticfeedback.HapticFeedbackType.LongPress)
                    dismiss()
                } else {
                    onDragReset(v.x, v.y)
                }
            }
        }
    }
}
