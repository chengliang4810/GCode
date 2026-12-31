package dev.gcode.mobile

import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.IconButton
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalAccessibilityManager
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import kotlinx.coroutines.delay
import java.text.DateFormat
import java.util.Date

internal val noticeKinds = mapOf(
    "completed" to "任务完成", "question" to "等待回答", "approval" to "待确认计划",
    "acceptance" to "军团待验收", "review" to "看板待验收", "failed" to "执行失败",
    "interrupted" to "执行中断", "changes" to "需要修改",
)

private enum class NoticeFilter(val label: String) { All("全部"), Pending("待处理"), Unread("未读") }

@Composable
internal fun NotificationCenterSheet(dismiss: () -> Unit) {
    var filter by rememberSaveable { mutableStateOf(NoticeFilter.All) }
    val notices = MobileNotifications.items
    val visible = when (filter) {
        NoticeFilter.All -> notices
        NoticeFilter.Pending -> notices.filter { it.pending }
        NoticeFilter.Unread -> notices.filterNot { it.read }
    }
    IosSheet(onDismiss = dismiss, background = Theme.Surface.grouped) {
        NavBar(title = { NavTitle("通知中心") }, inSheet = true, leading = {
            NavCircleButton("xmark", contentDescription = "关闭通知中心", onClick = dismiss)
        }, trailing = {
            NavCircleButton("checkmark.message", contentDescription = "全部标为已读",
                enabled = notices.any { !it.read }, onClick = { MobileNotifications.readAll() })
        })
        SegmentedPicker(NoticeFilter.entries, filter, { it.label }, { filter = it },
            Modifier.fillMaxWidth().padding(horizontal = SettingsGrid.pagePadX, vertical = SettingsGrid.rowPadY))
        key(filter) {
            LazyColumn(Modifier.fillMaxWidth().iosBottomSafeArea()) {
                if (visible.isEmpty()) item {
                    IosSection { IosRow(separator = false) {
                        T(when (filter) {
                            NoticeFilter.All -> "暂无通知"
                            NoticeFilter.Pending -> "暂无待处理通知"
                            NoticeFilter.Unread -> "暂无未读通知"
                        }, color = Sys.secondaryLabel)
                    } }
                }
                items(visible, key = { "${it.key}:${it.id}" }) { item ->
                    IosSection {
                        NoticeRow(item, preview = true, close = null) {
                            dismiss()
                            MobileNotifications.open(item)
                        }
                    }
                }
            }
        }
    }
}

@Composable
internal fun NoticeTimeout() {
    val item = MobileNotifications.banner ?: return
    val duration = if (item.pending) 7000L else 4000L
    val timeout = LocalAccessibilityManager.current?.calculateRecommendedTimeoutMillis(
        duration, containsIcons = true, containsText = true, containsControls = true) ?: duration
    LaunchedEffect(item, timeout) {
        delay(timeout)
        if (MobileNotifications.banner == item) MobileNotifications.dismiss()
    }
}

internal fun canShowNotice(height: Dp): Boolean =
    height >= Theme.Spacing.action + (SettingsGrid.controlRowPadY + Theme.Spacing.compact) * 2

internal fun MobileNotice.inAppHeading(preview: Boolean): String =
    if (preview) "${noticeKinds[kind] ?: "通知"} · $deviceName" else "新动态"

@Composable
internal fun BoxScope.ForegroundNotice(alignment: Alignment) {
    val item = MobileNotifications.banner ?: return
    fun close() {
        if (MobileNotifications.banner == item) MobileNotifications.dismiss()
    }
    BoxWithConstraints(Modifier.matchParentSize(), contentAlignment = alignment) {
        if (!canShowNotice(maxHeight)) return@BoxWithConstraints
        val shape = RoundedCornerShape(Theme.Radius.menu)
        Box(Modifier.padding(vertical = Theme.Spacing.compact)
            .softShadow(shape, if (LocalDark.current) .16f else .065f)
            .floatingChrome(shape, Theme.Palette.popover)
            .semantics { liveRegion = LiveRegionMode.Polite }
            .pointerInput(item) {
                var distance = 0f
                detectVerticalDragGestures(onDragStart = { distance = 0f }, onDragEnd = {
                    if (kotlin.math.abs(distance) > SettingsGrid.rowMinH.toPx()) close()
                }) { change, amount ->
                    change.consume()
                    distance += amount
                }
            }) {
            NoticeRow(item, MobileNotifications.preview, close = { close() }) {
                close()
                MobileNotifications.open(item)
            }
        }
    }
}

@Composable
private fun NoticeRow(item: MobileNotice, preview: Boolean, close: (() -> Unit)?, open: () -> Unit) {
    val time = remember(item.at) { DateFormat.getDateTimeInstance(DateFormat.SHORT, DateFormat.SHORT).format(Date(item.at)) }
    IosRow(onClick = open, separator = false,
        contentPadding = if (close == null) SettingsGrid.rowPadding else SettingsGrid.controlRowPadding) {
        if (!item.read) Sym("envelope", IosFont.body, Theme.accent, contentDescription = "未读")
        Column(Modifier.weight(1f).padding(horizontal = SettingsGrid.rowGapX),
            verticalArrangement = Arrangement.spacedBy(SettingsGrid.subtitleGapY)) {
            T(item.inAppHeading(preview), IosFont.headline,
                maxLines = if (close == null) Int.MAX_VALUE else 1)
            if (preview && item.title.isNotBlank()) T(item.title, maxLines = if (close == null) Int.MAX_VALUE else 2)
            if (close == null) T(time, IosFont.footnote, Sys.secondaryLabel)
        }
        if (preview && item.pending) Sym("clock", IosFont.body, Theme.accent, contentDescription = "待处理")
        if (close != null) IconButton(onClick = close) {
            Sym("xmark", IosFont.body, Sys.secondaryLabel, contentDescription = "关闭提示")
        }
    }
}
