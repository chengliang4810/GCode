// Adapted from Alma e5e84ba58, MIT. See resources/licenses/alma/MIT.txt.
package dev.gcode.mobile

import android.content.Context
import android.graphics.Typeface
import androidx.compose.ui.text.font.*
import androidx.core.content.res.ResourcesCompat
enum class TerminalFont(val rawValue: String) {
    Jetbrains("jetbrains"), Hack("hack"), Cascadia("cascadia");

    val id: String get() = rawValue

    val title: String
        get() = when (this) {
            Jetbrains -> "JetBrains Mono"
            Hack -> "Hack"
            Cascadia -> "Cascadia Code"
        }

    /** The bundled regular face; the bold face sits next to it. */
    private val regularRes: Int
        get() = when (this) {
            Jetbrains -> R.font.jetbrainsmononerdfontmono_regular
            Hack -> R.font.hacknerdfontmono_regular
            Cascadia -> R.font.caskaydiacovenerdfontmono_regular
        }
    private val boldRes: Int
        get() = when (this) {
            Jetbrains -> R.font.jetbrainsmononerdfontmono_bold
            Hack -> R.font.hacknerdfontmono_bold
            Cascadia -> R.font.caskaydiacovenerdfontmono_bold
        }

    /** The family for Compose text (sample rows, previews). */
    val fontFamily: FontFamily
        get() = FontFamily(Font(regularRes, FontWeight.Normal), Font(boldRes, FontWeight.Bold))

    /** The regular face for the terminal's canvas renderer. */
    fun typeface(context: Context): Typeface =
        (try { ResourcesCompat.getFont(context, regularRes) } catch (_: Throwable) { null }) ?: Typeface.MONOSPACE

    /** The bold face, for cells drawn bold. */
    fun boldTypeface(context: Context): Typeface =
        (try { ResourcesCompat.getFont(context, boldRes) } catch (_: Throwable) { null }) ?: Typeface.create(Typeface.MONOSPACE, Typeface.BOLD)

 }
