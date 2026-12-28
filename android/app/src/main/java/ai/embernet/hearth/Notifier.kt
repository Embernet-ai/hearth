package ai.embernet.hearth

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.core.app.NotificationCompat
import org.json.JSONObject

/** One notification channel per kind Hearth rings for, the same six the web settings list, so the phone's own settings mute one without the rest. */
object Notifier {
    const val STREAM_CHANNEL = "stream"
    /** The six kinds in the order the web settings list them, then the quiet notice that keeps the connection open. */
    val kindIds = listOf("mentioned", "assigned", "commented", "changed", "due_soon", "approvals", STREAM_CHANNEL)

    /** The words for one kind. */
    fun kindLabel(id: String): Int = if (id == STREAM_CHANNEL) R.string.channel_stream else kinds.getValue(id)

    private val kinds = mapOf(
        "assigned" to R.string.channel_assigned, "mentioned" to R.string.channel_mentioned, "commented" to R.string.channel_commented,
        "changed" to R.string.channel_changed, "due_soon" to R.string.channel_due_soon, "approvals" to R.string.channel_approvals,
    )

    fun channels(ctx: Context) {
        val nm = ctx.getSystemService(NotificationManager::class.java)
        kinds.forEach { (id, name) -> nm.createNotificationChannel(NotificationChannel(id, ctx.getString(name), NotificationManager.IMPORTANCE_HIGH)) }
        nm.createNotificationChannel(NotificationChannel(STREAM_CHANNEL, ctx.getString(R.string.channel_stream), NotificationManager.IMPORTANCE_MIN))
    }

    /** Shows one event from the stream. Tapping it opens Hearth at the item the server named; a newer event with the same tag replaces the older. */
    fun show(ctx: Context, e: JSONObject) {
        val kind = e.optString("kind").let { if (kinds.containsKey(it)) it else "changed" }
        val url = e.optString("url")
        val open = Intent(Intent.ACTION_VIEW, Uri.parse("ai.embernet.hearth://item?path=" + Uri.encode(url))).setPackage(ctx.packageName)
        val pi = PendingIntent.getActivity(ctx, e.optInt("id"), open, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val n = NotificationCompat.Builder(ctx, kind).setSmallIcon(android.R.drawable.ic_dialog_info).setContentTitle("Hearth")
            .setContentText(e.optString("body")).setStyle(NotificationCompat.BigTextStyle().bigText(e.optString("body")))
            .setContentIntent(pi).setAutoCancel(true).setCategory(NotificationCompat.CATEGORY_MESSAGE).build()
        val tag = e.optString("tag").ifEmpty { "hearth-${e.optLong("id")}" }
        runCatching { ctx.getSystemService(NotificationManager::class.java).notify(tag, 1, n) }
    }
}
