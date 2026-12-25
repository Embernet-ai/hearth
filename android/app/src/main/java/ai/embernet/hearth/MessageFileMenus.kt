package ai.embernet.hearth

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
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

private fun JSONArray?.pairs(): List<Pair<String, String>> = (0 until (this?.length() ?: 0)).map { this!!.getJSONObject(it).let { o -> o.optString("id") to o.optString("name") } }

/** Make an event from a chat message, the web menu's "Make an event": title, start, end, place and guests (the thread is ticked), then Hearth invites them. */
@Composable
fun EventFromMessage(api: Api, messageId: String, onDone: (String) -> Unit) {
    val scope = rememberCoroutineScope()
    var draft by remember { mutableStateOf<JSONObject?>(null) }
    var title by remember { mutableStateOf("") }
    var starts by remember { mutableStateOf("") }
    var ends by remember { mutableStateOf("") }
    var place by remember { mutableStateOf("") }
    var guests by remember { mutableStateOf(setOf<String>()) }
    var found by remember { mutableStateOf("") }
    var err by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    LaunchedEffect(messageId) {
        runCatching { withContext(Dispatchers.IO) { api.eventDraft(messageId) } }.onSuccess { d ->
            draft = d; title = d.optString("title"); starts = d.optString("starts"); ends = d.optString("ends")
            guests = d.optJSONArray("thread").pairs().map { it.first }.filter { it != d.optString("me") }.toSet()
        }.onFailure { err = it.message ?: "Could not load it" }
    }
    val d = draft
    AlertDialog(onDismissRequest = { onDone("") }, title = { Text("Make an event") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (d == null && err.isEmpty()) Text("Loading")
                if (d != null) {
                    OutlinedTextField(title, { title = it }, modifier = Modifier.fillMaxWidth(), label = { Text("Title") }, singleLine = true)
                    OutlinedTextField(starts, { starts = it }, modifier = Modifier.fillMaxWidth(), label = { Text("Starts (2026-12-31T09:00)") }, singleLine = true)
                    OutlinedTextField(ends, { ends = it }, modifier = Modifier.fillMaxWidth(), label = { Text("Ends") }, singleLine = true)
                    OutlinedTextField(place, { place = it }, modifier = Modifier.fillMaxWidth(), label = { Text("Place") }, singleLine = true)
                    Text("Guests", style = MaterialTheme.typography.titleSmall)
                    val thread = d.optJSONArray("thread").pairs().filter { it.first != d.optString("me") }
                    if (thread.isEmpty()) Text("Nobody else is in this thread.")
                    val everyone = d.optJSONArray("people").pairs()
                    val added = everyone.filter { it.first in guests && thread.none { t -> t.first == it.first } }
                    (thread + added).forEach { (id, name) ->
                        Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                            Checkbox(checked = id in guests, onCheckedChange = { on -> guests = if (on) guests + id else guests - id })
                            Text(name)
                        }
                    }
                    OutlinedTextField(found, { found = it }, modifier = Modifier.fillMaxWidth(), label = { Text("Add a guest") }, singleLine = true)
                    everyone.filter { found.isNotBlank() && it.first !in guests && it.first != d.optString("me") && it.second.contains(found.trim(), ignoreCase = true) }.take(5).forEach { (id, name) ->
                        TextButton(onClick = { guests = guests + id; found = "" }) { Text("Invite $name") }
                    }
                }
                if (err.isNotEmpty()) Text(err)
            }
        },
        confirmButton = {
            TextButton(enabled = d != null && !busy, onClick = {
                val bad = ChatLogic.eventError(title, starts, ends)
                if (bad.isNotEmpty()) { err = bad; return@TextButton }
                busy = true
                val body = JSONObject().put("title", title.trim()).put("notes", d?.optString("notes").orEmpty()).put("place", place.trim()).put("starts", starts.trim()).put("ends", ends.trim()).put("allDay", false).put("guests", JSONArray(guests.toList()))
                scope.launch {
                    runCatching { withContext(Dispatchers.IO) { api.makeEvent(messageId, body) } }
                        .onSuccess { r -> onDone("Event made" + if (r.optInt("invited") > 0) ", " + r.optInt("invited") + " invited" else "") }
                        .onFailure { err = it.message ?: "Could not make it"; busy = false }
                }
            }) { Text("Make the event") }
        },
        dismissButton = { TextButton(onClick = { onDone("") }) { Text("Cancel") } })
}

/** The Files long-press menu: rename, move to a folder and share, each only when the server says this person may, the same menu the web Files list opens. */
@Composable
fun FileMenuDialog(api: Api, id: String, onDone: () -> Unit) {
    val scope = rememberCoroutineScope()
    var info by remember { mutableStateOf<JSONObject?>(null) }
    var panel by remember { mutableStateOf("") }
    var title by remember { mutableStateOf("") }
    var person by remember { mutableStateOf("") }
    var level by remember { mutableStateOf("view") }
    var until by remember { mutableStateOf("") }
    var note by remember { mutableStateOf("") }
    var q by remember { mutableStateOf("") }
    fun load() { scope.launch { runCatching { withContext(Dispatchers.IO) { api.fileMenu(id) } }.onSuccess { info = it; title = it.optString("title") }.onFailure { note = it.message ?: "Could not open the menu" } } }
    fun run(ok: String, block: () -> Unit) { scope.launch { runCatching { withContext(Dispatchers.IO) { block() } }.onSuccess { panel = ""; q = ""; note = ok; load() }.onFailure { note = it.message ?: "That did not go through" } } }
    fun show(p: String) { panel = p; q = ""; note = ""; person = "" }
    LaunchedEffect(id) { load() }
    val f = info
    AlertDialog(onDismissRequest = onDone, title = { Text(f?.optString("title").orEmpty().ifEmpty { "File" }) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (f == null && note.isEmpty()) Text("Loading")
                if (f != null && panel.isEmpty()) {
                    if (f.optBoolean("rename")) OutlinedButton(onClick = { show("rename") }, modifier = Modifier.fillMaxWidth()) { Text("Rename") }
                    if (f.optBoolean("move")) OutlinedButton(onClick = { show("move") }, modifier = Modifier.fillMaxWidth()) { Text("Move to a folder") }
                    if (f.optBoolean("share")) OutlinedButton(onClick = { show("share") }, modifier = Modifier.fillMaxWidth()) { Text("Share") }
                    if (!f.optBoolean("rename") && !f.optBoolean("move") && !f.optBoolean("share")) Text("You can read this file. Only its owner can change it.")
                }
                if (f != null && panel == "rename") {
                    OutlinedTextField(title, { title = it }, modifier = Modifier.fillMaxWidth(), label = { Text("Name") }, singleLine = true)
                    Button1("Save the name", title.isNotBlank()) { run("Renamed") { api.fileRename(id, title.trim()) } }
                }
                if (f != null && panel == "move") {
                    OutlinedTextField(q, { q = it }, modifier = Modifier.fillMaxWidth(), label = { Text("Find a folder") }, singleLine = true)
                    if (f.optString("space").isNotEmpty()) TextButton(onClick = { run("Taken out of its folder") { api.fileMove(id, "") } }) { Text("Take it out of every folder") }
                    f.optJSONArray("spaces").pairs().filter { it.second.contains(q.trim(), ignoreCase = true) }.take(30).forEach { (sid, name) ->
                        TextButton(onClick = { run("Moved to $name") { api.fileMove(id, sid) } }) { Text((if (sid == f.optString("space")) "\u2713 " else "") + name) }
                    }
                }
                if (f != null && panel == "share") {
                    val guests = f.optJSONArray("guests")
                    for (i in 0 until (guests?.length() ?: 0)) {
                        val g = guests!!.getJSONObject(i)
                        Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                            Text(g.optString("name") + "  " + (ChatLogic.shareLevels.firstOrNull { it.first == g.optString("level") }?.second ?: g.optString("level")) + if (g.optString("expires").isNotEmpty()) " until " + g.optString("expires") else "", Modifier.weight(1f))
                            TextButton(onClick = { run("Stopped sharing") { api.fileUnshare(id, g.optString("id")) } }) { Text("Stop") }
                        }
                    }
                    OutlinedTextField(q, { q = it }, modifier = Modifier.fillMaxWidth(), label = { Text("Find a person") }, singleLine = true)
                    f.optJSONArray("people").pairs().filter { q.isNotBlank() && it.second.contains(q.trim(), ignoreCase = true) }.take(6).forEach { (pid, name) ->
                        TextButton(onClick = { person = pid; q = name }) { Text((if (pid == person) "\u2713 " else "") + name) }
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) { ChatLogic.shareLevels.forEach { (k, label) -> OutlinedButton(modifier = Modifier.weight(1f), contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 4.dp), onClick = { level = k }) { Text((if (k == level) "\u2713 " else "") + label, maxLines = 1) } } }
                    OutlinedTextField(until, { until = it }, modifier = Modifier.fillMaxWidth(), label = { Text("Last day, optional (2026-12-31)") }, singleLine = true)
                    Button1("Share", true) {
                        val bad = ChatLogic.shareError(person, until)
                        if (bad.isNotEmpty()) note = bad else run("Shared") { api.fileShare(id, person, level, until.trim()) }
                    }
                }
                if (note.isNotEmpty()) Text(note)
            }
        },
        confirmButton = { if (panel.isNotEmpty()) TextButton(onClick = { show("") }) { Text("Back") } },
        dismissButton = { TextButton(onClick = onDone) { Text("Close") } })
}

@Composable
private fun Button1(label: String, enabled: Boolean, onClick: () -> Unit) = androidx.compose.material3.Button(onClick = onClick, enabled = enabled, modifier = Modifier.fillMaxWidth()) { Text(label) }
