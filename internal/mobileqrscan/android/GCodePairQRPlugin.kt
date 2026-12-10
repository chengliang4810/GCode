package dev.mygo

import android.Manifest
import android.app.Activity
import android.app.AlertDialog
import android.content.ContentResolver
import android.content.Intent
import android.graphics.BitmapFactory
import android.net.Uri
import android.os.Build
import android.provider.MediaStore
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
import com.google.zxing.DecodeHintType
import com.google.zxing.RGBLuminanceSource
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
        val hint = TextView(activity).apply {
            text = args.optString("hint")
            accessibilityLiveRegion = TextView.ACCESSIBILITY_LIVE_REGION_POLITE
        }
        val content = LinearLayout(activity).apply {
            orientation = LinearLayout.VERTICAL
            val inset = (16 * resources.displayMetrics.density).toInt()
            hint.setPadding(inset, inset, inset, inset)
            addView(hint)
            val h = minOf(resources.displayMetrics.heightPixels / 2, (420 * resources.displayMetrics.density).toInt())
            addView(view, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, h))
        }
        val dialog = AlertDialog.Builder(activity)
            .setTitle(args.optString("title"))
            .setView(content)
            .setNegativeButton(args.optString("cancel")) { _, _ -> }
            .setNeutralButton(args.optString("photo"), null)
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
        val photoButton = dialog.getButton(AlertDialog.BUTTON_NEUTRAL)
        var picking = false
        photoButton.setOnClickListener {
            picking = true
            photoButton.isEnabled = false
            fun resume(message: String? = null) {
                picking = false
                photoButton.isEnabled = true
                if (message != null) hint.text = message
            }
            val done: (Int, Intent?) -> Unit = result@{ code, data ->
                if (active !== dialog) return@result
                val uri = data?.data
                if (code != Activity.RESULT_OK || uri == null) {
                    resume()
                    return@result
                }
                worker.execute {
                    val candidate = readPhoto(activity.contentResolver, uri)
                    main.execute {
                        if (active === dialog) {
                            if (candidate == null) {
                                resume(args.optString("photoError"))
                            } else {
                                link = candidate
                                failure = null
                                dialog.dismiss()
                            }
                        }
                    }
                }
            }
            try {
                try {
                    val action = if (Build.VERSION.SDK_INT >= 33) MediaStore.ACTION_PICK_IMAGES else Intent.ACTION_GET_CONTENT
                    PluginHost.startForResult(Intent(action).setType("image/*"), done)
                } catch (_: android.content.ActivityNotFoundException) {
                    PluginHost.startForResult(Intent(Intent.ACTION_OPEN_DOCUMENT).setType("image/*").addCategory(Intent.CATEGORY_OPENABLE), done)
                }
            } catch (_: android.content.ActivityNotFoundException) {
                resume(args.optString("pickerError"))
            }
        }
        PluginHost.requestPermissions(arrayOf(Manifest.permission.CAMERA)) { allowed ->
            if (active !== dialog) return@requestPermissions
            if (!allowed) {
                failure = PluginFailure("CameraPermission")
                hint.text = args.optString("cameraError")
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
                                if (active === dialog && !picking) {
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
                }.onFailure {
                    analysis.clearAnalyzer()
                    failure = PluginFailure("CameraUnavailable")
                    hint.text = args.optString("cameraError")
                }
            }, main)
        }
    }
}

private fun readPhoto(resolver: ContentResolver, uri: Uri): String? {
    if (uri.scheme != ContentResolver.SCHEME_CONTENT) return null
    return try {
        val options = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        resolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, options) }
        if (options.outWidth <= 0 || options.outHeight <= 0) return null
        val longest = maxOf(options.outWidth, options.outHeight)
        options.inSampleSize = 1
        while (longest / options.inSampleSize > 2048) options.inSampleSize *= 2
        options.inJustDecodeBounds = false
        val bitmap = resolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, options) } ?: return null
        try {
            val pixels = IntArray(bitmap.width * bitmap.height)
            bitmap.getPixels(pixels, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height)
            val source = RGBLuminanceSource(bitmap.width, bitmap.height, pixels)
            val reader = QRCodeReader()
            val hints = mapOf(DecodeHintType.TRY_HARDER to true)
            for (image in listOf(source, source.invert())) {
                val value = try {
                    reader.decode(BinaryBitmap(HybridBinarizer(image)), hints).text
                } catch (_: ReaderException) {
                    continue
                }
                return pairingLink(value)
            }
            null
        } finally {
            bitmap.recycle()
        }
    } catch (_: java.io.IOException) {
        null
    } catch (_: RuntimeException) {
        null
    }
}

private fun pairingLink(text: String): String? =
    text.trim().takeIf { it.length <= 4096 && it.startsWith("gcode://connect?") }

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
            pairingLink(reader.decode(BinaryBitmap(HybridBinarizer(luminance))).text)
        } catch (_: ReaderException) {
            null
        } finally {
            reader.reset()
        }
    }
}
