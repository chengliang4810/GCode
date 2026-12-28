package dev.gcode.mobile

import androidx.compose.animation.*
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.text
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextStyle

internal val TextStyle.tabularDigits get() = copy(fontFeatureSettings = "tnum")

@Composable
internal fun CountText(value: Int, style: TextStyle, color: Color = Color.Unspecified, pulse: Boolean = false) {
    val digits = style.tabularDigits
    if (plainEffects) {
        T(value.toString(), digits, color, maxLines = 1)
        return
    }
    val emphasis = if (pulse) {
        val scale = remember { Animatable(1f) }
        var previous by remember { mutableIntStateOf(value) }
        LaunchedEffect(value) {
            if (previous == value) return@LaunchedEffect
            previous = value
            scale.animateTo(1.14f, tween(100))
            scale.animateTo(1f, tween(175))
        }
        Modifier.graphicsLayer { scaleX = scale.value; scaleY = scale.value }
    } else Modifier
    AnimatedContent(
        value, emphasis.clipToBounds().clearAndSetSemantics { text = AnnotatedString(value.toString()) },
        transitionSpec = {
            val sign = if (targetState > initialState) 1 else -1
            (slideInVertically(tween(170)) { it * sign } + fadeIn(tween(120))) togetherWith
                (slideOutVertically(tween(170)) { -it * sign } + fadeOut(tween(120)))
        }, contentAlignment = Alignment.Center, label = "count",
    ) { n -> T(n.toString(), digits, color, maxLines = 1) }
}
