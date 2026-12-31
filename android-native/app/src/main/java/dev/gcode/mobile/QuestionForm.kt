package dev.gcode.mobile

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.input.key.*
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.text
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import org.json.JSONArray

@Composable
internal fun QuestionForm(
    draft: QuestionDraft, stopRunID: String, disabled: Boolean,
    edit: (Int, (QuestionPage) -> QuestionPage) -> Unit,
    stop: (String) -> Unit, answer: (JSONArray) -> Unit,
) {
    val focus = LocalFocusManager.current
    val answers = remember(draft) { draft.answers() }
    val actions: @Composable () -> Unit = {
        Row(Modifier.fillMaxWidth().padding(top = Theme.Spacing.compact), verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Theme.Spacing.inline, Alignment.End)) {
            if (stopRunID.isNotBlank()) {
                IconButton(enabled = !disabled, onClick = { stop(stopRunID) }) {
                    Sym("stop.circle.fill", 32.dp, contentDescription = "停止当前任务")
                }
            }
            Button(
                modifier = Modifier.weight(1f, fill = false).heightIn(min = Theme.Spacing.action),
                enabled = !disabled && answers != null,
                onClick = { answers?.let(answer) },
            ) { T("提交回答", IosFont.subheadline.semibold) }
        }
    }
    BoxWithConstraints(Modifier.fillMaxWidth().heightIn(max = 310.dp)) {
        val viewportHeight = maxHeight
        val short = viewportHeight < Theme.Spacing.action * 3
        Column {
            Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(Theme.Spacing.group)) {
                draft.pages.forEachIndexed { i, page ->
                    Column(verticalArrangement = Arrangement.spacedBy(Theme.Spacing.compact)) {
                        T(page.header, IosFont.headline, modifier = Modifier.semantics { heading() })
                        T(page.question)
                        if (page.options.isNotEmpty()) {
                            QuestionOptions(page, !disabled && page.custom.isEmpty()) { index ->
                                edit(i) { it.choose(index) }
                            }
                        }
                        val free = page.options.isEmpty()
                        val label = if (free) "回答" else "自定义回答"
                        val field = remember { BringIntoViewRequester() }
                        var focused by remember { mutableStateOf(false) }
                        var fieldHeight by remember { mutableIntStateOf(0) }
                        LaunchedEffect(focused, viewportHeight, fieldHeight) {
                            if (focused) field.bringIntoView()
                        }
                        OutlinedTextField(
                            value = page.text, onValueChange = { value -> edit(i) { it.copy(text = value) } },
                            modifier = Modifier.fillMaxWidth().bringIntoViewRequester(field)
                                .onFocusChanged { focused = it.hasFocus }
                                .onSizeChanged { fieldHeight = it.height }
                                .onPreviewKeyEvent { event ->
                                    if (event.type != KeyEventType.KeyDown || event.key != Key.Tab) return@onPreviewKeyEvent false
                                    focus.moveFocus(if (event.isShiftPressed) FocusDirection.Previous else FocusDirection.Next)
                                },
                            enabled = !disabled, maxLines = 4,
                            label = {
                                T(label, IosFont.callout, modifier = Modifier.clearAndSetSemantics {
                                    contentDescription = "${page.header}，$label"
                                })
                            },
                            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
                            keyboardActions = KeyboardActions(onDone = { focus.clearFocus() }),
                        )
                        if (!free) T("填写后只提交文字，清空可恢复选项。", IosFont.footnote, Theme.Text.detail)
                    }
                }
                if (short) actions()
            }
            if (!short) actions()
        }
    }
}

@Composable
private fun QuestionOptions(page: QuestionPage, enabled: Boolean, choose: (Int) -> Unit) {
    Column(if (page.multiple) Modifier else Modifier.selectableGroup()) {
        page.options.forEachIndexed { index, option ->
            val checked = page.custom.isEmpty() && index in page.selected
            val select = if (page.multiple) {
                Modifier.toggleable(checked, enabled = enabled, role = Role.Checkbox) { choose(index) }
            } else {
                Modifier.selectable(checked, enabled = enabled, role = Role.RadioButton) { choose(index) }
            }
            Row(Modifier.fillMaxWidth().then(select).heightIn(min = Theme.Spacing.action)
                .padding(vertical = Theme.Spacing.compact),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Theme.Spacing.inline)) {
                if (page.multiple) Checkbox(checked, onCheckedChange = null, enabled = enabled)
                else RadioButton(checked, onClick = null, enabled = enabled)
                Column(Modifier.weight(1f)) {
                    T(option.label, IosFont.body.medium)
                    T(option.description, IosFont.callout, Theme.Text.detail)
                    if (option.preview.isNotBlank()) {
                        T(option.preview, IosFont.code, modifier = Modifier.clearAndSetSemantics {
                            text = AnnotatedString("预览，${option.preview}")
                        })
                    }
                }
            }
        }
    }
}
