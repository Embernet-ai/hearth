package ai.embernet.hearth

import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.activity.ComponentActivity
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items as gridItems
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.io.IOException
import java.util.UUID

private fun JSONArray.objs(): List<JSONObject> = (0 until length()).map { getJSONObject(it) }
private fun JSONArray?.strings(): List<String> = if (this == null) emptyList() else (0 until length()).map { getString(it) }
private fun JSONObject.str(k: String): String = if (isNull(k)) "" else optString(k)

private fun tint(color: String): Color = when (color) {
    "red" -> Color(0xFF5C2B29); "orange" -> Color(0xFF614A19); "yellow" -> Color(0xFF635D19); "green" -> Color(0xFF345920); "teal" -> Color(0xFF16504B)
    "blue" -> Color(0xFF2D555E); "purple" -> Color(0xFF42275E); "pink" -> Color(0xFF5B2245); "gray" -> Color(0xFF3C3F43); else -> Color.Transparent
}

/**
 * Notes kept on the phone and sent when there is a signal. Every note the phone has seen is kept in a file; a change made with no signal is applied to
 * that copy at once and kept as a pending request, and the pending requests are sent in order the next time a call reaches the server. A note written
 * offline has a local id until the server gives it its own. Nothing is lost to a dropped connection, and nothing the server refuses is kept waiting.
 */
class NotesStore(ctx: Context, private val api: Api) {
    private val known = File(ctx.filesDir, "notes-known.json")
    private val pending = File(ctx.filesDir, "notes-pending.json")

    @Synchronized private fun readArr(f: File): JSONArray = runCatching { JSONArray(f.readText()) }.getOrDefault(JSONArray())
    @Synchronized private fun writeArr(f: File, a: JSONArray) { f.writeText(a.toString()) }

    val waiting: Int @Synchronized get() = readArr(pending).length()

    @Synchronized private fun all(): MutableMap<String, JSONObject> = LinkedHashMap<String, JSONObject>().also { m -> readArr(known).objs().forEach { m[it.getString("id")] = it } }
    @Synchronized private fun save(m: Map<String, JSONObject>) { writeArr(known, JSONArray(m.values.toList())) }

    private fun matches(n: JSONObject, view: String): Boolean {
        val archived = n.str("archived_at").isNotEmpty(); val trashed = n.str("deleted_at").isNotEmpty()
        return when (view) {
            "archive" -> archived && !trashed
            "trash" -> trashed
            "reminders" -> n.str("reminder_at").isNotEmpty() && !archived && !trashed
            else -> !archived && !trashed
        }
    }

    /** Applies a change to the phone's copy the way the server will. */
    private fun applyLocal(n: JSONObject, body: JSONObject) {
        val now = java.time.Instant.now().toString()
        when (body.optString("do")) {
            "pin" -> n.put("pinned", true); "unpin" -> n.put("pinned", false)
            "archive" -> { n.put("archived_at", now); n.put("deleted_at", JSONObject.NULL) }
            "restore" -> n.put("archived_at", JSONObject.NULL)
            "trash" -> { n.put("deleted_at", now); n.put("pinned", false) }
            "untrash" -> n.put("deleted_at", JSONObject.NULL)
            "reminder" -> { n.put("reminder_at", body.optString("reminder").ifEmpty { JSONObject.NULL }); n.put("repeat", body.optString("repeat")) }
            "save" -> { for (k in listOf("kind", "title", "body", "color")) if (body.has(k)) n.put(k, body.get(k)); if (body.has("labels")) n.put("labels", body.get("labels")) }
        }
        n.put("updated_at", now)
    }

    /** What the phone can show for a view: the server's answer when it can be reached, the phone's own copy when it cannot. Returns the notes and whether they are the phone's copy. */
    fun list(view: String, q: String): Pair<List<JSONObject>, Boolean> {
        var offline = false
        runCatching { flush() }
        if (waiting == 0) {
            try {
                val fresh = api.notes(view, q).getJSONArray("notes").objs()
                if (q.isBlank()) {
                    val m = all()
                    m.entries.removeAll { matches(it.value, view) && it.value.optString("role", "owner") == "owner" && !it.key.startsWith("local-") }
                    fresh.forEach { m[it.getString("id")] = it }
                    save(m)
                }
                return fresh to false
            } catch (e: ApiError) { throw e } catch (e: IOException) { offline = true }
        } else offline = true
        val rows = all().values.filter { matches(it, view) && (q.isBlank() || (it.str("title") + " " + it.str("body")).contains(q, ignoreCase = true)) }
        return rows.sortedWith(compareByDescending<JSONObject> { it.optBoolean("pinned") }.thenByDescending { it.str("updated_at") }) to offline
    }

    fun create(body: JSONObject) {
        try { api.noteCreate(body); return } catch (e: ApiError) { throw e } catch (e: IOException) { /* kept below */ }
        val id = "local-" + UUID.randomUUID()
        val n = JSONObject(body.toString()).put("id", id).put("role", "owner").put("pinned", false).put("files", JSONArray()).put("updated_at", java.time.Instant.now().toString())
        if (!n.has("labels")) n.put("labels", JSONArray())
        val m = all(); m[id] = n; save(m)
        writeArr(pending, readArr(pending).put(JSONObject().put("kind", "create").put("id", id).put("body", body)))
    }

    fun act(id: String, body: JSONObject) {
        val m = all()
        m[id]?.let { applyLocal(it, body); save(m) }
        if (!id.startsWith("local-")) {
            try { api.noteAct(id, body); return } catch (e: ApiError) { throw e } catch (e: IOException) { /* kept below */ }
        } else {
            // a note not yet sent: the change goes into the note that will be made
            val q = readArr(pending)
            for (i in 0 until q.length()) {
                val op = q.getJSONObject(i)
                if (op.getString("kind") == "create" && op.getString("id") == id) {
                    val b = op.getJSONObject("body")
                    when (body.optString("do")) { "save" -> for (k in listOf("kind", "title", "body", "color", "labels")) if (body.has(k)) b.put(k, body.get(k)); "trash" -> { m.remove(id); save(m); q.remove(i); writeArr(pending, q) } }
                    writeArr(pending, q)
                    return
                }
            }
            return
        }
        writeArr(pending, readArr(pending).put(JSONObject().put("kind", "act").put("id", id).put("body", body)))
    }

    /** Sends what is waiting, in order. Stops at the first request the network cannot carry; drops one the server refuses. */
    @Synchronized fun flush() {
        val q = readArr(pending)
        if (q.length() == 0) return
        val keep = JSONArray()
        var stopped = false
        val m = all()
        for (i in 0 until q.length()) {
            val op = q.getJSONObject(i)
            if (stopped) { keep.put(op); continue }
            try {
                if (op.getString("kind") == "create") {
                    val made = api.noteCreate(op.getJSONObject("body"))
                    m.remove(op.getString("id")); made.optString("id").takeIf { it.isNotEmpty() }?.let { m[it] = made }
                } else api.noteAct(op.getString("id"), op.getJSONObject("body"))
            } catch (e: ApiError) { if (e.code in 500..599 || e.code == 401) { stopped = true; keep.put(op) } }
            catch (e: IOException) { stopped = true; keep.put(op) }
        }
        save(m); writeArr(pending, keep)
    }
}

/** A site's picture, fetched with the device token. */
@Composable
private fun SiteImage(api: Api, site: String, file: String, modifier: Modifier = Modifier) {
    var bmp by remember(site, file) { mutableStateOf<android.graphics.Bitmap?>(null) }
    LaunchedEffect(site, file) {
        bmp = runCatching { withContext(Dispatchers.IO) { api.siteImage(site, file).let { android.graphics.BitmapFactory.decodeByteArray(it, 0, it.size) } } }.getOrNull()
    }
    bmp?.let { androidx.compose.foundation.Image(it.asImageBitmap(), null, modifier, contentScale = ContentScale.Crop) }
}

private val reminderPresets = listOf("In 1 hour" to 1L, "Tomorrow morning" to 24L, "In a week" to 168L)

@Composable
fun NotesTab(act: ComponentActivity, api: Api) {
    val scope = rememberCoroutineScope()
    val store = remember { NotesStore(act, api) }
    var view by remember { mutableStateOf("notes") }
    var grid by remember { mutableStateOf(true) }
    var q by remember { mutableStateOf("") }
    var notes by remember { mutableStateOf(listOf<JSONObject>()) }
    var offline by remember { mutableStateOf(false) }
    var msg by remember { mutableStateOf("") }
    var tick by remember { mutableStateOf(0) }
    var editing by remember { mutableStateOf<JSONObject?>(null) }
    var composing by remember { mutableStateOf(false) }

    LaunchedEffect(view, q, tick) {
        runCatching { withContext(Dispatchers.IO) { store.list(view, q) } }.onSuccess { notes = it.first; offline = it.second; msg = "" }.onFailure { msg = it.message ?: "Could not load" }
    }
    fun run(block: () -> Unit) = scope.launch { runCatching { withContext(Dispatchers.IO) { block() } }.onFailure { msg = it.message ?: "That did not work" }; tick++ }

    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            listOf("notes" to "Notes", "reminders" to "Reminders", "archive" to "Archive", "trash" to "Trash").forEach { (k, l) ->
                if (view == k) Button(onClick = {}) { Text(l) } else OutlinedButton(onClick = { view = k }) { Text(l) }
            }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            OutlinedTextField(q, { q = it }, label = { Text("Search your notes") }, singleLine = true, modifier = Modifier.weight(1f))
            OutlinedButton(onClick = { grid = !grid }) { Text(if (grid) "List" else "Grid") }
        }
        if (offline || store.waiting > 0) Text("No signal, or changes waiting: ${store.waiting} to send. What you write is kept on this phone and sent when Hearth can be reached.", color = MaterialTheme.colorScheme.tertiary)
        if (msg.isNotEmpty()) Text(msg, color = MaterialTheme.colorScheme.error)
        if (view == "notes") OutlinedButton(onClick = { composing = true }, modifier = Modifier.fillMaxWidth()) { Text("Take a note...") }
        if (notes.isEmpty()) Text(when (view) { "trash" -> "The trash is empty."; "archive" -> "Nothing is archived."; "reminders" -> "No reminders."; else -> "Notes you write show up here." })
        LazyVerticalGrid(GridCells.Adaptive(if (grid) 170.dp else 600.dp), verticalArrangement = Arrangement.spacedBy(8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            gridItems(notes, key = { it.getString("id") }) { n ->
                val id = n.getString("id")
                val role = n.optString("role", "owner")
                Card(Modifier.fillMaxWidth().clickable { editing = n }, colors = CardDefaults.cardColors(containerColor = tint(n.str("color")).takeIf { it != Color.Transparent } ?: MaterialTheme.colorScheme.surfaceVariant)) {
                    Column(Modifier.padding(10.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        if (n.str("title").isNotEmpty()) Text(n.str("title"), style = MaterialTheme.typography.titleMedium)
                        if (n.str("kind") == "list") {
                            NoteLogic.ordered(NoteLogic.parse(n.str("body"))).forEach { (i, it) ->
                                Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                                    Checkbox(it.done, enabled = role != "view" && view != "trash", onCheckedChange = { _ -> run { store.act(id, JSONObject().put("do", "save").put("kind", "list").put("title", n.str("title")).put("body", NoteLogic.tick(n.str("body"), i)).put("color", n.str("color")).put("labels", n.optJSONArray("labels") ?: JSONArray())) } })
                                    Text(it.text, textDecoration = if (it.done) androidx.compose.ui.text.style.TextDecoration.LineThrough else null)
                                }
                            }
                        } else Text(n.str("body"), maxLines = 12)
                        val chips = n.optJSONArray("labels").strings() + listOfNotNull(n.str("reminder_at").takeIf { it.isNotEmpty() }?.let { "Reminder " + it.take(16).replace('T', ' ') + (if (n.str("repeat").isNotEmpty()) " (" + n.str("repeat") + ")" else "") },
                            if (role != "owner") n.str("owner_name") + (if (role == "edit") ", you edit" else ", you read") else if (n.optInt("sharing") > 0) "Shared with ${n.optInt("sharing")}" else null)
                        if (chips.isNotEmpty()) Text(chips.joinToString("  "), style = MaterialTheme.typography.bodySmall)
                        Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                            if (view == "archive") TextButton(onClick = { run { store.act(id, JSONObject().put("do", "restore")) } }) { Text("Restore") }
                            else if (view == "trash") TextButton(onClick = { run { store.act(id, JSONObject().put("do", "untrash")) } }) { Text("Restore") }
                            else if (role == "owner") {
                                TextButton(onClick = { run { store.act(id, JSONObject().put("do", if (n.optBoolean("pinned")) "unpin" else "pin")) } }) { Text(if (n.optBoolean("pinned")) "Unpin" else "Pin") }
                                TextButton(onClick = { run { store.act(id, JSONObject().put("do", "archive")) } }) { Text("Archive") }
                                TextButton(onClick = { run { store.act(id, JSONObject().put("do", "trash")) } }) { Text("Trash") }
                            }
                        }
                    }
                }
            }
        }
    }
    if (composing) NoteEditor(null, onClose = { composing = false }) { body, _ -> composing = false; run { store.create(body) } }
    editing?.let { n ->
        val role = n.optString("role", "owner")
        NoteEditor(n, onClose = { editing = null }, readOnly = role == "view") { body, reminder ->
            editing = null
            run {
                if (n.optString("role", "owner") != "view") store.act(n.getString("id"), body.put("do", "save"))
                if (reminder != null && role == "owner") store.act(n.getString("id"), JSONObject().put("do", "reminder").put("reminder", reminder.first).put("repeat", reminder.second))
            }
        }
    }
}

/** Writing or changing one note: title, words or checklist items, a color, labels, and a reminder. A note shared to read opens read only. */
@Composable
private fun NoteEditor(n: JSONObject?, onClose: () -> Unit, readOnly: Boolean = false, onSave: (JSONObject, Pair<String, String>?) -> Unit) {
    var title by remember { mutableStateOf(n?.str("title").orEmpty()) }
    var kind by remember { mutableStateOf(n?.str("kind")?.ifEmpty { "text" } ?: "text") }
    var body by remember { mutableStateOf(if (n?.str("kind") == "list") "" else n?.str("body").orEmpty()) }
    val items = remember { mutableStateListOf<NoteItem>().also { l -> if (n?.str("kind") == "list") l.addAll(NoteLogic.parse(n.str("body"))) } }
    var color by remember { mutableStateOf(n?.str("color").orEmpty()) }
    var labels by remember { mutableStateOf(n?.optJSONArray("labels").strings().joinToString(", ")) }
    var reminder by remember { mutableStateOf<Pair<String, String>?>(null) }
    var repeat by remember { mutableStateOf(n?.str("repeat").orEmpty()) }
    val owner = n == null || n.optString("role", "owner") == "owner"
    AlertDialog(onDismissRequest = onClose, title = { Text(if (n == null) "New note" else if (readOnly) "Shared with you" else "Edit note") }, text = {
        Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            OutlinedTextField(title, { title = it }, label = { Text("Title") }, enabled = !readOnly, modifier = Modifier.fillMaxWidth())
            if (kind == "list") {
                items.forEachIndexed { i, it ->
                    Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                        Checkbox(it.done, enabled = !readOnly, onCheckedChange = { c -> items[i] = it.copy(done = c) })
                        OutlinedTextField(it.text, { t -> items[i] = it.copy(text = t) }, enabled = !readOnly, singleLine = true, modifier = Modifier.weight(1f))
                        if (!readOnly) TextButton(onClick = { items.removeAt(i) }) { Text("x") }
                    }
                }
                if (!readOnly) TextButton(onClick = { items.add(NoteItem(false, "")) }) { Text("Add item") }
            } else OutlinedTextField(body, { body = it }, label = { Text("Note") }, enabled = !readOnly, minLines = 4, modifier = Modifier.fillMaxWidth())
            if (owner && !readOnly) {
                Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                    Checkbox(kind == "list", onCheckedChange = { on ->
                        if (on) { kind = "list"; items.clear(); items.addAll(NoteLogic.parse(body.lines().filter { it.isNotBlank() }.joinToString("\n") { if (it.startsWith("[")) it else "[ ] $it" }).ifEmpty { listOf(NoteItem(false, "")) }) }
                        else { kind = "text"; body = items.filter { it.text.isNotBlank() }.joinToString("\n") { it.text } }
                    }); Text("Checklist")
                }
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    NoteLogic.colors.forEach { c ->
                        Box(Modifier.size(28.dp).clip(CircleShape).background(tint(c).takeIf { it != Color.Transparent } ?: Color.Gray).clickable { color = c })
                    }
                }
                OutlinedTextField(labels, { labels = it }, label = { Text("Labels, separated by commas") }, modifier = Modifier.fillMaxWidth())
                Text("Remind me" + (reminder?.let { ": " + it.first.take(16).replace('T', ' ') } ?: ""))
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    reminderPresets.forEach { (l, h) -> OutlinedButton(onClick = { reminder = java.time.Instant.now().plusSeconds(h * 3600).toString() to repeat }) { Text(l) } }
                }
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    listOf("" to "Once", "daily" to "Daily", "weekly" to "Weekly", "monthly" to "Monthly").forEach { (k, l) ->
                        if (repeat == k) Button(onClick = {}) { Text(l) } else OutlinedButton(onClick = { repeat = k; reminder = reminder?.copy(second = k) }) { Text(l) }
                    }
                    if (n?.str("reminder_at").orEmpty().isNotEmpty() || reminder != null) TextButton(onClick = { reminder = "" to "" }) { Text("Clear") }
                }
            }
        }
    }, confirmButton = {
        if (!readOnly) TextButton(onClick = {
            val text = if (kind == "list") NoteLogic.join(items) else body
            if (title.isBlank() && text.isBlank()) { onClose(); return@TextButton }
            val o = JSONObject().put("kind", kind).put("title", title).put("body", text).put("color", color)
                .put("labels", JSONArray(labels.split(',').map { it.trim() }.filter { it.isNotEmpty() }))
            if (n == null && reminder != null && reminder!!.first.isNotEmpty()) o.put("reminder", reminder!!.first).put("repeat", reminder!!.second)
            onSave(o, if (n != null) reminder else null)
        }) { Text("Save") }
    }, dismissButton = { TextButton(onClick = onClose) { Text("Close") } })
}

// ---- Sites -----------------------------------------------------------------------------------------------------------------------------------

/**
 * Sites on the phone: the sites you follow and the rest you can read, the company news, and any page of a site with every block and web part drawn: headings,
 * text, pictures, buttons, banners, call-outs, quick links, news, a document library, a list, events, people and recent documents. A PDF in a library opens
 * in the app's own viewer; other documents and lists open in Hearth. Editing a site stays on the web.
 */
@Composable
fun SitesTab(act: ComponentActivity, api: Api, server: String) {
    var open by remember { mutableStateOf<String?>(null) }
    val id = open
    if (id == null) {
        SitesList(api) { open = it }
    } else {
        androidx.activity.compose.BackHandler { open = null }
        SiteReader(act, api, server, id)
    }
}

@Composable
private fun SitesList(api: Api, openSite: (String) -> Unit) {
    val scope = rememberCoroutineScope()
    var data by remember { mutableStateOf<JSONObject?>(null) }
    var err by remember { mutableStateOf("") }
    var tick by remember { mutableStateOf(0) }
    LaunchedEffect(tick) { runCatching { withContext(Dispatchers.IO) { api.siteList() } }.onSuccess { data = it; err = "" }.onFailure { err = it.message ?: "Could not load" } }
    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Text("Sites", style = MaterialTheme.typography.titleLarge)
        if (err.isNotEmpty()) Text(err, color = MaterialTheme.colorScheme.error)
        OutlinedButton(onClick = { tick++ }) { Text("Refresh") }
        val sites = data?.optJSONArray("sites")?.objs().orEmpty()
        val news = data?.optJSONArray("news")?.objs().orEmpty()
        LazyColumn(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            if (news.isNotEmpty()) {
                item { Text("News", style = MaterialTheme.typography.titleMedium) }
                items(news) { n -> Card(Modifier.fillMaxWidth().clickable { openSite(n.getString("site_id")) }) { Column(Modifier.padding(10.dp)) { Text(n.str("title"), style = MaterialTheme.typography.titleSmall); Text(n.str("summary")); Text(n.str("site_title") + "  " + n.str("published_at").take(10), style = MaterialTheme.typography.bodySmall) } } }
            }
            val following = sites.filter { it.optBoolean("following") }
            if (following.isNotEmpty()) { item { Text("Following", style = MaterialTheme.typography.titleMedium) }; items(following) { s -> SiteCard(s, openSite) { on -> scope.launch { runCatching { withContext(Dispatchers.IO) { api.siteFollow(s.getString("id"), on) } }; tick++ } } } }
            item { Text("All sites", style = MaterialTheme.typography.titleMedium) }
            if (sites.isEmpty()) item { Text("No sites yet.") }
            items(sites) { s -> SiteCard(s, openSite) { on -> scope.launch { runCatching { withContext(Dispatchers.IO) { api.siteFollow(s.getString("id"), on) } }; tick++ } } }
        }
    }
}

@Composable
private fun SiteCard(s: JSONObject, open: (String) -> Unit, follow: (Boolean) -> Unit) {
    Card(Modifier.fillMaxWidth().clickable { open(s.getString("id")) }) {
        Row(Modifier.padding(10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(s.str("title"), style = MaterialTheme.typography.titleSmall)
                Text((if (s.str("kind") == "team") "Team site" else "Communication site") + (if (s.str("space_name").isNotEmpty()) ", " + s.str("space_name") else ""), style = MaterialTheme.typography.bodySmall)
                if (s.str("description").isNotEmpty()) Text(s.str("description"))
            }
            val on = s.optBoolean("following")
            OutlinedButton(onClick = { follow(!on) }) { Text(if (on) "Following" else "Follow") }
        }
    }
}

@Composable
private fun SiteReader(act: ComponentActivity, api: Api, server: String, id: String) {
    val scope = rememberCoroutineScope()
    var site by remember { mutableStateOf<JSONObject?>(null) }
    var slug by remember { mutableStateOf("home") }
    var page by remember { mutableStateOf<JSONObject?>(null) }
    var comments by remember { mutableStateOf(listOf<JSONObject>()) }
    var newsMode by remember { mutableStateOf(false) }
    var news by remember { mutableStateOf(listOf<JSONObject>()) }
    var err by remember { mutableStateOf("") }
    var pdf by remember { mutableStateOf<Pair<String, ByteArray>?>(null) }
    var typed by remember { mutableStateOf("") }
    var tick by remember { mutableStateOf(0) }
    LaunchedEffect(id) { runCatching { withContext(Dispatchers.IO) { api.site(id) } }.onSuccess { site = it }.onFailure { err = it.message ?: "Could not load" } }
    LaunchedEffect(id, slug, newsMode, tick) {
        runCatching {
            withContext(Dispatchers.IO) {
                if (newsMode) { news = api.siteNews(id).getJSONArray("news").objs(); null } else api.sitePage(id, slug)
            }
        }.onSuccess { r -> if (r != null) { page = r.getJSONObject("page"); comments = r.optJSONArray("comments")?.objs().orEmpty() }; err = "" }.onFailure { err = it.message ?: "Could not load"; page = null }
    }
    fun openPath(path: String) { act.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(server + path))) }
    fun go(u: String) {
        when {
            u.startsWith("/") -> openPath(u)
            u.contains("://") || u.startsWith("mailto:") -> act.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(u)))
            u.isNotEmpty() -> { slug = u; newsMode = false }
        }
    }
    pdf?.let { (name, bytes) ->
        androidx.activity.compose.BackHandler { pdf = null }
        ai.embernet.pdftools.PdfViewer(name = name, bytes = bytes, actions = emptyList(), onBack = { pdf = null }, onMessage = { err = it })
        return
    }
    val s = site
    Column(Modifier.padding(12.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (s == null) { Text(err.ifEmpty { "Loading..." }); return@Column }
        Text(s.str("title"), style = MaterialTheme.typography.titleLarge)
        val pages = s.optJSONArray("pages")?.objs().orEmpty().filter { it.str("kind") == "page" && it.str("status") == "published" }
        val navItems = s.optJSONArray("nav")?.objs().orEmpty()
        androidx.compose.foundation.lazy.LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            val links = if (navItems.isNotEmpty()) navItems.map { it.str("label") to it.str("url") } else pages.map { it.str("title") to it.str("slug") }
            items(links) { (l, u) -> if (!newsMode && u == slug) Button(onClick = {}) { Text(l) } else OutlinedButton(onClick = { go(u) }) { Text(l) } }
            item { if (newsMode) Button(onClick = {}) { Text("News") } else OutlinedButton(onClick = { newsMode = true }) { Text("News") } }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
            OutlinedTextField(typed, { typed = it }, label = { Text("Search this site") }, singleLine = true, modifier = Modifier.weight(1f))
        }
        if (typed.length >= 2) SearchHits(api, id, typed) { sl -> slug = sl; newsMode = false; typed = "" }
        if (err.isNotEmpty()) Text(err, color = MaterialTheme.colorScheme.error)
        if (newsMode) {
            if (news.isEmpty()) Text("No news yet.")
            news.forEach { n -> Card(Modifier.fillMaxWidth().clickable { slug = n.str("slug"); newsMode = false }) { Column(Modifier.padding(10.dp)) { Text(n.str("title"), style = MaterialTheme.typography.titleSmall); Text(n.str("summary")); Text(n.str("author") + "  " + n.str("published_at").take(10), style = MaterialTheme.typography.bodySmall) } } }
        } else page?.let { p ->
            if (p.str("kind") == "news") { Text(p.str("title"), style = MaterialTheme.typography.headlineSmall); Text(p.str("author") + "  " + p.str("published_at").take(10), style = MaterialTheme.typography.bodySmall) }
            Blocks(api, id, p.optJSONArray("blocks")?.objs().orEmpty(), ::go) { path, title -> if (title != null) { scope.launch { runCatching { withContext(Dispatchers.IO) { val f = File(act.cacheDir, "site.pdf"); api.download(path, f); f.readBytes().also { f.delete() } } }.onSuccess { pdf = title to it }.onFailure { err = it.message ?: "Could not open it" } } } else openPath(path) }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                val liked = p.optBoolean("liked")
                OutlinedButton(onClick = { scope.launch { runCatching { withContext(Dispatchers.IO) { api.sitePageDo(id, slug, if (liked) "unlike" else "like") } }; tick++ } }) { Text((if (liked) "Liked" else "Like") + " (${p.optInt("likes")})") }
                Text("${p.optInt("views")} views", style = MaterialTheme.typography.bodySmall)
            }
            Text("Comments (${comments.size})", style = MaterialTheme.typography.titleSmall)
            comments.forEach { c -> Column { Text(c.str("author") + "  " + c.str("created_at").take(16).replace('T', ' '), style = MaterialTheme.typography.bodySmall); Text(c.str("body")) } }
            var say by remember(slug) { mutableStateOf("") }
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                OutlinedTextField(say, { say = it }, label = { Text("Write a comment") }, modifier = Modifier.weight(1f))
                Button(enabled = say.isNotBlank(), onClick = { val b = say; say = ""; scope.launch { runCatching { withContext(Dispatchers.IO) { api.sitePageDo(id, slug, "comment", JSONObject().put("body", b)) } }; tick++ } }) { Text("Post") }
            }
        }
        if (s.str("footer").isNotEmpty()) Text(s.str("footer"), style = MaterialTheme.typography.bodySmall)
    }
}

@Composable
private fun SearchHits(api: Api, id: String, q: String, pick: (String) -> Unit) {
    var hits by remember { mutableStateOf(listOf<JSONObject>()) }
    LaunchedEffect(q) { kotlinx.coroutines.delay(300); hits = runCatching { withContext(Dispatchers.IO) { api.siteSearch(id, q).getJSONArray("hits").objs() } }.getOrDefault(emptyList()) }
    Column { hits.forEach { h -> TextButton(onClick = { pick(h.str("slug")) }) { Text(h.str("title") + "  " + h.str("snippet").take(60)) } }; if (hits.isEmpty()) Text("Nothing on this site matches.", style = MaterialTheme.typography.bodySmall) }
}

/** The blocks of a page. onOpen opens a path in Hearth; a title with it asks for the app's own PDF viewer. */
@Composable
private fun Blocks(api: Api, site: String, blocks: List<JSONObject>, go: (String) -> Unit, open: (String, String?) -> Unit) {
    blocks.forEach { b ->
        when (b.str("type")) {
            "heading" -> Text(b.str("text"), style = when (b.optInt("level")) { 1 -> MaterialTheme.typography.headlineMedium; 3 -> MaterialTheme.typography.titleMedium; else -> MaterialTheme.typography.titleLarge })
            "text" -> Text(b.str("text"))
            "richtext" -> Text(androidx.core.text.HtmlCompat.fromHtml(b.str("html"), androidx.core.text.HtmlCompat.FROM_HTML_MODE_COMPACT).toString().trim())
            "image" -> if (b.str("file").isNotEmpty()) SiteImage(api, site, b.str("file"), Modifier.fillMaxWidth().size(200.dp))
            "button" -> Button(onClick = { go(b.str("url")) }) { Text(b.str("label")) }
            "divider" -> androidx.compose.material3.HorizontalDivider()
            "spacer" -> Box(Modifier.size((b.optInt("size", 2) * 8).dp))
            "video" -> OutlinedButton(onClick = { go(b.str("url")) }) { Text("Watch the video") }
            "hero" -> Card(Modifier.fillMaxWidth()) {
                Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    if (b.str("file").isNotEmpty()) SiteImage(api, site, b.str("file"), Modifier.fillMaxWidth().size(140.dp))
                    Text(b.str("title"), style = MaterialTheme.typography.headlineSmall); if (b.str("text").isNotEmpty()) Text(b.str("text"))
                    if (b.str("url").isNotEmpty()) Button(onClick = { go(b.str("url")) }) { Text(b.str("label").ifEmpty { "Open" }) }
                }
            }
            "callout" -> Card(Modifier.fillMaxWidth()) { Column(Modifier.padding(12.dp)) { if (b.str("title").isNotEmpty()) Text(b.str("title"), style = MaterialTheme.typography.titleSmall); Text(b.str("text")); if (b.str("url").isNotEmpty()) TextButton(onClick = { go(b.str("url")) }) { Text(b.str("label").ifEmpty { "Open" }) } } }
            "quicklinks" -> Column { if (b.str("title").isNotEmpty()) Text(b.str("title"), style = MaterialTheme.typography.titleSmall); b.optJSONArray("links")?.objs().orEmpty().forEach { l -> TextButton(onClick = { go(l.str("url")) }) { Text(l.str("label")) } } }
            "gallery" -> Column { b.optJSONArray("files").strings().forEach { SiteImage(api, site, it, Modifier.fillMaxWidth().size(160.dp)) } }
            "countdown" -> Column { Text(b.str("title"), style = MaterialTheme.typography.titleSmall); Text(b.str("until").replace('T', ' ')) }
            "columns" -> b.optJSONArray("cols")?.let { cols -> (0 until cols.length()).forEach { Blocks(api, site, cols.getJSONArray(it).objs(), go, open) } }
            "news", "library", "list", "events", "people", "recent" -> WebPart(api, site, b, go, open)
        }
    }
}

@Composable
private fun WebPart(api: Api, site: String, b: JSONObject, go: (String) -> Unit, open: (String, String?) -> Unit) {
    var items by remember(b.toString()) { mutableStateOf<List<JSONObject>?>(null) }
    var more by remember(b.toString()) { mutableStateOf("") }
    val type = b.str("type")
    LaunchedEffect(b.toString()) {
        runCatching {
            withContext(Dispatchers.IO) {
                if (type == "news") api.siteNews(site, b.str("scope").ifEmpty { "site" }, b.optInt("limit", 5)).getJSONArray("news").objs() to ""
                else api.sitePart(site, type, b.str("ref"), b.str("kind"), b.optInt("limit", 5)).let { it.getJSONArray("items").objs() to it.str("more") }
            }
        }.onSuccess { items = it.first; more = it.second }.onFailure { items = emptyList() }
    }
    Card(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(10.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(b.str("title").ifEmpty { type.replaceFirstChar { it.uppercase() } }, style = MaterialTheme.typography.titleSmall)
            val list = items
            if (list == null) Text("Loading...") else if (list.isEmpty()) Text("Nothing here yet.")
            list?.forEach { x ->
                when (type) {
                    "news" -> TextButton(onClick = { go("/sites/${x.str("site_id")}?page=${x.str("slug")}") }) { Text(x.str("title") + "  " + x.str("site_title")) }
                    "people" -> Text(x.str("title") + "  " + x.str("role"))
                    "events" -> Text(x.str("title") + "  " + x.str("updated").take(16).replace('T', ' ') + (if (x.str("place").isNotEmpty()) "  " + x.str("place") else ""))
                    else -> TextButton(onClick = {
                        val href = x.str("href")
                        if (href.startsWith("/pdf/")) open("/api/v1/documents/" + href.removePrefix("/pdf/").substringBefore('?') + "/file", x.str("title") + ".pdf") else open(href, null)
                    }) { Text(x.str("title") + (if (x.str("status").isNotEmpty()) "  " + x.str("status") else "") + (if (x.str("due").isNotEmpty()) "  due " + x.str("due") else "")) }
                }
            }
            if (more.isNotEmpty() && type != "people") TextButton(onClick = { open(more, null) }) { Text("See all") }
        }
    }
}
