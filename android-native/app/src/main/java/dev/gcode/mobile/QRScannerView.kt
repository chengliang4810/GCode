// Full-screen QR scanner: CameraX preview + ML Kit barcode scanning, the
// reticle drawn on top (port of Pairing/QRScannerView.swift).

package dev.gcode.mobile

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.google.mlkit.vision.barcode.BarcodeScannerOptions
import com.google.mlkit.vision.barcode.BarcodeScanning
import com.google.mlkit.vision.barcode.common.Barcode
import com.google.mlkit.vision.common.InputImage
import androidx.compose.foundation.clickable
import androidx.compose.material3.*
import androidx.activity.compose.BackHandler
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

@Composable
fun QRScannerView(onCode: (String) -> Unit, onCancel: () -> Unit) {
    BackHandler(onBack=onCancel)
    val context = LocalContext.current
    var granted by remember {
        mutableStateOf(ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED)
    }
    var denied by remember { mutableStateOf(false) }
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok ->
        granted = ok; denied = !ok
    }
    androidx.lifecycle.compose.LifecycleResumeEffect(Unit) {
        if(ContextCompat.checkSelfPermission(context,Manifest.permission.CAMERA)==PackageManager.PERMISSION_GRANTED){
            granted=true;denied=false
        }
        onPauseOrDispose {}
    }
    LaunchedEffect(Unit) { if (!granted) launcher.launch(Manifest.permission.CAMERA) }

    Box(Modifier.fillMaxSize().background(Color.Black)) {
        if (denied) {
            Column(
                Modifier.align(Alignment.Center).padding(32.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Sym("camera.fill", IosFont.largeTitle, Color.White.copy(alpha = 0.6f))
                Text("无法使用相机", style=IosFont.headline, color=Color.White)
                Text("请在设置中允许相机权限，或返回粘贴配对链接。",style=IosFont.subheadline,color=Color.White,textAlign=TextAlign.Center)
                Button(onClick={
                    context.startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", context.packageName, null)))
                }) { Text("打开设置") }
            }
        } else if (granted) {
            CameraPreview(onCode){denied=true}
            Box(
                Modifier.align(Alignment.Center).size(240.dp)
                    .border(2.dp, Color.White.copy(alpha = 0.9f), RoundedCornerShape(24.dp)),
            )
        }
        Box(
            Modifier.statusBarsPadding().padding(16.dp).size(36.dp).clip(CircleShape)
                .background(Color.Black.copy(alpha = 0.4f)).clickable { onCancel() },
            contentAlignment = Alignment.Center,
        ) { Sym("xmark", IosFont.body.semibold, Color.White, contentDescription="关闭扫码") }
        Text("扫描电脑上 GCode 的配对二维码",style=IosFont.footnote,color=Color.White,
            modifier=Modifier.align(Alignment.BottomCenter).navigationBarsPadding().padding(bottom=40.dp))
    }
}

@Composable
private fun CameraPreview(onCode: (String) -> Unit, failed: () -> Unit) {
    val owner = LocalLifecycleOwner.current
    val fired = remember { AtomicBoolean(false) }
    val executor = remember { Executors.newSingleThreadExecutor() }
    val scanner = remember {
        BarcodeScanning.getClient(BarcodeScannerOptions.Builder().setBarcodeFormats(Barcode.FORMAT_QR_CODE).build())
    }
    var provider by remember { mutableStateOf<ProcessCameraProvider?>(null) }
    DisposableEffect(Unit) {
        onDispose {
            fired.set(true)
            provider?.unbindAll()
            scanner.close()
            executor.shutdown()
        }
    }
    AndroidView(
        factory = { ctx ->
            val view = PreviewView(ctx).apply { scaleType = PreviewView.ScaleType.FILL_CENTER }
            val future = ProcessCameraProvider.getInstance(ctx)
            future.addListener({
                if(fired.get())return@addListener
                val p = runCatching { future.get() }.getOrElse { failed();return@addListener }
                provider = p
                val preview = Preview.Builder().build().also { it.surfaceProvider = view.surfaceProvider }
                val analysis = ImageAnalysis.Builder()
                    .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST).build()
                analysis.setAnalyzer(executor) { proxy ->
                    @androidx.annotation.OptIn(androidx.camera.core.ExperimentalGetImage::class)
                    val media = proxy.image
                    if (media == null || fired.get()) { proxy.close(); return@setAnalyzer }
                    val image = InputImage.fromMediaImage(media, proxy.imageInfo.rotationDegrees)
                    scanner.process(image)
                        .addOnSuccessListener { codes ->
                            val value = codes.firstNotNullOfOrNull { it.rawValue }
                            if (value != null && fired.compareAndSet(false, true)) {
                                ContextCompat.getMainExecutor(ctx).execute {
                                    p.unbindAll()
                                    view.performHapticFeedback(android.view.HapticFeedbackConstants.VIRTUAL_KEY)
                                    onCode(value)
                                }
                            }
                        }
                        .addOnCompleteListener { proxy.close() }
                }
                runCatching {
                    p.unbindAll()
                    p.bindToLifecycle(owner, CameraSelector.DEFAULT_BACK_CAMERA, preview, analysis)
                }.onFailure { failed() }
            }, ContextCompat.getMainExecutor(ctx))
            view
        },
        modifier = Modifier.fillMaxSize(),
    )

}
