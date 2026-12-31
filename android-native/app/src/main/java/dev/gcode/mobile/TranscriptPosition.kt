package dev.gcode.mobile

import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalDensity
import org.json.JSONObject

internal data class ReadingAnchor(val rowID: String, val offset: Int, val height: Int)

// 消息从末尾向前布局。离开期间可能追加消息，旧下标不再对应原来的行。
internal fun ReadingAnchor?.startIn(messages: List<JSONObject>): Pair<Int, Int> {
    if (this == null) return 0 to 0
    val index = messages.indexOfLast { it.getString("ID") == rowID }
    return if (index < 0) 0 to 0 else messages.lastIndex - index to offset
}

@Composable
internal fun rememberTranscriptState(screen: ComputerScreen, id: String, messages: List<JSONObject>): LazyListState {
    val list = remember(screen, id) {
        val (index, offset) = screen.reading[id].startIn(messages)
        LazyListState(index, offset)
    }
    DisposableEffect(list) {
        onDispose {
            val row = list.layoutInfo.visibleItemsInfo.firstOrNull { it.index == list.firstVisibleItemIndex }
            val key = row?.key as? String
            if (key != null) {
                if (list.canScrollBackward) screen.reading[id] = ReadingAnchor(key, list.firstVisibleItemScrollOffset, row.size)
                else screen.reading.remove(id)
            }
        }
    }
    // 在新行布局前判断旧位置，防止稳定 key 将跟随末尾的用户留在上一条。
    val latest = messages.last().getString("ID")
    val following = remember(list, latest) { list.firstVisibleItemIndex == 0 && list.firstVisibleItemScrollOffset == 0 }
    LaunchedEffect(list, latest) {
        if (following && !list.isScrollInProgress) list.scrollToItem(0)
    }
    return list
}

@Composable
internal fun LazyListState.canShowLatestAction(): Boolean {
    val minHeight = with(LocalDensity.current) { (Theme.Spacing.action + Theme.Spacing.compact * 2).roundToPx() }
    return remember(this, minHeight) {
        derivedStateOf { canScrollBackward && layoutInfo.viewportSize.height >= minHeight }
    }.value
}
