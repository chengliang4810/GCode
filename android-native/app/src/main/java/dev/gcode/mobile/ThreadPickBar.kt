package dev.gcode.mobile

import androidx.compose.foundation.layout.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp

@Composable
internal fun ThreadPickBar(count: Int, allPinned: Boolean, pin: () -> Unit, archive: () -> Unit, done: () -> Unit) {
    BottomBar(Modifier) {
        Row(Modifier.fillMaxWidth().heightIn(min = 52.dp).padding(start = Theme.Spacing.group),
            verticalAlignment = Alignment.CenterVertically) {
            T("已选 $count 项", IosFont.footnote.semibold.tabularDigits, Theme.Text.detail,
                Modifier.weight(1f).semantics { liveRegion = LiveRegionMode.Polite }, maxLines = 1)
            PickIcon(if (allPinned) "pin.slash" else "pin.fill", if (allPinned) "取消置顶" else "置顶", Theme.Text.primary, count > 0, pin)
            PickIcon("archivebox", "归档", Theme.Text.primary, count > 0, archive)
            PickIcon("xmark", "完成", Theme.Text.primary, true, done)
        }
    }
}

@Composable
private fun PickIcon(name: String, label: String, tint: Color, enabled: Boolean, onClick: () -> Unit) {
    Box(
        Modifier.size(Theme.Spacing.action).pressable(enabled = enabled, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Sym(name, 18.dp, if (enabled) tint else tint.copy(alpha = 0.35f), contentDescription = label)
    }
}
