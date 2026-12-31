package dev.gcode.mobile

import android.Manifest
import android.app.*
import android.content.Context
import android.content.Intent
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.*
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner

private const val ONLINE = "host-online"
private const val EVENTS = "host-events"
private const val OPEN = "dev.gcode.mobile.OPEN_NOTICE."
private const val FLAGS = PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT

private val manager get() = Platform.context.getSystemService(NotificationManager::class.java)!!

internal fun postNotice(token: String, item: MobileNotice, preview: Boolean) {
    val context = Platform.context
    val intent = Intent(context, MainActivity::class.java).apply {
        action = OPEN + token
        addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP)
    }
    val notification = Notification.Builder(context, EVENTS)
        .setSmallIcon(R.drawable.ic_notice)
        .setContentTitle(if (preview) "${item.deviceName} · ${noticeKinds[item.kind] ?: "通知"}" else "GCode")
        .setContentText(if (preview && item.title.isNotBlank()) item.title else "有新的任务动态")
        .setVisibility(Notification.VISIBILITY_PRIVATE)
        .setAutoCancel(true)
        .setContentIntent(PendingIntent.getActivity(context, 0, intent, FLAGS))
        .build()
    try {
        manager.notify(token, 1, notification)
    } catch (_: SecurityException) {
        MobileNotifications.refreshPermission()
    }
}

internal fun cancelNotice(token: String) = manager.cancel(token, 1)
internal fun noticeToken(intent: Intent): String? = intent.action?.takeIf { it.startsWith(OPEN) }?.removePrefix(OPEN)
internal fun noticesAllowed() = manager.areNotificationsEnabled() &&
    manager.getNotificationChannel(EVENTS)?.importance != NotificationManager.IMPORTANCE_NONE

class HostOnlineService : Service() {
    override fun onBind(intent: Intent?) = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val open = Intent(this, MainActivity::class.java)
            .addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        val notification = Notification.Builder(this, ONLINE)
            .setSmallIcon(R.drawable.ic_notice)
            .setContentTitle("GCode")
            .setContentText("后台在线已开启")
            .setContentIntent(PendingIntent.getActivity(this, 0, open, FLAGS))
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .build()
        startForeground(2, notification)
        return START_NOT_STICKY
    }
}

@Composable
internal fun HostNotifications() {
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val context = Platform.context
    val service = remember { Intent(context, HostOnlineService::class.java) }
    var started by remember { mutableStateOf(false) }
    DisposableEffect(lifecycle) {
        manager.createNotificationChannels(listOf(
            NotificationChannel(ONLINE, "后台在线", NotificationManager.IMPORTANCE_LOW),
            NotificationChannel(EVENTS, "任务动态", NotificationManager.IMPORTANCE_HIGH).apply {
                enableVibration(true)
            }
        ))
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_START -> MobileNotifications.transition(true)
                Lifecycle.Event.ON_RESUME -> MobileNotifications.refreshPermission()
                Lifecycle.Event.ON_STOP -> MobileNotifications.transition(false)
                else -> Unit
            }
        }
        lifecycle.addObserver(observer)
        onDispose {
            lifecycle.removeObserver(observer)
            MobileNotifications.transition(false)
            context.stopService(service)
        }
    }
    val online = MobileNotifications.background && MobileNotifications.allowed
    LaunchedEffect(online, MobileNotifications.foreground) {
        if (!online && started) {
            context.stopService(service)
            started = false
        } else if (online && !started && lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)) {
            try {
                context.startForegroundService(service)
                started = true
            } catch (_: IllegalStateException) {
                MobileNotifications.setBackground(false)
            } catch (_: SecurityException) {
                MobileNotifications.setBackground(false)
            }
        }
    }
}

internal class NotificationSettings(val requestPermission: () -> Unit) {
    val enabled get() = MobileNotifications.enabled
    val allowed get() = MobileNotifications.allowed
    val background get() = MobileNotifications.background
    val preview get() = MobileNotifications.preview
    fun enabledKind(kind: String) = MobileNotifications.enabledKind(kind)
    fun setKind(kind: String, enabled: Boolean) = MobileNotifications.setKind(kind, enabled)
    fun setPreview(value: Boolean) = MobileNotifications.setPreview(value)
    fun setEnabled(value: Boolean) {
        MobileNotifications.setEnabled(value)
        if (value && !allowed) requestPermission()
    }
    fun setBackground(value: Boolean) {
        MobileNotifications.setBackground(value)
        if (value && !allowed) requestPermission()
    }
}

@Composable
internal fun rememberNotificationSettings(): NotificationSettings {
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        MobileNotifications.refreshPermission()
    }
    return remember(launcher) {
        NotificationSettings {
            val context = Platform.context
            if (Build.VERSION.SDK_INT >= 33 &&
                context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != android.content.pm.PackageManager.PERMISSION_GRANTED &&
                !noticePrefs.getBoolean("requested", false)
            ) {
                noticePrefs.edit().putBoolean("requested", true).apply()
                launcher.launch(Manifest.permission.POST_NOTIFICATIONS)
            } else {
                context.startActivity(Intent(android.provider.Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                    .putExtra(android.provider.Settings.EXTRA_APP_PACKAGE, context.packageName)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            }
        }
    }
}
