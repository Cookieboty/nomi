package agents.nomi.nomi_mobile

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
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
import android.speech.RecognitionListener
import android.speech.RecognizerIntent
import android.speech.SpeechRecognizer
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import java.io.ByteArrayOutputStream

class MainActivity : FlutterActivity() {
    companion object {
        private const val LIVE_CHANNEL = "nomi/live_activity"
        private const val SPEECH_CHANNEL = "nomi/speech"
        private const val MULTICAST_CHANNEL = "nomi/multicast"
        private const val NETWORK_CHANNEL = "nomi/network"

        private const val CHANNEL_STATUS = "nomi_live_status"
        private const val CHANNEL_APPROVAL = "nomi_live_approval"
        private const val NOTIF_ID = 4201

        private const val ACTION_APPROVE = "agents.nomi.nomi_mobile.ACTION_APPROVE"
        private const val ACTION_REJECT = "agents.nomi.nomi_mobile.ACTION_REJECT"
        private const val EXTRA_SESSION_ID = "sessionId"

        private const val REQ_NOTIFY = 1001
        private const val REQ_AUDIO = 1002
    }

    private var lock: WifiManager.MulticastLock? = null
    private var liveChannel: MethodChannel? = null
    private var speechChannel: MethodChannel? = null
    private var networkChannel: MethodChannel? = null
    private var networkCallback: ConnectivityManager.NetworkCallback? = null
    private var lastNetworkSignature: String? = null
    private var receiverRegistered = false

    private var pendingNotifyResult: MethodChannel.Result? = null
    private var pendingSpeechResult: MethodChannel.Result? = null
    private var pendingSpeechLocale: String? = null

    private var speechRecognizer: SpeechRecognizer? = null
    @Volatile private var recordingActive = false
    private var audioRecord: AudioRecord? = null
    private var recordThread: Thread? = null
    private var recordBuffer: ByteArrayOutputStream? = null
    private val recLock = Any()

    private val actionReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context?, intent: Intent?) {
            val action = intent?.action ?: return
            val sessionId = intent.getStringExtra(EXTRA_SESSION_ID) ?: ""
            when (action) {
                ACTION_APPROVE -> {
                    liveChannel?.invokeMethod(
                        "onNotificationAction",
                        mapOf("action" to "approve", "sessionId" to sessionId)
                    )
                }
                ACTION_REJECT -> {
                    liveChannel?.invokeMethod(
                        "onNotificationAction",
                        mapOf("action" to "reject", "sessionId" to sessionId)
                    )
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

        val live = MethodChannel(messenger, LIVE_CHANNEL)
        liveChannel = live
        live.setMethodCallHandler { call, result ->
            when (call.method) {
                "isSupported" -> result.success(hasNotificationPermission())
                "requestPermission" -> requestNotificationPermission(result)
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
    }

    private fun registerActionReceiver() {
        if (receiverRegistered) return
        val filter = IntentFilter().apply {
            addAction(ACTION_APPROVE)
            addAction(ACTION_REJECT)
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
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
        val mgr = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager? ?: return
        mgr.createNotificationChannel(
            NotificationChannel(CHANNEL_STATUS, "Live Task Status", NotificationManager.IMPORTANCE_LOW).apply {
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

    private fun syncLiveNotification(args: Map<String, Any?>): Boolean {
        if (!hasNotificationPermission()) return false
        val mgr = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager? ?: return false

        val status = (args["status"] as? String) ?: "idle"
        val sessionId = (args["sessionId"] as? String) ?: ""
        val title = (args["sessionTitle"] as? String)?.ifBlank { null } ?: "Nomi Agent"
        val hostName = (args["hostName"] as? String) ?: ""
        val backend = (args["backend"] as? String) ?: ""
        val step = (args["stepSummary"] as? String) ?: ""
        val badge = (args["badgeText"] as? String) ?: ""
        val canQuickApprove = (args["canQuickApprove"] as? Boolean) ?: false
        val isApproval = status == "waitingApproval"

        val openUri = Uri.Builder()
            .scheme("nomi-phone")
            .authority("session")
            .apply { if (sessionId.isNotEmpty()) appendQueryParameter("sessionId", sessionId) }
            .build()
        val openIntent = Intent(Intent.ACTION_VIEW, openUri, this, MainActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val contentPi = PendingIntent.getActivity(
            this,
            10,
            openIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )

        val channelId = if (isApproval) CHANNEL_APPROVAL else CHANNEL_STATUS
        val builder = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            Notification.Builder(this, channelId)
        } else {
            @Suppress("DEPRECATION")
            Notification.Builder(this)
        }

        val subText = listOf(hostName, backend).filter { it.isNotBlank() }.joinToString(" · ")
        builder
            .setSmallIcon(R.drawable.ic_stat_nomi)
            .setContentTitle(if (badge.isNotBlank()) "$badge · $title" else title)
            .setContentText(step.ifBlank { subText.ifBlank { "Nomi" } })
            .setOngoing(true)
            .setOnlyAlertOnce(!isApproval)
            .setCategory(if (isApproval) Notification.CATEGORY_CALL else Notification.CATEGORY_PROGRESS)
            .setContentIntent(contentPi)

        if (subText.isNotBlank()) {
            builder.setSubText(subText)
        }

        if (!isApproval) {
            builder.setProgress(100, 0, true)
        } else {
            builder.setProgress(0, 0, false)
        }

        if (Build.VERSION.SDK_INT >= 36) {
            val chip = badge.ifBlank { if (isApproval) "Needs you" else "Running" }.take(24)
            builder.setShortCriticalText(chip)
            val extras = Bundle().apply {
                putBoolean("android.requestPromotedOngoing", true)
            }
            builder.addExtras(extras)
            if (!isApproval) {
                builder.setStyle(Notification.ProgressStyle().setProgressIndeterminate(true))
            }
        }

        if (isApproval && canQuickApprove && sessionId.isNotEmpty()) {
            val rejectPi = PendingIntent.getBroadcast(
                this,
                21,
                Intent(ACTION_REJECT).setPackage(packageName).putExtra(EXTRA_SESSION_ID, sessionId),
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )
            val approvePi = PendingIntent.getBroadcast(
                this,
                22,
                Intent(ACTION_APPROVE).setPackage(packageName).putExtra(EXTRA_SESSION_ID, sessionId),
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )
            builder.addAction(Notification.Action.Builder(null, "Reject", rejectPi).build())
            builder.addAction(Notification.Action.Builder(null, "Approve", approvePi).build())
        }

        mgr.notify(NOTIF_ID, builder.build())
        return true
    }

    private fun cancelLiveNotification() {
        val mgr = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager?
        mgr?.cancel(NOTIF_ID)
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

    override fun onDestroy() {
        unregisterNetworkMonitor()
        lock?.takeIf { it.isHeld }?.release()
        stopAudioRecording(discard = true)
        speechRecognizer?.destroy()
        speechRecognizer = null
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
