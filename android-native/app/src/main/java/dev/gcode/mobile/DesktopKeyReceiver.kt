package dev.gcode.mobile

import android.content.Context
import android.text.InputType
import android.view.KeyEvent
import android.view.View
import android.view.inputmethod.BaseInputConnection
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputConnection
import android.view.inputmethod.InputMethodManager

/** The desktop owns the caret and committed text. Only IME composition stays here. */
internal class DesktopKeyReceiver(context: Context) : View(context) {
    lateinit var send: (String, String) -> Unit

    init {
        isFocusableInTouchMode = true
        importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_NO
    }

    override fun onAttachedToWindow() {
        super.onAttachedToWindow()
        post {
            if (isAttachedToWindow && requestFocus()) {
                context.getSystemService(InputMethodManager::class.java)?.showSoftInput(this, 0)
            }
        }
    }

    override fun onDetachedFromWindow() {
        context.getSystemService(InputMethodManager::class.java)?.hideSoftInputFromWindow(windowToken, 0)
        super.onDetachedFromWindow()
    }

    override fun onCheckIsTextEditor() = true

    override fun onCreateInputConnection(outAttrs: EditorInfo): InputConnection {
        outAttrs.inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
        outAttrs.imeOptions = EditorInfo.IME_ACTION_NONE or EditorInfo.IME_FLAG_NO_FULLSCREEN or
            EditorInfo.IME_FLAG_NO_EXTRACT_UI or EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING
        return object : BaseInputConnection(this, true) {
            override fun commitText(text: CharSequence?, newCursorPosition: Int): Boolean {
                super.commitText(text, newCursorPosition)
                return commit()
            }

            override fun finishComposingText(): Boolean {
                super.finishComposingText()
                return commit()
            }

            private fun commit(): Boolean {
                val buffer = editable ?: return false
                val result = buffer.toString()
                buffer.clear()
                if (isAttachedToWindow && result.isNotEmpty()) send("text", result)
                return true
            }

            override fun deleteSurroundingText(beforeLength: Int, afterLength: Int): Boolean {
                if (!editable.isNullOrEmpty()) return super.deleteSurroundingText(beforeLength, afterLength)
                if (isAttachedToWindow) repeat(beforeLength.coerceIn(0, 64)) { send("backspace", "") }
                return true
            }

            override fun deleteSurroundingTextInCodePoints(beforeLength: Int, afterLength: Int): Boolean {
                if (!editable.isNullOrEmpty()) return super.deleteSurroundingTextInCodePoints(beforeLength, afterLength)
                return deleteSurroundingText(beforeLength, afterLength)
            }

            override fun performEditorAction(actionCode: Int): Boolean {
                if (isAttachedToWindow) send("enter", "")
                return true
            }
        }
    }

    override fun onKeyDown(keyCode: Int, event: KeyEvent): Boolean {
        val action = when (keyCode) {
            KeyEvent.KEYCODE_DEL -> "backspace"
            KeyEvent.KEYCODE_ENTER, KeyEvent.KEYCODE_NUMPAD_ENTER -> "enter"
            KeyEvent.KEYCODE_TAB -> "tab"
            KeyEvent.KEYCODE_ESCAPE -> "escape"
            KeyEvent.KEYCODE_DPAD_LEFT -> "arrow_left"
            KeyEvent.KEYCODE_DPAD_RIGHT -> "arrow_right"
            KeyEvent.KEYCODE_DPAD_UP -> "arrow_up"
            KeyEvent.KEYCODE_DPAD_DOWN -> "arrow_down"
            else -> {
                val code = event.unicodeChar
                if (code < 32 || !Character.isValidCodePoint(code)) return super.onKeyDown(keyCode, event)
                send("text", String(Character.toChars(code)))
                return true
            }
        }
        send(action, "")
        return true
    }
}
