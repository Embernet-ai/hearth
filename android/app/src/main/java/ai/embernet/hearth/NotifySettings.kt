package ai.embernet.hearth

import android.app.NotificationManager
import android.content.Context
import android.content.Intent
import android.provider.Settings
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp

/** Whether a kind rings on this phone, in words, from the importance Android holds for its channel. */
object NotifyLogic {
    /** NotificationManager.IMPORTANCE_NONE is 0: the person turned that kind off in the phone's own settings. */
    fun state(importance: Int?, appAllowed: Boolean): String = when {
        !appAllowed -> "Off for Hearth"
        importance == null -> "Not set up yet"
        importance == NotificationManager.IMPORTANCE_NONE -> "Off"
        importance <= NotificationManager.IMPORTANCE_MIN -> "Quiet"
        else -> "On"
    }

    fun importanceOf(ctx: Context, id: String): Int? = ctx.getSystemService(NotificationManager::class.java).getNotificationChannel(id)?.importance
}

/** One row per kind Hearth rings for, each opening the phone's own settings for exactly that kind; per conversation bells stay in the conversation. */
@Composable
fun NotifySettings(ctx: Context, onBack: () -> Unit) {
    BackHandler(onBack = onBack)
    val allowed = ctx.getSystemService(NotificationManager::class.java).areNotificationsEnabled()
    Column(Modifier.padding(16.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) { OutlinedButton(onClick = onBack) { Text("Back") } }
        Text("Notification settings", style = MaterialTheme.typography.titleLarge)
        Text("Choose which kinds of alert ring on this phone. Each conversation has its own bell inside the conversation, with timed mutes.", style = MaterialTheme.typography.bodyMedium)
        Button(onClick = { ctx.startActivity(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, ctx.packageName)) }) { Text("All Hearth notifications") }
        Notifier.kindIds.forEach { id ->
            OutlinedButton(modifier = Modifier.fillMaxWidth(), onClick = {
                ctx.startActivity(Intent(Settings.ACTION_CHANNEL_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, ctx.packageName).putExtra(Settings.EXTRA_CHANNEL_ID, id))
            }) {
                Text(stringResource(Notifier.kindLabel(id)), Modifier.weight(1f))
                Text(NotifyLogic.state(NotifyLogic.importanceOf(ctx, id), allowed))
            }
        }
    }
}
