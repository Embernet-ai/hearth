package ai.embernet.hearth

import android.content.Context
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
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
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** The bundled emoji data, read once from the app's own assets: the whole set plus the names in English and the phone's languages. */
private class EmojiData(val base: EmojiLogic.Base, val rows: Map<String, List<String>>)

private suspend fun loadEmoji(ctx: Context): EmojiData = withContext(Dispatchers.IO) {
    fun read(name: String) = ctx.assets.open("emoji/$name.json").bufferedReader().use { it.readText() }
    val tags = ctx.resources.configuration.locales.let { l -> (0 until l.size()).map { l[it].toLanguageTag() } }
    val langs = EmojiLogic.searchLanguages(tags)
    val base = EmojiLogic.parseBase(read("base"))
    // An emoji newer than this phone's font would show as an empty box: leave out what the phone cannot draw. Row numbers stay the data's own, so search still lines up.
    val paint = android.graphics.Paint()
    val drawable = base.items.filter { paint.hasGlyph(it.char) }
    EmojiData(EmojiLogic.Base(base.groups, drawable), langs.associateWith { EmojiLogic.parseRows(read(it)) })
}

private const val PREFS = "emoji"

/**
 * The full emoji picker the web has: search by name or keyword, the nine Unicode groups, frequents and recents, and a skin tone that is remembered.
 * [onPick] gets the chosen character; the picker closes itself after it.
 */
@Composable
fun EmojiPicker(onPick: (String) -> Unit, onDismiss: () -> Unit) {
    val ctx = LocalContext.current
    val sp = remember { ctx.applicationContext.getSharedPreferences("hearth", Context.MODE_PRIVATE) }
    var data by remember { mutableStateOf<EmojiData?>(null) }
    var prefs by remember { mutableStateOf(EmojiLogic.readPrefs(sp.getString(PREFS, null))) }
    var q by remember { mutableStateOf("") }
    var toneMenu by remember { mutableStateOf(false) }
    val grid = rememberLazyGridState()
    LaunchedEffect(Unit) { data = loadEmoji(ctx) }

    fun pick(e: String) {
        prefs = EmojiLogic.used(prefs, e)
        sp.edit().putString(PREFS, EmojiLogic.writePrefs(prefs)).apply()
        onPick(e)
    }

    AlertDialog(onDismissRequest = onDismiss, title = { Text("Pick an emoji") },
        text = {
            val d = data
            if (d == null) { Text("Loading emoji") } else {
                val byChar = remember(d) { d.base.items.associateBy { it.char } }
                Column {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        OutlinedTextField(q, { q = it }, modifier = Modifier.weight(1f), singleLine = true, label = { Text("Search emoji") })
                        Box {
                            TextButton(onClick = { toneMenu = true }) { Text(if (prefs.tone == 0) "\uD83D\uDC4B" else "\uD83D\uDC4B" + EmojiLogic.TONES[prefs.tone]) }
                            DropdownMenu(toneMenu, { toneMenu = false }) {
                                EmojiLogic.TONES.forEachIndexed { n, t ->
                                    DropdownMenuItem(text = { Text("\uD83D\uDC4B$t  " + EmojiLogic.TONE_NAMES[n]) }, onClick = {
                                        toneMenu = false
                                        prefs = prefs.copy(tone = n)
                                        sp.edit().putString(PREFS, EmojiLogic.writePrefs(prefs)).apply()
                                    })
                                }
                            }
                        }
                    }
                    val hits = remember(q, d) { EmojiLogic.search(d.base.items, q, d.rows) }
                    if (q.isBlank()) {
                        // One tap on a group icon scrolls to it: the grid carries a header row per group.
                        val frequent = EmojiLogic.frequent(prefs).mapNotNull { byChar[it] }
                        val recent = prefs.recent.mapNotNull { byChar[it] }
                        val sections = buildList<Pair<String, List<EmojiItem>>> {
                            if (frequent.isNotEmpty()) add("Frequently used" to frequent)
                            if (recent.isNotEmpty()) add("Recent" to recent)
                            d.base.groups.forEachIndexed { g, key -> add((EmojiLogic.GROUP_LABELS[key] ?: key) to d.base.items.filter { it.group == g }) }
                        }
                        val starts = remember(sections.size, frequent.size, recent.size) {
                            var at = 0
                            sections.map { s -> at.also { at += 1 + s.second.size } }
                        }
                        val scope = androidx.compose.runtime.rememberCoroutineScope()
                        Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), horizontalArrangement = Arrangement.SpaceBetween) {
                            d.base.groups.forEachIndexed { g, key ->
                                val idx = sections.indexOfFirst { it.first == (EmojiLogic.GROUP_LABELS[key] ?: key) }
                                Text(EmojiLogic.GROUP_ICONS[key] ?: "", fontSize = 20.sp, modifier = Modifier.clickable { scope.launch { grid.scrollToItem(starts[idx]) } }.padding(4.dp))
                            }
                        }
                        LazyVerticalGrid(GridCells.Adaptive(44.dp), Modifier.height(320.dp), state = grid) {
                            sections.forEach { (title, list) ->
                                item(span = { GridItemSpan(maxLineSpan) }) { Text(title, style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(top = 8.dp, bottom = 2.dp)) }
                                items(list, key = { title + it.i }) { it -> EmojiCell(EmojiLogic.withTone(it, prefs.tone), it.label) { pick(EmojiLogic.withTone(it, prefs.tone)) } }
                            }
                        }
                    } else if (hits.isEmpty()) {
                        Text("No emoji match \"" + q.trim() + "\".", Modifier.fillMaxWidth().padding(24.dp), textAlign = TextAlign.Center)
                    } else {
                        LazyVerticalGrid(GridCells.Adaptive(44.dp), Modifier.height(320.dp)) {
                            items(hits, key = { it.i }) { it -> EmojiCell(EmojiLogic.withTone(it, prefs.tone), it.label) { pick(EmojiLogic.withTone(it, prefs.tone)) } }
                        }
                    }
                }
            }
        },
        confirmButton = {}, dismissButton = { OutlinedButton(onClick = onDismiss) { Text("Close") } })
}

@Composable
private fun EmojiCell(char: String, label: String, onClick: () -> Unit) {
    Box(Modifier.size(44.dp).semantics { contentDescription = label }.clickable(onClick = onClick).padding(2.dp), contentAlignment = Alignment.Center) {
        Text(char, fontSize = 26.sp, modifier = Modifier.padding(0.dp))
    }
}
