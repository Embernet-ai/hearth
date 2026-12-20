package ai.embernet.hearth

import android.content.Context
import android.util.Base64
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.security.MessageDigest
import java.util.UUID

/**
 * Field work done with no signal. An action is kept as the request the web app would have made (a path and a form body, plus a photograph for
 * the attach action) with a key made when the button was pressed, and is replayed through POST /offline/sync, which does each one exactly once and
 * answers with what happened. The server's list of replayable actions is the boundary: a status, a note, time, a photograph, a ticked step.
 * Applied and rejected actions leave the queue; a conflict stays until a person answers it, and anything the server could not settle stays and is sent again.
 */
class OfflineQueue(ctx: Context, private val api: Api) {
    private val file = File(ctx.filesDir, "offline-queue.json")
    private val photos = File(ctx.filesDir, "offline-photos").apply { mkdirs() }

    @Synchronized private fun read(): JSONArray = runCatching { JSONArray(file.readText()) }.getOrDefault(JSONArray())
    @Synchronized private fun write(a: JSONArray) { file.writeText(a.toString()) }

    val size: Int @Synchronized get() = read().length()

    @Synchronized fun add(path: String, form: Map<String, String>, photo: File? = null, photoType: String = "image/jpeg"): String {
        val key = UUID.randomUUID().toString()
        val body = form.entries.joinToString("&") { java.net.URLEncoder.encode(it.key, "UTF-8") + "=" + java.net.URLEncoder.encode(it.value, "UTF-8") }
        val op = JSONObject().put("key", key).put("path", path).put("body", body).put("at", System.currentTimeMillis())
        if (photo != null) {
            val kept = File(photos, "$key.jpg"); photo.copyTo(kept, overwrite = true)
            op.put("photo", kept.name).put("photo_name", "photo.jpg").put("photo_type", photoType)
        }
        write(read().put(op))
        return key
    }

    /** Sends everything waiting. Returns how many were settled. Safe to call at any time and from any thread; a second caller waits its turn. */
    @Synchronized fun flush(): Int {
        val all = read()
        if (all.length() == 0) return 0
        val ops = JSONArray()
        for (i in 0 until minOf(all.length(), 40)) {
            val o = all.getJSONObject(i)
            val w = JSONObject().put("key", o.getString("key")).put("path", o.getString("path")).put("body", o.getString("body")).put("at", o.getLong("at"))
            if (o.has("photo")) {
                val bytes = File(photos, o.getString("photo")).readBytes()
                val digest = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
                w.put("file", JSONObject().put("name", o.getString("photo_name")).put("type", o.getString("photo_type")).put("digest", digest)
                    .put("data", Base64.encodeToString(bytes, Base64.NO_WRAP)))
            }
            ops.put(w)
        }
        val res = api.post("/offline/sync", JSONObject().put("ops", ops)).optJSONArray("results") ?: return 0
        val done = HashMap<String, String>()
        for (i in 0 until res.length()) { val r = res.getJSONObject(i); done[r.getString("key")] = r.getString("status") }
        val keep = JSONArray()
        var settled = 0
        for (i in 0 until all.length()) {
            val o = all.getJSONObject(i)
            val st = done[o.getString("key")]
            // applied and rejected are over; conflict is a question for a person; pending and unknown are sent again.
            if (st == "applied" || st == "rejected") { settled++; if (o.has("photo")) File(photos, o.getString("photo")).delete() } else keep.put(o)
        }
        write(keep)
        return settled
    }
}
