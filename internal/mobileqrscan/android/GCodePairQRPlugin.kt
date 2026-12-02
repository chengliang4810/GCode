package dev.mygo

import android.Manifest
import android.app.AlertDialog
import android.os.SystemClock
import android.widget.LinearLayout
import android.widget.TextView
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.core.content.ContextCompat
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.LifecycleOwner
import com.google.zxing.BinaryBitmap
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.ReaderException
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.qrcode.QRCodeReader
import org.json.JSONObject
import java.util.concurrent.Executors

class GCodePairQRPlugin : MyGoPlugin {
    private var active: AlertDialog? = null

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        if (method != "scan") {
            reply.failure(PluginFailure("NoMethod"))
            return
        }
        if (active != null) {
            reply.failure(PluginFailure("ScannerBusy"))
            return
        }
        val activity = PluginHost.activity
        val owner = activity as? LifecycleOwner
        if (activity == null || owner == null || activity.isFinishing) {
            reply.failure(PluginFailure("CameraUnavailable"))
            return
        }

        val view = PreviewView(activity).apply {
            implementationMode = PreviewView.ImplementationMode.COMPATIBLE
            scaleType = PreviewView.ScaleType.FILL_CENTER
        }
        val content = LinearLayout(activity).apply {
            orientation = LinearLayout.VERTICAL
            val inset = (16 * resources.displayMetrics.density).toInt()
            addView(TextView(activity).apply {
                text = args.optString("hint")
                setPadding(inset, inset, inset, inset)
            })
            val h = minOf(resources.displayMetrics.heightPixels / 2, (420 * resources.displayMetrics.density).toInt())
            addView(view, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, h))
        }
        val dialog = AlertDialog.Builder(activity)
            .setTitle(args.optString("title"))
            .setView(content)
            .setNegativeButton(args.optString("cancel")) { _, _ -> }
            .create()
        val main = ContextCompat.getMainExecutor(activity)
        val worker = Executors.newSingleThreadExecutor()
        val preview = Preview.Builder().build().also { it.surfaceProvider = view.surfaceProvider }
        val analysis = ImageAnalysis.Builder()
            .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
            .build()
        var provider: ProcessCameraProvider? = null
        var link = ""
        var failure: PluginFailure? = null
        val lifecycle = object : DefaultLifecycleObserver {
            override fun onDestroy(owner: LifecycleOwner) {
                dialog.dismiss()
            }
        }
        fun fail(code: String) {
            failure = PluginFailure(code)
            dialog.dismiss()
        }
        active = dialog
        dialog.setOnDismissListener {
            active = null
            owner.lifecycle.removeObserver(lifecycle)
            analysis.clearAnalyzer()
            provider?.unbind(preview, analysis)
            worker.shutdown()
            val problem = failure
            if (problem != null) {
                reply.failure(problem)
            } else {
                reply.success(JSONObject().put("link", link))
            }
        }
        owner.lifecycle.addObserver(lifecycle)
        dialog.show()
        PluginHost.requestPermissions(arrayOf(Manifest.permission.CAMERA)) { allowed ->
            if (active !== dialog) return@requestPermissions
            if (!allowed) {
                fail("CameraPermission")
                return@requestPermissions
            }
            val future = ProcessCameraProvider.getInstance(activity)
            future.addListener({
                if (active !== dialog) return@addListener
                val decoder = PairQRDecoder()
                analysis.setAnalyzer(worker) { frame ->
                    try {
                        val candidate = decoder.read(frame)
                        if (candidate != null) {
                            main.execute {
                                if (active === dialog) {
                                    link = candidate
                                    dialog.dismiss()
                                }
                            }
                        }
                    } finally {
                        frame.close()
                    }
                }
                runCatching {
                    provider = future.get()
                    provider?.bindToLifecycle(owner, CameraSelector.DEFAULT_BACK_CAMERA, preview, analysis)
                }.onFailure { fail("CameraUnavailable") }
            }, main)
        }
    }
}

private class PairQRDecoder {
    private val reader = QRCodeReader()
    private var pixels = ByteArray(0)
    private var lastRead = 0L

    fun read(frame: ImageProxy): String? {
        val now = SystemClock.elapsedRealtime()
        if (now - lastRead < 100) return null
        lastRead = now
        val width = frame.width
        val height = frame.height
        val plane = frame.planes.firstOrNull() ?: return null
        val source = plane.buffer
        val start = source.position()
        if (width <= 0 || height <= 0 || source.limit() <= start + (height - 1) * plane.rowStride + (width - 1) * plane.pixelStride) {
            return null
        }
        if (pixels.size != width * height) pixels = ByteArray(width * height)
        for (y in 0 until height) {
            val row = start + y * plane.rowStride
            if (plane.pixelStride == 1) {
                source.position(row)
                source.get(pixels, y * width, width)
            } else {
                for (x in 0 until width) pixels[y * width + x] = source.get(row + x * plane.pixelStride)
            }
        }
        return try {
            val luminance = PlanarYUVLuminanceSource(pixels, width, height, 0, 0, width, height, false)
            val value = reader.decode(BinaryBitmap(HybridBinarizer(luminance))).text.trim()
            value.takeIf { it.length <= 4096 && it.startsWith("gcode://connect?") }
        } catch (_: ReaderException) {
            null
        } finally {
            reader.reset()
        }
    }
}
