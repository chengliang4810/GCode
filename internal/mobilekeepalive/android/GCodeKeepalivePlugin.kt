package dev.mygo

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.Uri
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import android.provider.Settings
import org.json.JSONObject

// A foreground service that keeps the process (and the Go app with it) out of
// the bucket Android freezes in the background: without it a paired host's
// event stream stops while the phone is in another app or the screen is off,
// and the task notifications this app posts for finished runs never arrive.
//
// specialUse is the type Android 14 and later requires an explanation for:
// nothing in the enumerated types describes "keeps my own network connection
// to my own computer open" (mygo-plugin.json carries the property Android
// reads). It is not dataSync, whose Android 15 ceiling of six hours a day
// would end the connection of anyone who leaves the phone connected longer
// than that.
private const val ID = 0x6c6b
private const val CHANNEL = "gcode-keepalive"

/** The foreground service of the app's host connection. */
class GCodeKeepaliveService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        running = true
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        running = true
        val title = intent?.getStringExtra("title") ?: "GCode"
        val body = intent?.getStringExtra("body").orEmpty()
        startForeground(ID, notification(this, title, body))
        // Not sticky: a restarted service would come up with Go dead, and a
        // notification promising a live connection that is not there is worse
        // than none. The phone reconnects when the app comes back.
        return START_NOT_STICKY
    }

    override fun onDestroy() {
        running = false
        super.onDestroy()
    }

    override fun onTaskRemoved(rootIntent: Intent?) {
        // Leaving the task leaves the service: the connection outlives the
        // screen, which is the whole point of holding it while the user is
        // elsewhere. The app's own Stop turns it off.
        super.onTaskRemoved(rootIntent)
    }

    companion object {
        /** Whether the service is running; what the settings screen reads. */
        @Volatile
        var running = false

        fun notification(context: Context, title: String, body: String): Notification {
            val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
            if (nm.getNotificationChannel(CHANNEL) == null) {
                // Low importance: a standing sign, not something to beep at.
                nm.createNotificationChannel(NotificationChannel(
                    CHANNEL, title, NotificationManager.IMPORTANCE_LOW,
                ).apply { setShowBadge(false) })
            }
            val open = Intent(context, MyGoActivity::class.java)
                .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
            val pi = PendingIntent.getActivity(context, ID, open, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
            val builder = Notification.Builder(context, CHANNEL)
                .setSmallIcon(context.applicationInfo.icon)
                .setContentTitle(title)
                .setContentText(body)
                .setContentIntent(pi)
                .setOngoing(true)
                .setOnlyAlertOnce(true)
            if (Build.VERSION.SDK_INT >= 31) builder.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE)
            return builder.build()
        }

        /** Shows the service's notification with new words, if it is running. */
        fun update(context: Context, title: String, body: String) {
            if (!running) return
            (context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager)
                .notify(ID, notification(context, title, body))
        }
    }
}

/** Go's side of the keepalive: gcode/internal/mobilekeepalive. */
class GCodeKeepalivePlugin : MyGoPlugin {
    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        val context = PluginHost.context
        when (method) {
            "start" -> start(context, args, reply)
            "update" -> {
                GCodeKeepaliveService.update(context, args.optString("title"), args.optString("body"))
                reply.success(null)
            }
            "stop" -> {
                context.stopService(Intent(context, GCodeKeepaliveService::class.java))
                GCodeKeepaliveService.running = false
                reply.success(null)
            }
            "status" -> reply.success(status(context))
            "requestBatteryOptimization" -> requestBatteryOptimization(context, reply)
            "openNotificationSettings" -> openNotificationSettings(context, reply)
            else -> reply.failure(PluginFailure("NoMethod"))
        }
    }

    private fun start(context: Context, args: JSONObject, reply: PluginReply) {
        val intent = Intent(context, GCodeKeepaliveService::class.java)
            .putExtra("title", args.optString("title"))
            .putExtra("body", args.optString("body"))
        try {
            if (GCodeKeepaliveService.running) {
                GCodeKeepaliveService.update(context, args.optString("title"), args.optString("body"))
                reply.success(null)
                return
            }
            context.startForegroundService(intent)
            reply.success(null)
        } catch (_: IllegalStateException) {
            // Android 12 and later refuse a foreground service started from the
            // background: the app had to be showing when it asked.
            reply.failure(PluginFailure("BackgroundStart"))
        } catch (_: SecurityException) {
            reply.failure(PluginFailure("NotAllowed"))
        }
    }

    private fun status(context: Context): Map<String, Any> {
        val power = context.getSystemService(Context.POWER_SERVICE) as PowerManager
        val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        // areNotificationsEnabled is the system's answer from Android 7: a
        // channel or the app blocked in settings, and the app-op the vendor
        // ROMs flip, all show up here.
        val notifications = nm.areNotificationsEnabled()
        return mapOf(
            "running" to GCodeKeepaliveService.running,
            "ignoringBatteryOptimizations" to power.isIgnoringBatteryOptimizations(context.packageName),
            "notifications" to notifications,
        )
    }

    private fun requestBatteryOptimization(context: Context, reply: PluginReply) {
        val power = context.getSystemService(Context.POWER_SERVICE) as PowerManager
        if (power.isIgnoringBatteryOptimizations(context.packageName)) {
            reply.success(mapOf("ignoringBatteryOptimizations" to true))
            return
        }
        val intent = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,
            Uri.parse("package:" + context.packageName))
        val launched = runCatching { PluginHost.activity?.startActivity(intent) }.isSuccess
        if (!launched) {
            // Some builds have no such settings page: fall back to the list.
            runCatching { PluginHost.activity?.startActivity(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS)) }
            reply.failure(PluginFailure("NoSettingsPage"))
            return
        }
        reply.success(mapOf("ignoringBatteryOptimizations" to false))
    }

    private fun openNotificationSettings(context: Context, reply: PluginReply) {
        val intent = Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
            .putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)
        val launched = runCatching { PluginHost.activity?.startActivity(intent) }.isSuccess
        if (launched) reply.success(null) else reply.failure(PluginFailure("NoSettingsPage"))
    }
}
