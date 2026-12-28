// Adapted from Alma e5e84ba58, MIT. See resources/licenses/alma/MIT.txt.
package dev.gcode.mobile

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.Rect
import android.graphics.Typeface
import android.net.Uri
import android.text.InputType
import android.view.ActionMode
import android.view.GestureDetector
import android.view.ScaleGestureDetector
import android.view.KeyEvent
import android.view.Menu
import android.view.MenuItem
import android.view.MotionEvent
import android.view.View
import android.view.inputmethod.BaseInputConnection
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputConnection
import android.view.inputmethod.InputMethodManager
import android.widget.OverScroller
import com.termux.terminal.KeyHandler
import com.termux.terminal.TerminalEmulator
import com.termux.terminal.TerminalOutput
import com.termux.terminal.TerminalSession
import com.termux.terminal.TerminalSessionClient
import com.termux.terminal.TextStyle
import com.termux.terminal.WcWidth
import kotlin.math.abs
import kotlin.math.ceil
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt
internal class TerminalHostView(context: Context, cols: Int, rows: Int) : View(context) {
    /** The grid the phone fits changed; the coordinator reports it. */
    var onFit: ((Int, Int) -> Unit)? = null
    var onInput: ((String) -> Unit)? = null
    var onBell: (() -> Unit)? = null
    var onOpenLink: ((String) -> Unit)? = null
    var onLinkMenu: ((String) -> Unit)? = null
    /** Line input is on: the keyboard belongs to the line field, and a tap
     *  that would have given it to the emulator asks for the field instead. */
    var lineMode = false
        set(value) {
            val was = field
            field = value
            if (value && !was && isFocused) {
                clearFocus()
                (context.getSystemService(Context.INPUT_METHOD_SERVICE) as? InputMethodManager)?.hideSoftInputFromWindow(windowToken, 0)
            }
        }
    var onWantsKeys: (() -> Unit)? = null

    private var cols = cols
    private var rows = rows
    private val density = resources.displayMetrics.density
    private val inset = 8 * density
    /** The terminals' text size in points (TerminalTextSize), shared with an
     *  agent's screen; the grid adapts to the screen at it. A pinch sets it. */
    private var clipboardText:String?
        get()=context.getSystemService(android.content.ClipboardManager::class.java).primaryClip?.getItemAt(0)?.text?.toString()
        set(value){ context.getSystemService(android.content.ClipboardManager::class.java).setPrimaryClip(android.content.ClipData.newPlainText("Terminal",value)) }
    private var textSizePt = 13f
    private val fontSize get() = textSizePt * density
    /** The size the pinch started from, while one is going on. */
    private var pinchBase: Float? = null
    private var pinchScale = 1f
    /** A pinch happened in this touch: the rest of it is the pinch's. */
    private var pinchedThisTouch = false
    private var lastFit: Pair<Int, Int>? = null

    private var face: TerminalFont? = null
    private var regular: Typeface = Typeface.MONOSPACE
    private var bold: Typeface = Typeface.create(Typeface.MONOSPACE, Typeface.BOLD)
    private val textPaint = Paint(Paint.ANTI_ALIAS_FLAG or Paint.SUBPIXEL_TEXT_FLAG).apply { textSize = fontSize; typeface = regular }
    private val fillPaint = Paint()
    private var cellW = 1f
    private var cellH = 1f
    private var ascent = 0f

    private var scheme: TerminalScheme = TerminalScheme.alma(false)

    /** Only what the phone itself asked for (mouse reports, a paste) goes up
     *  through the emulator's output. */
    private var forwardWrites = false

    private val output = object : TerminalOutput() {
        override fun write(data: ByteArray?, offset: Int, count: Int) {
            // Replies the emulator generates on its own (device attributes,
            // cursor reports, colour queries) are the Mac's terminal's to
            // give. Mirrored here they would be typed into the shell as a
            // second answer. Only keystrokes go up.
            if (!forwardWrites || data == null) return
            onInput?.invoke(String(data, offset, count, Charsets.UTF_8))
        }
        override fun titleChanged(oldTitle: String?, newTitle: String?) {}
        override fun onCopyTextToClipboard(text: String?) { if (text != null) clipboardText = text }
        override fun onPasteTextFromClipboard() {}
        override fun onBell() { onBell?.invoke() }
        override fun onColorsChanged() { invalidate() }
    }

    private val client = object : TerminalSessionClient {
        override fun onTextChanged(changedSession: TerminalSession) {}
        override fun onTitleChanged(changedSession: TerminalSession) {}
        override fun onSessionFinished(finishedSession: TerminalSession) {}
        override fun onCopyTextToClipboard(session: TerminalSession, text: String?) {}
        override fun onPasteTextFromClipboard(session: TerminalSession?) {}
        override fun onBell(session: TerminalSession) {}
        override fun onColorsChanged(session: TerminalSession) {}
        override fun onTerminalCursorStateChange(state: Boolean) {}
        override fun setTerminalShellPid(session: TerminalSession, pid: Int) {}
        override fun getTerminalCursorStyle(): Int? = TerminalEmulator.TERMINAL_CURSOR_STYLE_BLOCK
        override fun logError(tag: String?, message: String?) {}
        override fun logWarn(tag: String?, message: String?) {}
        override fun logInfo(tag: String?, message: String?) {}
        override fun logDebug(tag: String?, message: String?) {}
        override fun logVerbose(tag: String?, message: String?) {}
        override fun logStackTraceWithMessage(tag: String?, message: String?, e: Exception?) {}
        override fun logStackTrace(tag: String?, e: Exception?) {}
    }

    /** Images (Sixel, iTerm2) are cut into cells of this many pixels: a
     *  picture as wide as N cells of text takes N columns. */
    private val cellPxW get() = max(1, cellW.roundToInt())
    private val cellPxH get() = max(1, cellH.roundToInt())

    val emulator = TerminalEmulator(output, cols, rows, cellPxW, cellPxH, 2000, client)
    private val bitmapSrc = Rect()
    private val bitmapDst = android.graphics.RectF()
    private val bitmapPaint = Paint(Paint.FILTER_BITMAP_FLAG)

    // Scrolling: x pans a grid wider than the view; y below zero is the
    // scrollback (whole rows), above zero pans a grid taller than the view.
    private var scrollXPx = 0f
    private var scrollYPx = 0f
    private val scroller = OverScroller(context)
    private var wheelCarry = 0f
    /** A vertical swipe turns the program's wheel, not the scrollback. */
    private val swipeIsWheel get() = emulator.isMouseTrackingActive || emulator.isAlternateBufferActive

    // Selection, in (column, external row).
    private var selecting = false
    private var selA: Pair<Int, Int>? = null
    private var selB: Pair<Int, Int>? = null
    private var actionMode: ActionMode? = null

    init {
        isFocusable = true
        isFocusableInTouchMode = true
        measureCell()
    }

    // MARK: Grid and font

    fun setGrid(cols: Int, rows: Int) {
        if (cols == this.cols && rows == this.rows) return
        this.cols = cols
        this.rows = rows
        // Not a reset: the modes the Mac's program set (cursor keys, alt
        // screen) stay; the PTY already got the real resize from the server.
        emulator.resize(cols, rows, cellPxW, cellPxH)
        clampScroll()
        invalidate()
    }

    fun applyFace(f: TerminalFont) {
        if (f == face) return
        face = f
        regular = f.typeface(context)
        bold = f.boldTypeface(context)
        textPaint.typeface = regular
        measureCell()
        refit()
        invalidate()
    }

    /** Settings, or a pinch on an agent's screen, set another size. */
    fun applyTextSize(pt: Float) {
        if (pinchBase != null) return
        setTextSize(pt, report = true)
    }

    /** The grid that fits at the new size is asked of the Mac once the
     *  fingers lift, not at every step of a pinch. */
    private fun setTextSize(pt: Float, report: Boolean) {
        if (pt == textSizePt) return
        textSizePt = pt
        textPaint.textSize = fontSize
        measureCell()
        if (report) refit() else clampScroll()
        invalidate()
    }

    private val pinch = ScaleGestureDetector(context, object : ScaleGestureDetector.SimpleOnScaleGestureListener() {
        override fun onScaleBegin(detector: ScaleGestureDetector): Boolean {
            pinchBase = textSizePt
            pinchScale = 1f
            return true
        }
        override fun onScale(detector: ScaleGestureDetector): Boolean {
            val base = pinchBase ?: return false
            pinchScale *= detector.scaleFactor
            setTextSize((base * pinchScale).coerceIn(7f, 32f), report = false)
            return true
        }
        override fun onScaleEnd(detector: ScaleGestureDetector) {
            pinchBase = null
            context.getSharedPreferences("terminal",0).edit().putFloat("size",textSizePt).apply()
            performHapticFeedback(android.view.HapticFeedbackConstants.CLOCK_TICK)
            refit()
        }
    })

    /** Paints the scheme: page colours, caret, selection and the 16-colour
     *  palette the Mac's terminal shows for the same theme. */
    fun applyScheme(s: TerminalScheme) {
        if (s.id == scheme.id) return
        scheme = s
        invalidate()
    }

    /** The cell for this font size: the advance of "W" and the line
     *  height, each rounded to the pixel grid. */
    private fun measureCell() {
        textPaint.typeface = regular
        val fm = textPaint.fontMetrics
        cellW = max(1f, textPaint.measureText("W").roundToInt().toFloat())
        cellH = max(1f, ceil(fm.descent - fm.ascent + fm.leading))
        ascent = ceil(-fm.ascent)
        // Same grid: resize only takes the cell's pixels for later images.
        emulator.resize(cols, rows, cellPxW, cellPxH)
    }

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        super.onSizeChanged(w, h, oldw, oldh)
        refit()
    }

    private fun refit() {
        val availW = width - inset * 2
        val availH = height - inset * 2
        if (availW <= 0 || availH <= 0) return
        // What this screen fits, for the server to run the PTY at (or
        // smaller, if someone else attached fits less).
        val fit = max(2, (availW / cellW).toInt()) to max(1, (availH / cellH).toInt())
        if (pinchBase == null && lastFit != fit) {
            lastFit = fit
            onFit?.invoke(fit.first, fit.second)
        }
        clampScroll()
    }

    /** Feed Mac output, keep a reader scrolled into the scrollback where
     *  they were, and re-pin the offset when `clear` (ESC[3J) trimmed the
     *  scrollback under it. */
    fun mirrorFeed(bytes: ByteArray) {
        emulator.append(bytes, bytes.size)
        val scrolled = emulator.scrollCounter
        emulator.clearScrollCounter()
        if (scrolled != 0) {
            if (scrollYPx < 0) scrollYPx -= scrolled * cellH
            if (selA != null) {
                selA = selA?.let { it.first to it.second - scrolled }
                selB = selB?.let { it.first to it.second - scrolled }
            }
        }
        clampScroll()
        invalidate()
    }

    private val gridW get() = cellW * cols
    private val gridH get() = cellH * rows
    private val maxScrollX get() = max(0f, gridW + inset * 2 - width)
    private val maxScrollY get() = max(0f, gridH + inset * 2 - height)
    private val minScrollY get() = -emulator.screen.activeTranscriptRows * cellH

    private fun clampScroll() {
        scrollXPx = scrollXPx.coerceIn(0f, maxScrollX)
        scrollYPx = scrollYPx.coerceIn(minScrollY, maxScrollY)
    }

    private val topRow: Int
        get() = if (scrollYPx >= 0) 0 else -((-scrollYPx) / cellH).roundToInt().coerceAtMost(emulator.screen.activeTranscriptRows)

    // MARK: Drawing

    private fun color(index: Int): Int = when {
        index and 0xff000000.toInt() == 0xff000000.toInt() -> index
        index in 0..15 -> 0xff000000.toInt() or scheme.ansi[index]
        index == TextStyle.COLOR_INDEX_FOREGROUND || index == TextStyle.COLOR_INDEX_CURSOR -> 0xff000000.toInt() or scheme.foreground
        index == TextStyle.COLOR_INDEX_BACKGROUND -> 0xff000000.toInt() or scheme.background
        index in 0 until TextStyle.NUM_INDEXED_COLORS -> emulator.mColors.mCurrentColors[index]
        else -> 0xff000000.toInt() or scheme.foreground
    }

    override fun onDraw(canvas: Canvas) {
        val bg = 0xff000000.toInt() or scheme.background
        // Compose hosts views in an unclipped container: drawColor alone
        // painted the grid colour over the whole window, header included.
        canvas.clipRect(0, 0, width, height)
        canvas.drawColor(bg)
        canvas.save()
        canvas.translate(inset - scrollXPx, inset - max(0f, scrollYPx))
        canvas.clipRect(0f, 0f, gridW + 0.5f, gridH + 0.5f)
        val top = topRow
        val focused = isFocused
        val cursorVisible = emulator.shouldCursorBeVisible()
        val cursorRow = emulator.cursorRow
        val cursorCol = emulator.cursorCol
        val cursorStyle = emulator.cursorStyle
        val (s1, s2) = normalizedSelection() ?: (null to null)
        for (r in 0 until rows) {
            val ext = top + r
            val y = r * cellH
            val cx = if (cursorVisible && ext == cursorRow) cursorCol else -1
            var selX1 = -1
            var selX2 = -1
            if (s1 != null && s2 != null && ext in s1.second..s2.second) {
                selX1 = if (ext == s1.second) s1.first else 0
                selX2 = if (ext == s2.second) s2.first else cols - 1
            }
            drawRow(canvas, ext, y, cx, focused && cursorStyle == TerminalEmulator.TERMINAL_CURSOR_STYLE_BLOCK, selX1, selX2)
            if (cx >= 0) drawCaret(canvas, cx, y, focused, cursorStyle)
        }
        canvas.restore()
    }

    private fun drawRow(canvas: Canvas, ext: Int, y: Float, cursorX: Int, blockCursor: Boolean, selX1: Int, selX2: Int) {
        val screen = emulator.screen
        val row = screen.allocateFullLineIfNecessary(screen.externalToInternalRow(ext))
        val line = row.mText
        val used = row.spaceUsed
        val hasBitmaps = row.mHasTerminalBitmap
        var runStyle = 0L
        var runCursor = false
        var runSelected = false
        var runStartCol = -1
        var runStartIndex = 0
        var runMismatch = false
        var runMeasured = 0f
        var index = 0
        var column = 0
        while (column < cols) {
            if (index >= used) {
                // Past the text: a blank cell in the row's style.
                val style = row.getStyle(column)
                val insideCursor = cursorX == column && blockCursor
                val insideSelection = column in selX1..selX2 && selX1 >= 0
                if (runStartCol < 0 || style != runStyle || insideCursor != runCursor || insideSelection != runSelected || runMismatch) {
                    if (runStartCol >= 0) drawRun(canvas, line, runStartIndex, index - runStartIndex, runStartCol, column - runStartCol, runMeasured, y, runStyle, runCursor, runSelected)
                    runStyle = style; runCursor = insideCursor; runSelected = insideSelection
                    runStartCol = column; runStartIndex = index; runMismatch = false; runMeasured = 0f
                }
                column += 1
                continue
            }
            val ch = line[index]
            val high = Character.isHighSurrogate(ch) && index + 1 < used
            val charCount = if (high) 2 else 1
            val style = row.getStyle(column)
            if (hasBitmaps && TextStyle.isTerminalBitmap(style)) {
                // A cell of an image (Sixel, iTerm2): its slice of the
                // picture, not the placeholder character under it.
                if (runStartCol >= 0) drawRun(canvas, line, runStartIndex, index - runStartIndex, runStartCol, column - runStartCol, runMeasured, y, runStyle, runCursor, runSelected)
                runStartCol = -1
                drawBitmapCell(canvas, style, column, y, selX1 >= 0 && column in selX1..selX2)
                column += 1
                index += charCount
                continue
            }
            val cp = if (high) Character.toCodePoint(ch, line[index + 1]) else ch.code
            val w = max(1, WcWidth.width(cp))
            val insideCursor = blockCursor && (cursorX == column || (w == 2 && cursorX == column + 1))
            val insideSelection = selX1 >= 0 && column in selX1..selX2
            val measured = textPaint.measureText(line, index, charCount)
            val mismatch = abs(measured / cellW - w) > 0.01f
            if (runStartCol < 0 || style != runStyle || insideCursor != runCursor || insideSelection != runSelected || mismatch || runMismatch) {
                if (runStartCol >= 0) drawRun(canvas, line, runStartIndex, index - runStartIndex, runStartCol, column - runStartCol, runMeasured, y, runStyle, runCursor, runSelected)
                runStyle = style; runCursor = insideCursor; runSelected = insideSelection
                runStartCol = column; runStartIndex = index; runMismatch = mismatch; runMeasured = 0f
            }
            runMeasured += measured
            column += w
            index += charCount
            // Combining marks ride on the cell before them.
            while (index < used && WcWidth.width(line, index) <= 0) {
                index += if (Character.isHighSurrogate(line[index])) 2 else 1
            }
        }
        if (runStartCol >= 0) {
            drawRun(canvas, line, runStartIndex, min(index, used) - runStartIndex, runStartCol, cols - runStartCol, runMeasured, y, runStyle, runCursor, runSelected)
        }
    }

    private fun drawBitmapCell(canvas: Canvas, style: Long, col: Int, y: Float, selected: Boolean) {
        val image = emulator.screen.getTerminalBitmap(style) ?: return
        val bitmap = image.bitmap ?: return
        val x = TextStyle.getTerminalBitmapX(style)
        val iy = TextStyle.getTerminalBitmapY(style)
        bitmapSrc.set(x * image.cellWidth, iy * image.cellHeight, (x + 1) * image.cellWidth, (iy + 1) * image.cellHeight)
        val left = col * cellW
        bitmapDst.set(left, y, left + cellW, y + cellH)
        canvas.drawBitmap(bitmap, bitmapSrc, bitmapDst, bitmapPaint)
        if (selected) {
            fillPaint.color = (0x80000000.toInt()) or (scheme.selectionColors().first and 0xffffff)
            canvas.drawRect(bitmapDst, fillPaint)
        }
    }

    private fun drawRun(
        canvas: Canvas, text: CharArray, start: Int, count: Int, col: Int, colCount: Int, measured: Float,
        y: Float, style: Long, cursor: Boolean, selected: Boolean,
    ) {
        var fgIndex = TextStyle.decodeForeColor(style)
        val bgIndex = TextStyle.decodeBackColor(style)
        val effect = TextStyle.decodeEffect(style)
        val isBold = effect and TextStyle.CHARACTER_ATTRIBUTE_BOLD != 0
        val italic = effect and TextStyle.CHARACTER_ATTRIBUTE_ITALIC != 0
        val underline = effect and TextStyle.CHARACTER_ATTRIBUTE_UNDERLINE != 0
        val strike = effect and TextStyle.CHARACTER_ATTRIBUTE_STRIKETHROUGH != 0
        val inverse = effect and TextStyle.CHARACTER_ATTRIBUTE_INVERSE != 0
        val invisible = effect and TextStyle.CHARACTER_ATTRIBUTE_INVISIBLE != 0
        val dim = effect and TextStyle.CHARACTER_ATTRIBUTE_DIM != 0
        if (isBold && fgIndex in 0..7) fgIndex += 8
        var fg = color(fgIndex)
        var bg = color(bgIndex)
        if (inverse != emulator.isReverseVideo) { val t = fg; fg = bg; bg = t }
        if (selected) {
            val (selBg, selFg) = scheme.selectionColors()
            bg = 0xff000000.toInt() or selBg
            fg = 0xff000000.toInt() or selFg
        }
        if (cursor) {
            // The caret: the foreground colour, the cell's text in the page colour.
            bg = 0xff000000.toInt() or scheme.foreground
            fg = 0xff000000.toInt() or scheme.background
        }
        if (invisible) fg = bg
        if (dim) {
            val a = 2f / 3f
            val r = ((fg shr 16 and 0xff) * a + (bg shr 16 and 0xff) * (1 - a)).toInt()
            val g = ((fg shr 8 and 0xff) * a + (bg shr 8 and 0xff) * (1 - a)).toInt()
            val b = ((fg and 0xff) * a + (bg and 0xff) * (1 - a)).toInt()
            fg = 0xff000000.toInt() or (r shl 16) or (g shl 8) or b
        }
        val left = col * cellW
        val right = left + colCount * cellW
        if (bg != (0xff000000.toInt() or scheme.background)) {
            fillPaint.color = bg
            canvas.drawRect(left, y, right, y + cellH, fillPaint)
        }
        if (count <= 0) return
        textPaint.color = fg
        textPaint.typeface = if (isBold) bold else regular
        textPaint.textSkewX = if (italic) -0.25f else 0f
        textPaint.isUnderlineText = underline
        textPaint.isStrikeThruText = strike
        val wanted = colCount * cellW
        val squeeze = measured > 0 && abs(measured - wanted) > 0.5f && measured > wanted
        if (squeeze) {
            canvas.save()
            canvas.scale(wanted / measured, 1f, left, y)
        }
        canvas.drawText(text, start, count, left, y + ascent, textPaint)
        if (squeeze) canvas.restore()
        textPaint.typeface = regular
        textPaint.textSkewX = 0f
        textPaint.isUnderlineText = false
        textPaint.isStrikeThruText = false
    }

    /** The caret shapes the block run does not cover: a hollow box while the
     *  view is not taking keys, a bar or an underline when the Mac asks. */
    private fun drawCaret(canvas: Canvas, col: Int, y: Float, focused: Boolean, style: Int) {
        val left = col * cellW
        fillPaint.color = 0xff000000.toInt() or scheme.foreground
        when (style) {
            TerminalEmulator.TERMINAL_CURSOR_STYLE_BAR -> canvas.drawRect(left, y, left + 2 * density, y + cellH, fillPaint)
            TerminalEmulator.TERMINAL_CURSOR_STYLE_UNDERLINE -> canvas.drawRect(left, y + cellH - 2 * density, left + cellW, y + cellH, fillPaint)
            else -> if (!focused) {
                fillPaint.style = Paint.Style.STROKE
                fillPaint.strokeWidth = density
                canvas.drawRect(left + density / 2, y + density / 2, left + cellW - density / 2, y + cellH - density / 2, fillPaint)
                fillPaint.style = Paint.Style.FILL
            }
        }
    }

    override fun onFocusChanged(gainFocus: Boolean, direction: Int, previouslyFocusedRect: Rect?) {
        super.onFocusChanged(gainFocus, direction, previouslyFocusedRect)
        invalidate()
    }

    // MARK: Touch

    /** (column, external row) under a point of the view. */
    private fun cellAt(x: Float, y: Float): Pair<Int, Int> {
        val gx = x - inset + scrollXPx
        val gy = y - inset + max(0f, scrollYPx)
        val col = (gx / cellW).toInt().coerceIn(0, cols - 1)
        val row = (gy / cellH).toInt().coerceIn(0, rows - 1)
        return col to topRow + row
    }

    private val gestures = GestureDetector(context, object : GestureDetector.SimpleOnGestureListener() {
        override fun onDown(e: MotionEvent): Boolean {
            scroller.forceFinished(true)
            wheelCarry = 0f
            return true
        }

        override fun onSingleTapUp(e: MotionEvent): Boolean {
            if (actionMode != null) { actionMode?.finish(); return true }
            val (col, row) = cellAt(e.x, e.y)
            linkAt(col, row)?.let { onOpenLink?.invoke(it); return true }
            if (emulator.isMouseTrackingActive) {
                withForwardedWrites {
                    emulator.sendMouseEvent(TerminalEmulator.MOUSE_LEFT_BUTTON, col + 1, row - topRow + 1, true)
                    emulator.sendMouseEvent(TerminalEmulator.MOUSE_LEFT_BUTTON, col + 1, row - topRow + 1, false)
                }
            }
            showKeyboard()
            return true
        }

        override fun onScroll(e1: MotionEvent?, e2: MotionEvent, distanceX: Float, distanceY: Float): Boolean {
            if (selecting) return true
            if (swipeIsWheel && distanceY != 0f && abs(distanceY) >= abs(distanceX)) {
                sendWheelDelta(distanceY, e2.x, e2.y)
                return true
            }
            scrollXPx += distanceX
            scrollYPx += distanceY
            clampScroll()
            invalidate()
            return true
        }

        override fun onFling(e1: MotionEvent?, e2: MotionEvent, velocityX: Float, velocityY: Float): Boolean {
            if (selecting || swipeIsWheel) return true
            scroller.fling(
                scrollXPx.toInt(), scrollYPx.toInt(), -velocityX.toInt(), -velocityY.toInt(),
                0, maxScrollX.toInt(), minScrollY.toInt(), maxScrollY.toInt(),
            )
            postInvalidateOnAnimation()
            return true
        }

        override fun onLongPress(e: MotionEvent) {
            val (col, row) = cellAt(e.x, e.y)
            linkAt(col, row)?.let { onLinkMenu?.invoke(it); return }
            val (a, b) = wordBounds(col, row)
            selA = a to row
            selB = b to row
            selecting = true
            performHapticFeedback(android.view.HapticFeedbackConstants.LONG_PRESS)
            invalidate()
        }
    })

    override fun computeScroll() {
        if (scroller.computeScrollOffset()) {
            scrollXPx = scroller.currX.toFloat()
            scrollYPx = scroller.currY.toFloat()
            clampScroll()
            postInvalidateOnAnimation()
        }
    }

    @SuppressLint("ClickableViewAccessibility")
    override fun onTouchEvent(event: MotionEvent): Boolean {
        if (event.actionMasked == MotionEvent.ACTION_DOWN) parent?.requestDisallowInterceptTouchEvent(true)
        if (selecting) {
            when (event.actionMasked) {
                MotionEvent.ACTION_MOVE -> {
                    selB = cellAt(event.x, event.y)
                    invalidate()
                    return true
                }
                MotionEvent.ACTION_UP -> {
                    selecting = false
                    showSelectionMenu()
                    return true
                }
                MotionEvent.ACTION_CANCEL -> {
                    selecting = false
                    clearSelection()
                    return true
                }
            }
        }
        // Two fingers size the text (X: @Orz_C): the scroll and taps let
        // go of the touch, and it stays the pinch's until the fingers lift.
        pinch.onTouchEvent(event)
        if (pinch.isInProgress || pinchedThisTouch) {
            if (!pinchedThisTouch) {
                pinchedThisTouch = true
                val cancel = MotionEvent.obtain(event).apply { action = MotionEvent.ACTION_CANCEL }
                gestures.onTouchEvent(cancel)
                cancel.recycle()
                scroller.forceFinished(true)
            }
            if (event.actionMasked == MotionEvent.ACTION_UP || event.actionMasked == MotionEvent.ACTION_CANCEL) pinchedThisTouch = false
            return true
        }
        return gestures.onTouchEvent(event) || super.onTouchEvent(event)
    }

    override fun onGenericMotionEvent(event: MotionEvent): Boolean {
        if (event.actionMasked == MotionEvent.ACTION_SCROLL) {
            val vscroll = event.getAxisValue(MotionEvent.AXIS_VSCROLL)
            val hscroll = event.getAxisValue(MotionEvent.AXIS_HSCROLL)
            if (vscroll != 0f || hscroll != 0f) {
                // Android AXIS_VSCROLL > 0 means scroll up (away from user),
                // which corresponds to negative distanceY / negative scrollYPx delta.
                val (dx, dy) = TerminalWheelScroll.deltaPx(hscroll, vscroll, cellW, cellH)
                if (swipeIsWheel && dy != 0f && abs(dy) >= abs(dx)) {
                    sendWheelDelta(dy, event.x, event.y)
                } else {
                    scroller.forceFinished(true)
                    scrollXPx += dx
                    scrollYPx += dy
                    clampScroll()
                    invalidate()
                }
                return true
            }
        }
        return super.onGenericMotionEvent(event)
    }

    private fun sendWheelDelta(distanceY: Float, x: Float, y: Float) {
        // A program that reads the mouse (vim, tmux, less) scrolls
        // itself; one on the alternate screen without the mouse (a
        // full-screen TUI) has no scrollback, and takes the wheel as
        // arrow keys, as a desktop terminal's alternate scroll sends.
        wheelCarry += distanceY
        val (col, row) = cellAt(x, y)
        while (abs(wheelCarry) >= cellH) {
            val up = wheelCarry < 0
            wheelCarry += if (up) cellH else -cellH
            if (emulator.isMouseTrackingActive) {
                withForwardedWrites {
                    emulator.sendMouseEvent(
                        if (up) TerminalEmulator.MOUSE_WHEELUP_BUTTON else TerminalEmulator.MOUSE_WHEELDOWN_BUTTON,
                        col + 1, row - topRow + 1, true,
                    )
                }
            } else {
                val app = emulator.isCursorKeysApplicationMode
                onInput?.invoke(if (up) (if (app) "\u001bOA" else "\u001b[A") else (if (app) "\u001bOB" else "\u001b[B"))
            }
        }
    }

    private inline fun withForwardedWrites(block: () -> Unit) {
        forwardWrites = true
        try { block() } finally { forwardWrites = false }
    }

    private fun charAt(col: Int, ext: Int): Char {
        val screen = emulator.screen
        val row = screen.allocateFullLineIfNecessary(screen.externalToInternalRow(ext))
        val i = row.findStartOfColumn(col)
        return if (i < row.spaceUsed) row.mText[i] else ' '
    }

    /** The run of non-blank cells around a column. */
    private fun wordBounds(col: Int, ext: Int): Pair<Int, Int> {
        if (charAt(col, ext).isWhitespace()) return col to col
        var a = col
        var b = col
        while (a > 0 && !charAt(a - 1, ext).isWhitespace()) a--
        while (b < cols - 1 && !charAt(b + 1, ext).isWhitespace()) b++
        return a to b
    }

    private val linkUrlRe = Regex("""https?://[^\s<>"'`]+""", RegexOption.IGNORE_CASE)

    private fun linkAt(col: Int, ext: Int): String? {
        val text = emulator.screen.getSelectedText(0, ext, cols - 1, ext) ?: return null
        for (m in linkUrlRe.findAll(text)) {
            if (col in m.range) return webAddress(m.value.trimEnd('.', ',', ')', ']', ';', ':'))
        }
        return null
    }

    // MARK: Selection

    private fun normalizedSelection(): Pair<Pair<Int, Int>, Pair<Int, Int>>? {
        val a = selA ?: return null
        val b = selB ?: return null
        return if (a.second < b.second || (a.second == b.second && a.first <= b.first)) a to b else b to a
    }

    private fun clearSelection() {
        selA = null
        selB = null
        invalidate()
    }

    private fun selectedText(): String? {
        val (a, b) = normalizedSelection() ?: return null
        return emulator.screen.getSelectedText(a.first, a.second, b.first, b.second)
    }

    private fun showSelectionMenu() {
        actionMode?.finish()
        actionMode = startActionMode(object : ActionMode.Callback2() {
            override fun onCreateActionMode(mode: ActionMode, menu: Menu): Boolean {
                menu.add(Menu.NONE, 1, 0, android.R.string.copy)
                menu.add(Menu.NONE, 2, 1, android.R.string.paste)
                return true
            }
            override fun onPrepareActionMode(mode: ActionMode, menu: Menu): Boolean = false
            override fun onActionItemClicked(mode: ActionMode, item: MenuItem): Boolean {
                when (item.itemId) {
                    1 -> selectedText()?.let { clipboardText = it }
                    2 -> paste()
                }
                mode.finish()
                return true
            }
            override fun onDestroyActionMode(mode: ActionMode) {
                actionMode = null
                clearSelection()
            }
            override fun onGetContentRect(mode: ActionMode, view: View, outRect: Rect) {
                val (a, b) = normalizedSelection() ?: return
                val top = (a.second - topRow) * cellH + inset - max(0f, scrollYPx)
                val bottom = (b.second - topRow + 1) * cellH + inset - max(0f, scrollYPx)
                val left = if (a.second == b.second) a.first * cellW + inset - scrollXPx else inset - scrollXPx
                val right = if (a.second == b.second) (b.first + 1) * cellW + inset - scrollXPx else gridW + inset - scrollXPx
                outRect.set(left.toInt(), top.toInt(), right.toInt(), bottom.toInt())
            }
        }, ActionMode.TYPE_FLOATING)
    }

    private fun paste() {
        val text = clipboardText ?: return
        if (text.isEmpty()) return
        withForwardedWrites { emulator.paste(text) }
    }

    // MARK: Keys

    fun showKeyboard() {
        if (lineMode) {
            onWantsKeys?.invoke()
            return
        }
        if (!isFocused) requestFocus()
        val imm = context.getSystemService(Context.INPUT_METHOD_SERVICE) as? InputMethodManager
        imm?.showSoftInput(this, 0)
    }

    /** DEBUG: type through the emulator's own key path. */
    fun devInsert(text: String) = sendText(text)

    private fun sendText(text: String) {
        if (text.isEmpty()) return
        onInput?.invoke(text.replace("\r\n", "\r").replace('\n', '\r'))
    }

    override fun onCheckIsTextEditor(): Boolean = true

    override fun onCreateInputConnection(outAttrs: EditorInfo): InputConnection {
        // No autocorrect, no capitals, no smart punctuation: what is typed
        // is what the shell gets.
        outAttrs.inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD or
            InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
        outAttrs.imeOptions = EditorInfo.IME_FLAG_NO_FULLSCREEN or EditorInfo.IME_FLAG_NO_EXTRACT_UI
        return object : BaseInputConnection(this, true) {
            override fun finishComposingText(): Boolean {
                super.finishComposingText()
                flush()
                return true
            }

            override fun commitText(text: CharSequence?, newCursorPosition: Int): Boolean {
                super.commitText(text, newCursorPosition)
                flush()
                return true
            }

            override fun deleteSurroundingText(beforeLength: Int, afterLength: Int): Boolean {
                // The field is always empty once text is sent: a delete is a
                // backspace on the Mac.
                repeat(beforeLength) { sendKeyEvent(KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_DEL)) }
                return super.deleteSurroundingText(beforeLength, afterLength)
            }

            private fun flush() {
                val e = editable ?: return
                val s = e.toString()
                e.clear()
                sendText(s)
            }
        }
    }

    override fun onKeyDown(keyCode: Int, event: KeyEvent): Boolean {
        if (keyCode == KeyEvent.KEYCODE_BACK) return super.onKeyDown(keyCode, event)
        var keyMod = 0
        if (event.isCtrlPressed) keyMod = keyMod or KeyHandler.KEYMOD_CTRL
        if (event.isAltPressed) keyMod = keyMod or KeyHandler.KEYMOD_ALT
        if (event.isShiftPressed) keyMod = keyMod or KeyHandler.KEYMOD_SHIFT
        if (event.isNumLockOn) keyMod = keyMod or KeyHandler.KEYMOD_NUM_LOCK
        val code = KeyHandler.getCode(keyCode, keyMod, emulator.isCursorKeysApplicationMode, emulator.isKeypadApplicationMode)
        if (code != null) {
            onInput?.invoke(code)
            return true
        }
        val meta = event.metaState and (KeyEvent.META_CTRL_MASK or KeyEvent.META_ALT_MASK).inv()
        val uc = event.getUnicodeChar(meta)
        if (uc == 0 || uc and KeyCharacterMapCombining != 0) return super.onKeyDown(keyCode, event)
        var cp = uc
        if (event.isCtrlPressed) {
            cp = when (cp) {
                in 'a'.code..'z'.code -> cp - 'a'.code + 1
                in 'A'.code..'Z'.code -> cp - 'A'.code + 1
                ' '.code, '2'.code, '@'.code -> 0
                '['.code, '3'.code -> 27
                '\\'.code, '4'.code -> 28
                ']'.code, '5'.code -> 29
                '^'.code, '6'.code -> 30
                '_'.code, '7'.code, '/'.code -> 31
                '8'.code -> 127
                else -> cp
            }
        }
        val s = String(Character.toChars(cp))
        onInput?.invoke(if (event.isAltPressed) "\u001b$s" else s)
        return true
    }

    private companion object {
        const val KeyCharacterMapCombining = android.view.KeyCharacterMap.COMBINING_ACCENT
    }
}

/** Converts Android [MotionEvent.AXIS_HSCROLL]/[MotionEvent.AXIS_VSCROLL]
 *  wheel deltas into pixel scroll deltas matching [GestureDetector.OnGestureListener.onScroll]
 *  (positive AXIS_VSCROLL scrolls up -> negative dy). */
internal object TerminalWheelScroll {
    const val LINES_PER_NOTCH = 3f

    fun deltaPx(hScroll: Float, vScroll: Float, cellW: Float, cellH: Float): Pair<Float, Float> =
        (hScroll * cellW * LINES_PER_NOTCH) to (-vScroll * cellH * LINES_PER_NOTCH)
}

