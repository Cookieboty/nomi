package agents.nomi.nomi_mobile

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.Uri
import android.net.wifi.WifiManager
import android.os.Build
import android.os.Bundle
import android.os.IBinder
import android.os.PowerManager
import android.util.Log

class KeepAliveService : Service() {
    companion object {
        private const val TAG = "NomiKeepAlive"
        // Legacy low-importance channel kept for upgrades; keep-alive FGS uses CHANNEL_KEEPALIVE.
        const val CHANNEL_STATUS = "nomi_live_status"
        const val CHANNEL_KEEPALIVE = "nomi_keepalive_v3"
        const val CHANNEL_LIVE_UPDATES = "nomi_live_updates_v2"
        const val CHANNEL_APPROVAL = "nomi_live_approval"
        const val NOTIF_ID = 4201
        const val REMINDER_NOTIF_ID = 4202

        const val ACTION_APPROVE = "agents.nomi.nomi_mobile.ACTION_APPROVE"
        const val ACTION_REJECT = "agents.nomi.nomi_mobile.ACTION_REJECT"
        const val ACTION_FGS_STARTED = "agents.nomi.nomi_mobile.ACTION_FGS_STARTED"
        const val ACTION_FGS_FAILED = "agents.nomi.nomi_mobile.ACTION_FGS_FAILED"
        const val EXTRA_SESSION_ID = "sessionId"

        private const val ACTION_START = "agents.nomi.nomi_mobile.KEEPALIVE_START"
        private const val ACTION_STOP = "agents.nomi.nomi_mobile.KEEPALIVE_STOP"

        @Volatile
        var isRunning: Boolean = false
            private set

        @Volatile
        private var lastArgs: Map<String, Any?> = mapOf("status" to "keepalive")

        fun lastNotificationArgs(): Map<String, Any?> = lastArgs

        private const val EXTRA_STATUS = "status"
        private const val EXTRA_TITLE = "sessionTitle"
        private const val EXTRA_HOST = "hostName"
        private const val EXTRA_BACKEND = "backend"
        private const val EXTRA_STEP = "stepSummary"
        private const val EXTRA_BADGE = "badgeText"
        private const val EXTRA_QUICK_APPROVE = "canQuickApprove"
        private const val EXTRA_UPDATED_AT = "updatedAtMs"

        fun canPostPromoted(context: Context): Boolean {
            if (Build.VERSION.SDK_INT < 36) return false
            val mgr = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager? ?: return false
            return try {
                mgr.canPostPromotedNotifications()
            } catch (_: Throwable) {
                false
            }
        }

        fun isIgnoringBatteryOptimizations(context: Context): Boolean {
            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.M) return true
            val pm = context.getSystemService(Context.POWER_SERVICE) as PowerManager? ?: return false
            return try {
                pm.isIgnoringBatteryOptimizations(context.packageName)
            } catch (_: Throwable) {
                false
            }
        }

        fun logPromotedStatus(context: Context, notification: Notification, channelId: String) {
            if (Build.VERSION.SDK_INT < 36) return
            val mgr = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager? ?: return
            try {
                Log.i(
                    TAG,
                    "liveUpdate promoted=${mgr.canPostPromotedNotifications()} hasChar=${notification.hasPromotableCharacteristics()} channel=$channelId"
                )
            } catch (_: Throwable) {
            }
        }

        fun ensureNotificationChannels(context: Context) {
            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
            val mgr = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager? ?: return
            // Keep legacy low channel so upgrades do not crash; do not use it for FGS keep-alive.
            mgr.createNotificationChannel(
                NotificationChannel(CHANNEL_STATUS, "Background Connection (legacy)", NotificationManager.IMPORTANCE_LOW).apply {
                    setShowBadge(false)
                    setSound(null, null)
                    enableVibration(false)
                }
            )
            // DEFAULT importance: many Chinese OEMs freeze / kill FGS backed by LOW channels.
            mgr.createNotificationChannel(
                NotificationChannel(CHANNEL_KEEPALIVE, "Background Connection", NotificationManager.IMPORTANCE_DEFAULT).apply {
                    setShowBadge(false)
                    setSound(null, null)
                    enableVibration(false)
                }
            )
            mgr.createNotificationChannel(
                NotificationChannel(CHANNEL_LIVE_UPDATES, "Live Task Updates", NotificationManager.IMPORTANCE_DEFAULT).apply {
                    setShowBadge(false)
                    setSound(null, null)
                    enableVibration(false)
                }
            )
            mgr.createNotificationChannel(
                NotificationChannel(CHANNEL_APPROVAL, "Task Approvals", NotificationManager.IMPORTANCE_HIGH).apply {
                    setShowBadge(true)
                }
            )
        }

        fun buildLiveNotification(context: Context, args: Map<String, Any?>): Notification {
            val status = (args["status"] as? String) ?: "running"
            val sessionId = (args["sessionId"] as? String) ?: ""
            val isKeepAlive = status == "keepalive"
            val isApproval = status == "waitingApproval" || status == "approval"
            val title = (args["sessionTitle"] as? String)?.ifBlank { null } ?: if (isKeepAlive) "Nomi" else "Nomi Agent"
            val hostName = (args["hostName"] as? String) ?: ""
            val backend = (args["backend"] as? String) ?: ""
            val step = (args["stepSummary"] as? String) ?: ""
            val badge = (args["badgeText"] as? String) ?: ""
            val canQuickApprove = (args["canQuickApprove"] as? Boolean) ?: false
            val updatedAt = (args["updatedAtMs"] as? Number)?.toLong() ?: 0L
            val whenMs = if (updatedAt > 0L) updatedAt else System.currentTimeMillis()

            val openUri = if (isKeepAlive || sessionId.isEmpty()) {
                null
            } else {
                Uri.Builder()
                    .scheme("nomi-phone")
                    .authority("session")
                    .appendQueryParameter("sessionId", sessionId)
                    .build()
            }
            val openIntent = if (openUri != null) {
                Intent(Intent.ACTION_VIEW, openUri, context, MainActivity::class.java).apply {
                    flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
                }
            } else {
                Intent(context, MainActivity::class.java).apply {
                    flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
                }
            }
            val contentPi = PendingIntent.getActivity(
                context,
                10,
                openIntent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )

            // Desktop ShouldShow surfaces: actionable, alert, completion (never pure progress).
            // running + keepalive stay on the keep-alive channel as plain ongoing FGS notices.
            val isAlert = status == "failed" || status == "error"
            val isCompletion = status == "done"
            val useLiveUpdates = isApproval || isAlert || isCompletion
            val channelId = when {
                isApproval || isAlert -> CHANNEL_APPROVAL
                useLiveUpdates -> CHANNEL_LIVE_UPDATES
                else -> CHANNEL_KEEPALIVE
            }
            val builder = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                Notification.Builder(context, channelId)
            } else {
                @Suppress("DEPRECATION")
                Notification.Builder(context)
            }

            val subText = listOf(hostName, backend).filter { it.isNotBlank() }.joinToString(" · ")
            val shortChip = when {
                badge.isNotBlank() -> badge.trim().take(7)
                isApproval -> "待确认"
                isAlert -> "失败"
                isCompletion -> "完成"
                isKeepAlive -> "连接中"
                else -> "运行中"
            }

            builder
                .setSmallIcon(R.drawable.ic_stat_nomi)
                .setContentTitle(if (useLiveUpdates && badge.isNotBlank()) "$badge · $title" else title)
                .setContentText(
                    if (isKeepAlive) {
                        step.ifBlank { "Keeping connection alive" }
                    } else {
                        step.ifBlank { subText.ifBlank { shortChip } }
                    }
                )
                .setOngoing(true)
                .setOnlyAlertOnce(true)
                .setColorized(false)
                .setCategory(
                    when {
                        isKeepAlive -> Notification.CATEGORY_SERVICE
                        isApproval || isAlert || isCompletion -> Notification.CATEGORY_STATUS
                        else -> Notification.CATEGORY_SERVICE
                    }
                )
                .setContentIntent(contentPi)

            if (subText.isNotBlank()) {
                builder.setSubText(subText)
            }

            if (useLiveUpdates) {
                builder.setShowWhen(true)
                builder.setWhen(whenMs)
                builder.addExtras(Bundle().apply {
                    putBoolean("android.ongoingActivity", true)
                    putBoolean("android.requestPromotedOngoing", Build.VERSION.SDK_INT >= 36)
                })
            }

            if (Build.VERSION.SDK_INT >= 36 && useLiveUpdates) {
                try {
                    builder.setShortCriticalText(shortChip)
                } catch (_: Throwable) {
                }
                try {
                    Notification.Builder::class.java
                        .getMethod("setRequestPromotedOngoing", Boolean::class.javaPrimitiveType)
                        .invoke(builder, true)
                } catch (_: Throwable) {
                }
                try {
                    val progressStyle = Notification.ProgressStyle().apply {
                        setProgress(100)
                    }
                    builder.setStyle(progressStyle)
                } catch (t: Throwable) {
                    Log.w(TAG, "ProgressStyle unavailable; falling back without promoted style", t)
                    builder.setProgress(0, 0, false)
                }
            } else {
                builder.setProgress(0, 0, false)
            }

            if (isApproval && canQuickApprove && sessionId.isNotEmpty()) {
                val rejectPi = PendingIntent.getBroadcast(
                    context,
                    21,
                    Intent(ACTION_REJECT).setPackage(context.packageName).putExtra(EXTRA_SESSION_ID, sessionId),
                    PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                )
                val approvePi = PendingIntent.getBroadcast(
                    context,
                    22,
                    Intent(ACTION_APPROVE).setPackage(context.packageName).putExtra(EXTRA_SESSION_ID, sessionId),
                    PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                )
                builder.addAction(Notification.Action.Builder(null, "Reject", rejectPi).build())
                builder.addAction(Notification.Action.Builder(null, "Approve", approvePi).build())
            }

            return builder.build()
        }

        fun postReminderNotification(
            context: Context,
            sessionId: String,
            title: String,
            body: String,
        ): Boolean {
            ensureNotificationChannels(context)
            val mgr = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager? ?: return false
            val openUri = Uri.Builder()
                .scheme("nomi-phone")
                .authority("session")
                .apply { if (sessionId.isNotEmpty()) appendQueryParameter("sessionId", sessionId) }
                .build()
            val openIntent = Intent(Intent.ACTION_VIEW, openUri, context, MainActivity::class.java).apply {
                flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
            }
            val contentPi = PendingIntent.getActivity(
                context,
                11,
                openIntent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )
            val builder = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                Notification.Builder(context, CHANNEL_APPROVAL)
            } else {
                @Suppress("DEPRECATION")
                Notification.Builder(context)
            }
            builder
                .setSmallIcon(R.drawable.ic_stat_nomi)
                .setContentTitle(title.ifBlank { "Nomi" })
                .setContentText(body)
                .setAutoCancel(true)
                .setContentIntent(contentPi)
            mgr.notify(sessionId.ifBlank { null }, REMINDER_NOTIF_ID, builder.build())
            Log.i(TAG, "postReminder sessionId=$sessionId")
            return true
        }

        fun updateNotification(context: Context, args: Map<String, Any?>): Boolean {
            if (!isRunning) return false
            lastArgs = args
            ensureNotificationChannels(context)
            val mgr = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager? ?: return false
            val status = (args["status"] as? String) ?: "running"
            val isApproval = status == "waitingApproval" || status == "approval"
            val isIsland = isApproval || status == "done" || status == "failed" || status == "error"
            val channelId = when {
                isApproval || status == "failed" || status == "error" -> CHANNEL_APPROVAL
                isIsland -> CHANNEL_LIVE_UPDATES
                else -> CHANNEL_KEEPALIVE
            }
            val notification = buildLiveNotification(context, args)
            mgr.notify(NOTIF_ID, notification)
            if (isIsland) {
                logPromotedStatus(context, notification, channelId)
            }
            return true
        }

        fun start(context: Context, args: Map<String, Any?>): Boolean {
            ensureNotificationChannels(context)
            lastArgs = args
            if (isRunning) {
                return updateNotification(context, args)
            }
            val intent = Intent(context, KeepAliveService::class.java).apply {
                action = ACTION_START
                putExtra(EXTRA_STATUS, (args["status"] as? String) ?: "running")
                putExtra(EXTRA_SESSION_ID, (args["sessionId"] as? String) ?: "")
                putExtra(EXTRA_TITLE, (args["sessionTitle"] as? String) ?: "")
                putExtra(EXTRA_HOST, (args["hostName"] as? String) ?: "")
                putExtra(EXTRA_BACKEND, (args["backend"] as? String) ?: "")
                putExtra(EXTRA_STEP, (args["stepSummary"] as? String) ?: "")
                putExtra(EXTRA_BADGE, (args["badgeText"] as? String) ?: "")
                putExtra(EXTRA_QUICK_APPROVE, (args["canQuickApprove"] as? Boolean) ?: false)
                putExtra(EXTRA_UPDATED_AT, (args["updatedAtMs"] as? Number)?.toLong() ?: 0L)
            }
            return try {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                    context.startForegroundService(intent)
                } else {
                    context.startService(intent)
                }
                Log.i(TAG, "startForegroundService requested (status=${args["status"] ?: "running"})")
                true
            } catch (t: Throwable) {
                Log.w(TAG, "startForegroundService failed", t)
                false
            }
        }

        fun stop(context: Context) {
            isRunning = false
            try {
                context.stopService(Intent(context, KeepAliveService::class.java))
            } catch (_: Throwable) {
                // Ignore stop failures when service is not running.
            }
        }
    }

    private var wakeLock: PowerManager.WakeLock? = null
    private var wifiLock: WifiManager.WifiLock? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            isRunning = false
            releaseLocks()
            stopForegroundCompat()
            stopSelf()
            return START_NOT_STICKY
        }
        ensureNotificationChannels(this)
        val args = if (intent == null || (intent.action.isNullOrEmpty() && intent.extras == null)) {
            // START_STICKY after process death: native FGS only — Dart/WebSocket are NOT
            // restored here (architectural limit B1). Do not claim the relay is alive.
            val base = lastArgs.ifEmpty {
                mapOf(
                    "status" to "keepalive",
                    "sessionTitle" to "Nomi",
                    "stepSummary" to "Open Nomi to reconnect",
                )
            }
            base.toMutableMap().apply {
                put("stepSummary", "Open Nomi to reconnect")
                if ((this["sessionTitle"] as? String).isNullOrBlank()) put("sessionTitle", "Nomi")
                if ((this["status"] as? String).isNullOrBlank()) put("status", "keepalive")
            }
        } else {
            mapOf<String, Any?>(
                "status" to (intent.getStringExtra(EXTRA_STATUS) ?: (lastArgs["status"] as? String) ?: "keepalive"),
                "sessionId" to (intent.getStringExtra(EXTRA_SESSION_ID) ?: ""),
                "sessionTitle" to (intent.getStringExtra(EXTRA_TITLE) ?: ""),
                "hostName" to (intent.getStringExtra(EXTRA_HOST) ?: ""),
                "backend" to (intent.getStringExtra(EXTRA_BACKEND) ?: ""),
                "stepSummary" to (intent.getStringExtra(EXTRA_STEP) ?: ""),
                "badgeText" to (intent.getStringExtra(EXTRA_BADGE) ?: ""),
                "canQuickApprove" to (intent.getBooleanExtra(EXTRA_QUICK_APPROVE, false)),
                "updatedAtMs" to (intent.getLongExtra(EXTRA_UPDATED_AT, 0L)),
            )
        }
        lastArgs = args
        val status = (args["status"] as? String) ?: "keepalive"
        val notification = buildLiveNotification(this, args)
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
                startForeground(NOTIF_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_REMOTE_MESSAGING)
            } else {
                startForeground(NOTIF_ID, notification)
            }
            isRunning = true
            acquireLocks()
            Log.i(TAG, "startForeground active (status=$status)")
            notifyFgsLifecycle(true)
            if (status == "waitingApproval" || status == "approval") {
                logPromotedStatus(this, notification, CHANNEL_LIVE_UPDATES)
            }
        } catch (t: Throwable) {
            isRunning = false
            releaseLocks()
            Log.w(TAG, "startForeground threw", t)
            notifyFgsLifecycle(false)
            stopSelf()
            return START_NOT_STICKY
        }
        return START_STICKY
    }

    private fun notifyFgsLifecycle(started: Boolean) {
        val action = if (started) ACTION_FGS_STARTED else ACTION_FGS_FAILED
        try {
            sendBroadcast(Intent(action).setPackage(packageName))
        } catch (t: Throwable) {
            Log.w(TAG, "notifyFgsLifecycle failed", t)
        }
    }

    override fun onDestroy() {
        isRunning = false
        releaseLocks()
        stopForegroundCompat()
        super.onDestroy()
    }

    private fun acquireLocks() {
        try {
            if (wakeLock == null) {
                val pm = applicationContext.getSystemService(Context.POWER_SERVICE) as PowerManager?
                wakeLock = pm?.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "nomi:keepalive")?.apply {
                    setReferenceCounted(false)
                }
            }
            if (wakeLock?.isHeld == false) {
                // No timeout: FGS lifetime owns the lock; a 30-minute timeout previously
                // let OEM freezers kill the relay mid-session after the lock expired.
                @Suppress("DEPRECATION")
                wakeLock?.acquire()
            }
        } catch (t: Throwable) {
            Log.w(TAG, "acquire wakeLock failed", t)
        }
        try {
            if (wifiLock == null) {
                val wm = applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager?
                val mode = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                    WifiManager.WIFI_MODE_FULL_LOW_LATENCY
                } else {
                    @Suppress("DEPRECATION")
                    WifiManager.WIFI_MODE_FULL_HIGH_PERF
                }
                wifiLock = wm?.createWifiLock(mode, "nomi:keepalive")?.apply {
                    setReferenceCounted(false)
                }
            }
            if (wifiLock?.isHeld == false) {
                wifiLock?.acquire()
            }
        } catch (t: Throwable) {
            Log.w(TAG, "acquire wifiLock failed", t)
        }
    }

    private fun releaseLocks() {
        try {
            if (wakeLock?.isHeld == true) wakeLock?.release()
        } catch (_: Throwable) {
        }
        wakeLock = null
        try {
            if (wifiLock?.isHeld == true) wifiLock?.release()
        } catch (_: Throwable) {
        }
        wifiLock = null
    }

    override fun onBind(intent: Intent?): IBinder? = null

    private fun stopForegroundCompat() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
            stopForeground(STOP_FOREGROUND_REMOVE)
        } else {
            @Suppress("DEPRECATION")
            stopForeground(true)
        }
    }
}
