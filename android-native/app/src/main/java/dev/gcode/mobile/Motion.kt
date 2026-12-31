// Motion and chrome primitives, the port of Design/Motion.swift. SwiftUI
// springs are (response, dampingFraction); Compose wants stiffness, which
// for unit mass is (2π / response)².

package dev.gcode.mobile

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.interaction.InteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.runtime.State
import androidx.compose.runtime.produceState
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.MotionDurationScale
import kotlinx.coroutines.currentCoroutineContext
import androidx.compose.animation.core.AnimationSpec
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.addOutline
import androidx.compose.ui.graphics.asAndroidPath
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.node.DrawModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.node.invalidateDraw
import androidx.compose.ui.platform.InspectorInfo
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import dev.chrisbanes.haze.HazeState
import dev.chrisbanes.haze.HazeStyle
import dev.chrisbanes.haze.HazeTint
import dev.chrisbanes.haze.hazeEffect
import dev.chrisbanes.haze.hazeSource
import kotlinx.coroutines.launch
import kotlin.math.PI
import kotlin.math.ceil
import kotlin.math.max
import kotlin.math.min

/** SwiftUI's `.spring(response:dampingFraction:)`. */
fun <T> iosSpring(response: Double, damping: Double, visibility: T? = null): FiniteAnimationSpec<T> {
    val w = 2 * PI / response
    return if (visibility != null) spring(dampingRatio = damping.toFloat(), stiffness = (w * w).toFloat(), visibilityThreshold = visibility)
    else spring(dampingRatio = damping.toFloat(), stiffness = (w * w).toFloat())
}

object Motion {
    /**
     * A frame loop's step for ambient motion on a 120 Hz screen (a little
     * under 1/60 s, so the 2nd of two 8.3 ms vsyncs passes): 60 fps, the cap
     * iOS uses for its shimmer and orb (postmortem 371).
     */
    const val FRAME_60_NANOS: Long = 15_000_000L
    /** Crisp touch-down response. */
    fun <T> press(): FiniteAnimationSpec<T> = iosSpring(0.18, 0.92)
    /** Direct-manipulation / gesture hand-off spring. */
    fun <T> interactive(): FiniteAnimationSpec<T> = iosSpring(0.35, 0.8)
    /** Default for state changes: settles fast, no overshoot. */
    fun <T> snappy(): FiniteAnimationSpec<T> = iosSpring(0.28, 1.0)
    /** Layout/size changes that should feel weighty but still not bounce. */
    fun <T> settle(): FiniteAnimationSpec<T> = iosSpring(0.36, 1.0)
    /** Only after a flick or drag hand-off, where momentum is expected. */
    fun <T> bouncy(): FiniteAnimationSpec<T> = iosSpring(0.4, 0.8)
    /** Small stateful confirmations (copy checkmarks, icon morphs), synced with desktop mcSpringPop. */
    fun <T> pop(): FiniteAnimationSpec<T> = iosSpring(0.30, 0.86)
    fun <T> spring(response: Double, damping: Double): FiniteAnimationSpec<T> = iosSpring(response, damping)

    /** Restrained desaturated sage matching desktop msgGreen (#62846d / #8db19a). */
    fun copiedTint(dark: Boolean): Color = if (dark) Color(0xFF8DB19A) else Color(0xFF62846D)

    const val SWEEP_CASCADE_MS = 340f
    const val SWEEP_LINE_FADE_MS = 110f
    const val SWEEP_HOLD_MS = 200f
    const val SWEEP_OUT_MS = 420f
    const val SWEEP_TOTAL_MS = SWEEP_CASCADE_MS + SWEEP_HOLD_MS + SWEEP_OUT_MS
    const val SWEEP_REDUCE_TOTAL_MS = 320f
    const val SWEEP_MAX_BANDS = 48

    /** Normalized opacity [0, 1] for band [index] of [count] at [elapsedMs] after copying. */
    fun copySweepAlpha(elapsedMs: Float, index: Int, count: Int, reduce: Boolean): Float {
        if (elapsedMs < 0f || count <= 0) return 0f
        if (reduce) {
            if (elapsedMs >= SWEEP_REDUCE_TOTAL_MS) return 0f
            return 0.55f * (1f - enter.transform((elapsedMs / SWEEP_REDUCE_TOTAL_MS).coerceIn(0f, 1f)))
        }
        if (elapsedMs >= SWEEP_TOTAL_MS) return 0f
        val inWindow = SWEEP_CASCADE_MS - SWEEP_LINE_FADE_MS
        val start = if (count > 1) inWindow * index.toFloat() / (count - 1).toFloat() else 0f
        if (elapsedMs <= start) return 0f
        val fadeIn = if (elapsedMs < start + SWEEP_LINE_FADE_MS) {
            enter.transform(((elapsedMs - start) / SWEEP_LINE_FADE_MS).coerceIn(0f, 1f))
        } else 1f
        val fadeStart = SWEEP_CASCADE_MS + SWEEP_HOLD_MS
        if (elapsedMs <= fadeStart) return fadeIn
        val fadeOut = 1f - enter.transform(((elapsedMs - fadeStart) / SWEEP_OUT_MS).coerceIn(0f, 1f))
        return fadeIn * fadeOut
    }

    val snappyOffset: FiniteAnimationSpec<IntOffset> = iosSpring(0.28, 1.0, IntOffset(1, 1))
    val snappySize: FiniteAnimationSpec<IntSize> = iosSpring(0.28, 1.0, IntSize(1, 1))
    val settleSize: FiniteAnimationSpec<IntSize> = iosSpring(0.36, 1.0, IntSize(1, 1))
    /** `.easeOut(duration:)`, as the strong ease-out [enter]: Material's
     *  FastOutSlowIn starts slow (0.4, 0), and that read as lag. */
    fun <T> easeOut(ms: Int): AnimationSpec<T> = tween(ms, easing = enter)
    const val feedbackMillis = 120
    const val selectMillis = 180
    val enter = androidx.compose.animation.core.CubicBezierEasing(0.16f, 1f, 0.30f, 1f)
    val move = androidx.compose.animation.core.CubicBezierEasing(0.32f, 0.72f, 0f, 1f)
}

/** Reduce Motion (Android's "Remove animations"), updated while the window is active. */
val LocalReduceMotion = staticCompositionLocalOf { false }

/**
 * Touch-down feedback for any tappable surface (`PressableStyle`): a small
 * scale + dim that starts the instant the finger lands. No ripple, as on iOS.
 */
fun Modifier.pressable(
    enabled: Boolean = true,
    scale: Float = 0.96f,
    dim: Float = 0.85f,
    onLongClick: (() -> Unit)? = null,
    onClick: () -> Unit,
): Modifier = composed {
    val source = remember { MutableInteractionSource() }
    val pressed by source.collectIsPressedAsState()
    val down = enabled && pressed
    val reduced = plainEffects
    val progress = if (reduced) null else animateFloatAsState(
        if (down) 1f else 0f, if (down) Motion.press() else Motion.snappy(), label = "press",
    )
    // Keep the hit box fixed while the content responds to pressure.
    this.then(
        if (onLongClick != null) Modifier.combinedClickable(source, null, enabled, onLongClick = onLongClick, onClick = onClick)
        else Modifier.clickable(source, null, enabled, onClick = onClick)
    ).graphicsLayer {
        val amount = progress?.value?.coerceIn(0f, 1f) ?: if (down) 1f else 0f
        scaleX = if (reduced) 1f else 1f + (scale - 1f) * amount
        scaleY = scaleX
        alpha = 1f + (dim - 1f) * amount
    }
}

/** For rows and cells: no scale, just a quiet dim (`.pressableRow`). */
fun Modifier.pressableRow(enabled: Boolean = true, onLongClick: (() -> Unit)? = null, onClick: () -> Unit) =
    pressable(enabled, 1f, 0.7f, onLongClick, onClick)

/** The page's blur source. Screens mark their scrolling content with `glassSource()`. */
val LocalHaze = staticCompositionLocalOf<HazeState?> { null }

@Composable
fun ProvideGlass(content: @Composable () -> Unit) {
    val state = remember { HazeState() }
    CompositionLocalProvider(LocalHaze provides state, content = content)
}

/**
 * Whether [this] page has anything registered to blur. Haze draws nothing
 * at all for a state with no source, not even its tint or background, so
 * glass over it was clear and the rows under it read through the field (a
 * chat holding a widget keeps its list out of the blur, see ChatView).
 * Read in composition: it follows sources as they come and go.
 */
val HazeState.hasSource: Boolean get() = areas.isNotEmpty()

/** Content that floating chrome may blur. */
fun Modifier.glassSource(): Modifier = composed {
    val s = LocalHaze.current
    if (s == null) this else this.hazeSource(s)
}

/**
 * Floating chrome that content scrolls under (`floatingChrome`): a frosted
 * pane in `shape`, iOS 26's regular glass tint, or a solid tint when given.
 * On Android before 12 (no RenderEffect) Haze falls back to a scrim.
 */
/**
 * Dark glass inside a sheet, where there is nothing to blur. Measured on
 * iOS 26: at the large detent it lifts the sheet's colour, (33,37,43) to
 * (37,42,50) and (40,44,52) to (42,47,57), with a full 1pt rim; at the floating
 * medium detent it is a flat (31,33,37) with no rim.
 */
data class SheetGlass(
    val medium: Boolean,
    val background: Color,
    /** Flat (31,33,37), no rim: the medium detent, and a bar over content
     *  that does not scroll (the desktop sheet, measured (30,32,38)). */
    val flat: Boolean = medium,
    /** Light, medium detent: the flat glass chrome. (238,240,242) over a
     *  grouped sheet; (231,231,231) over a floating [.medium, .large] card. */
    val lightChrome: Color = Theme.P.secondary.light,
    /** Large detent over a page with nothing scrolling under the bar (the
     *  file error page): iOS draws plain content glass there, measured
     *  (30,33,38) over (39,43,51) with a full 1pt (59,66,77) rim. */
    val still: Boolean = false,
)
val LocalSheetGlass = androidx.compose.runtime.compositionLocalOf<SheetGlass?> { null }

/**
 * Set inside a navigation bar's item slots. iOS 26 draws toolbar items
 * with the bar's glass, which over the #282C34 page reads (42,47,57); a
 * `.glassEffect` placed in content reads darker, (30,33,38) (measured on
 * the composer, its buttons and the agents chips).
 */
val LocalToolbarGlass = androidx.compose.runtime.compositionLocalOf { false }

fun Modifier.floatingChrome(shape: Shape, tint: Color? = null): Modifier = composed {
    val dark = LocalDark.current
    val state = LocalHaze.current
    val sheet = if (tint == null && state == null) LocalSheetGlass.current else null
    if (sheet != null && !dark && sheet.medium) return@composed clip(shape).background(sheet.lightChrome)
    if (sheet != null && dark) {
        val fill = if (sheet.flat || sheet.still) Theme.Palette.card
            else androidx.compose.ui.graphics.lerp(sheet.background, Theme.P.pillHover.dark, .28f)
        return@composed clip(shape).background(fill)
            .then(if (sheet.flat) Modifier else Modifier.border(1.dp, Theme.Palette.border, shape))
    }
    val toolbar = LocalToolbarGlass.current
    val base = when {
        toolbar -> Theme.Palette.popover
        dark -> Theme.Surface.codeBlock
        else -> Color(0xFFFCFCFC)
    }
    val blur = state != null && state.hasSource && !plainEffects
    val opaqueTint = tint != null && tint.alpha >= .99f
    val plain = if (dark || (state != null && !blur)) base else base.copy(alpha = .94f)
    val solid = clip(shape).background(tint ?: plain)
    val panel = if (blur && !opaqueTint) {
        val background = if (dark) Theme.Surface.background else base
        val style = remember(background, tint, base, dark, toolbar) {
            HazeStyle(
                backgroundColor = background,
                tints = listOf(HazeTint(tint ?: base.copy(alpha = when {
                    dark && toolbar -> .82f
                    dark -> .62f
                    toolbar -> .95f
                    else -> .55f
                }))),
                blurRadius = if (dark) 20.dp else 12.dp,
                noiseFactor = 0f,
            )
        }
        solid.hazeEffect(state, style) { if (dark) inputScale = WideBlurInput }
    } else solid
    val edge = when {
        opaqueTint && tint.luminance() >= .05f -> Modifier.border(
            1.dp, androidx.compose.ui.graphics.lerp(tint, if (dark) Color(0xFF3CFFFF) else Color(0xFFC8FFFF), .45f), shape,
        )
        dark -> Modifier.border(1.dp, if (toolbar) DarkToolbarRim else DarkContentRim, shape)
        opaqueTint -> Modifier.background(Color.White.copy(alpha = .1f), shape)
        else -> Modifier.background(Color.White.copy(alpha = .25f), shape).border(hairlineWidth, Theme.Palette.border, shape)
    }
    panel.then(edge)
}

private val DarkToolbarRim = Brush.verticalGradient(listOf(Color(0xFF3A3A41), Theme.P.border.dark))
private val DarkContentRim = Brush.verticalGradient(listOf(Theme.P.border.dark, Theme.P.line2.dark))

/**
 * A blur 16dp or wider reads the same from content sampled at half size, and
 * costs a quarter of the pixels on every frame the page scrolls under it.
 */
internal val WideBlurInput = dev.chrisbanes.haze.HazeInputScale.Fixed(0.5f)

private val BackdropGlassStyle = HazeStyle(
    backgroundColor = Color.Black,
    // The lightbox's chrome over its black ground: iOS reads (19,19,19).
    tints = listOf(HazeTint(Color.White.copy(alpha = 0.075f))),
    blurRadius = 16.dp,
    noiseFactor = 0f,
)

/**
 * Glass over arbitrary content (the image viewer's buttons): like iOS 26's
 * glass it takes its colour from what is behind it, so over a bright image it
 * reads near-white (measured (253,251,251) over a white screenshot) and over
 * the black backdrop it stays dark.
 */
fun Modifier.backdropGlass(shape: Shape, state: HazeState): Modifier =
    this.softShadow(shape, 0.04f).clip(shape).hazeEffect(state, BackdropGlassStyle) { inputScale = WideBlurInput }

/**
 * Outer shadow around [shape] pre-rendered once per (size, shape, color, radius, dy)
 * into an offscreen bitmap and clipped strictly outside [shape] (PM-313).
 */
internal fun Modifier.cachedOuterShadow(shape: Shape, color: Color, radius: Dp, dy: Dp): Modifier =
    if (color.alpha <= 0f) this else this then CachedOuterShadowElement(shape, color, radius, dy)

private data class CachedOuterShadowElement(
    val shape: Shape,
    val color: Color,
    val radius: Dp,
    val dy: Dp,
) : ModifierNodeElement<CachedOuterShadowNode>() {
    override fun create(): CachedOuterShadowNode = CachedOuterShadowNode(shape, color, radius, dy)
    override fun update(node: CachedOuterShadowNode) {
        node.update(shape, color, radius, dy)
    }
    override fun InspectorInfo.inspectableProperties() {
        name = "cachedOuterShadow"
        properties["shape"] = shape
        properties["color"] = color
        properties["radius"] = radius
        properties["dy"] = dy
    }
}

private class CachedOuterShadowNode(
    private var shape: Shape,
    private var color: Color,
    private var radius: Dp,
    private var dy: Dp,
) : Modifier.Node(), DrawModifierNode {
    private var cachedImage: ImageBitmap? = null
    private var cachedOffset: IntOffset = IntOffset.Zero
    private var cachedDstSize: IntSize = IntSize.Zero
    private var cachedSize: Size = Size.Unspecified
    private var cachedLayoutDirection: LayoutDirection? = null
    private var cachedDensity: Float = Float.NaN
    private var dirty: Boolean = true

    /** The shape changed (not the shadow's own look): the geometry may be animating. */
    private var shapeMoved = false
    /** When the size or shape last changed, and the size it changed to. */
    private var movedAt = 0L
    private var seenSize: Size = Size.Unspecified
    private var settleJob: kotlinx.coroutines.Job? = null
    private var cachedPadX = 0
    private var cachedPadTop = 0
    private var cachedPadBottom = 0
    private var cachedScale = 1f

    fun update(shape: Shape, color: Color, radius: Dp, dy: Dp) {
        if (this.color != color || this.radius != radius || this.dy != dy) {
            dirty = true
        } else if (this.shape != shape) {
            shapeMoved = true
            movedAt = System.nanoTime()
        } else {
            return
        }
        this.shape = shape
        this.color = color
        this.radius = radius
        this.dy = dy
        invalidateDraw()
    }

    override fun onDetach() {
        settleJob?.cancel()
        settleJob = null
        cachedImage = null
        cachedSize = Size.Unspecified
        dirty = true
    }

    override fun androidx.compose.ui.graphics.drawscope.ContentDrawScope.draw() {
        val w = size.width
        val h = size.height
        if (w > 0f && h > 0f && color.alpha > 0f) {
            val now = System.nanoTime()
            if (size != seenSize) {
                seenSize = size
                movedAt = now
            }
            val img = cachedImage
            val same = img != null && !dirty && cachedLayoutDirection == layoutDirection && cachedDensity == density
            val moved = cachedSize != size || shapeMoved
            if (same && moved && now - movedAt < SETTLE_NANOS) {
                // The size or shape is animating (a composer growing, a card
                // opening): blurring a new bitmap on the CPU every frame of it
                // dropped frames. The last shadow is stretched over the new
                // bounds, its corners kept, and drawn again once it settles.
                drawNine(img!!)
                if (settleJob?.isActive != true) {
                    settleJob = coroutineScope.launch {
                        while (System.nanoTime() - movedAt < SETTLE_NANOS) kotlinx.coroutines.delay(SETTLE_NANOS / 1_000_000 + 8)
                        invalidateDraw()
                    }
                }
            } else {
                if (!same || moved) rebuildCache(this)
                cachedImage?.let { drawImage(image = it, dstOffset = cachedOffset, dstSize = cachedDstSize, filterQuality = FilterQuality.Low) }
            }
        }
        drawContent()
    }

    /** The cached shadow over the current bounds: corners as drawn, edges and middle stretched. */
    private fun androidx.compose.ui.graphics.drawscope.ContentDrawScope.drawNine(img: ImageBitmap) {
        val cw = cachedSize.width
        val ch = cachedSize.height
        val nw = ceil(size.width).toInt()
        val nh = ceil(size.height).toInt()
        val corner = (minOf(cw, ch, size.width, size.height) / 2f).toInt()
        val dstW = nw + cachedPadX * 2
        val dstH = nh + cachedPadTop + cachedPadBottom
        val srcW = img.width
        val srcH = img.height
        val sc = cachedScale
        // Column and row edges, in the bitmap and on screen.
        val sx = intArrayOf(0, ((cachedPadX + corner) * sc).toInt(), srcW - ((cachedPadX + corner) * sc).toInt(), srcW)
        val sy = intArrayOf(0, ((cachedPadTop + corner) * sc).toInt(), srcH - ((cachedPadBottom + corner) * sc).toInt(), srcH)
        val dx = intArrayOf(0, cachedPadX + corner, dstW - cachedPadX - corner, dstW)
        val dy = intArrayOf(0, cachedPadTop + corner, dstH - cachedPadBottom - corner, dstH)
        for (r in 0..2) for (c in 0..2) {
            val sw = sx[c + 1] - sx[c]
            val sh = sy[r + 1] - sy[r]
            val dw = dx[c + 1] - dx[c]
            val dh = dy[r + 1] - dy[r]
            if (sw <= 0 || sh <= 0 || dw <= 0 || dh <= 0) continue
            drawImage(
                image = img,
                srcOffset = IntOffset(sx[c], sy[r]),
                srcSize = IntSize(sw, sh),
                dstOffset = IntOffset(dx[c] - cachedPadX, dy[r] - cachedPadTop),
                dstSize = IntSize(dw, dh),
                filterQuality = FilterQuality.Low,
            )
        }
    }

    private fun rebuildCache(scope: androidx.compose.ui.graphics.drawscope.ContentDrawScope) {
        val size = scope.size
        val w = size.width
        val h = size.height
        val radiusPx = with(scope) { radius.toPx() }.coerceAtLeast(0.5f)
        val dyPx = with(scope) { dy.toPx() }
        val padX = ceil(radiusPx * 2f + 2f).toInt().coerceAtLeast(2)
        val padTop = ceil(radiusPx * 2f + max(0f, -dyPx) + 2f).toInt().coerceAtLeast(2)
        val padBottom = ceil(radiusPx * 2f + max(0f, dyPx) + 2f).toInt().coerceAtLeast(2)
        val fullW = ceil(w).toInt() + padX * 2
        val fullH = ceil(h).toInt() + padTop + padBottom
        val baseScale = if (radiusPx >= 24f) 0.5f else 1f
        val maxDim = max(fullW, fullH)
        val scale = if (maxDim * baseScale > 2048f) 2048f / maxDim else baseScale
        val bmpW = max(1, ceil(fullW * scale).toInt())
        val bmpH = max(1, ceil(fullH * scale).toInt())
        val scaleX = bmpW.toFloat() / fullW.toFloat()
        val scaleY = bmpH.toFloat() / fullH.toFloat()

        val outline = shape.createOutline(size, scope.layoutDirection, scope)
        val composePath = androidx.compose.ui.graphics.Path().apply { addOutline(outline) }
        val androidPath = android.graphics.Path(composePath.asAndroidPath())
        val matrix = android.graphics.Matrix().apply {
            postTranslate(padX.toFloat(), padTop.toFloat())
            postScale(scaleX, scaleY)
        }
        androidPath.transform(matrix)

        val bitmap = android.graphics.Bitmap.createBitmap(bmpW, bmpH, android.graphics.Bitmap.Config.ARGB_8888)
        val canvas = android.graphics.Canvas(bitmap)
        val scaledRadius = (radiusPx * ((scaleX + scaleY) * 0.5f)).coerceAtLeast(0.5f)
        val shadowArgb = color.toArgb()
        val shadowPaint = android.graphics.Paint(android.graphics.Paint.ANTI_ALIAS_FLAG).apply {
            this.color = shadowArgb
            maskFilter = android.graphics.BlurMaskFilter(scaledRadius, android.graphics.BlurMaskFilter.Blur.NORMAL)
        }
        canvas.save()
        canvas.translate(0f, dyPx * scaleY)
        canvas.drawPath(androidPath, shadowPaint)
        canvas.restore()

        // Strictly outside the shape: under translucent glass the shadow would
        // grey the fill (PM-313).
        val clearPaint = android.graphics.Paint(android.graphics.Paint.ANTI_ALIAS_FLAG).apply {
            xfermode = android.graphics.PorterDuffXfermode(android.graphics.PorterDuff.Mode.CLEAR)
        }
        canvas.drawPath(androidPath, clearPaint)

        cachedImage = bitmap.asImageBitmap()
        cachedOffset = IntOffset(-padX, -padTop)
        cachedDstSize = IntSize(fullW, fullH)
        cachedSize = size
        cachedLayoutDirection = scope.layoutDirection
        cachedDensity = scope.density
        cachedPadX = padX
        cachedPadTop = padTop
        cachedPadBottom = padBottom
        cachedScale = scale
        dirty = false
        shapeMoved = false
    }

    private companion object {
        /** A size or shape that holds this long has settled. */
        const val SETTLE_NANOS = 90_000_000L
    }
}

/** A blurred, slightly lowered shadow the shape of `shape` (iOS glass lift). */
fun Modifier.softShadow(shape: Shape, alpha: Float, radius: androidx.compose.ui.unit.Dp = 12.dp, dy: androidx.compose.ui.unit.Dp = 2.dp): Modifier =
    if (alpha <= 0f) this else cachedOuterShadow(shape, Color(0f, 0f, 0f, alpha.coerceIn(0f, 1f)), radius, dy)

/**
 * The press look of every `clickable` that names no indication of its own:
 * the tapped thing dims, as a UIButton does, instead of Material's grey
 * ripple spreading over the whole hit area (the tap flash). Down is
 * immediate; up eases back. Provided at the root over MaterialTheme's ripple.
 */
object IosIndication : androidx.compose.foundation.IndicationNodeFactory {
    private const val DIM = 0.6f

    override fun create(interactionSource: androidx.compose.foundation.interaction.InteractionSource): androidx.compose.ui.node.DelegatableNode =
        Node(interactionSource)

    override fun equals(other: Any?) = other === this
    override fun hashCode() = 0x105

    private class Node(private val source: androidx.compose.foundation.interaction.InteractionSource) :
        Modifier.Node(), androidx.compose.ui.node.DrawModifierNode {
        private val alpha = androidx.compose.animation.core.Animatable(1f)
        private val paint = androidx.compose.ui.graphics.Paint()

        override fun onAttach() {
            coroutineScope.launch {
                val pressed = mutableSetOf<androidx.compose.foundation.interaction.PressInteraction.Press>()
                source.interactions.collect { i ->
                    when (i) {
                        is androidx.compose.foundation.interaction.PressInteraction.Press -> pressed += i
                        is androidx.compose.foundation.interaction.PressInteraction.Release -> pressed -= i.press
                        is androidx.compose.foundation.interaction.PressInteraction.Cancel -> pressed -= i.press
                        else -> return@collect
                    }
                    val down = pressed.isNotEmpty()
                    launch {
                        if (down) alpha.snapTo(DIM).also { invalidateDraw() }
                        else alpha.animateTo(1f, tween(200, easing = Motion.enter)) { invalidateDraw() }
                    }
                }
            }
        }

        override fun androidx.compose.ui.graphics.drawscope.ContentDrawScope.draw() {
            val a = alpha.value
            if (a >= 1f) { drawContent(); return }
            paint.alpha = a
            drawContext.canvas.saveLayer(androidx.compose.ui.geometry.Rect(androidx.compose.ui.geometry.Offset.Zero, size), paint)
            drawContent()
            drawContext.canvas.restore()
        }
    }
}

/**
 * Flat monochrome top-to-bottom line cascade painted over a copied code block.
 * Runs strictly once per positive increment of [triggerSeq] (zero idle work).
 */
fun Modifier.copySweep(
    triggerSeq: Int,
    dark: Boolean,
    padY: Dp = 10.dp,
    linePitch: Dp = 20.dp,
): Modifier = composed {
    val reduce = LocalReduceMotion.current || plainEffects
    val elapsed = remember { Animatable(-1f) }
    val totalMs = if (reduce) Motion.SWEEP_REDUCE_TOTAL_MS else Motion.SWEEP_TOTAL_MS
    LaunchedEffect(triggerSeq, reduce) {
        if (triggerSeq <= 0) return@LaunchedEffect
        elapsed.snapTo(0f)
        elapsed.animateTo(totalMs, tween(totalMs.toInt(), easing = LinearEasing))
        elapsed.snapTo(-1f)
    }
    drawWithContent {
        drawContent()
        val ms = elapsed.value
        if (ms < 0f || ms >= totalMs || size.width <= 0f || size.height <= 0f) return@drawWithContent
        val tint = if (dark) Color.White else Color.Black
        val peak = if (dark) 0.125f else 0.105f
        if (reduce) {
            val a = Motion.copySweepAlpha(ms, 0, 1, reduce = true)
            if (a > 0.004f) drawRect(tint.copy(alpha = peak * a))
            return@drawWithContent
        }
        val padYPx = padY.toPx()
        val hasInset = size.height - 2f * padYPx >= 12.dp.toPx()
        val usableH = if (hasInset) size.height - 2f * padYPx else size.height
        val top = if (hasInset) padYPx else 0f
        val pitchPx = max(linePitch.toPx(), 16.dp.toPx())
        val count = min(Motion.SWEEP_MAX_BANDS, max(1, ceil(usableH / pitchPx).toInt()))
        val bandH = usableH / count.toFloat()
        val padXPx = min(8.dp.toPx(), size.width * 0.04f)
        val w = size.width - 2f * padXPx
        val gap = if (bandH > 6.dp.toPx()) 1.dp.toPx() else 0f
        val radius = CornerRadius(4.dp.toPx(), 4.dp.toPx())
        for (i in 0 until count) {
            val a = Motion.copySweepAlpha(ms, i, count, reduce = false)
            if (a <= 0.004f) continue
            val y = top + i * bandH
            val h = min(bandH - gap, top + usableH - y)
            if (h <= 0f) continue
            drawRoundRect(
                color = tint.copy(alpha = peak * a),
                topLeft = Offset(padXPx, y),
                size = Size(w, h),
                cornerRadius = radius,
            )
        }
    }
}


/** Read the scale from the active Compose window, including changes while resumed. */
@Composable
internal fun systemMotionDisabled(): State<Boolean> = produceState(false) {
    val scale = currentCoroutineContext()[MotionDurationScale] ?: return@produceState
    snapshotFlow { scale.scaleFactor == 0f }.collect { value = it }
}

/** One continuous position for both the selection and its associated glyphs.
 * Read the page offset in the layer, never recomposing a list during a drag. */
@Composable
internal fun selectionPosition(index: Int, drag: (() -> Float)? = null): () -> Float {
    if (plainEffects) return { index.toFloat() }
    if (drag != null) return drag
    val position = animateFloatAsState(index.toFloat(), tween(Motion.selectMillis, easing = Motion.enter), label = "selection")
    return { position.value }
}

@Composable
internal fun Modifier.selectionTrack(count: Int, position: () -> Float, weights: List<Float>? = null): Modifier {
    val direction = if (LocalLayoutDirection.current == LayoutDirection.Rtl) -1f else 1f
    return graphicsLayer {
        val last = (count - 1).coerceAtLeast(0)
        val slot = position().coerceIn(0f, last.toFloat())
        val fraction = slot - slot.toInt()
        val travel = 4f * fraction * (1f - fraction)
        val stretch = 1f + .035f * travel
        val index = slot.toInt()
        var start = slot
        var width = 1f
        if (weights != null) {
            start = fraction * weights[index]
            for (i in 0 until index) start += weights[i]
            width = weights[index] + (weights[minOf(index + 1, last)] - weights[index]) * fraction
        }
        translationX = direction * (start + (width - 1f) / 2f) * size.width
        scaleX = width * stretch
        scaleY = 1f / stretch
    }
}

/** Leave the entire hit target in place. Only the mark yields to pressure. */
@Composable
internal fun Modifier.actionPressure(source: InteractionSource): Modifier {
    if (plainEffects) return this
    val down by source.collectIsPressedAsState()
    val compression = animateFloatAsState(if (down) 1f else 0f,
        if (down) Motion.press() else Motion.pop(), label = "action pressure")
    return graphicsLayer {
        val t = compression.value
        scaleX = 1f - .06f * t
        scaleY = scaleX
        translationY = 1.dp.toPx() * t
    }
}
