package ai.embernet.hearth

import java.time.DateTimeException
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/**
 * The time zone the person reads their clock in. Hearth keeps it on the server: taken from this phone the first time they sign in, changed by
 * them in Settings on the web, and the same on every device. The phone reads it at launch and uses it for the day the calendar opens on,
 * every clock it shows and every "today"; it never overwrites a zone the person picked (the server refuses a device report once one exists).
 */
object Zones {
    /** The zone in use. Until the server has answered it is the last one kept, or this phone's own. */
    @Volatile var id: ZoneId = ZoneId.systemDefault()

    private val shown = DateTimeFormatter.ofPattern("yyyy-MM-dd HH:mm")

    /** A name that says nothing: a phone nobody set reports UTC. It is not offered to the server as the person's zone. */
    fun meaningless(name: String): Boolean = name in setOf("UTC", "Etc/UTC", "GMT", "Etc/GMT", "Etc/Unknown", "Z", "")

    /** Read the kept zone at start, before the server has answered. */
    fun restore(store: Store) {
        val kept = store.zone
        if (kept.isNotEmpty()) id = runCatching { ZoneId.of(kept) }.getOrDefault(id)
    }

    /** The zone from the body the server answers with ({zone, source, set}); the kept zone moves with it. */
    fun apply(store: Store, body: org.json.JSONObject) {
        val name = body.optString("zone")
        val z = runCatching { ZoneId.of(name) }.getOrNull() ?: return
        id = z
        store.zone = name
    }

    /** Ask the server for the person's zone and, when nothing has named one yet, report this phone's. Runs off the main thread. */
    fun sync(api: Api, store: Store) {
        var st = api.get("/app/zone")
        if (!st.optBoolean("set")) {
            val device = ZoneId.systemDefault().id
            if (!meaningless(device)) st = api.post("/app/zone", org.json.JSONObject().put("zone", device).put("source", "device"))
        }
        apply(store, st)
    }

    /** An instant as text on the person's clock, 2026-12-21 09:00, daylight saving read from the zone on that day. */
    fun show(iso: String): String = try {
        OffsetDateTime.parse(iso).atZoneSameInstant(id).format(shown)
    } catch (e: DateTimeException) {
        iso.take(16).replace('T', ' ')
    }
}
