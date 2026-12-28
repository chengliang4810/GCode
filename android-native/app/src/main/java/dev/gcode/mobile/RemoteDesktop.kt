package dev.gcode.mobile

import android.graphics.BitmapFactory
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.geometry.center
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.unit.*
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import hostkit.Client
import kotlinx.coroutines.*
import kotlin.math.roundToInt

@Composable
fun ColumnScope.RemoteDesktop(host: Client, exit: () -> Unit) {
    BackHandler { exit() }
    val owner = LocalLifecycleOwner.current
    DisposableEffect(owner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_STOP) exit()
        }
        owner.lifecycle.addObserver(observer)
        onDispose { owner.lifecycle.removeObserver(observer) }
    }
    val scope = rememberCoroutineScope()
    var session by remember { mutableStateOf("") }
    var frame by remember { mutableStateOf<ImageBitmap?>(null) }
    var error by remember { mutableStateOf("") }
    var text by remember { mutableStateOf("") }
    var mode by remember { mutableStateOf(ScreenScaleMode.Fit) }
    var room by remember { mutableStateOf(Size.Zero) }
    var pan by remember { mutableStateOf(Offset.Zero) }
    val density=LocalDensity.current.density
    var zoom by remember{mutableFloatStateOf(1f)}
    var marks by remember { mutableStateOf(emptyList<ScreenTapMark>()) }
    LaunchedEffect(marks){if(marks.isNotEmpty()){delay(ScreenTapMark.LIFE_MS);marks=emptyList()}}
    var right by remember { mutableStateOf(false) }

    LaunchedEffect(host) {
        var grant = ""
        try {
            withContext(Dispatchers.IO) { grant = host.openScreen() }
            session = grant
            while (isActive) {
                frame = withContext(Dispatchers.IO) {
                    val data = host.frame(grant)
                    requireNotNull(BitmapFactory.decodeByteArray(data, 0, data.size)).asImageBitmap()
                }
                delay(160)
            }
        } catch (e: Exception) {
            error = e.message ?: "连接已结束"
        } finally {
            session = ""
            frame = null
            if (grant.isNotEmpty()) withContext(NonCancellable + Dispatchers.IO) {
                runCatching { host.input(grant, "close", 0.0, 0.0, "") }
            }
        }
    }
    fun input(action: String, x: Double = 0.0, y: Double = 0.0, value: String = "") {
        val token = session
        if (token.isEmpty() || frame == null) return
        scope.launch {
            try {
                withContext(Dispatchers.IO) { host.input(token, action, x, y, value) }
                error = ""
                if (action == "text" && text == value) text = ""
            } catch (e: Exception) { error = e.message.orEmpty() }
        }
    }
    Row(Modifier.horizontalScroll(rememberScrollState())) {
        TextButton(onClick = exit) { Text("结束") }
        TextButton(onClick = { mode = mode.next(); pan = Offset.Zero;zoom=1f }) { Text(when(mode){ScreenScaleMode.Fit->"适应";ScreenScaleMode.Fill->"填充";else->"1:1"}) }
        TextButton(onClick = { right = !right }) { Text(if (right) "右键" else "左键") }
        TextButton(onClick = { input("backspace") }) { Text("退格") }
        TextButton(onClick = { input("enter") }) { Text("回车") }
    }
    if (error.isNotEmpty()) Text(error, color = MaterialTheme.colorScheme.error)
    else if (frame == null) Text("正在连接远程桌面…")
    val image = frame
    val base = if (image == null) Size.Zero else mode.contentSize(
        image.width.toFloat() / image.height, room, Size(image.width.toFloat(), image.height.toFloat()))
    val size=base*zoom
    val origin = Offset((room.width - size.width) / 2, (room.height - size.height) / 2) + pan
    fun tap(point:Offset,secondary:Boolean) {
        if(size.isEmpty())return
        val x=(point.x-origin.x)/size.width
        val y=(point.y-origin.y)/size.height
        if(x in 0f..1f && y in 0f..1f){
            marks=marks.takeLast(4)+ScreenTapMark(Offset(x,y),secondary)
            input(if(secondary)"right" else "click",x.toDouble(),y.toDouble())
        }
    }
    Box(Modifier.fillMaxWidth().weight(1f).clipToBounds().background(Color.Black)
        .onSizeChanged{room=Size(it.width.toFloat(),it.height.toFloat());pan=Offset.Zero;zoom=1f}
        .pointerInput(origin,size,right,session){detectTapGestures(onLongPress={tap(it,true)},onTap={tap(it,right)})}
        .pointerInput(base,room){
            detectTransformGestures { center,delta,factor,_ ->
                val next=(zoom*factor).coerceIn(1f,5f)
                val shift=center-room.center
                val target=pan+delta+(shift-pan)*(1f-next/zoom)
                val dx=maxOf(0f,(base.width*next-room.width)/2)
                val dy=maxOf(0f,(base.height*next-room.height)/2)
                zoom=next
                pan=Offset(target.x.coerceIn(-dx,dx),target.y.coerceIn(-dy,dy))
            }
        }){
        Canvas(Modifier.fillMaxSize()){
            if(image!=null && !base.isEmpty())drawImage(image,
                dstOffset=IntOffset(origin.x.roundToInt(),origin.y.roundToInt()),
                dstSize=IntSize((base.width*zoom).roundToInt(),(base.height*zoom).roundToInt()))
        }
        if(marks.isNotEmpty())ScreenTapMarks(marks,size.width/density,origin/density,perPointDown=size.height/density)
    }
    Row {
        OutlinedTextField(text, { text = it }, Modifier.weight(1f), label = { Text("向电脑输入文字") })
        TextButton(onClick = { input("text", value = text) }, enabled = text.isNotEmpty() && image != null) { Text("输入") }
    }
}
