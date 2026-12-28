package dev.gcode.mobile

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp

/** The chats list's select mode, at the foot of the list: how many are
 *  picked, 置顶 (取消置顶 when every one already is), Delete, and Done.
 *  The desktop sidebar's Select Mode on a phone (Discord: ɴᴇᴋᴏ); iOS's
 *  ThreadPickBar. */
@Composable
internal fun ThreadPickBar(count: Int, allPinned: Boolean, modifier: Modifier = Modifier, pin: () -> Unit, archive: () -> Unit, done: () -> Unit) {
    Row(
        modifier.height(48.dp).floatingChrome(CircleShape).padding(start = 18.dp, end = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        val style = IosFont.subheadline
        T("已选 ", style, Theme.Text.secondary, maxLines = 1)
        CountText(count, style, Theme.Text.secondary)
        T(" 项", style, Theme.Text.secondary, maxLines = 1)
        Spacer(Modifier.width(12.dp))
        PickIcon(if (allPinned) "pin.slash" else "pin.fill", if (allPinned) "取消置顶" else "置顶", Theme.Text.primary, count > 0, pin)
        PickIcon("archivebox", "归档", Theme.Text.destructive, count > 0, archive)
        PickIcon("xmark", "完成", Theme.Text.primary, true, done)
    }
}

@Composable
private fun PickIcon(name: String, label: String, tint: Color, enabled: Boolean, onClick: () -> Unit) {
    Box(
        Modifier.size(40.dp).pressable(enabled = enabled, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Sym(name, IosFont.body, if (enabled) tint else tint.copy(alpha = 0.35f), contentDescription = label)
    }
}
