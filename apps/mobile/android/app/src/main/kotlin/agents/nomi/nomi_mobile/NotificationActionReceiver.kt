package agents.nomi.nomi_mobile

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.SharedPreferences
import android.net.Uri
import android.util.Log

/**
 * Manifest-registered receiver for Live Updates / keep-alive notification actions.
 *
 * Unlike MainActivity's dynamic receiver, this survives Activity destruction. When the
 * Flutter engine is alive we forward to Dart immediately; otherwise we queue the action
 * and cold-start MainActivity via nomi-phone://quick-approve|quick-reject so the app can
 * complete it once the mobilecp link is online. Process death still cannot execute the
 * RPC without Dart (B1) — the queue + deep link is the honest best-effort path.
 */
class NotificationActionReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent?) {
        val raw = intent?.action ?: return
        val action = when (raw) {
            KeepAliveService.ACTION_APPROVE -> "approve"
            KeepAliveService.ACTION_REJECT -> "reject"
            else -> return
        }
        val sessionId = intent.getStringExtra(KeepAliveService.EXTRA_SESSION_ID)?.trim().orEmpty()
        if (sessionId.isEmpty()) {
            Log.w(TAG, "notification action missing sessionId")
            return
        }
        Log.i(TAG, "notification action=$action sessionId=$sessionId")

        if (MainActivity.dispatchNotificationAction(action, sessionId)) {
            PendingNotificationActions.clear(context)
            return
        }

        PendingNotificationActions.enqueue(context, action, sessionId)
        val host = if (action == "approve") "quick-approve" else "quick-reject"
        val uri = Uri.Builder()
            .scheme("nomi-phone")
            .authority(host)
            .appendQueryParameter("sessionId", sessionId)
            .build()
        val launch = Intent(Intent.ACTION_VIEW, uri, context, MainActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_NEW_TASK or
                Intent.FLAG_ACTIVITY_SINGLE_TOP or
                Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        try {
            context.startActivity(launch)
        } catch (t: Throwable) {
            Log.w(TAG, "failed to cold-start for queued action", t)
        }
    }

    companion object {
        private const val TAG = "NomiNotifAction"
    }
}

/** Tiny SharedPreferences queue so a killed Activity still delivers the action on next launch. */
object PendingNotificationActions {
    private const val PREFS = "nomi_pending_notif_actions"
    private const val KEY_ACTION = "action"
    private const val KEY_SESSION = "sessionId"

    private fun prefs(context: Context): SharedPreferences =
        context.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    fun enqueue(context: Context, action: String, sessionId: String) {
        prefs(context).edit()
            .putString(KEY_ACTION, action)
            .putString(KEY_SESSION, sessionId)
            .apply()
    }

    fun take(context: Context): Pair<String, String>? {
        val p = prefs(context)
        val action = p.getString(KEY_ACTION, null) ?: return null
        val sessionId = p.getString(KEY_SESSION, null) ?: return null
        if (action.isEmpty() || sessionId.isEmpty()) {
            clear(context)
            return null
        }
        clear(context)
        return action to sessionId
    }

    fun clear(context: Context) {
        prefs(context).edit().clear().apply()
    }
}
