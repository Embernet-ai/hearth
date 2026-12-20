package ai.embernet.hearth

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent

/** Starts the stream again after a restart or an update, for a phone that is signed in. */
class BootReceiver : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) { if (Store(ctx).signedIn) StreamService.start(ctx) }
}
