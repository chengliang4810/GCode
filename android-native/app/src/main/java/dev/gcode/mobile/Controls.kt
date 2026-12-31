// More iOS controls: the segmented Picker, the navigation-bar search
// field and the toolbar's grouped glass pill.

package dev.gcode.mobile

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.background
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import org.json.JSONObject

@Composable
internal fun Choice(label: String, rows: List<JSONObject>, selected: String, icon: String? = null,
    enabled: Boolean = true, pick: (String) -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box {
        val background = if (icon != null) Modifier.background(Theme.Surface.card, CircleShape) else Modifier
        Row(
            Modifier.semantics { role = Role.Button }.pressable(enabled = enabled) { open = true }
                .heightIn(min = Theme.Spacing.action).then(background)
                .padding(horizontal = 12.dp, vertical = 9.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (icon != null) Sym(icon, 16.dp, Theme.Text.detail, Modifier.padding(end = 6.dp))
            val name = rows.find { it.getString("ID") == selected }?.optString("Title") ?: label
            T(name, IosFont.subheadline.medium, modifier = Modifier.weight(1f, false), maxLines = 1)
            Sym("chevron.down", 13.dp, modifier = Modifier.padding(start = 6.dp))
        }
        if (open && enabled) IosMenu(true, { open = false }, rows.map { row ->
            val id = row.getString("ID")
            MenuItem(row.getString("Title"), checked = selected == id) { pick(id) }
        })
    }
}

/** `Picker(...).pickerStyle(.segmented)` on iOS 26: a capsule track, the selection a raised pill. */
@Composable
fun <T> SegmentedPicker(
    options: List<T>, selection: T, label: (T) -> String, onSelect: (T) -> Unit, modifier: Modifier = Modifier,
    dragPosition: (() -> Float)? = null,
    /** Drawn at the picked segment's end, for an option that has one (the
     *  chat list's projects menu in Projects, Discord: Been); a tap on the
     *  picked segment then goes to [onReselect]. */
    accessory: (@Composable (T) -> Unit)? = null,
    onReselect: ((T) -> Unit)? = null,
    /** An icon before an option's title (the side switch's, Discord: Alex). */
    icon: (@Composable (T) -> Unit)? = null,
) {
    // A selection outside the options (the thread's "medium" against a
    // model offering low/high/max) shows no segment selected, as on iOS.
    val index = options.indexOf(selection)
    val position = selectionPosition(index.coerceAtLeast(0), dragPosition)
    val dark = LocalDark.current
    Box(
        modifier.fillMaxWidth().heightIn(min = 40.dp).height(IntrinsicSize.Min).clip(CircleShape).background(Theme.Palette.secondary)
            .padding(2.dp),
    ) {
        if (index >= 0) Box(
            Modifier.fillMaxWidth(1f / options.size).fillMaxHeight().selectionTrack(options.size, position)
                .lift(if (dark) 0.dp else 3.dp, CircleShape)
                .clip(CircleShape).background(if (dark) Theme.P.pillHover.dark else Theme.Palette.card),
        )
        Row(Modifier.fillMaxSize().selectableGroup()) {
            options.forEachIndexed { i, o ->
                Box(
                    Modifier.weight(1f).fillMaxHeight()
                        .selectable(selected = i == index, role = Role.Tab, interactionSource = remember { MutableInteractionSource() }, indication = null) {
                            if (i != index) onSelect(o) else onReselect?.invoke(o)
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    // UISegmentedControl insets each title ~4.5pt and truncates past it:
                    // the workspace "Changes · 8" reads "Changes…" in a fifth of a phone.
                    // Inter sets ~4% wider than SF, so the inset here is 3dp: at
                    // 4.5 the semibold selection lost a letter ("Change…").
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        if (icon != null) { icon(o); Spacer(Modifier.width(5.dp)) }
                        T(
                            label(o), IosFont.footnote.medium.tabularDigits, Sys.label,
                            Modifier.padding(horizontal = 3.dp), maxLines = 1,
                        )
                    }
                    if (i == index && accessory != null) Box(Modifier.align(Alignment.CenterEnd)) { accessory(o) }
                }
            }
        }
    }
}

@Composable
internal fun Modifier.fieldFocus(focused: Boolean, shape: Shape): Modifier {
    val target = if (focused) Theme.accent else Color.Transparent
    val edge = if (plainEffects) target else animateColorAsState(
        target, tween(Motion.feedbackMillis, easing = Motion.enter), label = "field border",
    ).value
    return border(1.dp, edge, shape)
}

/** `.searchable(placement: .navigationBarDrawer(displayMode: .always))`. */
@Composable
fun SearchField(
    query: String, onChange: (String) -> Unit, prompt: String, modifier: Modifier = Modifier,
    /** Floating at the bottom: the button beside it only lets go of the
     *  keyboard (the query stays), and Esc does too. */
    hidesKeyboard: Boolean = false,
    onFocus: (Boolean) -> Unit = {},
    /** To focus the field from elsewhere (Ctrl+F). */
    focusRequester: androidx.compose.ui.focus.FocusRequester? = null,
    label: String = prompt,
) {
    var focused by remember { mutableStateOf(false) }
    val focus = LocalFocusManager.current
    // The search bar is navigation-bar chrome: the bar's lighter glass.
    val height = Theme.Spacing.action
    CompositionLocalProvider(LocalToolbarGlass provides true) {
    Row(modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Row(
            Modifier.weight(1f).heightIn(min = height).floatingChrome(CircleShape).fieldFocus(focused, CircleShape)
                .padding(start = 14.dp, end = if (query.isEmpty()) 14.dp else 0.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Sym("magnifyingglass", 15.dp, Theme.Text.detail)
            Box(Modifier.weight(1f)) {
                if (query.isEmpty()) T(prompt, IosFont.body, Theme.Text.detail,
                    modifier = Modifier.clearAndSetSemantics { }, maxLines = 1)
                BasicTextField(
                    query, onChange, Modifier.fillMaxWidth()
                        .semantics { contentDescription = label }
                        .then(if (focusRequester != null) Modifier.focusRequester(focusRequester) else Modifier)
                        .onFocusChanged { focused = it.isFocused; onFocus(it.isFocused) }
                        .onPreviewKeyEvent { e ->
                            if (hidesKeyboard && e.key == androidx.compose.ui.input.key.Key.Escape) { focus.clearFocus(); true } else false
                        },
                    singleLine = true, textStyle = IosFont.body.copy(color = Sys.label),
                    cursorBrush = SolidColor(Theme.accent),
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                    keyboardActions = KeyboardActions(onSearch = { focus.clearFocus() }),
                )
            }
            if (query.isNotEmpty()) {
                Box(Modifier.size(height).pressable { onChange("") }, contentAlignment = Alignment.Center) {
                    Sym("xmark.circle.fill", 16.dp, Theme.Text.detail, contentDescription = "清空搜索")
                }
            }
        }
        if (focused) {
            Spacer(Modifier.width(8.dp))
            if (hidesKeyboard) {
                Box(Modifier.size(height).floatingChrome(CircleShape).pressable { focus.clearFocus() }
                    .semantics { contentDescription = "收起键盘" }, contentAlignment = Alignment.Center) {
                    Sym("keyboard.chevron.compact.down", 17.dp, Sys.label)
                }
            } else Box(Modifier.size(height).floatingChrome(CircleShape).pressable { onChange(""); focus.clearFocus() }, contentAlignment = Alignment.Center) {
                Sym("xmark", 16.dp, Sys.label, contentDescription = "取消搜索")
            }
        }
    }
    }
}

class SwipeAction(val title: String, val symbol: String, val color: Color, val action: () -> Unit)

internal fun Modifier.disclosure(open: Boolean, toggle: () -> Unit): Modifier =
    semantics { stateDescription = if (open) "已展开" else "已折叠" }
        .clickable(role = Role.Button, onClick = toggle)

@Composable
internal fun DisclosureGlyph(open: Boolean, ink: Color) {
    if (plainEffects) {
        Sym(if (open) "chevron.down" else "chevron.right", 14.dp, ink)
        return
    }
    val angle = animateFloatAsState(if (open) 90f else 0f, Motion.interactive(), label = "disclosure")
    Sym("chevron.right", 14.dp, ink, Modifier.graphicsLayer { rotationZ = angle.value })
}

@Composable
internal fun DisclosureButton(text: String, open: Boolean, toggle: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = Theme.Spacing.action).disclosure(open, toggle),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(Theme.Spacing.inline),
    ) {
        DisclosureGlyph(open, Theme.Text.detail)
        T(text, IosFont.body.medium, Theme.Text.primary, Modifier.weight(1f))
    }
}

@Composable
internal fun FloatingAction(symbol: String, label: String, onClick: () -> Unit) {
    Box(Modifier.size(Theme.Spacing.action).floatingChrome(CircleShape).pressable { onClick() }
        .semantics { role = Role.Button }, contentAlignment = Alignment.Center) {
        Sym(symbol, toolbarSymbolSize(symbol), Theme.Text.primary, contentDescription = label)
    }
}

/** iOS 26 groups adjacent toolbar buttons into one glass capsule. */
@Composable
fun NavButtonGroup(spacing: Dp = 5.dp, content: @Composable RowScope.() -> Unit) {
    // Measured on iOS 26: the settings + screen capsule is 110pt wide (glyphs ~59pt apart);
    // a capsule of narrower glyphs is narrower (agents + compose: 104pt, 56pt apart).
    Row(Modifier.height(44.dp).floatingChrome(CircleShape), horizontalArrangement = Arrangement.spacedBy(spacing), verticalAlignment = Alignment.CenterVertically, content = content)
}

/** One symbol inside a NavButtonGroup. */
@Composable
fun NavGroupIcon(symbol: String, enabled: Boolean = true, contentDescription: String? = null, onLongClick: (() -> Unit)? = null, badge: Color? = null, tint: Color = Theme.Text.primary, width: Dp = 52.dp, onClick: () -> Unit) {
    Box(Modifier.size(width = width, height = 44.dp).pressable(enabled, onLongClick = onLongClick) { onClick() }, contentAlignment = Alignment.Center) {
        Box {
            Sym(symbol, toolbarSymbolSize(symbol), if (enabled) tint else Sys.tertiaryLabel, contentDescription = contentDescription)
            if (badge != null) Box(Modifier.align(Alignment.TopEnd).offset(3.dp, (-2).dp).size(7.dp).clip(CircleShape).background(badge))
        }
    }
}
