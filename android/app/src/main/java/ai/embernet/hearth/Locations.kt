package ai.embernet.hearth

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Slider
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import org.maplibre.android.MapLibre
import org.maplibre.android.camera.CameraUpdateFactory
import org.maplibre.android.geometry.LatLng
import org.maplibre.android.maps.MapLibreMap
import org.maplibre.android.maps.MapView
import org.maplibre.android.maps.Style
import org.maplibre.android.module.http.HttpRequestUtil
import org.maplibre.android.style.layers.CircleLayer
import org.maplibre.android.style.layers.FillLayer
import org.maplibre.android.style.layers.LineLayer
import org.maplibre.android.style.layers.PropertyFactory
import org.maplibre.android.style.sources.GeoJsonSource
import java.time.ZoneId
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.sin

private const val EARTH = 6371008.8
private const val DEFAULT_RADIUS = 150

/** The fence as a GeoJSON polygon, 64 points on a circle of [m] meters around the pin. */
internal fun fenceJson(lat: Double, lng: Double, m: Double): String {
    val ring = (0..64).joinToString(",") { i ->
        val t = i / 64.0 * 2 * PI
        val dLat = Math.toDegrees(m * sin(t) / EARTH)
        val dLng = Math.toDegrees(m * cos(t) / (EARTH * cos(Math.toRadians(lat))))
        "[${lng + dLng},${lat + dLat}]"
    }
    return """{"type":"Feature","properties":{},"geometry":{"type":"Polygon","coordinates":[[$ring]]}}"""
}

private fun pinJson(lat: Double, lng: Double) = """{"type":"Feature","properties":{},"geometry":{"type":"Point","coordinates":[$lng,$lat]}}"""
private const val EMPTY = """{"type":"FeatureCollection","features":[]}"""

private fun JSONArray.objs(): List<JSONObject> = (0 until length()).map { getJSONObject(it) }

/** Locations: add one, or move a pin and resize a fence, from the phone. A manager's screen, like the web page's Locations. */
@Composable
fun LocationsTab(api: Api) {
    var sites by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var companies by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var err by remember { mutableStateOf("") }
    var done by remember { mutableStateOf("") }
    var editing by remember { mutableStateOf<JSONObject?>(null) }
    var adding by remember { mutableStateOf(false) }
    var tick by remember { mutableStateOf(0) }
    LaunchedEffect(tick) {
        runCatching {
            withContext(Dispatchers.IO) { api.sites().objs() to api.siteCompanies().objs() }
        }.onSuccess { sites = it.first; companies = it.second; err = "" }
            .onFailure { err = if ((it as? ApiError)?.code == 403) "Locations are set up by a manager." else it.message ?: "Could not load" }
    }
    if (adding || editing != null) {
        LocationForm(api, editing, companies, onDone = { msg -> done = msg; adding = false; editing = null; tick++ }, onCancel = { adding = false; editing = null })
        return
    }
    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
            Text("Locations", style = MaterialTheme.typography.titleLarge)
            if (err.isEmpty()) Button(onClick = { adding = true }) { Text("Add location") }
        }
        if (done.isNotEmpty()) Text(done, color = MaterialTheme.colorScheme.primary)
        if (err.isNotEmpty()) Text(err, color = MaterialTheme.colorScheme.error)
        sites.forEach { s ->
            Card(Modifier.fillMaxWidth().clickable { editing = s }) {
                Column(Modifier.padding(12.dp)) {
                    Text(s.optString("name"), style = MaterialTheme.typography.titleMedium)
                    val rules = s.optJSONObject("rules")
                    val fence = if (rules != null && !rules.isNull("lat") && rules.optBoolean("geofence_on")) "fence ${rules.optInt("radius_m")} m" else "no fence"
                    Text(listOf(s.optString("company"), fence, s.optString("timezone")).filter { it.isNotEmpty() }.joinToString(", "), style = MaterialTheme.typography.bodySmall)
                }
            }
        }
    }
}

@Composable
private fun LocationForm(api: Api, site: JSONObject?, companies: List<JSONObject>, onDone: (String) -> Unit, onCancel: () -> Unit) {
    val scope = rememberCoroutineScope()
    val rules = site?.optJSONObject("rules")
    var companyId by remember { mutableStateOf(site?.optString("company_id").orEmpty()) }
    var companyMenu by remember { mutableStateOf(false) }
    var name by remember { mutableStateOf(site?.optString("name").orEmpty()) }
    var address by remember { mutableStateOf(site?.optString("location").orEmpty()) }
    var lat by remember { mutableStateOf(if (rules != null && !rules.isNull("lat")) rules.optDouble("lat") else null as Double?) }
    var lng by remember { mutableStateOf(if (rules != null && !rules.isNull("lng")) rules.optDouble("lng") else null as Double?) }
    var radius by remember { mutableStateOf(rules?.optInt("radius_m", DEFAULT_RADIUS) ?: DEFAULT_RADIUS) }
    var zone by remember { mutableStateOf(site?.optString("timezone").orEmpty()) }
    var schedulable by remember { mutableStateOf(site?.optBoolean("schedulable", true) ?: true) }
    var fenceOn by remember { mutableStateOf(rules?.optBoolean("geofence_on", true) ?: true) }
    var q by remember { mutableStateOf("") }
    var results by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var searchNote by remember { mutableStateOf("") }
    var fly by remember { mutableStateOf(0) }
    var errors by remember { mutableStateOf<Map<String, String>>(emptyMap()) }
    var general by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    val zones = remember { ZoneId.getAvailableZoneIds().sorted() }

    fun place(la: Double, lo: Double, fromSearch: Boolean) {
        lat = la; lng = lo
        if (fromSearch) fly++
        scope.launch {
            runCatching { withContext(Dispatchers.IO) { api.geoTimezone(la, lo) } }.onSuccess { if (it.isNotEmpty()) zone = it }
            if (!fromSearch && address.isEmpty()) runCatching { withContext(Dispatchers.IO) { api.geoReverse(la, lo) } }.onSuccess { address = it }
        }
    }

    LaunchedEffect(q) {
        if (q.trim().length < 3) { results = emptyList(); searchNote = ""; return@LaunchedEffect }
        delay(300)
        runCatching { withContext(Dispatchers.IO) { api.geoSearch(q.trim(), lat, lng).objs() } }
            .onSuccess { results = it; searchNote = if (it.isEmpty()) "No match. Try the street and city, or tap the map to drop the pin." else "" }
            .onFailure { results = emptyList(); searchNote = "Address search is not available right now. Tap the map to drop the pin." }
    }

    fun save() {
        busy = true; errors = emptyMap(); general = ""
        val body = JSONObject().put("name", name).put("location", address).put("timezone", zone).put("radius_m", radius)
            .put("schedulable", schedulable).put("geofence_on", fenceOn)
        if (lat != null && lng != null) body.put("lat", lat).put("lng", lng)
        if (site == null) body.put("company_id", companyId)
        scope.launch {
            runCatching { withContext(Dispatchers.IO) { if (site == null) api.addSite(body) else api.editSite(site.optString("id"), body) } }
                .onSuccess {
                    val owner = it.optString("company").ifEmpty { companies.firstOrNull { c -> c.optString("id") == companyId }?.optString("name").orEmpty() }
                    val fence = if (lat != null && fenceOn) "fence $radius m around the pin" else "no fence"
                    onDone((if (site == null) "Added " else "Saved ") + name + ": " + listOf(if (owner.isNotEmpty()) "under $owner" else "", fence, zone).filter { s -> s.isNotEmpty() }.joinToString(", ") + ".")
                }
                .onFailure { e -> busy = false; errors = (e as? ApiError)?.fields.orEmpty(); general = if (errors.isEmpty()) e.message ?: "That did not save. Try again." else "" }
        }
    }

    Column(Modifier.padding(16.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(if (site == null) "Add a location" else "Edit ${site.optString("name")}", style = MaterialTheme.typography.titleLarge)
        if (site == null) {
            Text("Company that owns it")
            OutlinedButton(onClick = { companyMenu = true }, modifier = Modifier.fillMaxWidth()) {
                Text(companies.firstOrNull { it.optString("id") == companyId }?.optString("name") ?: "Choose a company")
            }
            DropdownMenu(expanded = companyMenu, onDismissRequest = { companyMenu = false }) {
                companies.forEach { c -> DropdownMenuItem(text = { Text(c.optString("name")) }, onClick = { companyId = c.optString("id"); companyMenu = false }) }
            }
            errors["company_id"]?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        } else Text("Company: ${site.optString("company")}", style = MaterialTheme.typography.bodySmall)
        OutlinedTextField(name, { name = it }, label = { Text("Name") }, modifier = Modifier.fillMaxWidth(), isError = errors.containsKey("name"), singleLine = true)
        errors["name"]?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        OutlinedTextField(q, { q = it }, label = { Text("Find the address") }, modifier = Modifier.fillMaxWidth(), singleLine = true)
        results.forEach { r ->
            TextButton(onClick = { address = r.optString("label"); q = ""; results = emptyList(); place(r.optDouble("lat"), r.optDouble("lng"), true) }, modifier = Modifier.fillMaxWidth()) {
                Text(r.optString("label"), modifier = Modifier.fillMaxWidth())
            }
        }
        if (searchNote.isNotEmpty()) Text(searchNote, style = MaterialTheme.typography.bodySmall)
        PickMap(api, lat, lng, radius, fly) { la, lo -> place(la, lo, false) }
        Text("Tap the map to place the pin. Use the slider to size the geofence.", style = MaterialTheme.typography.bodySmall)
        errors["lat"]?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        OutlinedTextField(address, { address = it }, label = { Text("Address") }, modifier = Modifier.fillMaxWidth(), singleLine = true)
        Text("Geofence radius: $radius m")
        Slider(value = radius.toFloat(), onValueChange = { radius = (Math.round(it / 5f) * 5).coerceIn(25, 1000) }, valueRange = 25f..1000f)
        errors["radius_m"]?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        OutlinedTextField(zone, { zone = it }, label = { Text("Time zone") }, modifier = Modifier.fillMaxWidth(), singleLine = true, isError = errors.containsKey("timezone"))
        if (zone.isNotEmpty() && zone !in zones) zones.filter { it.contains(zone, ignoreCase = true) }.take(5).forEach { z -> TextButton(onClick = { zone = z }) { Text(z) } }
        errors["timezone"]?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) { Switch(schedulable, { schedulable = it }); Text("Schedule people here") }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) { Switch(fenceOn, { fenceOn = it }); Text("Geofence on") }
        if (general.isNotEmpty()) Text(general, color = MaterialTheme.colorScheme.error)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Button(onClick = { save() }, enabled = !busy) { Text(if (busy) "Saving" else if (site == null) "Add location" else "Save the location") }
            OutlinedButton(onClick = onCancel) { Text("Cancel") }
        }
    }
}

/** The map: the basemap from our own server, the pin, and the fence circle. A tap moves the pin. */
@Composable
private fun PickMap(api: Api, lat: Double?, lng: Double?, radius: Int, fly: Int, onPick: (Double, Double) -> Unit) {
    val ctx = LocalContext.current
    val mapView = remember { MapLibre.getInstance(ctx); HttpRequestUtil.setOkHttpClient(api.mapHttp()); MapView(ctx) }
    var map by remember { mutableStateOf<MapLibreMap?>(null) }
    var ready by remember { mutableStateOf(false) }
    val pick by rememberUpdatedState(onPick)
    DisposableEffect(mapView) {
        mapView.onStart(); mapView.onResume()
        onDispose { mapView.onPause(); mapView.onStop(); mapView.onDestroy() }
    }
    AndroidView(
        factory = {
            // The map sits inside a scrolling form: hand it the touches so a drag pans the map and does not scroll the page.
            mapView.setOnTouchListener { v, _ -> v.parent?.requestDisallowInterceptTouchEvent(true); false }
            mapView.getMapAsync { m ->
                map = m
                m.setStyle(Style.Builder().fromUri(api.geoStyleUrl())) { st ->
                    st.addSource(GeoJsonSource("fence", EMPTY))
                    st.addSource(GeoJsonSource("pin", EMPTY))
                    st.addLayer(FillLayer("fence-fill", "fence").withProperties(PropertyFactory.fillColor("#0e7490"), PropertyFactory.fillOpacity(0.16f)))
                    st.addLayer(LineLayer("fence-line", "fence").withProperties(PropertyFactory.lineColor("#0e7490"), PropertyFactory.lineWidth(2f)))
                    st.addLayer(CircleLayer("pin-dot", "pin").withProperties(PropertyFactory.circleColor("#d92d20"), PropertyFactory.circleRadius(7f), PropertyFactory.circleStrokeColor("#ffffff"), PropertyFactory.circleStrokeWidth(2f)))
                    ready = true
                }
                m.addOnMapClickListener { ll -> pick(ll.latitude, ll.longitude); true }
            }
            mapView
        },
        modifier = Modifier.fillMaxWidth().height(300.dp),
    )
    LaunchedEffect(ready, lat, lng, radius) {
        val st = map?.style ?: return@LaunchedEffect
        if (!ready) return@LaunchedEffect
        st.getSourceAs<GeoJsonSource>("fence")?.setGeoJson(if (lat != null && lng != null) fenceJson(lat, lng, radius.toDouble()) else EMPTY)
        st.getSourceAs<GeoJsonSource>("pin")?.setGeoJson(if (lat != null && lng != null) pinJson(lat, lng) else EMPTY)
    }
    LaunchedEffect(ready, fly) {
        if (ready && lat != null && lng != null) map?.animateCamera(CameraUpdateFactory.newLatLngZoom(LatLng(lat, lng), 17.0))
    }
    LaunchedEffect(ready) {
        if (ready && lat == null) map?.moveCamera(CameraUpdateFactory.newLatLngZoom(LatLng(39.8, -98.5), 3.5))
    }
}
