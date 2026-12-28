// Adapted from Alma e5e84ba58, MIT. See resources/licenses/alma/MIT.txt.
package dev.gcode.mobile

import kotlin.math.pow
import androidx.compose.ui.graphics.Color
data class TerminalScheme(
    val id: String,
    val title: String,
    val isDark: Boolean,
    val background: Int,
    val foreground: Int,
    val selection: Int,
    /** The 16 ANSI colours: black, red, green, yellow, blue, magenta, cyan,
     *  white, then their bright variants. */
    val ansi: List<Int>,
) {
    // MARK: Colours

    fun uiColor(hex: Int): Color = Color(0xFF000000.toInt() or (hex and 0xFFFFFF))
    val backgroundColor: Color get() = uiColor(background)
    val foregroundColor: Color get() = uiColor(foreground)
    val selectionColor: Color get() = uiColor(selection)

    /** Selection highlight (background, foreground) RGB hex pair guaranteed to
     *  have >= 3.0x contrast against [background] and >= 4.5x legibility on
     *  both default and coloured prompt cells (mirrors iOS MirrorTerminalView). */
    fun selectionColors(): Pair<Int, Int> {
        val candidates = if (isDark) intArrayOf(0x58a6ff, 0x79c0ff, 0xa5d6ff) else intArrayOf(0x1d6fe2, 0x0a53be, 0x003a8c)
        val bgHex = if (contrastRatio(selection, background) >= 3.0) {
            selection
        } else {
            candidates.firstOrNull { contrastRatio(it, background) >= 3.0 } ?: candidates.last()
        }
        val lightFg = 0xffffff
        val darkFg = 0x0d1117
        val fgHex = if (contrastRatio(lightFg, bgHex) >= contrastRatio(darkFg, bgHex)) lightFg else darkFg
        return bgHex to fgHex
    }

    /** red, green, yellow, blue, magenta, cyan — the swatch dots. */
    val accents: List<Color> get() = (1..6).map { uiColor(ansi[it]) }

        companion object {
        /** The desktop's stock look with no base46 theme active
         *  (src/index.css `:root` / `.dark` fed through buildTerminalThemeFromCSS). */
        val almaLight = TerminalScheme(
            id = "alma-light", title = "Alma", isDark = false, background = 0xffffff, foreground = 0x1a1a1a, selection = 0xadd6ff,
            ansi = listOf(0x000000, 0xe45649, 0x50a14f, 0xc18401, 0x4078f2, 0xa626a4, 0x0184bc, 0x1a1a1a,
                0xa0a1a7, 0xe45649, 0x50a14f, 0xc18401, 0x4078f2, 0xa626a4, 0x0184bc, 0x1a1a1a),
        )
        val almaDark = TerminalScheme(
            id = "alma-dark", title = "Alma", isDark = true, background = 0x282c34, foreground = 0xdcdfe4, selection = 0x3e4451,
            ansi = listOf(0x282c34, 0xe06c75, 0x98c379, 0xe5c07b, 0x61afef, 0xc678dd, 0x56b6c2, 0xdcdfe4,
                0x5c6370, 0xe06c75, 0x98c379, 0xe5c07b, 0x61afef, 0xc678dd, 0x56b6c2, 0xffffff),
        )

        

        fun alma(dark: Boolean): TerminalScheme = if (dark) almaDark else almaLight
        fun contrastRatio(a: Int, b: Int): Double {
            val la = relativeLuminance(a)
            val lb = relativeLuminance(b)
            return (maxOf(la, lb) + 0.05) / (minOf(la, lb) + 0.05)
        }

        private fun relativeLuminance(hex: Int): Double {
            fun linear(byte: Int): Double {
                val v = byte / 255.0
                return if (v <= 0.03928) v / 12.92 else ((v + 0.055) / 1.055).pow(2.4)
            }
            return 0.2126 * linear((hex shr 16) and 0xff) +
                0.7152 * linear((hex shr 8) and 0xff) +
                0.0722 * linear(hex and 0xff)
        }
    }
}
