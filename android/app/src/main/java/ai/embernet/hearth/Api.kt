package ai.embernet.hearth

import android.net.Uri
import android.util.Base64
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.asRequestBody
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.security.MessageDigest
import java.security.SecureRandom
import java.util.concurrent.TimeUnit

/** A refused request. [fields] is one message per form field when the server says which field is wrong and how to fix it. */
class ApiError(val code: Int, message: String, val fields: Map<String, String> = emptyMap()) : IOException(message)

/** One Hearth server, and the calls this app makes to it with the phone's device token. */
class Api(private val store: Store) {
    val http: OkHttpClient = OkHttpClient.Builder().connectTimeout(15, TimeUnit.SECONDS).readTimeout(30, TimeUnit.SECONDS).build()
    private val json = "application/json; charset=utf-8".toMediaType()

    private fun req(path: String): Request.Builder =
        Request.Builder().url(store.server + path).header("Authorization", "Bearer ${store.token}").header("Accept", "application/json")

    private fun call(r: Request): String = http.newCall(r).execute().use { resp ->
        val body = resp.body?.string().orEmpty()
        if (resp.code == 401) { store.signOutLocal(); throw ApiError(401, "Signed out. Sign in again.") }
        if (!resp.isSuccessful) {
            val j = runCatching { JSONObject(body) }.getOrNull()
            val fields = j?.optJSONObject("fields")?.let { f -> f.keys().asSequence().associateWith { f.optString(it) } }.orEmpty()
            throw ApiError(resp.code, j?.optString("error").orEmpty().ifEmpty { "Hearth answered ${resp.code}" }, fields)
        }
        body
    }

    fun get(path: String): JSONObject = JSONObject(call(req(path).get().build()))
    fun post(path: String, body: JSONObject = JSONObject()): JSONObject =
        call(req(path).post(body.toString().toRequestBody(json)).build()).let { if (it.isBlank()) JSONObject() else JSONObject(it) }

    /** Changes many tasks at once: ids and one op (status, priority, due, assignees_add, assignees_remove, duplicate, archive). The answer carries a batch id for the undo. */
    fun bulkTasks(ids: List<String>, op: JSONObject): JSONObject = post("/app/tasks/bulk", JSONObject().put("ids", JSONArray(ids)).put("op", op))
    fun bulkTaskOptions(): JSONObject = get("/app/tasks/bulk/options")
    fun undoBulkTasks(batch: String): JSONObject = post("/app/tasks/bulk/undo", JSONObject().put("batch", batch))
    /** The client the map draws with: the same one, with this phone's token on every request to this server (tiles and fonts included). */
    fun mapHttp(): OkHttpClient {
        val host = store.server.toHttpUrlOrNull()?.host
        return http.newBuilder().addInterceptor { chain ->
            val r = chain.request()
            chain.proceed(if (host != null && r.url.host == host) r.newBuilder().header("Authorization", "Bearer ${store.token}").build() else r)
        }.build()
    }

    fun patch(path: String, body: JSONObject): JSONObject =
        call(req(path).patch(body.toString().toRequestBody(json)).build()).let { if (it.isBlank()) JSONObject() else JSONObject(it) }

    fun whoami(): JSONObject = get("/api/v1/whoami")
    fun clockNow(): JSONObject = get("/api/v1/time-clock/now")
    fun sites(): JSONArray = get("/api/v1/schedule/sites").optJSONArray("sites") ?: JSONArray()

    /** The companies a location can be added under (managers). */
    fun siteCompanies(): JSONArray = get("/api/v1/schedule/companies").optJSONArray("companies") ?: JSONArray()
    fun addSite(body: JSONObject): JSONObject = post("/api/v1/schedule/sites", body)
    fun editSite(id: String, body: JSONObject): JSONObject = patch("/api/v1/schedule/sites/$id", body)
    /** Address search, the address under a pin and the time zone of a point, all from the geo service through Hearth. */
    fun geoSearch(q: String, lat: Double?, lng: Double?): JSONArray =
        get("/api/v1/geo/search?q=${Uri.encode(q)}" + if (lat != null && lng != null) "&lat=$lat&lng=$lng" else "").optJSONArray("results") ?: JSONArray()
    fun geoReverse(lat: Double, lng: Double): String =
        (get("/api/v1/geo/reverse?lat=$lat&lng=$lng").optJSONArray("results") ?: JSONArray()).optJSONObject(0)?.optString("label").orEmpty()
    fun geoTimezone(lat: Double, lng: Double): String = get("/api/v1/geo/timezone?lat=$lat&lng=$lng").optString("timezone")
    /** Where the map style comes from: the geo service's style, pointed back at this server for tiles and fonts. */
    fun geoStyleUrl(): String = store.server + "/api/v1/geo/style.json?base=" + Uri.encode(store.server + "/api/v1/geo")

    fun clockIn(siteId: String, lat: Double?, lng: Double?, accuracy: Double?): JSONObject = post("/api/v1/time-clock/in", fix(siteId, lat, lng, accuracy))
    fun clockOut(siteId: String, lat: Double?, lng: Double?, accuracy: Double?): JSONObject = post("/api/v1/time-clock/out", fix(siteId, lat, lng, accuracy))

    private fun fix(siteId: String, lat: Double?, lng: Double?, accuracy: Double?) = JSONObject().put("site_id", siteId).put("source", "phone").apply {
        if (lat != null && lng != null) { put("lat", lat); put("lng", lng); if (accuracy != null) put("accuracy_m", accuracy) }
    }

    fun calendar(fromIso: String, toIso: String): JSONArray = calendarWith(fromIso, toIso, emptySet()).optJSONArray("events") ?: JSONArray()

    /** The calendar window with the chosen holiday calendars added, and the list of holiday calendars the server offers ("holiday_calendars": key and name). */
    fun calendarWith(fromIso: String, toIso: String, holidays: Set<String>): JSONObject =
        get("/calendar.json?from=${Uri.encode(fromIso)}&to=${Uri.encode(toIso)}" + holidays.joinToString("") { "&holidays=" + Uri.encode(it) })

    /** The one unified chat: the same channels and direct messages the web chat shows, newest activity first. */
    fun channels(): JSONArray = get("/chat/api/channels").optJSONArray("channels") ?: JSONArray()
    fun messages(channelId: String): JSONArray = get("/chat/api/channels/$channelId/messages?limit=60").optJSONArray("messages") ?: JSONArray()
    fun postMessage(channelId: String, body: String, parent: String = ""): JSONObject = post("/chat/api/channels/$channelId/messages", JSONObject().put("body", body).apply { if (parent.isNotEmpty()) put("parent", parent) })
    /** The newest page with where the person had read to: {messages, more, lastRead}. */
    fun messagesPage(channelId: String): JSONObject = get("/chat/api/channels/$channelId/messages?limit=60")
    /** Marks these conversations read; the answer names those that moved. */
    fun markRead(channelIds: List<String>): JSONObject = post("/chat/api/read", JSONObject().put("channels", JSONArray(channelIds)))
    /** Searches one conversation: up to 40 hits, newest first. */
    fun searchIn(channelId: String, q: String): JSONArray = get("/chat/api/search?channel=${Uri.encode(channelId)}&q=${Uri.encode(q)}").optJSONArray("hits") ?: JSONArray()
    /** The replies in one message's thread, oldest first. */
    fun replies(messageId: String): JSONArray = get("/chat/api/messages/$messageId/replies").optJSONArray("messages") ?: JSONArray()
    /** Adds the person's reaction, or takes it back when they already left that one. */
    fun react(messageId: String, emoji: String): JSONObject = post("/chat/api/messages/$messageId/reactions", JSONObject().put("emoji", emoji))
    fun editMessage(messageId: String, body: String): JSONObject = post("/chat/api/messages/$messageId/edit", JSONObject().put("body", body))
    fun deleteMessage(messageId: String): JSONObject = post("/chat/api/messages/$messageId/delete")
    /** The bell: all, mentions or off, for this person on this conversation. */
    fun setNotify(channelId: String, mode: String): JSONObject = post("/chat/api/channels/$channelId/notify", JSONObject().put("mode", mode))
    /** Mutes one conversation until the moment given (ISO 8601), then the person's own bell applies again. */
    fun muteUntil(channelId: String, untilIso: String): JSONObject = post("/chat/api/channels/$channelId/notify", JSONObject().put("mode", "mute").put("until", untilIso))
    fun pin(messageId: String, pinned: Boolean): JSONObject = post("/chat/api/messages/$messageId/pin", JSONObject().put("pinned", pinned))
    fun markUnreadFrom(messageId: String): JSONObject = post("/chat/api/messages/$messageId/unread")
    fun forward(messageId: String, channelId: String): JSONObject = post("/chat/api/messages/$messageId/forward", JSONObject().put("channel", channelId))
    /** Makes a task from the message; the answer has its title and url. */
    fun makeTask(messageId: String): JSONObject = post("/chat/api/messages/$messageId/task")
    /** What a message would start as an event, and who is in its thread: {title, notes, starts, ends, thread:[{id,name}], people:[{id,name}], me}. */
    fun eventDraft(messageId: String): JSONObject = get("/chat/api/messages/$messageId/event")
    /** Makes the event from the message (title, notes, place, starts, ends, allDay, guests); the answer has its id, how many were invited and the calendar url. */
    fun makeEvent(messageId: String, body: JSONObject): JSONObject = post("/chat/api/messages/$messageId/event", body)
    /** What the Files long-press menu may offer for one file: rename, move and share flags, the guests, and the people and folders to pick from. */
    fun fileMenu(id: String): JSONObject = get("/files/menu/$id")
    fun fileRename(id: String, title: String): JSONObject = post("/files/menu/$id/rename", JSONObject().put("title", title))
    fun fileMove(id: String, space: String): JSONObject = post("/files/menu/$id/move", JSONObject().put("space", space))
    fun fileShare(id: String, person: String, level: String, expires: String): JSONObject = post("/files/menu/$id/share", JSONObject().put("person", person).put("level", level).put("expires", expires))
    fun fileUnshare(id: String, person: String): JSONObject = post("/files/menu/$id/unshare", JSONObject().put("person", person))
    /** My chat nickname and the room the server allows for it: {me:{id,real,nickname,name}, admin, max}. */
    fun nicknames(): JSONObject = get("/chat/api/nicknames")
    /** Sets a chat nickname for "me" or for a person id (an admin only); an empty one clears it. */
    fun setNickname(who: String, nickname: String): JSONObject =
        call(req("/chat/api/people/$who/nickname").put(JSONObject().put("nickname", nickname).toString().toRequestBody(json)).build()).let { if (it.isBlank()) JSONObject() else JSONObject(it) }
    /** Everyone a person can name in chat: id, name (the nickname when set), real, nickname, handle. */
    fun chatPeople(): JSONArray = get("/chat/api/people").optJSONArray("people") ?: JSONArray()
    fun serverUrl(): String = store.server

    /** The week's hours: the person's own, or a colleague's when [person] is one the server lists in "people" (it refuses anybody else). */
    fun myTime(person: String = ""): JSONObject = get(if (person.isEmpty()) "/app/time" else "/app/time?person=" + java.net.URLEncoder.encode(person, "UTF-8"))
    fun logTime(minutes: Int, note: String): JSONObject = post("/app/time", JSONObject().put("minutes", minutes).put("note", note))
    fun approvals(): JSONArray = get("/app/approvals").optJSONArray("time") ?: JSONArray()
    fun decide(entry: String, decision: String, note: String = ""): JSONObject = post("/app/approvals/$entry", JSONObject().put("decision", decision).put("note", note))

    /** The person's own open work: tasks and work orders assigned to them. */
    fun myTasks(): JSONArray = get("/api/v1/documents?assignee=me&limit=100").optJSONArray("documents") ?: JSONArray()

    fun shifts(fromIso: String, toIso: String, personId: String): JSONArray =
        get("/api/v1/schedule/shifts?from=${Uri.encode(fromIso)}&to=${Uri.encode(toIso)}&person_id=${Uri.encode(personId)}").optJSONArray("shifts") ?: JSONArray()
    fun respondShift(id: String, confirm: Boolean): JSONObject = post("/api/v1/schedule/shifts/$id/respond", JSONObject().put("confirm", confirm))
    fun shiftRequests(): JSONArray = get("/api/v1/schedule/requests").optJSONArray("requests") ?: JSONArray()
    fun askShiftRequest(kind: String, shiftId: String, comment: String): JSONObject =
        post("/api/v1/schedule/requests", JSONObject().put("kind", kind).put("shift_id", shiftId).put("comment", comment))
    fun timeOff(): JSONObject = get("/app/time-off")
    fun askTimeOff(startsOn: String, endsOn: String, kind: String, reason: String): JSONObject =
        post("/app/time-off", JSONObject().put("starts_on", startsOn).put("ends_on", endsOn).put("kind", kind).put("reason", reason))
    fun decideTimeOff(id: String, approve: Boolean): JSONObject = post("/app/time-off/$id/decide", JSONObject().put("approve", approve))
    fun checklist(docId: String): JSONArray = get("/app/documents/$docId/checklist").optJSONArray("steps") ?: JSONArray()
    /** The forms taking answers, one form with its questions, and one finished set of answers (question id to value). */
    fun forms(): JSONArray = get("/app/forms").optJSONArray("forms") ?: JSONArray()
    fun form(id: String): JSONObject = get("/app/forms/$id")
    fun answerForm(id: String, answers: JSONObject): JSONObject = post("/app/forms/$id/responses", JSONObject().put("answers", answers))
    /** The signed-in person's own training: course, who assigned it, due date, progress percent, status, completion date and certificate link. */
    fun university(): JSONArray = get("/app/university").optJSONArray("assignments") ?: JSONArray()
    fun people(q: String): JSONArray = get("/app/people?q=${Uri.encode(q)}").optJSONArray("people") ?: JSONArray()
    fun search(q: String): JSONArray = get("/api/search?q=${Uri.encode(q)}&size=20").optJSONArray("hits") ?: JSONArray()
    fun contacts(q: String): JSONArray = get("/api/v1/contacts?q=${Uri.encode(q)}").optJSONArray("contacts") ?: JSONArray()
    fun deals(): JSONArray = get("/api/v1/deals").optJSONArray("deals") ?: JSONArray()
    fun pdfs(): JSONArray = get("/api/v1/documents?kind=pdf&limit=100").optJSONArray("documents") ?: JSONArray()
    fun download(path: String, to: java.io.File) {
        http.newCall(req(path).get().build()).execute().use { r ->
            if (!r.isSuccessful) throw ApiError(r.code, "Hearth answered ${r.code}")
            to.outputStream().use { o -> r.body!!.byteStream().copyTo(o) }
        }
    }
    fun uploadPdf(file: java.io.File, title: String): JSONObject {
        val body = okhttp3.MultipartBody.Builder().setType(okhttp3.MultipartBody.FORM).addFormDataPart("title", title)
            .addFormDataPart("file", file.name, file.asRequestBody("application/pdf".toMediaType())).build()
        return JSONObject(call(req("/api/v1/files").post(body).build()))
    }
    /** Puts a new version of a PDF in Files in place, the raw bytes as the body, the way the signed copy replaces the original. */
    fun replacePdf(id: String, bytes: ByteArray): Unit {
        call(req("/api/v1/documents/$id/file").put(bytes.toRequestBody("application/pdf".toMediaType())).build())
    }
    fun uploadPdfBytes(name: String, bytes: ByteArray): JSONObject {
        val body = okhttp3.MultipartBody.Builder().setType(okhttp3.MultipartBody.FORM).addFormDataPart("title", name.removeSuffix(".pdf"))
            .addFormDataPart("file", name, bytes.toRequestBody("application/pdf".toMediaType())).build()
        return JSONObject(call(req("/api/v1/files").post(body).build()))
    }
    /** Notes: the same /notes/api the web page uses, which the device token stands in for. view is notes, reminders, archive or trash. */
    fun notes(view: String, q: String = ""): JSONObject = get("/notes/api?view=$view" + (if (q.isBlank()) "" else "&q=${Uri.encode(q)}"))
    fun noteCreate(body: JSONObject): JSONObject = post("/notes/api", body)
    fun noteAct(id: String, body: JSONObject): JSONObject = post("/notes/api/$id", body)

    /** Sites: the intranet, read on the phone. Editing a site stays on the web. */
    fun siteList(): JSONObject = get("/sites/api")
    fun site(id: String): JSONObject = get("/sites/api/$id?visit=1")
    fun sitePage(id: String, slug: String): JSONObject = get("/sites/api/$id/page/${Uri.encode(slug)}?view=1&comments=1")
    fun siteNews(id: String, scope: String = "site", limit: Int = 30): JSONObject = get("/sites/api/$id/news?scope=$scope&limit=$limit")
    fun sitePart(id: String, part: String, ref: String, kind: String, limit: Int): JSONObject =
        get("/sites/api/$id/part/$part?ref=${Uri.encode(ref)}&kind=${Uri.encode(kind)}&limit=$limit")
    fun siteSearch(id: String, q: String): JSONObject = get("/sites/api/$id/search?q=${Uri.encode(q)}")
    fun siteFollow(id: String, on: Boolean): JSONObject = post("/sites/api/$id", JSONObject().put("follow", on))
    fun sitePageDo(id: String, slug: String, what: String, extra: JSONObject = JSONObject()): JSONObject =
        post("/sites/api/$id/page/${Uri.encode(slug)}/do", extra.put("do", what))
    /** A site's own picture (a hero, a picture block, a news thumbnail), as bytes, for the person's own device token. */
    fun siteImage(id: String, file: String): ByteArray = http.newCall(req("/sites/api/$id/img/$file").get().build()).execute().use { r ->
        if (!r.isSuccessful) throw ApiError(r.code, "Hearth answered ${r.code}")
        r.body!!.bytes()
    }
    fun meetings(): JSONObject = get("/app/meetings")
    fun startMeeting(title: String): JSONObject = post("/app/meetings", JSONObject().put("title", title))
    /** A huddle or a one-on-one call from a conversation (hearth#626): the answer is {id, title, audio}, and the line that rings the other person is left in the conversation. */
    fun startChannelMeeting(channelId: String, call: Boolean): JSONObject = post("/app/meetings", JSONObject().put("channel", channelId).put(if (call) "call" else "huddle", true))
    fun joinMeeting(id: String): JSONObject = post("/app/meetings/$id/join")

    /** Opens (or finds) the direct message with one person and returns its channel id. */
    fun openDm(person: String): String = post("/dm", JSONObject().put("people", JSONArray().put(person))).getString("id")

    fun signOut() { runCatching { post("/app/signout") }; store.signOutLocal() }

    companion object {
        private val rnd = SecureRandom()

        fun newVerifier(): String = ByteArray(48).also { rnd.nextBytes(it) }.let { Base64.encodeToString(it, Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING) }
        fun challenge(verifier: String): String =
            Base64.encodeToString(MessageDigest.getInstance("SHA-256").digest(verifier.toByteArray()), Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING)

        /** What a person typed into the server box, as an address: https is added when they gave none. Null when it is not an address. */
        fun normalize(input: String): String? {
            var s = input.trim().trimEnd('/')
            if (s.isEmpty()) return null
            if (!s.contains("://")) s = "https://$s"
            val u = s.toHttpUrlOrNull() ?: return null
            return u.newBuilder().encodedPath("/").build().toString().trimEnd('/')
        }

        /** Asks the address whether it is a Hearth, the same check the web app's connect page makes. */
        fun probe(client: OkHttpClient, base: String): Boolean = runCatching {
            client.newCall(Request.Builder().url("$base/.well-known/hearth").build()).execute().use { r ->
                r.isSuccessful && JSONObject(r.body?.string().orEmpty()).optString("app") == "hearth"
            }
        }.getOrDefault(false)

        fun loginUrl(base: String, challenge: String, state: String): Uri =
            Uri.parse("$base/app/login").buildUpon().appendQueryParameter("challenge", challenge).appendQueryParameter("state", state).build()

        /** Trades the one-time code for the device token. */
        fun exchange(client: OkHttpClient, base: String, code: String, verifier: String, device: String): String {
            val body = JSONObject().put("code", code).put("verifier", verifier).put("device", device).toString().toRequestBody("application/json".toMediaType())
            client.newCall(Request.Builder().url("$base/app/exchange").post(body).build()).execute().use { r ->
                val text = r.body?.string().orEmpty()
                if (!r.isSuccessful) throw ApiError(r.code, runCatching { JSONObject(text).optString("error") }.getOrNull().orEmpty().ifEmpty { "Sign-in failed" })
                return JSONObject(text).getString("token")
            }
        }
    }
}
