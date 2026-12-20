package ai.embernet.hearth

import android.net.Uri
import android.util.Base64
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.security.MessageDigest
import java.security.SecureRandom
import java.util.concurrent.TimeUnit

class ApiError(val code: Int, message: String) : IOException(message)

/** One Hearth server, and the calls this app makes to it with the phone's device token. */
class Api(private val store: Store) {
    val http: OkHttpClient = OkHttpClient.Builder().connectTimeout(15, TimeUnit.SECONDS).readTimeout(30, TimeUnit.SECONDS).build()
    private val json = "application/json; charset=utf-8".toMediaType()

    private fun req(path: String): Request.Builder =
        Request.Builder().url(store.server + path).header("Authorization", "Bearer ${store.token}").header("Accept", "application/json")

    private fun call(r: Request): String = http.newCall(r).execute().use { resp ->
        val body = resp.body?.string().orEmpty()
        if (resp.code == 401) { store.signOutLocal(); throw ApiError(401, "Signed out. Sign in again.") }
        if (!resp.isSuccessful) throw ApiError(resp.code, runCatching { JSONObject(body).optString("error") }.getOrNull().orEmpty().ifEmpty { "Hearth answered ${resp.code}" })
        body
    }

    fun get(path: String): JSONObject = JSONObject(call(req(path).get().build()))
    fun post(path: String, body: JSONObject = JSONObject()): JSONObject =
        call(req(path).post(body.toString().toRequestBody(json)).build()).let { if (it.isBlank()) JSONObject() else JSONObject(it) }

    fun whoami(): JSONObject = get("/api/v1/whoami")
    fun clockNow(): JSONObject = get("/api/v1/time-clock/now")
    fun sites(): JSONArray = get("/api/v1/schedule/sites").optJSONArray("sites") ?: JSONArray()

    fun clockIn(siteId: String, lat: Double?, lng: Double?, accuracy: Double?): JSONObject = post("/api/v1/time-clock/in", fix(siteId, lat, lng, accuracy))
    fun clockOut(siteId: String, lat: Double?, lng: Double?, accuracy: Double?): JSONObject = post("/api/v1/time-clock/out", fix(siteId, lat, lng, accuracy))

    private fun fix(siteId: String, lat: Double?, lng: Double?, accuracy: Double?) = JSONObject().put("site_id", siteId).put("source", "phone").apply {
        if (lat != null && lng != null) { put("lat", lat); put("lng", lng); if (accuracy != null) put("accuracy_m", accuracy) }
    }

    fun calendar(fromIso: String, toIso: String): JSONArray =
        get("/calendar.json?from=${Uri.encode(fromIso)}&to=${Uri.encode(toIso)}").optJSONArray("events") ?: JSONArray()

    /** The one unified chat: the same channels and direct messages the web chat shows, newest activity first. */
    fun channels(): JSONArray = get("/chat/api/channels").optJSONArray("channels") ?: JSONArray()
    fun messages(channelId: String): JSONArray = get("/chat/api/channels/$channelId/messages?limit=60").optJSONArray("messages") ?: JSONArray()
    fun postMessage(channelId: String, body: String): JSONObject = post("/chat/api/channels/$channelId/messages", JSONObject().put("body", body))

    fun myTime(): JSONObject = get("/app/time")
    fun logTime(minutes: Int, note: String): JSONObject = post("/app/time", JSONObject().put("minutes", minutes).put("note", note))
    fun approvals(): JSONArray = get("/app/approvals").optJSONArray("time") ?: JSONArray()
    fun decide(entry: String, decision: String, note: String = ""): JSONObject = post("/app/approvals/$entry", JSONObject().put("decision", decision).put("note", note))

    /** The person's own open work: tasks and work orders assigned to them. */
    fun myTasks(): JSONArray = get("/api/v1/documents?assignee=me&limit=100").optJSONArray("documents") ?: JSONArray()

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
