package ai.embernet.hearth

import android.content.Intent
import android.net.Uri
import androidx.activity.ComponentActivity
import androidx.compose.foundation.clickable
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
        val z = ZoneId.systemDefault(); val from = LocalDate.now().atStartOfDay(z)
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
    var from by remember { mutableStateOf(LocalDate.now().plusDays(1).toString()) }
    var to by remember { mutableStateOf(LocalDate.now().plusDays(1).toString()) }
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

/** The company directory: write to a colleague or message them in chat. */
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
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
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
@Composable
fun FilesTab(act: ComponentActivity, api: Api) {
    val scope = rememberCoroutineScope()
    var msg by remember { mutableStateOf("") }
    // null is the list; a viewer holds the PDF's name and bytes and the document it came from ("" for one not saved yet); the scanner is its own screen.
    var viewing by remember { mutableStateOf<Triple<String, ByteArray, String>?>(null) }
    var scanning by remember { mutableStateOf(false) }
    var reload by remember { mutableStateOf(0) }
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
                Card(Modifier.fillMaxWidth().clickable {
                    scope.launch {
                        runCatching {
                            withContext(Dispatchers.IO) {
                                val out = java.io.File(act.cacheDir, "open.pdf"); api.download("/api/v1/documents/${f.optString("id")}/file", out); out.readBytes().also { out.delete() }
                            }
                        }.onSuccess { viewing = Triple(f.optString("title").ifEmpty { "File" } + ".pdf", it, f.optString("id")) }.onFailure { msg = it.message ?: "Could not open it" }
                    }
                }) { Column(Modifier.padding(12.dp)) { Text(f.optString("title"), style = MaterialTheme.typography.titleSmall); Text(f.optString("author") + "  " + f.optString("updated_at").take(10)) } }
            }
        }
    }
}
