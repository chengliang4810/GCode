package dev.gcode.mobile

import android.content.pm.ActivityInfo
import android.content.res.Configuration
import android.graphics.BitmapFactory
import androidx.compose.ui.platform.LocalConfiguration
import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalActivity
import androidx.compose.foundation.background
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import hostkit.Client
import hostkit.ScreenPad
import kotlinx.coroutines.*

@Composable
fun ColumnScope.RemoteDesktop(host: Client, exit: () -> Unit) {
    val owner = LocalLifecycleOwner.current
    val activity = LocalActivity.current
    val originalOrientation = rememberSaveable { activity?.requestedOrientation ?: ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED }
    DisposableEffect(owner, activity) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_STOP && activity?.isChangingConfigurations != true) exit()
        }
        owner.lifecycle.addObserver(observer)
        onDispose {
            owner.lifecycle.removeObserver(observer)
            if (activity != null && !activity.isChangingConfigurations && activity.requestedOrientation != originalOrientation) {
                activity.requestedOrientation = originalOrientation
            }
        }
    }
    var attempt by remember { mutableIntStateOf(0) }
    var frame by remember { mutableStateOf<ImageBitmap?>(null) }
    var error by remember { mutableStateOf("") }
    var grant by remember { mutableStateOf("") }
    val pad = remember(host, attempt) { ScreenPad() }
    val scope = rememberCoroutineScope()
    val feedback = remember { SnackbarHostState() }

    LaunchedEffect(host, attempt) {
        var token = ""
        error = ""
        try {
            withContext(Dispatchers.IO) { token = host.openScreen() }
            grant = token
            while (isActive) {
                val started = android.os.SystemClock.elapsedRealtime()
                frame = withContext(Dispatchers.IO) {
                    val data = host.frame(token)
                    requireNotNull(BitmapFactory.decodeByteArray(data, 0, data.size)).asImageBitmap()
                }
                delay((80 - (android.os.SystemClock.elapsedRealtime() - started)).coerceAtLeast(16))
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = e.message ?: "连接已结束"
        } finally {
            grant = ""
            frame = null
            if (token.isNotEmpty()) withContext(NonCancellable + Dispatchers.IO) {
                runCatching { host.input(token, "close", 0.0, 0.0, "") }
            }
        }
    }

    fun flush() {
        val token = grant
        if (token.isEmpty() || !pad.beginFlush()) return
        scope.launch {
            try {
                withContext(Dispatchers.IO) { host.flushScreen(token, pad) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (token != grant) return@launch
                feedback.currentSnackbarData?.dismiss()
                feedback.showSnackbar(e.message ?: "输入失败")
            }
        }
    }
    Box(Modifier.fillMaxWidth().weight(1f)) {
        val picture = frame
        if (picture == null) {
            BackHandler { exit() }
            Column(Modifier.align(Alignment.Center).verticalScroll(rememberScrollState()).padding(24.dp),
                horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(12.dp)) {
                if (error.isEmpty()) {
                    CircularProgressIndicator()
                    Text("正在连接远程桌面…")
                } else {
                    Sym("desktopcomputer", 36.dp, Theme.accent)
                    Text("未连接到远程桌面", style = MaterialTheme.typography.titleLarge)
                    Text(error)
                    Button(onClick = { attempt++ }) { Text("重新连接") }
                }
                TextButton(onClick = exit) { Text("返回") }
            }
        } else {
            DesktopViewer(picture, pad, ::flush, exit)
        }
        SnackbarHost(feedback, Modifier.align(Alignment.TopCenter))
    }
}

@Composable
internal fun DesktopViewer(
    picture: ImageBitmap, pad: ScreenPad, flush: () -> Unit, exit: () -> Unit,
) {
    var pointer by rememberSaveable { mutableStateOf(true) }
    var mode by rememberSaveable { mutableStateOf(ScreenScaleMode.Fit) }
    var reset by remember { mutableIntStateOf(0) }
    var settings by remember { mutableStateOf(false) }
    var keyboard by remember { mutableStateOf(false) }
    var collapsed by remember { mutableStateOf(false) }
    val landscape = LocalConfiguration.current.orientation == Configuration.ORIENTATION_LANDSCAPE
    val activity = LocalActivity.current
    BackHandler {
        when {
            keyboard -> keyboard = false
            collapsed -> collapsed = false
            else -> exit()
        }
    }
    Box(Modifier.fillMaxSize().background(Color.Black)) {
        Column(Modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally) {
            BoxWithConstraints(Modifier.fillMaxWidth().weight(1f)) {
                val extra = maxHeight - maxWidth * (picture.height.toFloat() / picture.width)
                val padHeight = if (!landscape && pointer && !collapsed && !keyboard && mode == ScreenScaleMode.Fit && extra >= 200.dp)
                    minOf(extra - 24.dp, maxHeight * 0.48f) else 0.dp
                DesktopCanvas(picture, pad, mode, pointer, reset, padHeight, flush, Modifier.fillMaxSize())
                if (padHeight > 0.dp) {
                    Column(Modifier.align(Alignment.BottomCenter).height(padHeight).widthIn(max = 560.dp)
                        .fillMaxWidth().padding(horizontal = 12.dp)) {
                        val ink = Theme.Palette.mutedForeground
                        Canvas(Modifier.fillMaxWidth().weight(1f)) {
                            val grid = 16.dp.toPx()
                            for (i in 1 until (size.width / grid).toInt()) {
                                for (j in 1 until (size.height / grid).toInt()) {
                                    drawCircle(ink, 0.9.dp.toPx(), Offset(i * grid, j * grid))
                                }
                            }
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            listOf("左键" to "click", "右键" to "right").forEach { (title, action) ->
                                FilledTonalButton(onClick = { pad.key(action, ""); flush() }, modifier = Modifier.weight(1f)) {
                                    Text(title, color = Theme.Text.primary)
                                }
                            }
                        }
                    }
                }
            }
            if (keyboard) {
                DesktopKeyboard({ keyboard = false }) { action, value ->
                    pad.key(action, value)
                    flush()
                }
            } else if (!collapsed) {
                Surface(Modifier.padding(vertical = 8.dp), shape = CircleShape, color = Theme.Surface.cell) {
                    Row(Modifier.horizontalScroll(rememberScrollState()).padding(horizontal = 4.dp),
                        verticalAlignment = Alignment.CenterVertically) {
                        IconButton(onClick = exit) { Sym("xmark", 18.dp, Theme.Text.primary, contentDescription = "退出远程桌面") }
                        FilledTonalButton(onClick = { pointer = !pointer }, contentPadding = PaddingValues(horizontal = 12.dp)) {
                            Sym(if (pointer) "cursorarrow" else "hand.point.up.left", 18.dp, Theme.Text.primary)
                            Spacer(Modifier.width(6.dp))
                            Text(if (pointer) "指针" else "触控", color = Theme.Text.primary)
                        }
                        IconButton(onClick = {
                            activity?.requestedOrientation = if (landscape) ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT
                                else ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
                        }) {
                            Sym(
                                if (landscape) "rectangle.portrait.rotate" else "rectangle.landscape.rotate",
                                20.dp,
                                Theme.Text.primary,
                                contentDescription = if (landscape) "切换竖屏" else "切换横屏",
                            )
                        }
                        IconButton(onClick = { keyboard = true }) { Sym("keyboard", 22.dp, Theme.Text.primary, contentDescription = "键盘") }
                        IconButton(onClick = { settings = true }) { Sym("gearshape", 20.dp, Theme.Text.primary, contentDescription = "画面与手势") }
                        IconButton(onClick = { collapsed = true }) { Sym("chevron.down", 18.dp, Theme.Text.primary, contentDescription = "收起工具栏") }
                    }
                }
            }
        }
        if (collapsed) {
            FilledTonalIconButton(onClick = { collapsed = false }, modifier = Modifier.align(Alignment.BottomEnd).padding(8.dp)) {
                Sym("ellipsis", 20.dp, Theme.Text.primary, contentDescription = "展开工具栏")
            }
        }
    }
    if (settings) IosSheet(onDismiss = { settings = false }) {
        Column(Modifier.verticalScroll(rememberScrollState()).padding(20.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
            Text("画面与手势", style = MaterialTheme.typography.titleLarge)
            SegmentedPicker(ScreenScaleMode.entries, mode, { it.title }, { mode = it; reset++; settings = false })
            TextButton(onClick = { mode = ScreenScaleMode.Fit; reset++; settings = false }) { Text("恢复完整画面") }
            Text(if (pointer) "指针模式" else "触控模式", style = MaterialTheme.typography.titleMedium)
            Text(if (pointer) "单指滑动移动指针，轻点任意位置点击指针所在处。" else "轻点画面直接点击，单指滑动平移放大的画面。")
            Text("双指轻点或单指长按松开可点右键，按住再滑动可拖拽。")
            Text("双指上下滑动滚动页面，捏合或张开放大缩小。")
        }
    }
}

private val desktopKeys = listOf(
    Triple("delete.left", "退格", "backspace"), Triple("return", "回车", "enter"),
    Triple("arrow.left", "向左", "arrow_left"), Triple("arrow.up", "向上", "arrow_up"),
    Triple("arrow.down", "向下", "arrow_down"), Triple("arrow.right", "向右", "arrow_right")
)

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun DesktopKeyboard(close: () -> Unit, send: (String, String) -> Unit) {
    val visible = WindowInsets.isImeVisible
    var opened by remember { mutableStateOf(false) }
    LaunchedEffect(visible) {
        if (visible) opened = true else if (opened) close()
    }
    Surface(color = Theme.Surface.cell) {
        Box {
            AndroidView(factory = ::DesktopKeyReceiver, update = { it.send = send }, modifier = Modifier.size(1.dp))
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                IconButton(onClick = close) {
                    Sym("keyboard.chevron.compact.down", 20.dp, Theme.Text.primary, contentDescription = "收起键盘")
                }
                Row(Modifier.weight(1f).horizontalScroll(rememberScrollState()),
                    verticalAlignment = Alignment.CenterVertically) {
                    TextButton(onClick = { send("escape", "") }) { Text("Esc") }
                    TextButton(onClick = { send("tab", "") }) { Text("Tab") }
                    desktopKeys.forEach { (symbol, title, action) ->
                        IconButton(onClick = { send(action, "") }) {
                            Sym(symbol, 18.dp, Theme.Text.primary, contentDescription = title)
                        }
                    }
                }
            }
        }
    }
}
