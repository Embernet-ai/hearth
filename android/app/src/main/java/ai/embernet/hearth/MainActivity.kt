package ai.embernet.hearth

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.location.Location
import android.location.LocationManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PowerManager
import android.provider.Settings
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.material3.Checkbox
import androidx.compose.material3.TextButton
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.ui.Alignment
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationRailItem
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Tab
import androidx.compose.material3.ScrollableTabRow
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.key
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

class MainActivity : ComponentActivity() {
    private lateinit var store: Store
    private lateinit var api: Api
    private lateinit var queue: OfflineQueue
    /** Whether this phone has a token. Read again whenever the app comes back to the front, because the browser's sign-in ends in SignInActivity, not here. */
    private val signed = mutableStateOf(false)
    private val scope0 = kotlinx.coroutines.CoroutineScope(Dispatchers.Main)

    override fun onResume() {
        super.onResume()
        signed.value = store.signedIn
        if (store.signedIn) StreamService.start(this)
    }

    override fun onStart() { super.onStart(); StreamService.appVisible = true }
    override fun onStop() { StreamService.appVisible = false; super.onStop() }

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        store = Store(this)
        api = Api(store)
        queue = OfflineQueue(this, api)
        Notifier.channels(this)
        Zones.restore(store)
        if (store.signedIn) {
            StreamService.start(this)
            // The person's own zone: read from Hearth, and named by this phone the first time when nothing has named one.
            Thread { runCatching { Zones.sync(api, store) } }.start()
        }
        openItem(intent)
        setContent { HearthTheme { Column(Modifier.fillMaxSize().safeDrawingPadding()) { Root() } } }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        openItem(intent)
    }

    /** A tapped notification arrives as ai.embernet.hearth://item?path=/documents/x. The item opens on this phone's own Hearth, never on an address the notification supplied. */
    private fun openItem(i: Intent?) {
        val d = i?.data ?: return
        if (d.scheme != "ai.embernet.hearth" || d.host != "item" || !store.signedIn) return
        val path = d.getQueryParameter("path").orEmpty()
        if (!path.startsWith("/") || path.startsWith("//") || path.contains("\\")) return
        androidx.browser.customtabs.CustomTabsIntent.Builder().build().launchUrl(this, Uri.parse(store.server + path))
    }

    @Composable
    private fun Root() {
        if (!signed.value) Connect { signed.value = store.signedIn } else Home(onOut = { signed.value = false })
    }

    /** The same step as the web app's /connect: type the address, the phone asks it whether it is a Hearth, and only then is it remembered. */
    @Composable
    private fun Connect(@Suppress("UNUSED_PARAMETER") done: () -> Unit) {
        var address by remember { mutableStateOf(store.server.removePrefix("https://")) }
        var msg by remember { mutableStateOf("") }
        var busy by remember { mutableStateOf(false) }
        val scope = rememberCoroutineScope()
        Column(Modifier.padding(24.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text("Hearth", style = MaterialTheme.typography.headlineMedium)
            Text("Type the address of your Hearth.")
            OutlinedTextField(address, { address = it }, label = { Text("Hearth server address") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            if (msg.isNotEmpty()) Text(msg, color = MaterialTheme.colorScheme.error)
            Button(enabled = !busy, onClick = {
                val base = Api.normalize(address)
                if (base == null) { msg = "That is not an address."; return@Button }
                busy = true; msg = ""
                scope.launch {
                    val ok = withContext(Dispatchers.IO) { Api.probe(api.http, base) }
                    busy = false
                    if (!ok) { msg = "Nothing at that address answers as a Hearth."; return@launch }
                    store.server = base
                    SignInActivity.begin(this@MainActivity, base)
                }
            }) { Text(if (busy) "Checking" else "Continue") }
        }
    }

    /** The screens, in the order a field day goes. Phones show five of them along the bottom and the rest under More; a tablet shows every one down the side. */
    private val screens = listOf("Today", "Tasks", "Schedule", "Locations", "Time", "Calendar", "Chat", "Meetings", "Files", "People", "Forms", "University", "Notes", "Sites", "CRM", "Search", "Settings")
    private val primary = listOf("Today", "Tasks", "Chat", "Calendar", "More")

    @Composable
    private fun Home(onOut: () -> Unit) {
        var screen by remember { mutableStateOf("Today") }
        var more by remember { mutableStateOf(false) }
        var dm by remember { mutableStateOf<String?>(null) }
        // The badge on Chat: what has arrived in the person's conversations, read again the moment the live stream says a message came and now and then as a safety net.
        var chatUnread by remember { mutableStateOf(0) }
        LaunchedEffect(Unit) {
            suspend fun look() { runCatching { withContext(Dispatchers.IO) { api.channels().let { a -> (0 until a.length()).map { a.getJSONObject(it) }.filter { it.optBoolean("member") }.sumOf { it.optInt("unread") } } } }.onSuccess { chatUnread = it } }
            look()
            kotlinx.coroutines.coroutineScope {
                launch { StreamService.chatBus.collect { look() } }
                while (true) { kotlinx.coroutines.delay(30_000); look() }
            }
        }
        val wide = androidx.compose.ui.platform.LocalConfiguration.current.screenWidthDp >= 720
        androidx.activity.compose.BackHandler(enabled = more) { more = false }
        androidx.activity.compose.BackHandler(enabled = !more && screen != "Today") { screen = "Today" }
        val content: @Composable () -> Unit = {
            when (screen) {
                "Today" -> Today()
                "Tasks" -> TasksTab()
                "Schedule" -> ScheduleTab(api, store.me)
                "Locations" -> LocationsTab(api)
                "Time" -> TimeTab()
                "Calendar" -> CalendarTab()
                "Chat" -> ChatTab(dm) { dm = null }
                "Meetings" -> MeetingsTab(this, api)
                "Files" -> FilesTab(this, api)
                "People" -> PeopleTab(this, api) { who -> scope0.launch { runCatching { withContext(Dispatchers.IO) { api.openDm(who) } }.onSuccess { dm = it; screen = "Chat" } } }
                "Forms" -> FormsTab(api)
                "University" -> UniversityTab(this, api)
                "Notes" -> NotesTab(this, api)
                "Sites" -> SitesTab(this, api, store.server)
                "CRM" -> CrmTab(this, api)
                "Search" -> SearchTab(this, api, store)
                else -> SettingsTab(onOut)
            }
        }
        if (wide) {
            Row(Modifier.fillMaxSize()) {
                androidx.compose.material3.NavigationRail {
                    screens.forEach { s0 -> NavigationRailItem(selected = screen == s0, onClick = { screen = s0 }, icon = {}, label = { Text(if (s0 == "Chat" && chatUnread > 0) "Chat ($chatUnread)" else s0) }, alwaysShowLabel = true) }
                }
                Column(Modifier.weight(1f)) { content() }
            }
        } else {
            Column(Modifier.fillMaxSize()) {
                Column(Modifier.weight(1f)) { if (more) MoreList { s0 -> screen = s0; more = false } else content() }
                androidx.compose.material3.NavigationBar {
                    primary.forEach { s0 ->
                        val on = if (s0 == "More") screen !in primary.dropLast(1) || more else screen == s0 && !more
                        NavigationBarItem(selected = on, onClick = { if (s0 == "More") more = !more else { screen = s0; more = false } }, icon = {}, label = { Text(if (s0 == "Chat" && chatUnread > 0) "Chat ($chatUnread)" else s0) }, alwaysShowLabel = true)
                    }
                }
            }
        }
    }

    @Composable
    private fun MoreList(pick: (String) -> Unit) {
        LazyColumn(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            items(screens.filter { it !in primary.dropLast(1) }) { s0 ->
                Card(Modifier.fillMaxWidth().clickable { pick(s0) }) { Text(s0, Modifier.padding(16.dp), style = MaterialTheme.typography.titleMedium) }
            }
        }
    }

    @Composable
    private fun Today() {
        val scope = rememberCoroutineScope()
        var sites by remember { mutableStateOf(listOf<Pair<String, String>>()) }
        var site by remember { mutableStateOf("") }
        var clockedIn by remember { mutableStateOf(false) }
        var status by remember { mutableStateOf("") }
        var busy by remember { mutableStateOf(false) }
        val askLocation = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { }

        fun refresh() = scope.launch {
            runCatching {
                withContext(Dispatchers.IO) {
                    val now = api.clockNow()
                    val mine = now.optJSONArray("clocked_in")?.length() ?: 0
                    val ss = api.sites()
                    Triple(mine > 0, (0 until ss.length()).map { ss.getJSONObject(it) }.map { it.getString("id") to it.optString("name") }, now)
                }
            }.onSuccess { (inNow, ss, _) -> clockedIn = inNow; sites = ss; if (site.isEmpty()) site = ss.firstOrNull()?.first ?: "" }
                .onFailure { status = it.message ?: "Could not reach Hearth" }
        }
        LaunchedEffect(Unit) { refresh() }

        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(if (clockedIn) "You are clocked in." else "You are clocked out.", style = MaterialTheme.typography.titleLarge)
            sites.forEach { (id, name) ->
                Row { if (site == id) Button(onClick = {}) { Text(name) } else OutlinedButton(onClick = { site = id }) { Text(name) } }
            }
            Button(enabled = !busy && site.isNotEmpty(), modifier = Modifier.fillMaxWidth(), onClick = {
                if (checkSelfPermission(Manifest.permission.ACCESS_FINE_LOCATION) != PackageManager.PERMISSION_GRANTED) askLocation.launch(Manifest.permission.ACCESS_FINE_LOCATION)
                busy = true
                scope.launch {
                    val loc = withContext(Dispatchers.IO) { lastFix() }
                    val r = runCatching {
                        withContext(Dispatchers.IO) {
                            val o: JSONObject = if (clockedIn) api.clockOut(site, loc?.latitude, loc?.longitude, loc?.accuracy?.toDouble())
                            else api.clockIn(site, loc?.latitude, loc?.longitude, loc?.accuracy?.toDouble())
                            o
                        }
                    }
                    busy = false
                    r.onSuccess { status = if (it.optBoolean("flagged")) "Saved. It was outside the location and goes to your approver." else "Saved."; refresh() }
                        .onFailure { status = it.message ?: "Could not save the punch" }
                }
            }) { Text(if (clockedIn) "Clock out" else "Clock in") }
            if (status.isNotEmpty()) Text(status)
        }
    }

    /** A fresh fix when the phone can give one within six seconds, otherwise the newest one it remembers; null with no permission or no fix at all. */
    @Suppress("MissingPermission")
    private fun lastFix(): Location? {
        if (checkSelfPermission(Manifest.permission.ACCESS_FINE_LOCATION) != PackageManager.PERMISSION_GRANTED) return null
        val lm = getSystemService(LocationManager::class.java)
        val fresh = java.util.concurrent.atomic.AtomicReference<Location?>(null)
        val gate = java.util.concurrent.CountDownLatch(1)
        val provider = listOf(LocationManager.GPS_PROVIDER, LocationManager.NETWORK_PROVIDER, LocationManager.FUSED_PROVIDER).firstOrNull { runCatching { lm.isProviderEnabled(it) }.getOrDefault(false) }
        if (provider != null) {
            runCatching {
                val listener = object : android.location.LocationListener {
                    override fun onLocationChanged(l: Location) { fresh.set(l); gate.countDown() }
                    @Deprecated("Deprecated in API 29") override fun onStatusChanged(p: String?, st: Int, e: Bundle?) {}
                    override fun onProviderEnabled(p: String) {}
                    override fun onProviderDisabled(p: String) {}
                }
                lm.requestLocationUpdates(provider, 0L, 0f, listener, android.os.Looper.getMainLooper())
                gate.await(6, java.util.concurrent.TimeUnit.SECONDS)
                lm.removeUpdates(listener)
            }
        }
        return fresh.get() ?: lm.getProviders(true).mapNotNull { runCatching { lm.getLastKnownLocation(it) }.getOrNull() }.maxByOrNull { it.time }
    }

    @OptIn(androidx.compose.foundation.layout.ExperimentalLayoutApi::class)
    @Composable
    private fun CalendarTab() {
        var events by remember { mutableStateOf(listOf<JSONObject>()) }
        var offered by remember { mutableStateOf(listOf<JSONObject>()) }
        var chosen by remember { mutableStateOf(store.holidays) }
        var err by remember { mutableStateOf("") }
        LaunchedEffect(chosen) {
            runCatching {
                withContext(Dispatchers.IO) {
                    val z = Zones.id
                    val from = LocalDate.now(z).atStartOfDay(z)
                    val body = api.calendarWith(from.format(DateTimeFormatter.ISO_OFFSET_DATE_TIME), from.plusDays(14).format(DateTimeFormatter.ISO_OFFSET_DATE_TIME), chosen)
                    val arr = body.optJSONArray("events") ?: JSONArray()
                    val hol = body.optJSONArray("holiday_calendars") ?: JSONArray()
                    Pair((0 until arr.length()).map { arr.getJSONObject(it) }, (0 until hol.length()).map { hol.getJSONObject(it) })
                }
            }.onSuccess { events = it.first; offered = it.second; err = "" }.onFailure { err = it.message ?: "Could not read the calendar" }
        }
        LazyColumn(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (offered.isNotEmpty()) item {
                Column {
                    Text("Holidays", style = MaterialTheme.typography.titleSmall)
                    androidx.compose.foundation.layout.FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        offered.forEach { h ->
                            val key = h.optString("key")
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Checkbox(checked = key in chosen, onCheckedChange = { on ->
                                    chosen = if (on) chosen + key else chosen - key
                                    store.holidays = chosen
                                })
                                Text(h.optString("name"))
                            }
                        }
                    }
                }
            }
            if (err.isNotEmpty()) item { Text(err) }
            if (err.isEmpty() && events.isEmpty()) item { Text("Nothing in the next two weeks.") }
            items(events) { e ->
                Card(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp)) {
                        Text(e.optString("title"), style = MaterialTheme.typography.titleMedium)
                        Text(Zones.show(e.optString("starts")) + if (e.optString("place").isNotEmpty()) "  " + e.optString("place") else "")
                    }
                }
            }
        }
    }

    /** The person's assigned tasks and work orders; opening one shows its status, notes and photographs, all of which work with no signal and send when it returns. */
    @OptIn(ExperimentalFoundationApi::class, androidx.compose.foundation.layout.ExperimentalLayoutApi::class)
    @Composable
    private fun TasksTab() {
        val scope = rememberCoroutineScope()
        // Long-press a task to start selecting; then tap more. The bar acts on all of them with the same per-task checks the web list uses.
        var picked by remember { mutableStateOf(setOf<String>()) }
        var bulkNote by remember { mutableStateOf("") }
        var batch by remember { mutableStateOf("") }
        var menu by remember { mutableStateOf("") }
        var dialog by remember { mutableStateOf("") }
        var bulkOpts by remember { mutableStateOf<BulkOptions?>(null) }
        var open by remember { mutableStateOf<JSONObject?>(null) }
        var list by remember { mutableStateOf(listOf<JSONObject>()) }
        var err by remember { mutableStateOf("") }
        var waiting by remember { mutableStateOf(queue.size) }
        fun load() = scope.launch {
            runCatching { withContext(Dispatchers.IO) { runCatching { queue.flush() }; api.myTasks().let { a -> (0 until a.length()).map { a.getJSONObject(it) } } } }
                .onSuccess { list = it; err = "" }.onFailure { err = (it.message ?: "Could not read your tasks") + if (list.isNotEmpty()) " Showing what was loaded." else "" }
            waiting = queue.size
        }
        LaunchedEffect(Unit) { while (true) { load().join(); kotlinx.coroutines.delay(20_000) } }
        val wide = androidx.compose.ui.platform.LocalConfiguration.current.screenWidthDp >= 720
        val o = open
        androidx.activity.compose.BackHandler(enabled = o != null || picked.isNotEmpty()) { if (picked.isNotEmpty()) picked = emptySet() else { open = null; load() } }
        fun bulk(op: JSONObject) = scope.launch {
            val ids = picked.toList()
            runCatching { withContext(Dispatchers.IO) { api.bulkTasks(ids, op) } }
                .onSuccess { r ->
                    val sk = r.optJSONArray("skipped")?.let { a -> (0 until a.length()).map { a.getJSONObject(it) } }.orEmpty()
                    bulkNote = "Changed ${r.optInt("applied")} of ${ids.size}" + if (sk.isNotEmpty()) ". Skipped ${sk.map { it.optString("id") }.toSet().size}: " + sk.take(3).joinToString("; ") { (it.optString("title").ifEmpty { "A task" }) + " (" + it.optString("reason") + ")" } else ""
                    batch = r.optString("batch")
                    picked = emptySet(); menu = ""
                    load()
                }.onFailure { bulkNote = it.message ?: "Could not change them" }
        }
        fun openDialog(kind: String) = scope.launch {
            menu = ""
            if (bulkOpts == null) runCatching { withContext(Dispatchers.IO) { BulkOptions.of(api.bulkTaskOptions()) } }.onSuccess { bulkOpts = it }
            dialog = kind
        }
        fun undo() = scope.launch {
            val b = batch
            runCatching { withContext(Dispatchers.IO) { api.undoBulkTasks(b) } }
                .onSuccess { bulkNote = "Undone for ${it.optInt("applied")} tasks"; batch = ""; load() }.onFailure { bulkNote = it.message ?: "Could not undo" }
        }
        if (dialog.isNotEmpty()) BulkDialog(dialog, bulkOpts, (if (dialog == "merge") list.filter { it.optString("id") in picked } else list.filter { it.optString("id") !in picked }).map { it.optString("id") to it.optString("title") }, onPick = { op -> dialog = ""; bulk(op) }, onDismiss = { dialog = "" })
        val listPane: @Composable () -> Unit = {
            LazyColumn(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (waiting > 0) item { Text("$waiting waiting to send", color = MaterialTheme.colorScheme.primary) }
                if (err.isNotEmpty()) item { Text(err) }
                if (err.isEmpty() && list.isEmpty()) item { Text("Nothing is assigned to you.") }
                if (bulkNote.isNotEmpty()) item {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(bulkNote, Modifier.weight(1f))
                        if (batch.isNotEmpty()) TextButton(onClick = { undo() }) { Text("Undo") }
                        TextButton(onClick = { bulkNote = ""; batch = "" }) { Text("Dismiss") }
                    }
                }
                if (picked.isNotEmpty()) item {
                    Column {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Checkbox(checked = picked.size == list.size, onCheckedChange = { on -> picked = if (on) list.map { it.optString("id") }.toSet() else emptySet() })
                            Text("${picked.size} selected", Modifier.weight(1f))
                            TextButton(onClick = { picked = emptySet() }) { Text("Clear") }
                        }
                        androidx.compose.foundation.layout.FlowRow(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                            Box {
                                OutlinedButton(onClick = { menu = "status" }) { Text("Status") }
                                DropdownMenu(expanded = menu == "status", onDismissRequest = { menu = "" }) {
                                    listOf("todo", "in_progress", "blocked", "done", "cancelled").forEach { s -> DropdownMenuItem(text = { Text(s.replace('_', ' ')) }, onClick = { bulk(JSONObject().put("status", s)) }) }
                                }
                            }
                            Box {
                                OutlinedButton(onClick = { menu = "prio" }) { Text("Priority") }
                                DropdownMenu(expanded = menu == "prio", onDismissRequest = { menu = "" }) {
                                    listOf("Urgent" to 3, "High" to 2, "Normal" to 1, "Low" to 0).forEach { (n, v) -> DropdownMenuItem(text = { Text(n) }, onClick = { bulk(JSONObject().put("priority", v)) }) }
                                }
                            }
                            Box {
                                OutlinedButton(onClick = { menu = "due" }) { Text("Due date") }
                                DropdownMenu(expanded = menu == "due", onDismissRequest = { menu = "" }) {
                                    val today = LocalDate.now(Zones.id)
                                    listOf("Today" to today, "Tomorrow" to today.plusDays(1), "Next week" to today.plusDays(7)).forEach { (n, d) -> DropdownMenuItem(text = { Text(n) }, onClick = { bulk(JSONObject().put("due", d.toString())) }) }
                                    DropdownMenuItem(text = { Text("Clear") }, onClick = { bulk(JSONObject().put("due", "")) })
                                }
                            }
                            Box {
                                OutlinedButton(onClick = { menu = "who" }) { Text("Assignees") }
                                DropdownMenu(expanded = menu == "who", onDismissRequest = { menu = "" }) {
                                    DropdownMenuItem(text = { Text("Add me") }, onClick = { bulk(JSONObject().put("assignees_add", org.json.JSONArray().put(store.me))) })
                                    DropdownMenuItem(text = { Text("Remove me") }, onClick = { bulk(JSONObject().put("assignees_remove", org.json.JSONArray().put(store.me))) })
                                    DropdownMenuItem(text = { Text("Pick people") }, onClick = { openDialog("who") })
                                }
                            }
                            Box {
                                OutlinedButton(onClick = { menu = "more" }) { Text("More") }
                                DropdownMenu(expanded = menu == "more", onDismissRequest = { menu = "" }) {
                                    DropdownMenuItem(text = { Text("Move to a space") }, onClick = { openDialog("move") })
                                    DropdownMenuItem(text = { Text("Convert to subtask") }, onClick = { openDialog("parent") })
                                    DropdownMenuItem(text = { Text("Set dependency") }, onClick = { openDialog("dep") })
                                    DropdownMenuItem(text = { Text("Custom field") }, onClick = { openDialog("field") })
                                    DropdownMenuItem(text = { Text("Tags") }, onClick = { openDialog("tags") })
                                    DropdownMenuItem(text = { Text("Task type or milestone") }, onClick = { openDialog("type") })
                                    DropdownMenuItem(text = { Text("Start date") }, onClick = { openDialog("start") })
                                    DropdownMenuItem(text = { Text("Time estimate") }, onClick = { openDialog("est") })
                                    DropdownMenuItem(text = { Text("Also show in a list") }, onClick = { openDialog("lists") })
                                    DropdownMenuItem(text = { Text("Merge tasks") }, onClick = { openDialog("merge") })
                                }
                            }
                            OutlinedButton(onClick = { openDialog("dup") }) { Text("Duplicate") }
                            OutlinedButton(onClick = { bulk(JSONObject().put("archive", true)) }) { Text("Archive") }
                        }
                    }
                }
                items(list) { t ->
                    val st = t.optJSONObject("task")?.optString("status").orEmpty()
                    val id = t.optString("id")
                    Card(Modifier.fillMaxWidth().combinedClickable(
                        onClick = { if (picked.isNotEmpty()) picked = if (id in picked) picked - id else picked + id else open = t },
                        onLongClick = { picked = picked + id },
                    )) {
                        Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically) {
                            if (picked.isNotEmpty()) Checkbox(checked = id in picked, onCheckedChange = { on -> picked = if (on) picked + id else picked - id })
                            Column {
                                Text(t.optString("title"), style = MaterialTheme.typography.titleMedium)
                                Text(st.replace('_', ' '))
                            }
                        }
                    }
                }
            }
        }
        if (wide) {
            Row(Modifier.fillMaxSize()) {
                Column(Modifier.weight(1f)) { listPane() }
                Column(Modifier.weight(1.4f)) {
                    if (o != null) key(o.optString("id")) { TaskDetail(o, onBack = { open = null; load() }) { waiting = queue.size } }
                    else Text("Pick a task to see its steps, notes and photos.", Modifier.padding(24.dp))
                }
            }
        } else if (o != null) {
            TaskDetail(o, onBack = { open = null; load() }) { waiting = queue.size }
        } else listPane()
    }

    @Composable
    private fun TaskDetail(t: JSONObject, onBack: () -> Unit, onQueued: () -> Unit) {
        val scope = rememberCoroutineScope()
        val id = t.optString("id")
        var status by remember { mutableStateOf(t.optJSONObject("task")?.optString("status").orEmpty()) }
        var note by remember { mutableStateOf("") }
        var msg by remember { mutableStateOf("") }
        val version = t.optLong("version")
        fun send() = scope.launch { withContext(Dispatchers.IO) { runCatching { queue.flush() } }; onQueued() }
        val shot = remember { java.io.File(cacheDir, "photos").apply { mkdirs() }.let { java.io.File(it, "next.jpg") } }
        val take = rememberLauncherForActivityResult(ActivityResultContracts.TakePicture()) { ok ->
            if (ok) { queue.add("/documents/$id/files", mapOf("caption" to "From the phone"), photo = shot); msg = "Photo kept. It sends when there is a signal."; onQueued(); send() }
        }
        var steps by remember { mutableStateOf(listOf<JSONObject>()) }
        LaunchedEffect(id) { runCatching { withContext(Dispatchers.IO) { api.checklist(id).let { a -> (0 until a.length()).map { a.getJSONObject(it) } } } }.onSuccess { steps = it } }
        val ticked = remember { mutableStateOf(setOf<String>()) }
        androidx.compose.foundation.lazy.LazyColumn(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) { item { Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            OutlinedButton(onClick = onBack) { Text("Back") }
            Text(t.optString("title"), style = MaterialTheme.typography.titleLarge)
            if (steps.isNotEmpty()) Text("Steps", style = MaterialTheme.typography.titleMedium)
            steps.forEach { st ->
                val sid = st.optString("id"); val done = st.optBoolean("done") || sid in ticked.value
                Row(verticalAlignment = Alignment.CenterVertically) {
                    androidx.compose.material3.Checkbox(checked = done, onCheckedChange = { on ->
                        if (on && !done) { queue.add("/documents/$id/checklist/$sid", mapOf("done" to "1")); ticked.value = ticked.value + sid; msg = "Step ticked. It sends when there is a signal."; onQueued(); send() }
                    })
                    Text(st.optString("text"))
                }
            }
            if (t.optString("body").isNotBlank()) Text(t.optString("body").take(600))
            Text("Status: ${status.replace('_', ' ')}")
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                listOf("todo" to "To do", "in_progress" to "Doing", "blocked" to "Blocked", "done" to "Done").forEach { (k, label) ->
                    if (status == k) Button(onClick = {}, contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 10.dp)) { Text(label) }
                    else OutlinedButton(onClick = {
                        queue.add("/documents/$id/status", mapOf("status" to k, "version" to version.toString()))
                        status = k; msg = "Saved. It sends when there is a signal."; onQueued(); send()
                    }, contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 10.dp)) { Text(label) }
                }
            }
            OutlinedTextField(note, { note = it }, label = { Text("Add a note") }, modifier = Modifier.fillMaxWidth())
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(enabled = note.isNotBlank(), onClick = {
                    queue.add("/documents/$id/comments", mapOf("body" to note)); note = ""; msg = "Note kept. It sends when there is a signal."; onQueued(); send()
                }) { Text("Save note") }
                OutlinedButton(onClick = {
                    val uri = androidx.core.content.FileProvider.getUriForFile(this@MainActivity, "$packageName.photos", shot)
                    take.launch(uri)
                }) { Text("Take photo") }
            }
            if (msg.isNotEmpty()) Text(msg)
        } } }
    }

    private fun hm(min: Int) = "${min / 60}h ${min % 60}m"

    /** Hours for the week: what the person recorded and whether it waits, a form to record more, and the hours that wait on their own decision. */
    @Composable
    private fun TimeTab() {
        val scope = rememberCoroutineScope()
        var entries by remember { mutableStateOf(listOf<JSONObject>()) }
        var total by remember { mutableStateOf(0) }
        var waiting by remember { mutableStateOf(listOf<JSONObject>()) }
        var hours by remember { mutableStateOf("") }
        var mins by remember { mutableStateOf("") }
        var note by remember { mutableStateOf("") }
        var msg by remember { mutableStateOf("") }
        // Whose hours: the server lists the people this person may open (their people, or everybody for the Executive team) and nobody else gets a picker.
        var people by remember { mutableStateOf(listOf<Pair<String, String>>()) }
        var whose by remember { mutableStateOf("") }
        var pickOpen by remember { mutableStateOf(false) }
        fun load() = scope.launch {
            runCatching {
                withContext(Dispatchers.IO) {
                    val t = api.myTime(whose)
                    val pl = t.optJSONArray("people")
                    people = (0 until (pl?.length() ?: 0)).map { pl!!.getJSONObject(it).let { o -> o.optString("id") to o.optString("name") } }
                    val a = t.optJSONArray("entries")
                    val ap = runCatching { api.approvals() }.getOrNull()
                    Triple(t.optInt("minutes"), (0 until (a?.length() ?: 0)).map { a!!.getJSONObject(it) }, (0 until (ap?.length() ?: 0)).map { ap!!.getJSONObject(it) })
                }
            }.onSuccess { (m, e, w) -> total = m; entries = e; waiting = w }.onFailure { msg = it.message ?: "Could not read your hours" }
        }
        LaunchedEffect(whose) { load() }
        LazyColumn(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (people.size > 1) item {
                Box {
                    OutlinedButton(onClick = { pickOpen = true }) { Text("Showing: " + (people.firstOrNull { (id, _) -> id == (if (whose.isEmpty()) people[0].first else whose) }?.second ?: people[0].second) + if (whose.isEmpty()) " (me)" else "") }
                    DropdownMenu(expanded = pickOpen, onDismissRequest = { pickOpen = false }) {
                        people.forEachIndexed { i, (id, name) -> DropdownMenuItem(text = { Text(name + if (i == 0) " (me)" else "") }, onClick = { whose = if (i == 0) "" else id; pickOpen = false }) }
                    }
                }
            }
            item { Text(if (whose.isEmpty()) "This week: ${hm(total)}" else "This week, read only: ${hm(total)}", style = MaterialTheme.typography.titleLarge) }
            if (whose.isEmpty()) item {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(hours, { hours = it.filter(Char::isDigit) }, label = { Text("Hours") }, singleLine = true, modifier = Modifier.weight(1f))
                    OutlinedTextField(mins, { mins = it.filter(Char::isDigit) }, label = { Text("Minutes") }, singleLine = true, modifier = Modifier.weight(1f))
                }
            }
            if (whose.isEmpty()) item { OutlinedTextField(note, { note = it }, label = { Text("What was it") }, modifier = Modifier.fillMaxWidth()) }
            if (whose.isEmpty()) item {
                Button(onClick = {
                    val m = (hours.toIntOrNull() ?: 0) * 60 + (mins.toIntOrNull() ?: 0)
                    scope.launch {
                        runCatching { withContext(Dispatchers.IO) { api.logTime(m, note) } }
                            .onSuccess { hours = ""; mins = ""; note = ""; msg = "Saved."; load() }.onFailure { msg = it.message ?: "Could not save" }
                    }
                }) { Text("Submit time") }
            }
            if (msg.isNotEmpty()) item { Text(msg) }
            items(entries) { e ->
                Card(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp)) {
                        Text("${e.optString("started").take(10)}  ${hm(e.optInt("minutes"))}  ${e.optString("status").replace('_', ' ')}", style = MaterialTheme.typography.titleSmall)
                        if (e.optString("note").isNotEmpty()) Text(e.optString("note"))
                        if (e.optString("decided_note").isNotEmpty()) Text(e.optString("decided_note"))
                    }
                }
            }
            if (waiting.isNotEmpty()) item { Text("Waiting on you", style = MaterialTheme.typography.titleMedium) }
            items(waiting) { e ->
                Card(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp)) {
                        Text("${e.optString("person")}  ${e.optString("started").take(10)}  ${hm(e.optInt("minutes"))}")
                        if (e.optString("note").isNotEmpty()) Text(e.optString("note"))
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Button(onClick = { scope.launch { runCatching { withContext(Dispatchers.IO) { api.decide(e.optString("id"), "approve") } }.onSuccess { load() }.onFailure { msg = it.message ?: "No" } } }) { Text("Approve") }
                            OutlinedButton(onClick = { scope.launch { runCatching { withContext(Dispatchers.IO) { api.decide(e.optString("id"), "back", "Please check these hours") } }.onSuccess { load() }.onFailure { msg = it.message ?: "No" } } }) { Text("Send back") }
                        }
                    }
                }
            }
        }
    }

    @Composable
    private fun ChatTab(openId: String? = null, consumed: () -> Unit = {}) {
        var open by remember { mutableStateOf<Pair<String, String>?>(null) }
        LaunchedEffect(openId) { if (openId != null) { open = openId to "Direct message"; consumed() } }
        val o = open
        androidx.activity.compose.BackHandler(enabled = o != null) { open = null }
        val wide = androidx.compose.ui.platform.LocalConfiguration.current.screenWidthDp >= 720
        if (wide) {
            Row(Modifier.fillMaxSize()) {
                Column(Modifier.weight(1f)) { ChannelList { id, name -> open = id to name } }
                Column(Modifier.weight(1.6f)) {
                    if (o != null) key(o.first) { ChatRoom(o.first, o.second, { i, n -> open = i to n }) { open = null } } else Text("Pick a conversation.", Modifier.padding(24.dp))
                }
            }
        } else if (o == null) ChannelList { id, name -> open = id to name } else ChatRoom(o.first, o.second, { i, n -> open = i to n }) { open = null }
    }

    @Composable
    private fun ChannelList(onOpen: (String, String) -> Unit) {
        var list by remember { mutableStateOf(listOf<JSONObject>()) }
        var err by remember { mutableStateOf("") }
        LaunchedEffect(Unit) {
            suspend fun look() {
                runCatching { withContext(Dispatchers.IO) { api.channels().let { a -> (0 until a.length()).map { a.getJSONObject(it) } } } }
                    .onSuccess { l -> list = l.filter { it.optBoolean("member") }.sortedByDescending { it.optString("lastAt") }; err = "" }
                    .onFailure { err = it.message ?: "Could not read chat" }
            }
            look()
            kotlinx.coroutines.coroutineScope {
                launch { StreamService.chatBus.collect { look() } }
                while (true) { kotlinx.coroutines.delay(30_000); look() }
            }
        }
        val scopeL = rememberCoroutineScope()
        LazyColumn(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (err.isNotEmpty()) item { Text(err) }
            if (list.any { it.optInt("unread") > 0 }) item {
                OutlinedButton(onClick = {
                    val ids = ChatLogic.toMarkRead(list.associate { it.optString("id") to it.optInt("unread") })
                    scopeL.launch { runCatching { withContext(Dispatchers.IO) { api.markRead(ids) } }.onSuccess { list = list.map { c -> if (c.optString("id") in ids) JSONObject(c.toString()).put("unread", 0) else c } }.onFailure { err = it.message ?: "Could not mark read" } }
                }) { Text("Mark all read") }
            }
            items(list) { c ->
                val peers = c.optJSONArray("peers")?.let { a -> (0 until a.length()).map { a.optString(it) } }.orEmpty()
                val name = c.optString("name").ifEmpty { peers.joinToString(", ").ifEmpty { "Direct message" } }
                Card(Modifier.fillMaxWidth().clickable { onOpen(c.optString("id"), name) }) {
                    Column(Modifier.padding(12.dp)) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                            Text(name, style = MaterialTheme.typography.titleMedium)
                            if (c.optInt("unread") > 0) Text("${c.optInt("unread")} new", color = MaterialTheme.colorScheme.primary)
                        }
                        if (c.optString("lastLine").isNotEmpty()) Text(c.optString("lastLine"), maxLines = 1)
                    }
                }
            }
        }
    }

    @OptIn(ExperimentalFoundationApi::class)
    @Composable
    private fun ChatRoom(id: String, name: String, onOpen: (String, String) -> Unit, onBack: () -> Unit) {
        val scope = rememberCoroutineScope()
        var msgs by remember { mutableStateOf(listOf<JSONObject>()) }
        var draft by remember { mutableStateOf("") }
        var err by remember { mutableStateOf("") }
        var bell by remember(id) { mutableStateOf(Bell.All) }
        var bellMenu by remember { mutableStateOf(false) }
        var mutedUntil by remember(id) { mutableStateOf("") }
        var forwarding by remember { mutableStateOf<JSONObject?>(null) }
        var eventing by remember { mutableStateOf<String?>(null) }
        var chans by remember { mutableStateOf(listOf<JSONObject>()) }
        var note by remember { mutableStateOf("") }
        var lastRead by remember(id) { mutableStateOf("") }
        var searching by remember(id) { mutableStateOf(false) }
        var emojiFor by remember(id) { mutableStateOf("") }
        var q by remember(id) { mutableStateOf("") }
        var hits by remember(id) { mutableStateOf(listOf<JSONObject>()) }
        val listState = androidx.compose.foundation.lazy.rememberLazyListState()
        var menuFor by remember { mutableStateOf("") }
        var editing by remember { mutableStateOf<JSONObject?>(null) }
        var thread by remember { mutableStateOf<JSONObject?>(null) }
        androidx.compose.runtime.DisposableEffect(id) { StreamService.openChat = id; onDispose { if (StreamService.openChat == id) StreamService.openChat = null } }
        // New messages arrive over the live stream (StreamService.chatBus) the moment they are posted; the slow loop is only a safety net.
        LaunchedEffect(id) {
            runCatching { withContext(Dispatchers.IO) { api.channels() } }.onSuccess { a ->
                (0 until a.length()).map { a.getJSONObject(it) }.also { l -> chans = l }.firstOrNull { it.optString("id") == id }?.let { bell = Bell.of(it.optString("notify")); mutedUntil = if (it.isNull("mutedUntil")) "" else it.optString("mutedUntil") }
            }
        }
        LaunchedEffect(id) {
            suspend fun look() {
                runCatching { withContext(Dispatchers.IO) { api.messagesPage(id) } }
                    .onSuccess { r -> if (lastRead.isEmpty()) lastRead = r.optString("lastRead"); msgs = (r.optJSONArray("messages") ?: org.json.JSONArray()).let { a -> (0 until a.length()).map { a.getJSONObject(it) } }.sortedBy { it.optString("createdAt") }; err = "" }
                    .onFailure { err = it.message ?: "Could not read the channel" }
            }
            look()
            kotlinx.coroutines.coroutineScope {
                launch { StreamService.chatBus.collect { if (it == id) look() } }
                while (true) { kotlinx.coroutines.delay(20_000); look() }
            }
        }
        fun refresh() { scope.launch { runCatching { withContext(Dispatchers.IO) { api.messages(id) } }.onSuccess { a -> msgs = (0 until a.length()).map { a.getJSONObject(it) }.sortedBy { it.optString("createdAt") } } } }
        fun act(block: () -> Unit) { scope.launch { runCatching { withContext(Dispatchers.IO) { block() } }.onSuccess { refresh() }.onFailure { err = it.message ?: "That did not go through" } } }
        fun copy(label: String, text: String) { getSystemService(android.content.ClipboardManager::class.java).setPrimaryClip(android.content.ClipData.newPlainText(label, text)) }
        Column(Modifier.fillMaxSize().padding(12.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                OutlinedButton(onClick = onBack) { Text("Back") }
                Text("  $name", style = MaterialTheme.typography.titleMedium, modifier = Modifier.weight(1f))
            }
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                val here = chans.firstOrNull { it.optString("id") == id }
                val peerN = here?.optJSONArray("peers")?.length() ?: 0
                fun startCall(call: Boolean) { scope.launch { runCatching { withContext(Dispatchers.IO) { api.startChannelMeeting(id, call) } }.onSuccess { m -> startActivity(Intent(this@MainActivity, MeetingRoomActivity::class.java).putExtra("id", m.getString("id")).putExtra("title", if (call) "Call" else "Huddle").putExtra("audio", m.optBoolean("audio"))) }.onFailure { err = it.message ?: "Could not start it" } } }
                ChatLogic.startButtons(here?.optString("kind").orEmpty(), peerN).forEach { b ->
                    OutlinedButton(modifier = Modifier.weight(1f), contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 8.dp), onClick = {
                        when (b) { "Call" -> startCall(true); "Huddle" -> startCall(false)
                            else -> scope.launch { runCatching { withContext(Dispatchers.IO) { api.startMeeting(name) } }.onSuccess { m -> startActivity(Intent(this@MainActivity, MeetingRoomActivity::class.java).putExtra("id", m.getString("id")).putExtra("title", m.optString("title"))) }.onFailure { err = it.message ?: "Could not start it" } } }
                    }) { Text(b, maxLines = 1) }
                }
            }
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                OutlinedButton(modifier = Modifier.weight(1f), contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 8.dp), onClick = { searching = !searching; if (!searching) { q = ""; hits = emptyList() } }) { Text("Search", maxLines = 1) }
                OutlinedButton(modifier = Modifier.weight(1.2f), contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 8.dp), onClick = {
                    scope.launch {
                        runCatching { withContext(Dispatchers.IO) { api.channels().let { x -> (0 until x.length()).map { x.getJSONObject(it) }.filter { it.optBoolean("member") } } } }.onSuccess { l ->
                            chans = l
                            val n = ChatLogic.nextUnread(l.map { it.optString("id") }, l.associate { it.optString("id") to it.optInt("unread") }, id)
                            val c = l.firstOrNull { it.optString("id") == n }
                            if (n != null && c != null) {
                                val peers = c.optJSONArray("peers")?.let { x -> (0 until x.length()).map { x.optString(it) } }.orEmpty()
                                onOpen(n, c.optString("name").ifEmpty { peers.joinToString(", ").ifEmpty { "Direct message" } })
                            } else note = "Nothing else is unread"
                        }.onFailure { err = it.message ?: "Could not look" }
                    }
                }) { Text("Next unread", maxLines = 1) }
                Box(Modifier.weight(1.2f)) {
                    OutlinedButton(modifier = Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 8.dp), onClick = { bellMenu = true }) { Text(if (ChatLogic.muted(mutedUntil)) "Bell: Muted" else "Bell: " + bell.short, maxLines = 1) }
                    DropdownMenu(bellMenu, { bellMenu = false }) {
                        Bell.entries.forEach { b ->
                            DropdownMenuItem(text = { Text((if (b == bell) "\u2713 " else "") + b.label) }, onClick = {
                                bellMenu = false
                                val was = bell
                                val wasMute = mutedUntil
                                bell = b; mutedUntil = ""
                                scope.launch { runCatching { withContext(Dispatchers.IO) { api.setNotify(id, b.mode) } }.onFailure { bell = was; mutedUntil = wasMute; err = it.message ?: "Could not change the bell" } }
                            })
                        }
                        listOf("1h" to "Mute for 1 hour", "8h" to "Mute for 8 hours", "tomorrow" to "Mute until tomorrow").forEach { (k, label) ->
                            DropdownMenuItem(text = { Text(label) }, onClick = {
                                bellMenu = false
                                val until = ChatLogic.muteEnd(k, java.time.ZonedDateTime.now()).toInstant().toString()
                                val wasMute = mutedUntil
                                mutedUntil = until
                                scope.launch { runCatching { withContext(Dispatchers.IO) { api.muteUntil(id, until) } }.onFailure { mutedUntil = wasMute; err = it.message ?: "Could not mute" } }
                            })
                        }
                    }
                }
            }
            if (ChatLogic.muted(mutedUntil)) Text("Muted until " + Zones.show(mutedUntil), style = MaterialTheme.typography.labelSmall)
            if (note.isNotEmpty()) Text(note, style = MaterialTheme.typography.labelMedium)
            if (err.isNotEmpty()) Text(err)
            if (searching) {
                OutlinedTextField(q, { q = it; scope.launch { hits = if (it.trim().length < 2) emptyList() else runCatching { withContext(Dispatchers.IO) { api.searchIn(id, it.trim()).let { a -> (0 until a.length()).map { a.getJSONObject(it) } } } }.getOrElse { err = it.message ?: "Search failed"; emptyList() } } },
                    modifier = Modifier.fillMaxWidth(), label = { Text("Search this conversation") })
                hits.take(8).forEach { h ->
                    TextButton(onClick = {
                        val at = msgs.indexOfFirst { it.optString("id") == h.optString("id") }
                        if (at >= 0) { searching = false; q = ""; hits = emptyList(); scope.launch { listState.animateScrollToItem(at) } } else note = "That message is further back"
                    }) { Text(h.optString("author") + ": " + ChatLogic.excerpt(h.optString("excerpt")), maxLines = 1) }
                }
            }
            val bar = ChatLogic.unread(msgs.map { ChatLogic.Line(it.optString("createdAt"), it.optBoolean("mine")) }, lastRead)
            if (bar.second > 0) Row(verticalAlignment = Alignment.CenterVertically) {
                Text("${bar.second} new since " + Zones.show(lastRead), Modifier.weight(1f), style = MaterialTheme.typography.labelMedium)
                TextButton(onClick = { scope.launch { listState.animateScrollToItem(bar.first) } }) { Text("Jump to first unread") }
                TextButton(onClick = { lastRead = msgs.lastOrNull()?.optString("createdAt").orEmpty() }) { Text("Dismiss") }
            }
            LazyColumn(Modifier.weight(1f).padding(vertical = 8.dp), state = listState, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                items(msgs, key = { it.optString("id") }) { m ->
                    val mid = m.optString("id")
                    Box {
                        Column(Modifier.fillMaxWidth().combinedClickable(onClick = {}, onLongClick = { menuFor = mid })) {
                            Text(m.optString("author") + "  " + Zones.show(m.optString("createdAt")) + if (m.optString("editedAt").isNotEmpty()) "  (edited)" else "", style = MaterialTheme.typography.labelSmall)
                            Text(ChatLogic.text(m.optString("body")))
                            // A huddle's line carries the meeting's address: one tap joins it in the native room.
                            Regex("/meetings/([0-9A-Za-z-]+)").find(m.optString("body"))?.let { hit ->
                                OutlinedButton(onClick = { startActivity(Intent(this@MainActivity, MeetingRoomActivity::class.java).putExtra("id", hit.groupValues[1]).putExtra("title", "Huddle")) }) { Text("Join the huddle") }
                            }
                            val rs = m.optJSONArray("reactions")
                            if (rs != null && rs.length() > 0) Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                for (i in 0 until rs.length()) {
                                    val r = rs.getJSONObject(i)
                                    val on = r.optBoolean("mine")
                                    val chipText = r.optString("emoji") + " " + r.optInt("count")
                                    if (on) Button(onClick = { act { api.react(mid, r.optString("emoji")) } }) { Text(chipText) } else OutlinedButton(onClick = { act { api.react(mid, r.optString("emoji")) } }) { Text(chipText) }
                                }
                            }
                            val rl = ChatLogic.replyLine(m.optInt("replies"))
                            if (rl.isNotEmpty() && m.optString("parentId").isEmpty()) TextButton(onClick = { thread = m }) { Text(rl) }
                        }
                        DropdownMenu(menuFor == mid, { menuFor = "" }) {
                            val acts = ChatLogic.actions(m.optBoolean("mine"), false)
                            ChatLogic.realNameLine(m.optString("author"), m.optString("authorReal")).takeIf { it.isNotEmpty() }?.let { line -> Text(line, Modifier.padding(horizontal = 16.dp, vertical = 8.dp), style = MaterialTheme.typography.labelMedium) }
                            if (MsgAction.React in acts) Row(Modifier.padding(horizontal = 8.dp)) {
                                ChatLogic.quick.take(4).forEach { e -> TextButton(onClick = { menuFor = ""; act { api.react(mid, e) } }) { Text(e) } }
                            }
                            if (MsgAction.React in acts) Row(Modifier.padding(horizontal = 8.dp)) {
                                ChatLogic.quick.drop(4).forEach { e -> TextButton(onClick = { menuFor = ""; act { api.react(mid, e) } }) { Text(e) } }
                            }
                            if (MsgAction.React in acts) DropdownMenuItem(text = { Text("More emoji") }, onClick = { menuFor = ""; emojiFor = mid })
                            if (MsgAction.ReplyInThread in acts) DropdownMenuItem(text = { Text("Reply in thread") }, onClick = { menuFor = ""; thread = m })
                            if (MsgAction.CopyText in acts) DropdownMenuItem(text = { Text("Copy text") }, onClick = { menuFor = ""; copy("message", ChatLogic.text(m.optString("body"))) })
                            if (MsgAction.CopyLink in acts) DropdownMenuItem(text = { Text("Copy link") }, onClick = { menuFor = ""; copy("link", ChatLogic.link(api.serverUrl(), id, mid)) })
                            if (MsgAction.Pin in acts) DropdownMenuItem(text = { Text(if (m.optBoolean("pinned")) "Unpin" else "Pin to conversation") }, onClick = { menuFor = ""; val on = !m.optBoolean("pinned"); act { api.pin(mid, on) }; note = if (on) "Pinned to this conversation" else "Unpinned" })
                            if (MsgAction.MarkUnread in acts) DropdownMenuItem(text = { Text("Mark unread from here") }, onClick = { menuFor = ""; act { api.markUnreadFrom(mid) }; note = "Marked unread from here" })
                            if (MsgAction.Forward in acts) DropdownMenuItem(text = { Text("Forward") }, onClick = { menuFor = ""; forwarding = m })
                            if (MsgAction.MakeTask in acts) DropdownMenuItem(text = { Text("Make a task") }, onClick = { menuFor = ""; scope.launch { runCatching { withContext(Dispatchers.IO) { api.makeTask(mid) } }.onSuccess { note = "Task made: " + it.optString("title") }.onFailure { err = it.message ?: "Could not make the task" } } })
                            if (MsgAction.MakeEvent in acts) DropdownMenuItem(text = { Text("Make an event") }, onClick = { menuFor = ""; eventing = mid })
                            if (MsgAction.Edit in acts) DropdownMenuItem(text = { Text("Edit") }, onClick = { menuFor = ""; editing = m })
                            if (MsgAction.Delete in acts) DropdownMenuItem(text = { Text("Delete") }, onClick = { menuFor = ""; act { api.deleteMessage(mid) } })
                        }
                    }
                }
            }
            if (emojiFor.isNotEmpty()) EmojiPicker(onDismiss = { emojiFor = "" }, onPick = { e -> val mid = emojiFor; emojiFor = ""; if (mid == "draft") draft += e else act { api.react(mid, e) } })
            Row(verticalAlignment = Alignment.CenterVertically) {
                OutlinedTextField(draft, { draft = it }, modifier = Modifier.weight(1f), label = { Text("Message") })
                TextButton(onClick = { emojiFor = "draft" }) { Text("\uD83D\uDE42") }
                Button(enabled = draft.isNotBlank(), onClick = {
                    val text = draft
                    draft = ""
                    scope.launch {
                        runCatching { withContext(Dispatchers.IO) { api.postMessage(id, text) } }.onFailure { err = it.message ?: "Could not send"; draft = text }
                    }
                }) { Text("Send") }
            }
        }
        eventing?.let { mid -> EventFromMessage(api, mid, onDone = { eventing = null; if (it.isNotEmpty()) note = it }) }
        forwarding?.let { m ->
            var q by remember { mutableStateOf("") }
            val targets = chans.filter { it.optBoolean("member") && it.optBoolean("canPost", true) }.filter { c ->
                val peers = c.optJSONArray("peers")?.let { a -> (0 until a.length()).map { a.optString(it) } }.orEmpty()
                (c.optString("name").ifEmpty { peers.joinToString(", ") }).contains(q.trim(), ignoreCase = true)
            }
            androidx.compose.material3.AlertDialog(onDismissRequest = { forwarding = null }, title = { Text("Forward to") },
                text = {
                    Column {
                        OutlinedTextField(q, { q = it }, modifier = Modifier.fillMaxWidth(), label = { Text("Find a channel or person") })
                        LazyColumn(Modifier.weight(1f, fill = false)) {
                            items(targets, key = { it.optString("id") }) { c ->
                                val peers = c.optJSONArray("peers")?.let { a -> (0 until a.length()).map { a.optString(it) } }.orEmpty()
                                val label = c.optString("name").ifEmpty { peers.joinToString(", ").ifEmpty { "Direct message" } }
                                TextButton(onClick = { val mid = m.optString("id"); val to = c.optString("id"); forwarding = null; scope.launch { runCatching { withContext(Dispatchers.IO) { api.forward(mid, to) } }.onSuccess { note = "Forwarded to $label" }.onFailure { err = it.message ?: "Could not forward" } } }) { Text(label) }
                            }
                        }
                    }
                },
                confirmButton = {}, dismissButton = { TextButton(onClick = { forwarding = null }) { Text("Cancel") } })
        }
        editing?.let { m ->
            var text by remember(m.optString("id")) { mutableStateOf(ChatLogic.text(m.optString("body"))) }
            androidx.compose.material3.AlertDialog(onDismissRequest = { editing = null }, title = { Text("Edit message") },
                text = { OutlinedTextField(text, { text = it }, modifier = Modifier.fillMaxWidth()) },
                confirmButton = { Button(enabled = text.isNotBlank(), onClick = { val mid = m.optString("id"); val t = text; editing = null; act { api.editMessage(mid, t) } }) { Text("Save") } },
                dismissButton = { TextButton(onClick = { editing = null }) { Text("Cancel") } })
        }
        thread?.let { root ->
            var replies by remember(root.optString("id")) { mutableStateOf(listOf<JSONObject>()) }
            var reply by remember(root.optString("id")) { mutableStateOf("") }
            val rid = root.optString("id")
            fun load() { scope.launch { runCatching { withContext(Dispatchers.IO) { api.replies(rid) } }.onSuccess { a -> replies = (0 until a.length()).map { a.getJSONObject(it) } } } }
            LaunchedEffect(rid) { load() }
            androidx.compose.material3.AlertDialog(onDismissRequest = { thread = null; refresh() }, title = { Text("Thread") },
                text = {
                    Column {
                        Text(root.optString("author") + ": " + ChatLogic.text(root.optString("body")), style = MaterialTheme.typography.labelMedium)
                        LazyColumn(Modifier.weight(1f, fill = false), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            items(replies, key = { it.optString("id") }) { r -> Column { Text(r.optString("author"), style = MaterialTheme.typography.labelSmall); Text(ChatLogic.text(r.optString("body"))) } }
                        }
                        OutlinedTextField(reply, { reply = it }, modifier = Modifier.fillMaxWidth(), label = { Text("Reply") })
                    }
                },
                confirmButton = { Button(enabled = reply.isNotBlank(), onClick = { val t = reply; reply = ""; scope.launch { runCatching { withContext(Dispatchers.IO) { api.postMessage(id, t, parent = rid) } }.onSuccess { load() }.onFailure { err = it.message ?: "Could not send" } } }) { Text("Send") } },
                dismissButton = { TextButton(onClick = { thread = null; refresh() }) { Text("Close") } })
        }
    }

    /** The chat nickname: everyone sets their own; an admin can also pick anyone (the same panel as the web chat's more menu). */
    @Composable
    private fun NicknameSection() {
        val scope = rememberCoroutineScope()
        var me by remember { mutableStateOf<JSONObject?>(null) }
        var admin by remember { mutableStateOf(false) }
        var max by remember { mutableStateOf(40) }
        var people by remember { mutableStateOf(listOf<JSONObject>()) }
        var target by remember { mutableStateOf("me") }
        var targetName by remember { mutableStateOf("") }
        var text by remember { mutableStateOf("") }
        var pick by remember { mutableStateOf(false) }
        var msg by remember { mutableStateOf("") }
        LaunchedEffect(Unit) {
            runCatching { withContext(Dispatchers.IO) { api.nicknames() } }.onSuccess { j ->
                me = j.optJSONObject("me"); admin = j.optBoolean("admin"); max = j.optInt("max", 40); text = me?.optString("nickname").orEmpty(); targetName = me?.optString("real").orEmpty()
            }
            if (admin) runCatching { withContext(Dispatchers.IO) { api.chatPeople() } }.onSuccess { a -> people = (0 until a.length()).map { a.getJSONObject(it) } }
        }
        if (me == null) return
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text("Chat nickname", style = MaterialTheme.typography.titleSmall)
            Text("The name people see in chat. Your real name shows when they long-press a message.", style = MaterialTheme.typography.bodySmall)
            if (admin) Box {
                OutlinedButton(onClick = { pick = true }) { Text("For: " + (if (target == "me") "Me" else targetName)) }
                DropdownMenu(pick, { pick = false }) {
                    DropdownMenuItem(text = { Text("Me") }, onClick = { pick = false; target = "me"; targetName = me?.optString("real").orEmpty(); text = me?.optString("nickname").orEmpty(); msg = "" })
                    people.forEach { p -> DropdownMenuItem(text = { Text(p.optString("real").ifEmpty { p.optString("name") }) }, onClick = { pick = false; target = p.optString("id"); targetName = p.optString("real").ifEmpty { p.optString("name") }; text = p.optString("nickname"); msg = "" }) }
                }
            }
            OutlinedTextField(text, { text = it; msg = "" }, modifier = Modifier.fillMaxWidth(), singleLine = true, label = { Text("Nickname") })
            val bad = ChatLogic.nicknameError(text, max)
            if (bad.isNotEmpty()) Text(bad, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
            if (msg.isNotEmpty()) Text(msg, style = MaterialTheme.typography.bodySmall)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(enabled = bad.isEmpty(), onClick = {
                    scope.launch { runCatching { withContext(Dispatchers.IO) { api.setNickname(target, text.trim()) } }.onSuccess { msg = if (text.isBlank()) "Nickname cleared." else "Saved." }.onFailure { msg = it.message ?: "Could not save." } }
                }) { Text("Save") }
                OutlinedButton(onClick = { text = ""; scope.launch { runCatching { withContext(Dispatchers.IO) { api.setNickname(target, "") } }.onSuccess { msg = "Nickname cleared." }.onFailure { msg = it.message ?: "Could not clear." } } }) { Text("Clear") }
            }
        }
    }

    @Composable
    private fun SettingsTab(onOut: () -> Unit) {
        val scope = rememberCoroutineScope()
        var notifyOpen by remember { mutableStateOf(false) }
        if (notifyOpen) { NotifySettings(this) { notifyOpen = false }; return }
        val askNotify = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { }
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(store.server)
            NicknameSection()
            Button(onClick = { if (Build.VERSION.SDK_INT >= 33) askNotify.launch(Manifest.permission.POST_NOTIFICATIONS) }) { Text("Allow notifications") }
            OutlinedButton(onClick = { notifyOpen = true }) { Text("Notification settings") }
            OutlinedButton(onClick = {
                val pm = getSystemService(PowerManager::class.java)
                if (!pm.isIgnoringBatteryOptimizations(packageName))
                    startActivity(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:$packageName")))
            }) { Text("Keep Hearth connected in the background") }
            OutlinedButton(onClick = {
                scope.launch { withContext(Dispatchers.IO) { api.signOut() }; StreamService.stop(this@MainActivity); onOut() }
            }) { Text("Sign out of this phone") }
        }
    }
}
