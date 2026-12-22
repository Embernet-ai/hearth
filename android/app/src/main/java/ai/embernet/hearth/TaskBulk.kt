package ai.embernet.hearth

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import org.json.JSONArray
import org.json.JSONObject

/** What the bulk bar can offer, read once from the server: people, spaces and the task custom fields. */
class BulkOptions(val people: List<Pair<String, String>>, val spaces: List<Pair<String, String>>, val fields: List<JSONObject>) {
    companion object {
        fun of(j: JSONObject): BulkOptions {
            fun pairs(a: JSONArray?, k: String) = (0 until (a?.length() ?: 0)).map { a!!.getJSONObject(it).let { o -> o.optString("id") to o.optString(k) } }
            val f = j.optJSONArray("fields")
            return BulkOptions(pairs(j.optJSONArray("people"), "name"), pairs(j.optJSONArray("spaces"), "name"), (0 until (f?.length() ?: 0)).map { f!!.getJSONObject(it) })
        }
    }
}

/**
 * The pickers behind the phone's bulk bar, the same actions the web bar has: any assignee (add or remove), move to a space, convert to a
 * subtask, set a dependency, set a custom field. [kind] is who, move, parent, dep or field; [onPick] gets the op to send.
 */
@Composable
fun BulkDialog(kind: String, opts: BulkOptions?, targets: List<Pair<String, String>>, onPick: (JSONObject) -> Unit, onDismiss: () -> Unit) {
    var adding by remember { mutableStateOf(true) }
    var chosen by remember { mutableStateOf(setOf<String>()) }
    var field by remember { mutableStateOf<JSONObject?>(null) }
    var value by remember { mutableStateOf("") }
    val title = when (kind) { "who" -> "Assignees"; "move" -> "Move to a space"; "parent" -> "Make a subtask of"; "dep" -> "Blocked by"; else -> "Custom field" }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = {
            Column(Modifier.heightIn(max = 420.dp)) {
                when (kind) {
                    "who" -> {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            RadioButton(selected = adding, onClick = { adding = true }); Text("Add")
                            RadioButton(selected = !adding, onClick = { adding = false }); Text("Remove")
                        }
                        LazyColumn { items(opts?.people ?: emptyList()) { (id, name) ->
                            Row(Modifier.fillMaxWidth().clickable { chosen = if (id in chosen) chosen - id else chosen + id }, verticalAlignment = Alignment.CenterVertically) {
                                Checkbox(checked = id in chosen, onCheckedChange = { chosen = if (it) chosen + id else chosen - id }); Text(name)
                            }
                        } }
                    }
                    "move" -> LazyColumn(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        item { Text("No space", Modifier.fillMaxWidth().clickable { onPick(JSONObject().put("space", "")) }.padding(8.dp)) }
                        items(opts?.spaces ?: emptyList()) { (id, name) -> Text(name, Modifier.fillMaxWidth().clickable { onPick(JSONObject().put("space", id)) }.padding(8.dp)) }
                    }
                    "parent", "dep" -> LazyColumn(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        if (kind == "parent") item { Text("Make top-level tasks", Modifier.fillMaxWidth().clickable { onPick(JSONObject().put("parent", "")) }.padding(8.dp)) }
                        items(targets) { (id, name) -> Text(name, Modifier.fillMaxWidth().clickable { onPick(JSONObject().put(if (kind == "parent") "parent" else "blocked_by", id)) }.padding(8.dp)) }
                    }
                    else -> {
                        val f = field
                        if (f == null) {
                            LazyColumn { items(opts?.fields ?: emptyList()) { o -> Text(o.optString("label"), Modifier.fillMaxWidth().clickable { field = o }.padding(8.dp)) } }
                        } else {
                            val options = f.optJSONArray("options")
                            if (options != null && options.length() > 0) {
                                LazyColumn { items((0 until options.length()).map { options.getString(it) }) { o -> Text(o, Modifier.fillMaxWidth().clickable { value = o }.padding(8.dp)) } }
                                Text("Chosen: " + value.ifEmpty { "nothing" })
                            } else OutlinedTextField(value = value, onValueChange = { value = it }, label = { Text(f.optString("label")) })
                        }
                    }
                }
            }
        },
        confirmButton = {
            when (kind) {
                "who" -> TextButton(enabled = chosen.isNotEmpty(), onClick = { onPick(JSONObject().put(if (adding) "assignees_add" else "assignees_remove", JSONArray(chosen.toList()))) }) { Text("Apply") }
                "field" -> field?.let { f -> TextButton(onClick = { onPick(JSONObject().put("properties", JSONObject().put(f.optString("id"), value))) }) { Text(if (value.isEmpty()) "Clear field" else "Set field") } }
                else -> {}
            }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
}
