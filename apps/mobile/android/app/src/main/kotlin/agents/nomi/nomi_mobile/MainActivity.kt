package agents.nomi.nomi_mobile

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.MediaRecorder
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.Uri
import android.net.wifi.WifiManager
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import android.speech.RecognitionListener
import android.speech.RecognizerIntent
import android.speech.SpeechRecognizer
import android.util.Log
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import java.io.ByteArrayOutputStream
import java.util.Locale

class MainActivity : FlutterActivity() {
    companion object {
        private const val LIVE_CHANNEL = "nomi/live_activity"
        private const val BACKGROUND_CHANNEL = "nomi/background"
        private const val SPEECH_CHANNEL = "nomi/speech"
        private const val MULTICAST_CHANNEL = "nomi/multicast"
        private const val NETWORK_CHANNEL = "nomi/network"
        private const val PICKER_CHANNEL = "nomi/picker"

        private const val REQ_NOTIFY = 1001
        private const val REQ_AUDIO = 1002
        private const val REQ_SAVE_FILE = 1003

        @Volatile
        private var liveChannelRef: MethodChannel? = null

        /** Forward a notification action to Dart when the engine is alive. */
        @JvmStatic
        fun dispatchNotificationAction(action: String, sessionId: String): Boolean {
            val ch = liveChannelRef ?: return false
            return try {
                ch.invokeMethod(
                    "onNotificationAction",
                    mapOf("action" to action, "sessionId" to sessionId)
                )
                true
            } catch (t: Throwable) {
                Log.w("NomiKeepAlive", "dispatchNotificationAction failed", t)
                false
            }
        }
    }

    private var lock: WifiManager.MulticastLock? = null
    private var liveChannel: MethodChannel? = null
    private var backgroundChannel: MethodChannel? = null
    private var speechChannel: MethodChannel? = null
    private var networkChannel: MethodChannel? = null
    private var keepAliveArmed = false
    private var keepAliveArgs: Map<String, Any?> = emptyMap()
    private var fgStartRequestedThisTransition = false
    private var networkCallback: ConnectivityManager.NetworkCallback? = null
    private var lastNetworkSignature: String? = null
    private var receiverRegistered = false

    private var pendingNotifyResult: MethodChannel.Result? = null
    private var pendingSpeechResult: MethodChannel.Result? = null
    private var pendingSpeechLocale: String? = null
    private var pendingSaveResult: MethodChannel.Result? = null
    private var pendingSaveBytes: ByteArray? = null

    private var speechRecognizer: SpeechRecognizer? = null
    @Volatile private var recordingActive = false
    private var audioRecord: AudioRecord? = null
    private var recordThread: Thread? = null
    private var recordBuffer: ByteArrayOutputStream? = null
    private val recLock = Any()

    private val actionReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context?, intent: Intent?) {
            // Approve/reject are handled by manifest-registered NotificationActionReceiver (B2).
            when (intent?.action) {
                KeepAliveService.ACTION_FGS_STARTED -> {
                    fgStartRequestedThisTransition = true
                    backgroundChannel?.invokeMethod("onForegroundServiceStarted", null)
                }
                KeepAliveService.ACTION_FGS_FAILED -> {
                    fgStartRequestedThisTransition = false
                    backgroundChannel?.invokeMethod("onForegroundServiceFailed", null)
                }
                KeepAliveService.ACTION_FGS_STOPPED -> {
                    fgStartRequestedThisTransition = false
                    backgroundChannel?.invokeMethod("onForegroundServiceStopped", null)
                }
            }
        }
    }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        ensureNotificationChannels()
        registerActionReceiver()

        val messenger = flutterEngine.dartExecutor.binaryMessenger

        MethodChannel(messenger, MULTICAST_CHANNEL).setMethodCallHandler { call, result ->
            when (call.method) {
                "acquire" -> {
                    val wifi = applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager?
                    if (lock == null && wifi != null) {
                        lock = wifi.createMulticastLock("nomi-mdns").apply { setReferenceCounted(false) }
                    }
                    lock?.acquire()
                    result.success(lock != null)
                }
                "release" -> {
                    lock?.takeIf { it.isHeld }?.release()
                    result.success(true)
                }
                else -> result.notImplemented()
            }
        }

        val netCh = MethodChannel(messenger, NETWORK_CHANNEL)
        networkChannel = netCh
        registerNetworkMonitor()

        MethodChannel(messenger, PICKER_CHANNEL).setMethodCallHandler { call, result ->
            if (call.method == "saveFile") {
                @Suppress("UNCHECKED_CAST")
                val args = call.arguments as? Map<String, Any?> ?: emptyMap()
                val name = (args["name"] as? String)?.ifBlank { "file" } ?: "file"
                val bytes = args["bytes"] as? ByteArray
                if (bytes == null || bytes.isEmpty()) {
                    result.success(false)
                    return@setMethodCallHandler
                }
                pendingSaveResult?.success(false)
                pendingSaveResult = result
                pendingSaveBytes = bytes
                try {
                    val intent = Intent(Intent.ACTION_CREATE_DOCUMENT).apply {
                        addCategory(Intent.CATEGORY_OPENABLE)
                        type = "*/*"
                        putExtra(Intent.EXTRA_TITLE, name)
                    }
                    @Suppress("DEPRECATION")
                    startActivityForResult(intent, REQ_SAVE_FILE)
                } catch (_: Throwable) {
                    pendingSaveResult = null
                    pendingSaveBytes = null
                    result.success(false)
                }
            } else {
                result.notImplemented()
            }
        }

        val live = MethodChannel(messenger, LIVE_CHANNEL)
        liveChannel = live
        liveChannelRef = live
        live.setMethodCallHandler { call, result ->
            when (call.method) {
                "isSupported" -> result.success(hasNotificationPermission())
                "requestPermission" -> requestNotificationPermission(result)
                "getCapabilities" -> result.success(capabilitiesMap())
                "openPromotedSettings" -> result.success(openPromotedNotificationSettings())
                "requestIgnoreBatteryOptimizations" -> result.success(requestIgnoreBatteryOptimizations())
                "openAppDetailsSettings" -> result.success(openAppDetailsSettings())
                "openOemBackgroundSettings" -> result.success(openOemBackgroundSettings())
                "sync" -> {
                    @Suppress("UNCHECKED_CAST")
                    val args = call.arguments as? Map<String, Any?> ?: emptyMap()
                    result.success(syncLiveNotification(args))
                }
                "end" -> {
                    cancelLiveNotification()
                    result.success(true)
                }
                else -> result.notImplemented()
            }
        }

        val bgCh = MethodChannel(messenger, BACKGROUND_CHANNEL)
        backgroundChannel = bgCh
        bgCh.setMethodCallHandler { call, result ->
            when (call.method) {
                "setKeepAlivePolicy" -> {
                    @Suppress("UNCHECKED_CAST")
                    val raw = call.arguments as? Map<String, Any?> ?: emptyMap()
                    val armed = (raw["armed"] as? Boolean) ?: false
                    @Suppress("UNCHECKED_CAST")
                    val args = (raw["args"] as? Map<String, Any?>) ?: emptyMap()
                    keepAliveArmed = armed
                    if (args.isNotEmpty()) {
                        keepAliveArgs = args
                        if (KeepAliveService.isRunning) {
                            KeepAliveService.updateNotification(this, args)
                        }
                    }
                    result.success(true)
                }
                "isForegroundServiceRunning" -> result.success(KeepAliveService.isRunning)
                "isIgnoringBatteryOptimizations" -> result.success(KeepAliveService.isIgnoringBatteryOptimizations(this))
                "requestIgnoreBatteryOptimizations" -> result.success(requestIgnoreBatteryOptimizations())
                "startForegroundService" -> {
                    @Suppress("UNCHECKED_CAST")
                    val args = call.arguments as? Map<String, Any?> ?: emptyMap()
                    keepAliveArgs = args
                    val started = KeepAliveService.start(this, args)
                    if (started) fgStartRequestedThisTransition = true
                    result.success(started)
                }
                "stopForegroundService" -> {
                    fgStartRequestedThisTransition = false
                    KeepAliveService.stop(this)
                    result.success(true)
                }
                "beginBackgroundTask", "endBackgroundTask" -> result.success(true)
                "notifyReminder" -> {
                    if (!hasNotificationPermission()) {
                        Log.w("NomiKeepAlive", "notifyReminder skipped: notification permission denied")
                        result.success(false)
                    } else {
                        @Suppress("UNCHECKED_CAST")
                        val args = call.arguments as? Map<String, Any?> ?: emptyMap()
                        val sessionId = (args["sessionId"] as? String) ?: ""
                        val title = (args["title"] as? String) ?: "Nomi"
                        val body = (args["body"] as? String) ?: ""
                        val posted = KeepAliveService.postReminderNotification(this, sessionId, title, body)
                        Log.i("NomiKeepAlive", "notifyReminder posted=$posted sessionId=$sessionId")
                        result.success(posted)
                    }
                }
                else -> result.notImplemented()
            }
        }

        val speech = MethodChannel(messenger, SPEECH_CHANNEL)
        speechChannel = speech
        speech.setMethodCallHandler { call, result ->
            when (call.method) {
                "isAvailable" -> result.success(true)
                "start" -> {
                    @Suppress("UNCHECKED_CAST")
                    val args = call.arguments as? Map<String, Any?>
                    val locale = args?.get("locale") as? String
                    startSpeechWithPermission(locale, result)
                }
                "stop" -> {
                    if (audioRecord != null || recordingActive) {
                        stopAudioRecording(discard = false)
                    } else {
                        speechRecognizer?.stopListening()
                    }
                    result.success(true)
                }
                "cancel" -> {
                    if (audioRecord != null || recordingActive) {
                        stopAudioRecording(discard = true)
                    } else {
                        speechRecognizer?.cancel()
                    }
                    result.success(true)
                }
                else -> result.notImplemented()
            }
        }
    
        // Deliver any action queued while Activity/engine was down (B2).
        drainPendingNotificationAction()
    }

    private fun registerActionReceiver() {
        if (receiverRegistered) return
        val filter = IntentFilter().apply {
            addAction(KeepAliveService.ACTION_FGS_STARTED)
            addAction(KeepAliveService.ACTION_FGS_FAILED)
            addAction(KeepAliveService.ACTION_FGS_STOPPED)
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            registerReceiver(actionReceiver, filter, Context.RECEIVER_NOT_EXPORTED)
        } else {
            @Suppress("DEPRECATION")
            registerReceiver(actionReceiver, filter)
        }
        receiverRegistered = true
    }

    private fun ensureNotificationChannels() {
        KeepAliveService.ensureNotificationChannels(this)
    }

    private fun hasNotificationPermission(): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) return true
        return checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED
    }

    private fun requestNotificationPermission(result: MethodChannel.Result) {
        if (hasNotificationPermission()) {
            result.success(true)
            return
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            pendingNotifyResult = result
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), REQ_NOTIFY)
        } else {
            result.success(true)
        }
    }

    private fun capabilitiesMap(): Map<String, Any> {
        val notif = hasNotificationPermission()
        val promoted = KeepAliveService.canPostPromoted(this)
        val progressStyleReady = hasProgressStyleApi()
        // Android 16 Live Updates (ColorOS / Pixel / etc.). Older Honor 流体云 proprietary
        // APIs are not wired; those devices fall back to ongoing notifications + in-app island.
        val nativeLive = Build.VERSION.SDK_INT >= 36 && notif && promoted && progressStyleReady
        return mapOf(
            "notificationGranted" to notif,
            "canPostPromoted" to promoted,
            "nativeLiveUpdates" to nativeLive,
            "ignoringBatteryOptimizations" to KeepAliveService.isIgnoringBatteryOptimizations(this),
            "manufacturer" to Build.MANUFACTURER,
            "brand" to Build.BRAND,
            "oemFamily" to oemFamily(),
            "sdkInt" to Build.VERSION.SDK_INT,
        )
    }

    private fun hasProgressStyleApi(): Boolean {
        if (Build.VERSION.SDK_INT < 36) return false
        return try {
            Class.forName("android.app.Notification\$ProgressStyle")
            true
        } catch (_: Throwable) {
            false
        }
    }

    private fun oemFamily(): String {
        val m = Build.MANUFACTURER.lowercase(Locale.US)
        val b = Build.BRAND.lowercase(Locale.US)
        val fingerprint = "$m $b"
        return when {
            listOf("xiaomi", "redmi", "poco", "blackshark").any { fingerprint.contains(it) } -> "xiaomi"
            listOf("huawei", "harmony").any { fingerprint.contains(it) } -> "huawei"
            fingerprint.contains("honor") -> "honor"
            listOf("oppo", "realme", "coloros").any { fingerprint.contains(it) } -> "oppo"
            fingerprint.contains("oneplus") -> "oneplus"
            listOf("vivo", "iqoo").any { fingerprint.contains(it) } -> "vivo"
            fingerprint.contains("samsung") -> "samsung"
            fingerprint.contains("google") || fingerprint.contains("pixel") -> "google"
            fingerprint.contains("meizu") -> "meizu"
            else -> m.ifBlank { "unknown" }
        }
    }

    private fun notifyCapabilitiesChanged() {
        liveChannel?.invokeMethod("onCapabilitiesChanged", capabilitiesMap())
    }

    private fun openPromotedNotificationSettings(): Boolean {
        if (Build.VERSION.SDK_INT >= 36) {
            try {
                startActivity(
                    Intent("android.settings.APP_NOTIFICATION_PROMOTION_SETTINGS").apply {
                        putExtra(Settings.EXTRA_APP_PACKAGE, packageName)
                    }
                )
                return true
            } catch (_: Throwable) {
            }
        }
        return try {
            startActivity(
                Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).apply {
                    putExtra(Settings.EXTRA_APP_PACKAGE, packageName)
                }
            )
            true
        } catch (_: Throwable) {
            false
        }
    }

    private fun requestIgnoreBatteryOptimizations(): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.M) return true
        if (!KeepAliveService.isIgnoringBatteryOptimizations(this)) {
            try {
                startActivity(
                    Intent(
                        Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,
                        Uri.parse("package:$packageName")
                    )
                )
                return true
            } catch (_: Throwable) {
            }
            try {
                startActivity(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
                return true
            } catch (_: Throwable) {
            }
        }
        return try {
            startActivity(
                Intent(
                    Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                    Uri.parse("package:$packageName")
                )
            )
            true
        } catch (_: Throwable) {
            false
        }
    }

    private fun openAppDetailsSettings(): Boolean {
        return try {
            startActivity(
                Intent(
                    Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                    Uri.parse("package:$packageName")
                )
            )
            true
        } catch (_: Throwable) {
            false
        }
    }

    /**
     * Best-effort deep link into OEM auto-start / background activity screens.
     * Falls back to app details when the vendor activity is missing.
     */
    private fun openOemBackgroundSettings(): Boolean {
        val family = oemFamily()
        val candidates = oemBackgroundIntents(family)
        for (intent in candidates) {
            try {
                intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                if (intent.resolveActivity(packageManager) != null) {
                    startActivity(intent)
                    Log.i("NomiKeepAlive", "opened OEM background settings family=$family component=${intent.component}")
                    return true
                }
            } catch (t: Throwable) {
                Log.w("NomiKeepAlive", "OEM background intent failed family=$family", t)
            }
        }
        return openAppDetailsSettings()
    }

    private fun oemBackgroundIntents(family: String): List<Intent> {
        val pkg = packageName
        val intents = mutableListOf<Intent>()
        fun activity(packageName: String, className: String) {
            intents.add(Intent().setComponent(ComponentName(packageName, className)))
        }
        when (family) {
            "xiaomi" -> {
                activity("com.miui.securitycenter", "com.miui.permcenter.autostart.AutoStartManagementActivity")
                activity("com.miui.securitycenter", "com.miui.powercenter.PowerSettings")
            }
            "huawei" -> {
                activity("com.huawei.systemmanager", "com.huawei.systemmanager.startupmgr.ui.StartupNormalAppListActivity")
                activity("com.huawei.systemmanager", "com.huawei.systemmanager.appcontrol.activity.StartupAppControlActivity")
                activity("com.huawei.systemmanager", "com.huawei.systemmanager.optimize.process.ProtectActivity")
            }
            "honor" -> {
                activity("com.hihonor.systemmanager", "com.huawei.systemmanager.startupmgr.ui.StartupNormalAppListActivity")
                activity("com.hihonor.systemmanager", "com.huawei.systemmanager.appcontrol.activity.StartupAppControlActivity")
                activity("com.huawei.systemmanager", "com.huawei.systemmanager.startupmgr.ui.StartupNormalAppListActivity")
            }
            "oppo", "oneplus" -> {
                activity("com.coloros.safecenter", "com.coloros.safecenter.permission.startup.StartupAppListActivity")
                activity("com.oplus.safecenter", "com.oplus.safecenter.permission.startup.StartupAppListActivity")
                activity("com.coloros.safecenter", "com.coloros.safecenter.startupapp.StartupAppListActivity")
                activity("com.oneplus.security", "com.oneplus.security.chainlaunch.view.ChainLaunchAppListActivity")
            }
            "vivo" -> {
                activity("com.iqoo.secure", "com.iqoo.secure.ui.phoneoptimize.AddWhiteListActivity")
                activity("com.vivo.permissionmanager", "com.vivo.permissionmanager.activity.BgStartUpManagerActivity")
                activity("com.iqoo.secure", "com.iqoo.secure.ui.phoneoptimize.BgStartUpManager")
            }
            "samsung" -> {
                intents.add(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
            }
            "meizu" -> {
                activity("com.meizu.safe", "com.meizu.safe.permission.SmartBGActivity")
            }
        }
        intents.add(
            Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:$pkg"))
        )
        return intents
    }

    private fun syncLiveNotification(args: Map<String, Any?>): Boolean {
        if (!hasNotificationPermission()) return false
        if (KeepAliveService.isRunning) {
            return KeepAliveService.updateNotification(this, args)
        }
        val mgr = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager? ?: return false
        KeepAliveService.ensureNotificationChannels(this)
        val notification = KeepAliveService.buildLiveNotification(this, args)
        mgr.notify(KeepAliveService.NOTIF_ID, notification)
        KeepAliveService.logPromotedStatus(this, notification, KeepAliveService.CHANNEL_LIVE_UPDATES)
        return true
    }

    private fun cancelLiveNotification() {
        if (KeepAliveService.isRunning) return
        val mgr = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager?
        mgr?.cancel(KeepAliveService.NOTIF_ID)
    }

    private fun startSpeechWithPermission(locale: String?, result: MethodChannel.Result) {
        val granted = checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
        if (granted) {
            beginSpeechOrAudioFallback(locale, result)
            return
        }
        pendingSpeechResult = result
        pendingSpeechLocale = locale
        requestPermissions(arrayOf(Manifest.permission.RECORD_AUDIO), REQ_AUDIO)
    }

    private fun beginSpeechOrAudioFallback(locale: String?, result: MethodChannel.Result) {
        if (SpeechRecognizer.isRecognitionAvailable(this)) {
            beginSpeechListening(locale, result)
        } else {
            beginAudioRecording(result)
        }
    }

    private fun beginAudioRecording(result: MethodChannel.Result) {
        stopAudioRecording(discard = true)
        val sampleRate = 16000
        val channelConfig = AudioFormat.CHANNEL_IN_MONO
        val encoding = AudioFormat.ENCODING_PCM_16BIT
        val minBuf = AudioRecord.getMinBufferSize(sampleRate, channelConfig, encoding)
        val bufSize = if (minBuf > 0) maxOf(minBuf * 2, 4096) else 4096

        val recorder = try {
            AudioRecord(MediaRecorder.AudioSource.MIC, sampleRate, channelConfig, encoding, bufSize)
        } catch (_: SecurityException) {
            result.error("PERMISSION_DENIED", "Microphone permission denied", null)
            return
        } catch (t: Throwable) {
            result.error("UNAVAILABLE", t.message ?: "AudioRecord init failed", null)
            return
        }

        if (recorder.state != AudioRecord.STATE_INITIALIZED) {
            recorder.release()
            result.error("UNAVAILABLE", "AudioRecord not initialized", null)
            return
        }

        val out = ByteArrayOutputStream()
        synchronized(recLock) {
            audioRecord = recorder
            recordBuffer = out
            recordingActive = true
        }

        try {
            recorder.startRecording()
        } catch (t: Throwable) {
            synchronized(recLock) {
                recordingActive = false
                audioRecord = null
                recordBuffer = null
            }
            recorder.release()
            result.error("UNAVAILABLE", t.message ?: "AudioRecord start failed", null)
            return
        }

        val maxPcmBytes = sampleRate * 2 * 60
        val thread = Thread({
            val buf = ByteArray(2048)
            var hitMax = false
            try {
                while (recordingActive) {
                    val read = recorder.read(buf, 0, buf.size)
                    if (read > 0) {
                        synchronized(recLock) {
                            val currentOut = recordBuffer
                            if (currentOut != null) {
                                currentOut.write(buf, 0, read)
                                if (currentOut.size() >= maxPcmBytes) {
                                    hitMax = true
                                    recordingActive = false
                                }
                            }
                        }
                    } else if (read < 0) {
                        break
                    }
                }
            } catch (_: Throwable) {
            } finally {
                if (hitMax) {
                    runOnUiThread { stopAudioRecording(discard = false) }
                }
            }
        }, "nomi-audio-rec").apply {
            isDaemon = true
            start()
        }

        synchronized(recLock) {
            recordThread = thread
        }
        speechChannel?.invokeMethod("onSpeechState", "listening")
        result.success(true)
    }

    private fun stopAudioRecording(discard: Boolean) {
        val recorder: AudioRecord?
        val thread: Thread?
        synchronized(recLock) {
            recordingActive = false
            recorder = audioRecord
            thread = recordThread
            audioRecord = null
            recordThread = null
        }

        if (recorder != null) {
            try {
                if (recorder.recordingState == AudioRecord.RECORDSTATE_RECORDING) {
                    recorder.stop()
                }
            } catch (_: IllegalStateException) {
            }
        }
        if (thread != null && thread !== Thread.currentThread()) {
            try {
                thread.join(1000)
            } catch (_: InterruptedException) {
            }
        }
        recorder?.release()

        val pcm: ByteArray?
        synchronized(recLock) {
            pcm = if (discard) null else recordBuffer?.toByteArray()
            recordBuffer = null
        }

        if (!discard && pcm != null && pcm.isNotEmpty()) {
            val wav = buildWavHeader(pcm, sampleRate = 16000, channels = 1, bitsPerSample = 16)
            speechChannel?.invokeMethod("onSpeechAudio", wav)
        }
        speechChannel?.invokeMethod("onSpeechState", "idle")
    }

    private fun buildWavHeader(pcm: ByteArray, sampleRate: Int, channels: Int, bitsPerSample: Int): ByteArray {
        val totalDataLen = pcm.size + 36
        val byteRate = sampleRate * channels * bitsPerSample / 8
        val blockAlign = channels * bitsPerSample / 8
        val header = ByteArray(44)
        header[0] = 'R'.code.toByte(); header[1] = 'I'.code.toByte(); header[2] = 'F'.code.toByte(); header[3] = 'F'.code.toByte()
        header[4] = (totalDataLen and 0xff).toByte()
        header[5] = ((totalDataLen shr 8) and 0xff).toByte()
        header[6] = ((totalDataLen shr 16) and 0xff).toByte()
        header[7] = ((totalDataLen shr 24) and 0xff).toByte()
        header[8] = 'W'.code.toByte(); header[9] = 'A'.code.toByte(); header[10] = 'V'.code.toByte(); header[11] = 'E'.code.toByte()
        header[12] = 'f'.code.toByte(); header[13] = 'm'.code.toByte(); header[14] = 't'.code.toByte(); header[15] = ' '.code.toByte()
        header[16] = 16; header[17] = 0; header[18] = 0; header[19] = 0
        header[20] = 1; header[21] = 0
        header[22] = channels.toByte(); header[23] = 0
        header[24] = (sampleRate and 0xff).toByte()
        header[25] = ((sampleRate shr 8) and 0xff).toByte()
        header[26] = ((sampleRate shr 16) and 0xff).toByte()
        header[27] = ((sampleRate shr 24) and 0xff).toByte()
        header[28] = (byteRate and 0xff).toByte()
        header[29] = ((byteRate shr 8) and 0xff).toByte()
        header[30] = ((byteRate shr 16) and 0xff).toByte()
        header[31] = ((byteRate shr 24) and 0xff).toByte()
        header[32] = blockAlign.toByte(); header[33] = 0
        header[34] = bitsPerSample.toByte(); header[35] = 0
        header[36] = 'd'.code.toByte(); header[37] = 'a'.code.toByte(); header[38] = 't'.code.toByte(); header[39] = 'a'.code.toByte()
        header[40] = (pcm.size and 0xff).toByte()
        header[41] = ((pcm.size shr 8) and 0xff).toByte()
        header[42] = ((pcm.size shr 16) and 0xff).toByte()
        header[43] = ((pcm.size shr 24) and 0xff).toByte()
        val out = ByteArray(44 + pcm.size)
        System.arraycopy(header, 0, out, 0, 44)
        System.arraycopy(pcm, 0, out, 44, pcm.size)
        return out
    }

    private fun beginSpeechListening(locale: String?, result: MethodChannel.Result) {
        speechRecognizer?.destroy()
        val sr = SpeechRecognizer.createSpeechRecognizer(this)
        speechRecognizer = sr
        sr.setRecognitionListener(object : RecognitionListener {
            override fun onReadyForSpeech(params: Bundle?) {
                speechChannel?.invokeMethod("onSpeechState", "listening")
            }

            override fun onBeginningOfSpeech() {}
            override fun onRmsChanged(rmsdB: Float) {}
            override fun onBufferReceived(buffer: ByteArray?) {}
            override fun onEndOfSpeech() {
                speechChannel?.invokeMethod("onSpeechState", "processing")
            }

            override fun onError(error: Int) {
                speechChannel?.invokeMethod("onSpeechError", "speech_error_$error")
            }

            override fun onResults(results: Bundle?) {
                val list = results?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)
                val text = list?.firstOrNull() ?: ""
                speechChannel?.invokeMethod("onSpeechResult", mapOf("text" to text, "isFinal" to true))
            }

            override fun onPartialResults(partialResults: Bundle?) {
                val list = partialResults?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)
                val text = list?.firstOrNull() ?: ""
                if (text.isNotEmpty()) {
                    speechChannel?.invokeMethod("onSpeechResult", mapOf("text" to text, "isFinal" to false))
                }
            }

            override fun onEvent(eventType: Int, params: Bundle?) {}
        })

        val intent = Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH).apply {
            putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
            putExtra(RecognizerIntent.EXTRA_PARTIAL_RESULTS, true)
            if (!locale.isNullOrBlank()) {
                putExtra(RecognizerIntent.EXTRA_LANGUAGE, locale)
            }
        }
        sr.startListening(intent)
        result.success(true)
    }

    override fun onRequestPermissionsResult(
        requestCode: Int,
        permissions: Array<out String>,
        grantResults: IntArray
    ) {
        val granted = grantResults.isNotEmpty() && grantResults[0] == PackageManager.PERMISSION_GRANTED
        when (requestCode) {
            REQ_NOTIFY -> {
                pendingNotifyResult?.success(granted)
                pendingNotifyResult = null
                notifyCapabilitiesChanged()
            }
            REQ_AUDIO -> {
                val res = pendingSpeechResult
                val loc = pendingSpeechLocale
                pendingSpeechResult = null
                pendingSpeechLocale = null
                if (res != null) {
                    if (granted) {
                        beginSpeechOrAudioFallback(loc, res)
                    } else {
                        res.error("PERMISSION_DENIED", "Microphone permission denied", null)
                    }
                }
            }
            else -> super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        }
    }

    private fun registerNetworkMonitor() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.N) return
        val cm = applicationContext.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager? ?: return
        if (networkCallback != null) return

        // Capture initial baseline without emitting a spurious transition at cold start.
        lastNetworkSignature = currentNetworkSnapshot(cm).let { "${it["hasNetwork"]}:${it["transport"]}:${it["netId"]}" }

        val cb = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                dispatchNetworkChange(cm, network)
            }

            override fun onCapabilitiesChanged(network: Network, capabilities: NetworkCapabilities) {
                dispatchNetworkChange(cm, network, capabilities)
            }

            override fun onLost(network: Network) {
                dispatchNetworkChange(cm, null)
            }
        }
        networkCallback = cb
        try {
            cm.registerDefaultNetworkCallback(cb)
        } catch (_: Throwable) {
            networkCallback = null
        }
    }

    private fun currentNetworkSnapshot(
        cm: ConnectivityManager,
        network: Network? = null,
        capsArg: NetworkCapabilities? = null
    ): Map<String, Any> {
        val active = network ?: cm.activeNetwork
        val caps = capsArg ?: (if (active != null) cm.getNetworkCapabilities(active) else null)
        val hasNet = caps != null && caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
        val transport = when {
            caps == null || !hasNet -> "none"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> "ethernet"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "cellular"
            else -> "other"
        }
        val netId = active?.toString() ?: ""
        return mapOf("hasNetwork" to hasNet, "transport" to transport, "netId" to netId)
    }

    private fun dispatchNetworkChange(
        cm: ConnectivityManager,
        network: Network?,
        capsArg: NetworkCapabilities? = null
    ) {
        val snap = currentNetworkSnapshot(cm, network, capsArg)
        val sig = "${snap["hasNetwork"]}:${snap["transport"]}:${snap["netId"]}"
        if (sig == lastNetworkSignature) return
        lastNetworkSignature = sig
        runOnUiThread {
            networkChannel?.invokeMethod(
                "onNetworkChanged",
                mapOf("hasNetwork" to snap["hasNetwork"], "transport" to snap["transport"])
            )
        }
    }

    private fun unregisterNetworkMonitor() {
        val cb = networkCallback ?: return
        networkCallback = null
        val cm = applicationContext.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager? ?: return
        try {
            cm.unregisterNetworkCallback(cb)
        } catch (_: Throwable) {
        }
    }

    private fun ensureKeepAliveInForegroundTransition(reason: String) {
        if (!keepAliveArmed || KeepAliveService.isRunning || fgStartRequestedThisTransition) return
        fgStartRequestedThisTransition = true
        if (KeepAliveService.start(this, keepAliveArgs)) {
            Log.i("NomiKeepAlive", "start requested on $reason")
            // H1: only confirm running when startForeground already completed (e.g. service
            // was already up). Otherwise wait for KeepAliveService ACTION_FGS_STARTED.
            if (KeepAliveService.isRunning) {
                backgroundChannel?.invokeMethod("onForegroundServiceStarted", null)
            }
        } else {
            fgStartRequestedThisTransition = false
        }
    }

    override fun onUserLeaveHint() {
        super.onUserLeaveHint()
        ensureKeepAliveInForegroundTransition("onUserLeaveHint")
    }

    override fun onPause() {
        ensureKeepAliveInForegroundTransition("onPause")
        super.onPause()
    }

    override fun onResume() {
        val shouldStop = fgStartRequestedThisTransition || KeepAliveService.isRunning
        fgStartRequestedThisTransition = false
        if (shouldStop) {
            KeepAliveService.stop(this)
            backgroundChannel?.invokeMethod("onForegroundServiceStopped", null)
        }
        super.onResume()
        notifyCapabilitiesChanged()
        drainPendingNotificationAction()
    }

    private fun drainPendingNotificationAction() {
        val pending = PendingNotificationActions.take(this) ?: return
        val (action, sessionId) = pending
        if (!dispatchNotificationAction(action, sessionId)) {
            // Engine not ready yet — re-queue; deep link from the receiver may still land.
            PendingNotificationActions.enqueue(this, action, sessionId)
        }
    }

    @Suppress("DEPRECATION")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode != REQ_SAVE_FILE) {
            super.onActivityResult(requestCode, resultCode, data)
            return
        }
        val res = pendingSaveResult
        val bytes = pendingSaveBytes
        pendingSaveResult = null
        pendingSaveBytes = null
        val uri = data?.data
        if (resultCode != RESULT_OK || uri == null || bytes == null) {
            res?.success(false)
            return
        }
        var ok = false
        try {
            contentResolver.openOutputStream(uri)?.use { out ->
                out.write(bytes)
                out.flush()
                ok = true
            }
        } catch (_: Throwable) {
            ok = false
        }
        res?.success(ok)
    }

    override fun onDestroy() {
        unregisterNetworkMonitor()
        lock?.takeIf { it.isHeld }?.release()
        stopAudioRecording(discard = true)
        speechRecognizer?.destroy()
        speechRecognizer = null
        if (liveChannelRef === liveChannel) {
            liveChannelRef = null
        }
        liveChannel = null
        if (receiverRegistered) {
            try {
                unregisterReceiver(actionReceiver)
            } catch (_: IllegalArgumentException) {
            }
            receiverRegistered = false
        }
        super.onDestroy()
    }
}
