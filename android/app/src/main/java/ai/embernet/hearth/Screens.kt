package ai.embernet.hearth

import android.content.Intent
import android.net.Uri
import androidx.activity.ComponentActivity
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter

private fun JSONArray.objects(): List<JSONObject> = (0 until length()).map { getJSONObject(it) }

/** Loads something once and again on demand; shows its error in place of the list, and keeps what it last had. */
@Composable
private fun <T> Loaded(key: Any = Unit, load: suspend () -> T, content: @Composable (T, () -> Unit) -> Unit) {
    val scope = rememberCoroutineScope()
    var value by remember { mutableStateOf<T?>(null) }
    var err by remember { mutableStateOf("") }
    var tick by remember { mutableStateOf(0) }
    LaunchedEffect(key, tick) {
        runCatching { withContext(Dispatchers.IO) { load() } }.onSuccess { value = it; err = "" }.onFailure { err = it.message ?: "Could not load" }
    }
    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (err.isNotEmpty()) Text(err, color = MaterialTheme.colorScheme.error)
        value?.let { content(it) { scope.launch { tick++ } } }
    }
}

/** The person's shifts for the next two weeks. Confirm or decline an offered shift; ask to swap or drop one. Time off sits beside it. */
@Composable
fun ScheduleTab(api: Api, me: String) {
    val scope = rememberCoroutineScope()
    var msg by remember { mutableStateOf("") }
    Loaded(load = {
        val z = Zones.id; val from = LocalDate.now(z).atStartOfDay(z)
        Triple(api.shifts(from.format(DateTimeFormatter.ISO_OFFSET_DATE_TIME), from.plusDays(14).format(DateTimeFormatter.ISO_OFFSET_DATE_TIME), me).objects(),
            api.shiftRequests().objects(), api.timeOff())
    }) { (shifts, requests, off), reload ->
        LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (msg.isNotEmpty()) item { Text(msg) }
            item { Text("My shifts", style = MaterialTheme.typography.titleMedium) }
            if (shifts.isEmpty()) item { Text("No shifts in the next two weeks.") }
            items(shifts) { sh ->
                Card(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(sh.optString("starts_at").take(16).replace('T', ' ') + " to " + sh.optString("ends_at").substring(11, 16), style = MaterialTheme.typography.titleSmall)
                        Text(listOf(sh.optString("site_name"), sh.optString("position_name")).filter { it.isNotEmpty() }.joinToString(", ") + "  " + sh.optString("status"))
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            OutlinedButton(onClick = { scope.launch { runCatching { withContext(Dispatchers.IO) { api.respondShift(sh.optString("id"), true) } }.onSuccess { msg = "Confirmed."; reload() }.onFailure { msg = it.message ?: "No" } } }) { Text("Confirm") }
                            OutlinedButton(onClick = { scope.launch { runCatching { withContext(Dispatchers.IO) { api.askShiftRequest("swap", sh.optString("id"), "Can anyone take this?") } }.onSuccess { msg = "Swap asked."; reload() }.onFailure { msg = it.message ?: "No" } } }) { Text("Ask to swap") }
                            OutlinedButton(onClick = { scope.launch { runCatching { withContext(Dispatchers.IO) { api.askShiftRequest("drop", sh.optString("id"), "") } }.onSuccess { msg = "Drop asked."; reload() }.onFailure { msg = it.message ?: "No" } } }) { Text("Drop") }
                        }
                    }
                }
            }
            if (requests.isNotEmpty()) item { Text("Swaps and drops", style = MaterialTheme.typography.titleMedium) }
            items(requests) { r -> Text("${r.optString("kind")}  ${r.optString("requester")}  ${r.optString("status")}") }
            item { Text("Time off", style = MaterialTheme.typography.titleMedium) }
            item { TimeOffForm(api, off.optJSONArray("kinds") ?: JSONArray(), reload) }
            items((off.optJSONArray("mine") ?: JSONArray()).objects()) { t ->
                Text("${t.optString("starts_on")} to ${t.optString("ends_on")}  ${t.optString("kind_label")}  ${t.optString("status")}")
            }
            val decide = (off.optJSONArray("to_decide") ?: JSONArray()).objects()
            if (decide.isNotEmpty()) item { Text("Waiting on you", style = MaterialTheme.typography.titleMedium) }
            items(decide) { t ->
                Card(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp)) {
                        Text("${t.optString("person")}  ${t.optString("starts_on")} to ${t.optString("ends_on")}  ${t.optString("kind_label")}")
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Button(onClick = { scope.launch { runCatching { withContext(Dispatchers.IO) { api.decideTimeOff(t.optString("id"), true) } }.onSuccess { reload() }.onFailure { msg = it.message ?: "No" } } }) { Text("Approve") }
                            OutlinedButton(onClick = { scope.launch { runCatching { withContext(Dispatchers.IO) { api.decideTimeOff(t.optString("id"), false) } }.onSuccess { reload() }.onFailure { msg = it.message ?: "No" } } }) { Text("Decline") }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun TimeOffForm(api: Api, kinds: JSONArray, reload: () -> Unit) {
    val scope = rememberCoroutineScope()
    var from by remember { mutableStateOf(LocalDate.now(Zones.id).plusDays(1).toString()) }
    var to by remember { mutableStateOf(LocalDate.now(Zones.id).plusDays(1).toString()) }
    var kind by remember { mutableStateOf("vacation") }
    var reason by remember { mutableStateOf("") }
    var msg by remember { mutableStateOf("") }
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedTextField(from, { from = it }, label = { Text("First day") }, singleLine = true, modifier = Modifier.weight(1f))
            OutlinedTextField(to, { to = it }, label = { Text("Last day") }, singleLine = true, modifier = Modifier.weight(1f))
        }
        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            kinds.objects().take(4).forEach { k ->
                val key = k.optString("key")
                if (kind == key) Button(onClick = {}) { Text(k.optString("label").removeSuffix(" leave")) } else OutlinedButton(onClick = { kind = key }) { Text(k.optString("label").removeSuffix(" leave")) }
            }
        }
        OutlinedTextField(reason, { reason = it }, label = { Text("Reason") }, modifier = Modifier.fillMaxWidth())
        Button(onClick = { scope.launch { runCatching { withContext(Dispatchers.IO) { api.askTimeOff(from, to, kind, reason) } }.onSuccess { msg = "Request sent. Your approver has been told."; reload() }.onFailure { msg = it.message ?: "Could not send" } } }) { Text("Request time off") }
        if (msg.isNotEmpty()) Text(msg)
    }
}

/** The company directory: call or write to a colleague, or message them in chat. */
@Composable
fun PeopleTab(act: ComponentActivity, api: Api, onMessage: (String) -> Unit) {
    var q by remember { mutableStateOf("") }
    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        OutlinedTextField(q, { q = it }, label = { Text("Find a person") }, singleLine = true, modifier = Modifier.fillMaxWidth())
        var list by remember { mutableStateOf(listOf<JSONObject>()) }
        var err by remember { mutableStateOf("") }
        LaunchedEffect(q) {
            kotlinx.coroutines.delay(250)
            runCatching { withContext(Dispatchers.IO) { api.people(q).objects() } }.onSuccess { list = it; err = "" }.onFailure { err = it.message ?: "Could not read the directory" }
        }
        if (err.isNotEmpty()) Text(err)
        LazyColumn(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            items(list) { p ->
                Card(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp)) {
                        Text(p.optString("name"), style = MaterialTheme.typography.titleMedium)
                        if (p.optString("phone").isNotEmpty()) Text(p.optString("phone"))
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            if (p.optString("phone").isNotEmpty()) OutlinedButton(onClick = { act.startActivity(Intent(Intent.ACTION_DIAL, Uri.parse("tel:" + p.optString("phone").filter { it.isDigit() || it == '+' }))) }) { Text("Call") }
                            if (p.optString("email").isNotEmpty()) OutlinedButton(onClick = { act.startActivity(Intent(Intent.ACTION_SENDTO, Uri.parse("mailto:" + p.optString("email")))) }) { Text("Mail") }
                            OutlinedButton(onClick = { onMessage(p.optString("id")) }) { Text("Message") }
                        }
                    }
                }
            }
        }
    }
}

/** The unified search the web top bar runs: everything this person may see, across Hearth, EmberOps and Thoth. */
@Composable
fun SearchTab(act: ComponentActivity, api: Api, store: Store) {
    var q by remember { mutableStateOf("") }
    var hits by remember { mutableStateOf(listOf<JSONObject>()) }
    var err by remember { mutableStateOf("") }
    LaunchedEffect(q) {
        if (q.length < 2) { hits = emptyList(); return@LaunchedEffect }
        kotlinx.coroutines.delay(350)
        runCatching { withContext(Dispatchers.IO) { api.search(q).objects() } }.onSuccess { hits = it; err = "" }.onFailure { err = it.message ?: "Search could not be reached" }
    }
    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        OutlinedTextField(q, { q = it }, label = { Text("Search") }, singleLine = true, modifier = Modifier.fillMaxWidth())
        if (err.isNotEmpty()) Text(err)
        LazyColumn(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            items(hits) { h ->
                Card(Modifier.fillMaxWidth().clickable {
                    val u = h.optString("url")
                    val target = if (u.startsWith("http")) u else store.server + u
                    androidx.browser.customtabs.CustomTabsIntent.Builder().build().launchUrl(act, Uri.parse(target))
                }) {
                    Column(Modifier.padding(12.dp)) {
                        Text(h.optString("title").replace(Regex("</?mark>"), ""), style = MaterialTheme.typography.titleSmall)
                        Text(h.optString("type") + "  " + h.optString("app"), style = MaterialTheme.typography.labelSmall)
                        val sn = h.optString("snippet").replace(Regex("</?mark>"), "")
                        if (sn.isNotEmpty()) Text(sn, maxLines = 2)
                    }
                }
            }
        }
    }
}

/** Contacts and deals, with a tap to call or write. */
@Composable
fun CrmTab(act: ComponentActivity, api: Api) {
    var q by remember { mutableStateOf("") }
    var deals by remember { mutableStateOf(false) }
    var contacts by remember { mutableStateOf(listOf<JSONObject>()) }
    var dl by remember { mutableStateOf(listOf<JSONObject>()) }
    var err by remember { mutableStateOf("") }
    LaunchedEffect(q, deals) {
        kotlinx.coroutines.delay(250)
        runCatching { withContext(Dispatchers.IO) { if (deals) api.deals().objects() to emptyList() else emptyList<JSONObject>() to api.contacts(q).objects() } }
            .onSuccess { (d, c) -> dl = d; contacts = c; err = "" }.onFailure { err = it.message ?: "Could not read the CRM" }
    }
    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (!deals) Button(onClick = {}) { Text("Contacts") } else OutlinedButton(onClick = { deals = false }) { Text("Contacts") }
            if (deals) Button(onClick = {}) { Text("Deals") } else OutlinedButton(onClick = { deals = true }) { Text("Deals") }
        }
        if (!deals) OutlinedTextField(q, { q = it }, label = { Text("Find a contact") }, singleLine = true, modifier = Modifier.fillMaxWidth())
        if (err.isNotEmpty()) Text(err)
        LazyColumn(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            items(contacts) { c ->
                Card(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp)) {
                        Text(c.optString("name"), style = MaterialTheme.typography.titleMedium)
                        Text(listOf(c.optString("title"), c.optString("company")).filter { it.isNotEmpty() && it != "null" }.joinToString(", "))
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            val ph = c.optString("phone"); val em = c.optString("email")
                            if (ph.isNotEmpty() && ph != "null") OutlinedButton(onClick = { act.startActivity(Intent(Intent.ACTION_DIAL, Uri.parse("tel:$ph"))) }) { Text("Call") }
                            if (em.isNotEmpty() && em != "null") OutlinedButton(onClick = { act.startActivity(Intent(Intent.ACTION_SENDTO, Uri.parse("mailto:$em"))) }) { Text("Mail") }
                        }
                    }
                }
            }
            items(dl) { d ->
                Card(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp)) {
                        Text(d.optString("name").ifEmpty { d.optString("title") }, style = MaterialTheme.typography.titleMedium)
                        Text(listOf(d.optString("stage"), d.optString("amount")).filter { it.isNotEmpty() && it != "null" }.joinToString("  "))
                    }
                }
            }
        }
    }
}

/** PDFs kept in Hearth Files, with the shared viewer and signer to read and sign them, a scanner to turn paper into a PDF, and a picker to add one from the phone. */
@OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)
@Composable
fun FilesTab(act: ComponentActivity, api: Api) {
    val scope = rememberCoroutineScope()
    var msg by remember { mutableStateOf("") }
    // null is the list; a viewer holds the PDF's name and bytes and the document it came from ("" for one not saved yet); the scanner is its own screen.
    var viewing by remember { mutableStateOf<Triple<String, ByteArray, String>?>(null) }
    var scanning by remember { mutableStateOf(false) }
    var reload by remember { mutableStateOf(0) }
    var menuFile by remember { mutableStateOf<String?>(null) }
    val pick = androidx.activity.compose.rememberLauncherForActivityResult(androidx.activity.result.contract.ActivityResultContracts.GetContent()) { uri ->
        if (uri != null) scope.launch {
            runCatching { withContext(Dispatchers.IO) { act.contentResolver.openInputStream(uri)!!.use { it.readBytes() } } }
                .onSuccess { viewing = Triple("Phone PDF " + LocalDate.now() + ".pdf", it, "") }.onFailure { msg = it.message ?: "Could not read it" }
        }
    }
    val save = ai.embernet.pdftools.PdfAction("Save to Hearth Files") { name, bytes ->
        scope.launch { runCatching { withContext(Dispatchers.IO) { api.uploadPdfBytes(ai.embernet.pdftools.signedName(name), bytes) } }.onSuccess { msg = "Saved to Files." }.onFailure { msg = it.message ?: "Could not save" } }
    }
    val v = viewing
    androidx.activity.compose.BackHandler(enabled = scanning || v != null) { if (scanning) scanning = false else { viewing = null; reload++ } }
    if (scanning) {
        ai.embernet.pdftools.ScanPages(
            actions = listOf(ai.embernet.pdftools.ScanAction("Save to Hearth Files") { name, pdf ->
                scope.launch { runCatching { withContext(Dispatchers.IO) { api.uploadPdfBytes(name, pdf) } }.onSuccess { msg = "Scan saved to Files."; scanning = false; reload++ }.onFailure { msg = it.message ?: "Could not save" } }
            }),
            onMessage = { msg = it }, onBack = { scanning = false })
        return
    }
    if (v != null) {
        val replace = ai.embernet.pdftools.PdfAction("Replace it in Files") { _, bytes ->
            if (v.third.isNotEmpty()) scope.launch { runCatching { withContext(Dispatchers.IO) { api.replacePdf(v.third, bytes) } }.onSuccess { msg = "Files has the signed copy." }.onFailure { msg = it.message ?: "Could not replace it" } } else msg = "Save it as a new file instead."
        }
        ai.embernet.pdftools.PdfViewer(name = v.first, bytes = v.second, actions = listOf(replace, save), onBack = { viewing = null; reload++ }, onMessage = { msg = it })
        return
    }
    menuFile?.let { fid -> FileMenuDialog(api, fid, onDone = { menuFile = null; reload++ }) }
    Loaded(key = reload, load = { api.pdfs().objects() }) { files, _ ->
        LazyColumn(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            item {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedButton(onClick = { scanning = true }) { Text("Scan paper") }
                    OutlinedButton(onClick = { pick.launch("application/pdf") }) { Text("Add a PDF") }
                }
            }
            if (msg.isNotEmpty()) item { Text(msg) }
            if (files.isEmpty()) item { Text("No PDFs in Files yet.") }
            items(files) { f ->
                Card(Modifier.fillMaxWidth().combinedClickable(onLongClick = { menuFile = f.optString("id") }, onClick = {
                    scope.launch {
                        runCatching {
                            withContext(Dispatchers.IO) {
                                val out = java.io.File(act.cacheDir, "open.pdf"); api.download("/api/v1/documents/${f.optString("id")}/file", out); out.readBytes().also { out.delete() }
                            }
                        }.onSuccess { viewing = Triple(f.optString("title").ifEmpty { "File" } + ".pdf", it, f.optString("id")) }.onFailure { msg = it.message ?: "Could not open it" }
                    }
                })) { Column(Modifier.padding(12.dp)) { Text(f.optString("title"), style = MaterialTheme.typography.titleSmall); Text(f.optString("author") + "  " + f.optString("updated_at").take(10)) } }
            }
        }
    }
}

/**
 * The forms that are taking answers, the same ones the web Forms area runs: inspections, audits, surveys, quizzes. Pick one, answer it question by question
 * (text, one choice, several choices, a star rating, a 0 to 10 score), and send it. A choice that the form sends to a later question skips the ones between,
 * the way the web form does. It needs a signal; the server says which required question is empty or which answer is not on offer.
 */
@Composable
fun FormsTab(api: Api) {
    var open by remember { mutableStateOf<String?>(null) }
    val id = open
    if (id == null) {
        Loaded(load = { api.forms().objects() }) { list, reload ->
            Text("Forms", style = MaterialTheme.typography.titleLarge)
            if (list.isEmpty()) Text("No forms are taking answers right now.")
            OutlinedButton(onClick = reload) { Text("Refresh") }
            LazyColumn(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                items(list) { f ->
                    Card(Modifier.fillMaxWidth().clickable { open = f.optString("id") }) {
                        Column(Modifier.padding(12.dp)) {
                            Text(f.optString("name"), style = MaterialTheme.typography.titleMedium)
                            Text("${f.optInt("questions")} questions")
                        }
                    }
                }
            }
        }
    } else {
        androidx.activity.compose.BackHandler { open = null }
        FormFill(api, id) { open = null }
    }
}

/**
 * University: the person's own training, as on the web screen. Each course shows who assigned it, when it is due, how far along they are, its
 * status, the day they finished and their certificate, with a button that opens the course on the University through Vord. Nothing of
 * anybody else's is here; a manager's view of their people is on the web screen.
 */
@Composable
fun UniversityTab(act: ComponentActivity, api: Api) {
    fun open(url: String) { if (url.isNotEmpty()) act.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url))) }
    Loaded(load = { api.university().objects() }) { list, reload ->
        Text("University", style = MaterialTheme.typography.titleLarge)
        if (list.isEmpty()) Text("Nothing is assigned to you.")
        OutlinedButton(onClick = reload) { Text("Refresh") }
        LazyColumn(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            items(list) { a ->
                val done = a.optString("status") == "completed"
                Card(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(a.optString("title"), style = MaterialTheme.typography.titleMedium)
                        Text("Assigned by ${a.optString("assigned_by")}" + (if (a.optString("due").isNotEmpty()) ", due ${a.optString("due")}" else ""))
                        androidx.compose.material3.LinearProgressIndicator(progress = { a.optInt("progress") / 100f }, modifier = Modifier.fillMaxWidth())
                        Text("${a.optInt("progress")}%, ${a.optString("status_label")}" + (if (a.optString("completed_on").isNotEmpty()) ", finished ${a.optString("completed_on")}" else ""),
                            color = if (a.optBoolean("overdue")) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface)
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            if (a.optString("open_url").isNotEmpty()) {
                                if (done) OutlinedButton(onClick = { open(a.optString("open_url")) }) { Text("Open course") }
                                else Button(onClick = { open(a.optString("open_url")) }) { Text(if (a.optInt("progress") > 0) "Continue" else "Open course") }
                            }
                            if (a.optString("certificate_url").isNotEmpty()) OutlinedButton(onClick = { open(a.optString("certificate_url")) }) { Text("Certificate") }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun FormFill(api: Api, id: String, onDone: () -> Unit) {
    val scope = rememberCoroutineScope()
    var form by remember { mutableStateOf<JSONObject?>(null) }
    var err by remember { mutableStateOf("") }
    var sent by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    val answers = remember { mutableStateMapOf<String, Any>() }
    LaunchedEffect(id) { runCatching { withContext(Dispatchers.IO) { api.form(id) } }.onSuccess { form = it }.onFailure { err = it.message ?: "Could not open the form" } }
    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        OutlinedButton(onClick = onDone) { Text("Back to forms") }
        val f = form
        if (err.isNotEmpty()) Text(err, color = MaterialTheme.colorScheme.error)
        if (sent) {
            Text("Sent. Thank you.", style = MaterialTheme.typography.titleMedium)
            Button(onClick = onDone) { Text("Done") }
        } else if (f != null) {
            val qs = f.getJSONArray("questions").objects()
            // The questions a person is asked: a choice that carries a jump skips what lies between.
            val asked = mutableListOf<JSONObject>()
            var i = 0
            while (i < qs.size) {
                val q = qs[i]; asked.add(q)
                val skip = q.optJSONObject("skips")?.optInt((answers[q.optString("id")] as? String).orEmpty(), 0) ?: 0
                i = if (skip - 1 > i) skip - 1 else i + 1
            }
            Text(f.optString("name"), style = MaterialTheme.typography.titleLarge)
            LazyColumn(verticalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.weight(1f)) {
                items(asked) { q -> QuestionField(q, answers) }
                item {
                    Button(enabled = !busy, onClick = {
                        busy = true; err = ""
                        val body = JSONObject()
                        asked.forEach { q -> answers[q.optString("id")]?.let { v -> body.put(q.optString("id"), if (v is Set<*>) JSONArray(v.toList()) else v) } }
                        scope.launch {
                            runCatching { withContext(Dispatchers.IO) { api.answerForm(id, body) } }.onSuccess { sent = true }.onFailure { err = it.message ?: "Could not send" }
                            busy = false
                        }
                    }) { Text(if (busy) "Sending" else "Send") }
                }
            }
        }
    }
}

@Composable
private fun QuestionField(q: JSONObject, answers: androidx.compose.runtime.snapshots.SnapshotStateMap<String, Any>) {
    val qid = q.optString("id")
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(q.optString("headline") + if (q.optBoolean("required")) " *" else "", style = MaterialTheme.typography.titleMedium)
        when (q.optString("type")) {
            "multipleChoiceSingle" -> (q.optJSONArray("choices") ?: JSONArray()).let { c -> (0 until c.length()).map { c.getString(it) } }.forEach { label ->
                val on = answers[qid] == label
                if (on) Button(onClick = { answers.remove(qid) }) { Text(label) } else OutlinedButton(onClick = { answers[qid] = label }) { Text(label) }
            }
            "multipleChoiceMulti" -> (q.optJSONArray("choices") ?: JSONArray()).let { c -> (0 until c.length()).map { c.getString(it) } }.forEach { label ->
                @Suppress("UNCHECKED_CAST") val have = (answers[qid] as? Set<String>) ?: emptySet()
                val on = label in have
                val flip = { answers[qid] = if (on) have - label else have + label }
                if (on) Button(onClick = flip) { Text(label) } else OutlinedButton(onClick = flip) { Text(label) }
            }
            "rating", "nps" -> {
                val lo = if (q.optString("type") == "nps") 0 else 1
                val hi = if (q.optString("type") == "nps") 10 else 5
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    (lo..hi).forEach { n ->
                        if (answers[qid] == n) Button(onClick = { answers.remove(qid) }, contentPadding = androidx.compose.foundation.layout.PaddingValues(0.dp), modifier = Modifier.weight(1f)) { Text("$n") }
                        else OutlinedButton(onClick = { answers[qid] = n }, contentPadding = androidx.compose.foundation.layout.PaddingValues(0.dp), modifier = Modifier.weight(1f)) { Text("$n") }
                    }
                }
            }
            else -> OutlinedTextField((answers[qid] as? String).orEmpty(), { answers[qid] = it }, modifier = Modifier.fillMaxWidth())
        }
    }
}
