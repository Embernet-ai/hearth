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
import androidx.compose.foundation.layout.Arrangement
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
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Tab
import androidx.compose.material3.TabRow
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
import org.json.JSONObject
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter

class MainActivity : ComponentActivity() {
    private lateinit var store: Store
    private lateinit var api: Api

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        store = Store(this)
        api = Api(store)
        Notifier.channels(this)
        if (store.signedIn) StreamService.start(this)
        setContent { MaterialTheme { Column(Modifier.fillMaxSize().safeDrawingPadding()) { Root() } } }
    }

    @Composable
    private fun Root() {
        var signedIn by remember { mutableStateOf(store.signedIn) }
        LaunchedEffect(Unit) { signedIn = store.signedIn }
        if (!signedIn) Connect { signedIn = store.signedIn } else Home(onOut = { signedIn = false })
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

    @Composable
    private fun Home(onOut: () -> Unit) {
        var tab by remember { mutableStateOf(0) }
        val titles = listOf("Today", "Calendar", "Settings")
        Column(Modifier.fillMaxSize()) {
            TabRow(selectedTabIndex = tab) { titles.forEachIndexed { i, t -> Tab(selected = tab == i, onClick = { tab = i }, text = { Text(t) }) } }
            when (tab) {
                0 -> Today()
                1 -> CalendarTab()
                else -> SettingsTab(onOut)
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

    @Suppress("MissingPermission")
    private fun lastFix(): Location? {
        if (checkSelfPermission(Manifest.permission.ACCESS_FINE_LOCATION) != PackageManager.PERMISSION_GRANTED) return null
        val lm = getSystemService(LocationManager::class.java)
        return lm.getProviders(true).mapNotNull { runCatching { lm.getLastKnownLocation(it) }.getOrNull() }.maxByOrNull { it.time }
    }

    @Composable
    private fun CalendarTab() {
        var events by remember { mutableStateOf(listOf<JSONObject>()) }
        var err by remember { mutableStateOf("") }
        LaunchedEffect(Unit) {
            runCatching {
                withContext(Dispatchers.IO) {
                    val z = ZoneId.systemDefault()
                    val from = LocalDate.now().atStartOfDay(z)
                    val arr = api.calendar(from.format(DateTimeFormatter.ISO_OFFSET_DATE_TIME), from.plusDays(14).format(DateTimeFormatter.ISO_OFFSET_DATE_TIME))
                    (0 until arr.length()).map { arr.getJSONObject(it) }
                }
            }.onSuccess { events = it }.onFailure { err = it.message ?: "Could not read the calendar" }
        }
        LazyColumn(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (err.isNotEmpty()) item { Text(err) }
            if (err.isEmpty() && events.isEmpty()) item { Text("Nothing in the next two weeks.") }
            items(events) { e ->
                Card(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp)) {
                        Text(e.optString("title"), style = MaterialTheme.typography.titleMedium)
                        Text(e.optString("starts").take(16).replace('T', ' ') + if (e.optString("place").isNotEmpty()) "  " + e.optString("place") else "")
                    }
                }
            }
        }
    }

    @Composable
    private fun SettingsTab(onOut: () -> Unit) {
        val scope = rememberCoroutineScope()
        val askNotify = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { }
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(store.server)
            Button(onClick = { if (Build.VERSION.SDK_INT >= 33) askNotify.launch(Manifest.permission.POST_NOTIFICATIONS) }) { Text("Allow notifications") }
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
