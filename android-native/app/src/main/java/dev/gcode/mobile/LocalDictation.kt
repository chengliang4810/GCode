package dev.gcode.mobile

import android.Manifest
import android.media.*
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LifecycleResumeEffect
import com.k2fsa.sherpa.onnx.*
import kotlinx.coroutines.*
import java.util.concurrent.atomic.AtomicBoolean

// Adapted from Alma LocalASR. The recognizer reads only packaged assets.
private fun recognize(assets: android.content.res.AssetManager, samples: FloatArray): String {
    val model = OfflineModelConfig(
        senseVoice = OfflineSenseVoiceModelConfig(model="model.int8.onnx", language="auto", useInverseTextNormalization=true),
        tokens="tokens.txt", numThreads=2, provider="cpu", debug=false)
    val recognizer = OfflineRecognizer(assets, OfflineRecognizerConfig(
        featConfig=FeatureConfig(sampleRate=16000,featureDim=80),modelConfig=model,decodingMethod="greedy_search"))
    try {
        val stream=recognizer.createStream()
        try {
            stream.acceptWaveform(samples,16000)
            recognizer.decode(stream)
            return recognizer.getResult(stream).text.trim()
        } finally { stream.release() }
    } finally { recognizer.release() }
}

@android.annotation.SuppressLint("MissingPermission")
private suspend fun capture(stop: AtomicBoolean): FloatArray {
    val channel=AudioFormat.CHANNEL_IN_MONO
    val pcm=AudioFormat.ENCODING_PCM_16BIT
    val input=AudioRecord(MediaRecorder.AudioSource.MIC,16000,channel,pcm,
        maxOf(8192,AudioRecord.getMinBufferSize(16000,channel,pcm)))
    try {
        input.startRecording()
        check(input.recordingState==AudioRecord.RECORDSTATE_RECORDING) { "无法启动麦克风" }
        val data=ShortArray(16000*30)
        var n=0
        while (!stop.get() && n<data.size) {
            currentCoroutineContext().ensureActive()
            val count=input.read(data,n,minOf(800,data.size-n))
            check(count>0) { "录音中断" }
            n+=count
        }
        check(n>=3200) { "录音太短" }
        return FloatArray(n) { data[it]/32768f }
    } finally { input.release() }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun LocalDictation(draft: String, change: (String) -> Unit, onFocus: (Boolean) -> Unit, leading: @Composable () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val current by rememberUpdatedState { text: String -> change(draft + text) }
    val keyboard = LocalSoftwareKeyboardController.current
    val focus = remember { FocusRequester() }
    var focused by remember { mutableStateOf(false) }
    var job by remember { mutableStateOf<Job?>(null) }
    var stop by remember { mutableStateOf<AtomicBoolean?>(null) }
    var holding by remember { mutableStateOf(false) }
    var requestForHold by remember { mutableStateOf(false) }

    fun notice(message: String) = Toast.makeText(context, message, Toast.LENGTH_SHORT).show()
    fun cancel() {
        holding = false
        job?.cancel()
        stop = null
        job = null
    }
    fun finish() {
        stop?.set(true)
        stop = null
    }
    fun start() {
        if (job != null) return
        val flag = AtomicBoolean()
        stop = flag
        job = scope.launch {
            try {
                val samples = withContext(Dispatchers.IO) { capture(flag) }
                stop = null
                val result = withContext(Dispatchers.Default) { recognize(context.assets, samples) }
                if (result.isBlank()) notice("未识别到语音") else current(result)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                notice(e.message ?: "本地识别失败")
            } finally {
                if (job == coroutineContext[Job]) {
                    stop = null
                    job = null
                    holding = false
                }
            }
        }
    }
    LifecycleResumeEffect(Unit) { onPauseOrDispose { cancel() } }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        when {
            !granted -> notice("请允许麦克风权限")
            requestForHold -> notice("已授权，请重新按住输入框说话")
            else -> start()
        }
    }
    fun begin(hold: Boolean) {
        if (job != null) return
        if (context.checkSelfPermission(Manifest.permission.RECORD_AUDIO) != android.content.pm.PackageManager.PERMISSION_GRANTED) {
            requestForHold = hold
            permission.launch(Manifest.permission.RECORD_AUDIO)
            return
        }
        holding = hold
        start()
    }

    BoxWithConstraints(
        Modifier.fillMaxWidth().heightIn(min = ComposerBarLayout.actionSize),
        contentAlignment = androidx.compose.ui.Alignment.CenterStart,
    ) {
        val padding = Theme.Spacing.compact
        val style = IosFont.body.copy(color = Theme.Text.primary)
        val lineHeight = with(LocalDensity.current) { style.lineHeight.toDp() }
        val lines = ((maxHeight - padding * 2) / lineHeight).toInt().coerceIn(1, 6)
        var editor by remember { mutableStateOf(TextFieldValue(draft, TextRange(draft.length))) }
        val value = if (editor.text == draft) editor else TextFieldValue(draft, TextRange(draft.length))
        SideEffect { if (editor.text != draft) editor = value }
        BasicTextField(value, { next ->
            editor = next
            if (next.text != draft) change(next.text)
        }, Modifier.fillMaxWidth().focusRequester(focus)
            .onFocusChanged {
                if (it.isFocused && !focused) editor = TextFieldValue(draft, TextRange(draft.length))
                focused = it.isFocused
                onFocus(focused)
            }.padding(horizontal = Theme.Spacing.inline, vertical = padding),
            maxLines = lines, textStyle = style,
            cursorBrush = SolidColor(Theme.accent),
            decorationBox = { inner ->
                Box {
                    if (draft.isEmpty()) T(when {
                        holding -> "松开转文字"
                        job != null && stop == null -> "正在转文字…"
                        focused -> "发送消息"
                        else -> ComposerBarLayout.prompt
                    }, color = Theme.Text.detail)
                    inner()
                }
            })
        if (!focused || !WindowInsets.isImeVisible) {
            Box(Modifier.matchParentSize().pointerInput(Unit) {
                detectTapGestures(
                    onTap = {
                        editor = TextFieldValue(draft, TextRange(draft.length))
                        focus.requestFocus()
                        keyboard?.show()
                    },
                    onLongPress = { begin(true) },
                    onPress = {
                        val released = tryAwaitRelease()
                        if (holding) {
                            holding = false
                            if (released) finish() else cancel()
                        }
                    }
                )
            })
        }
    }
    leading()
    val micPress = remember { MutableInteractionSource() }
    IconButton(interactionSource = micPress, modifier = Modifier.size(ComposerBarLayout.actionSize),
        enabled=!holding && (job==null || stop!=null), onClick={
            val active=stop
            if (active != null) finish() else begin(false)
        }) {
        Box(Modifier.actionPressure(micPress)) {
            when {
                stop!=null -> Text("■",color=androidx.compose.ui.graphics.Color.Red)
                job!=null -> CircularProgressIndicator(Modifier.size(18.dp))
                else -> Icon(painter=androidx.compose.ui.res.painterResource(android.R.drawable.ic_btn_speak_now),contentDescription="本地语音输入",tint=Theme.Text.primary)
            }
        }
    }
}
