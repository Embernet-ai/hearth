package ai.embernet.hearth

import android.Manifest
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.unit.dp
import io.livekit.android.LiveKit
import io.livekit.android.events.RoomEvent
import io.livekit.android.events.collect
import io.livekit.android.renderer.TextureViewRenderer
import io.livekit.android.room.Room
import io.livekit.android.room.track.VideoTrack
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** A Hearth meeting in a native room: the address and token come from POST /app/meetings/{id}/join, the room is LiveKit's mobile SDK, with audio and video both ways. */
class MeetingRoomActivity : ComponentActivity() {
    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        val id = intent.getStringExtra("id") ?: run { finish(); return }
        val title = intent.getStringExtra("title").orEmpty()
        val audioOnly = intent.getBooleanExtra("audio", false)
        val store = Store(this); val api = Api(store)
        setContent { HearthTheme { Column(Modifier.fillMaxSize().safeDrawingPadding()) { Room(api, id, title, audioOnly) { finish() } } } }
    }

    @Composable
    private fun Room(api: Api, id: String, title: String, audioOnly: Boolean, leave: () -> Unit) {
        val room = remember { LiveKit.create(applicationContext) }
        val tracks = remember { mutableStateListOf<VideoTrack>() }
        var status by remember { mutableStateOf("Joining") }
        var mic by remember { mutableStateOf(true) }
        var cam by remember { mutableStateOf(!audioOnly) }
        var granted by remember { mutableStateOf(false) }
        var sharing by remember { mutableStateOf(false) }
        val scope = androidx.compose.runtime.rememberCoroutineScope()
        // Sharing the screen: the person says yes in the system's own dialog; LiveKit runs the media projection foreground service (its own, merged into the manifest) while the share does.
        val capture = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
            val data = r.data
            if (r.resultCode == android.app.Activity.RESULT_OK && data != null) {
                scope.launch {
                    runCatching { room.localParticipant.setScreenShareEnabled(true, io.livekit.android.room.track.screencapture.ScreenCaptureParams(data)) }.onSuccess { sharing = true }.onFailure { status = it.message ?: "Could not share the screen" }
                }
            }
        }
        val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { r -> granted = r[Manifest.permission.RECORD_AUDIO] == true }
        LaunchedEffect(Unit) { ask.launch(arrayOf(Manifest.permission.RECORD_AUDIO, Manifest.permission.CAMERA)) }
        LaunchedEffect(granted) {
            if (!granted) return@LaunchedEffect
            runCatching {
                val j = withContext(Dispatchers.IO) { api.joinMeeting(id) }
                room.connect(j.getString("url"), j.getString("token"))
                room.localParticipant.setMicrophoneEnabled(true)
                room.localParticipant.setCameraEnabled(!audioOnly)
                // The person's own picture first, so they see what the others see.
                (room.localParticipant.getTrackPublication(io.livekit.android.room.track.Track.Source.CAMERA)?.track as? VideoTrack)?.let { if (it !in tracks) tracks.add(0, it) }
                status = "In the meeting"
            }.onFailure { status = it.message ?: "Could not join" }
        }
        LaunchedEffect(room) {
            room.events.collect { e ->
                when (e) {
                    is RoomEvent.TrackSubscribed -> (e.track as? VideoTrack)?.let { tracks.add(it) }
                    is RoomEvent.TrackUnsubscribed -> (e.track as? VideoTrack)?.let { tracks.remove(it) }
                    is RoomEvent.Disconnected -> status = "The meeting ended"
                    else -> {}
                }
            }
        }
        DisposableEffect(Unit) { onDispose { room.disconnect(); room.release() } }
        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(title.ifEmpty { "Meeting" }, style = MaterialTheme.typography.titleLarge)
            Text(status)
            tracks.forEach { t -> VideoTile(room, t) }
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedButton(modifier = Modifier.weight(1f), onClick = { mic = !mic }) { Text(if (mic) "Mute" else "Unmute", maxLines = 1) }
                OutlinedButton(modifier = Modifier.weight(1f), onClick = { cam = !cam }) { Text(if (cam) "Camera off" else "Camera on", maxLines = 1) }
            }
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedButton(modifier = Modifier.weight(1f), onClick = {
                    if (sharing) { scope.launch { runCatching { room.localParticipant.setScreenShareEnabled(false) }; sharing = false } }
                    else capture.launch(getSystemService(android.media.projection.MediaProjectionManager::class.java).createScreenCaptureIntent())
                }) { Text(if (sharing) "Stop sharing" else "Share screen", maxLines = 1) }
                Button(modifier = Modifier.weight(1f), onClick = leave) { Text("Leave", maxLines = 1) }
            }
        }
        LaunchedEffect(mic) { runCatching { room.localParticipant.setMicrophoneEnabled(mic) } }
        LaunchedEffect(cam) { runCatching { room.localParticipant.setCameraEnabled(cam) } }
    }

    @Composable
    private fun VideoTile(room: Room, track: VideoTrack) {
        AndroidView(factory = { c -> TextureViewRenderer(c).also { room.initVideoRenderer(it); track.addRenderer(it) } },
            modifier = Modifier.fillMaxWidth().height(220.dp), onRelease = { track.removeRenderer(it) })
    }
}

/** The Meetings list: running now, recent, start one. */
@Composable
fun MeetingsTab(act: ComponentActivity, api: Api) {
    var data by remember { mutableStateOf<org.json.JSONObject?>(null) }
    var err by remember { mutableStateOf("") }
    var title by remember { mutableStateOf("") }
    LaunchedEffect(Unit) {
        while (true) {
            runCatching { withContext(Dispatchers.IO) { api.meetings() } }.onSuccess { data = it; err = "" }.onFailure { err = it.message ?: "Could not read meetings" }
            kotlinx.coroutines.delay(15_000)
        }
    }
    fun join(id: String, t: String) = act.startActivity(android.content.Intent(act, MeetingRoomActivity::class.java).putExtra("id", id).putExtra("title", t))
    val scope = androidx.compose.runtime.rememberCoroutineScope()
    androidx.compose.foundation.lazy.LazyColumn(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (err.isNotEmpty()) item { Text(err) }
        if (data?.optBoolean("on") == false) item { Text("Meetings are not on for this Hearth.") }
        item {
            androidx.compose.material3.OutlinedTextField(title, { title = it }, label = { Text("Start a meeting") }, singleLine = true, modifier = Modifier.fillMaxWidth())
        }
        item {
            Button(onClick = { scope.launch { runCatching { val m = withContext(Dispatchers.IO) { api.startMeeting(title.ifBlank { "Meeting" }) }; join(m.getString("id"), m.optString("title")) } } }) { Text("Start and join") }
        }
        val open = data?.optJSONArray("open")
        if (open != null && open.length() > 0) item { Text("Running now", style = MaterialTheme.typography.titleMedium) }
        for (i in 0 until (open?.length() ?: 0)) {
            val m = open!!.getJSONObject(i)
            item { androidx.compose.material3.Card(Modifier.fillMaxWidth()) { Column(Modifier.padding(12.dp)) { Text(m.optString("title")); Text("Started by " + m.optString("started_by")); Button(onClick = { join(m.getString("id"), m.optString("title")) }) { Text("Join") } } } }
        }
    }
}
