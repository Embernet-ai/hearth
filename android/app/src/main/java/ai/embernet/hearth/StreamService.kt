package ai.embernet.hearth

import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.Network
import android.os.IBinder
import android.os.PowerManager
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import okhttp3.OkHttpClient
import okhttp3.Request
import org.json.JSONObject
import java.util.concurrent.TimeUnit

/**
 * Hearth's own notification stream, and the only way this app is told things while closed: no Google or other push company is involved.
 * A foreground service holds one connection to GET /app/stream (server-sent events). It asks for events after the id it last handled, so a
 * phone that was asleep, in a tunnel or restarted reads what it missed once and in order. When the connection drops it waits (1 s, doubling
 * to 60 s, with jitter) and reconnects at once when the network returns. The server sends a line every 20 s, and a read that hears nothing
 * for 60 s is a dead connection and is replaced. A phone in Doze holds the connection only as long as Android allows; the app asks once
 * for the battery exemption, and every event waits in the server for the next connection.
 */
class StreamService : Service() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var loop: Job? = null
    @Volatile private var networkBack = false
    private lateinit var store: Store

    private val client: OkHttpClient = OkHttpClient.Builder().readTimeout(60, TimeUnit.SECONDS).connectTimeout(20, TimeUnit.SECONDS).retryOnConnectionFailure(false).build()

    override fun onBind(i: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        store = Store(this)
        Notifier.channels(this)
        val n = NotificationCompat.Builder(this, Notifier.STREAM_CHANNEL).setSmallIcon(android.R.drawable.stat_notify_sync)
            .setContentTitle("Hearth").setContentText(getString(R.string.stream_running)).setOngoing(true).setPriority(NotificationCompat.PRIORITY_MIN).build()
        ServiceCompat.startForeground(this, 7, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
        getSystemService(ConnectivityManager::class.java).registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) { networkBack = true }
        })
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (!store.signedIn) { stopSelf(); return START_NOT_STICKY }
        if (loop?.isActive != true) loop = scope.launch { run() }
        return START_STICKY
    }

    private suspend fun run() {
        var wait = 1000L
        while (scope.isActive && store.signedIn) {
            val healthy = runCatching { readOnce() }.getOrElse { false }
            if (!store.signedIn) break
            wait = if (healthy) 1000L else (wait * 2).coerceAtMost(60_000L)
            var left = wait + (Math.random() * wait * 0.3).toLong()
            networkBack = false
            while (left > 0 && !networkBack) { delay(500); left -= 500 }
        }
        stopSelf()
    }

    /** One connection. True when it carried an event or stayed up past a heartbeat, so a healthy phone does not climb the backoff. */
    private fun readOnce(): Boolean {
        val after = store.lastEvent
        val url = store.server + "/app/stream" + if (after >= 0) "?after=$after" else ""
        val req = Request.Builder().url(url).header("Authorization", "Bearer ${store.token}").header("Accept", "text/event-stream").build()
        var healthy = false
        client.newCall(req).execute().use { resp ->
            if (resp.code == 401) { store.signOutLocal(); return false }
            if (!resp.isSuccessful) return false
            val src = resp.body?.source() ?: return false
            var event = ""; var data = StringBuilder(); var id = -1L
            while (true) {
                val line = src.readUtf8Line() ?: break
                when {
                    line.isEmpty() -> {
                        if (data.isNotEmpty()) healthy = handle(event, data.toString(), id) || healthy
                        event = ""; data = StringBuilder(); id = -1L
                    }
                    line.startsWith(":") -> healthy = true
                    line.startsWith("event:") -> event = line.substring(6).trim()
                    line.startsWith("data:") -> data.append(line.substring(5).trim())
                    line.startsWith("id:") -> id = line.substring(3).trim().toLongOrNull() ?: -1L
                }
            }
        }
        return healthy
    }

    private fun handle(event: String, data: String, id: Long): Boolean {
        val j = runCatching { JSONObject(data) }.getOrNull() ?: return false
        when (event) {
            "ready" -> if (store.lastEvent < 0) store.lastEvent = j.optLong("after", 0)
            "notify" -> {
                val lock = getSystemService(PowerManager::class.java).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "hearth:notify").apply { acquire(10_000) }
                // An event that cannot be shown is still passed over, so one bad event never makes the same one come back on every reconnect.
                try {
                    if (!(appVisible && openChat != null && j.optString("tag") == "hearth-channel-" + openChat)) runCatching { Notifier.show(this, j) }
                    // A chat message wakes the open chat screens at once, so they do not wait for their slow loop.
                    j.optString("tag").takeIf { it.startsWith("hearth-channel-") }?.let { chatBus.tryEmit(it.removePrefix("hearth-channel-")) }
                    if (id >= 0) store.lastEvent = id
                } finally { runCatching { lock.release() } }
            }
        }
        return true
    }

    override fun onDestroy() { scope.cancel(); super.onDestroy() }

    companion object {
        /** The conversation open on screen right now, and whether the app is in the foreground: nothing rings for that conversation. */
        @Volatile var openChat: String? = null
        @Volatile var appVisible = false
        /** The id of a conversation a message just arrived in. */
        val chatBus = kotlinx.coroutines.flow.MutableSharedFlow<String>(extraBufferCapacity = 16)
        fun start(ctx: Context) { runCatching { androidx.core.content.ContextCompat.startForegroundService(ctx, Intent(ctx, StreamService::class.java)) } }
        fun stop(ctx: Context) { ctx.stopService(Intent(ctx, StreamService::class.java)) }
    }
}
