package dev.gcode.mobile

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import org.json.JSONObject

@Composable
internal fun ActivityGroup(group: JSONObject) {
    val steps = group.rows("Activity")
    var manual by rememberSaveable(group.getString("ID")) { mutableStateOf<Boolean?>(null) }
    val open = manual ?: group.optBoolean("Expanded")
    val ink = Theme.Palette.mutedForeground
    Column(Modifier.fillMaxWidth()) {
        Row(Modifier.fillMaxWidth().disclosure(open) { manual = !open }.heightIn(min = 32.dp),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (steps.any { it.optString("Status") == "running" }) {
                ActivityIndicator(12.dp, ink)
            }
            Text(group.getString("Text"), Modifier.weight(1f, false), color = ink, style = IosFont.subheadline,
                maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (group.optBoolean("Browser") || steps.any { it.optBoolean("Browser") }) {
                LocalBrowser.current?.let { browser ->
                    IconButton(onClick = { browser.show(agent = true) }, modifier = Modifier.size(32.dp)) {
                        Sym("globe", 17.dp, contentDescription = "查看会话浏览器")
                    }
                }
            }
            DisclosureGlyph(open, ink)
        }
        ActivityReveal(open) {
            steps.forEachIndexed { index, step ->
                key(step.getString("ID")) { ActivityStep(step, index == steps.lastIndex) }
            }
        }
    }
}

@Composable
private fun ActivityStep(step: JSONObject, last: Boolean) {
    val body = step.optString("Detail")
    val caption = step.optString("Caption")
    val label = step.getString("Text")
    val duration = step.optString("Duration")
    val failed = step.getString("Role") == "tool-error"
    val ink = if (failed) Theme.Palette.destructive else Theme.Palette.mutedForeground
    val line = Sys.separator
    var open by rememberSaveable { mutableStateOf(false) }
    val symbol = when (step.optString("Glyph")) {
        "magnifer" -> "magnifyingglass"
        "document" -> "doc"
        "document-add" -> "doc.badge.plus"
        "pen" -> "pencil"
        "trash-bin-minimalistic" -> "trash"
        "global" -> "globe"
        "checklist" -> "checkmark.circle"
        "bot" -> "person.2"
        "chat-round-line", "brain" -> "brain"
        "terminal" -> "terminal"
        else -> "wrench.and.screwdriver"
    }
    Column(Modifier.fillMaxWidth().drawBehind {
        val x = 6.dp.toPx()
        val y = 16.dp.toPx()
        val bend = 6.dp.toPx()
        val path = Path().apply {
            moveTo(x, 0f)
            if (!last) { lineTo(x, size.height); moveTo(x, 0f) }
            lineTo(x, y - bend)
            quadraticTo(x, y, x + bend, y)
            lineTo(21.5.dp.toPx(), y)
        }
        drawPath(path, line, style = Stroke(1.dp.toPx()))
    }.padding(start = 25.5.dp)) {
        Row(Modifier.fillMaxWidth().then(if (body.isBlank()) Modifier else Modifier.disclosure(open) { open = !open }).heightIn(min = 32.dp),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (step.optString("Status") == "running") {
                ActivityIndicator(16.dp, ink)
            } else Sym(if (failed) "exclamationmark.circle" else symbol, 16.dp, ink)
            if (label.isNotBlank()) Text(label, color = ink, style = IosFont.subheadline, maxLines = 1)
            if (caption.isNotBlank()) {
                val badge = if (step.optBoolean("File")) Modifier.background(ink.copy(alpha = .06f),
                    RoundedCornerShape(5.dp)).padding(horizontal = 6.dp) else Modifier
                Text(caption, Modifier.weight(1f, false).then(badge), color = ink, style = IosFont.subheadline,
                    maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            if (duration.isNotEmpty()) Text(duration, color = ink, style = IosFont.caption, maxLines = 1)
            if (body.isNotBlank()) DisclosureGlyph(open, ink)
        }
        if (body.isNotBlank()) ActivityReveal(open) {
            Box(Modifier.padding(start = 24.dp, bottom = 6.dp)) {
                SelectionContainer { CodePanel(label.ifBlank { "详情" }, body) }
            }
        }
    }
}

private fun Modifier.disclosure(open: Boolean, toggle: () -> Unit): Modifier =
    semantics { stateDescription = if (open) "已展开" else "已折叠" }
        .clickable(role = Role.Button, onClick = toggle)

@Composable
private fun DisclosureGlyph(open: Boolean, ink: Color) {
    if (plainEffects) {
        Sym(if (open) "chevron.down" else "chevron.right", 14.dp, ink)
        return
    }
    val angle = animateFloatAsState(if (open) 90f else 0f, Motion.interactive(), label = "disclosure")
    Sym("chevron.right", 14.dp, ink, Modifier.graphicsLayer { rotationZ = angle.value })
}

@Composable
private fun ActivityReveal(open: Boolean, content: @Composable ColumnScope.() -> Unit) {
    val reduced = plainEffects
    AnimatedVisibility(
        visible = open,
        enter = if (reduced) EnterTransition.None else expandVertically(tween(160, easing = Motion.enter), expandFrom = Alignment.Top) +
            fadeIn(tween(125, delayMillis = 25)),
        exit = if (reduced) ExitTransition.None else shrinkVertically(tween(120), shrinkTowards = Alignment.Top) + fadeOut(tween(90))
    ) { Column(content = content) }
}

@Composable
internal fun ActivityIndicator(size: Dp, ink: Color) {
    if (plainEffects) Sym("clock", size, ink, contentDescription = "执行中")
    else CircularProgressIndicator(Modifier.size(size), color = ink, strokeWidth = 1.5.dp)
}
