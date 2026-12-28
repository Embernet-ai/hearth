package ai.embernet.hearth

import android.app.NotificationManager
import org.junit.Assert.assertEquals
import org.junit.Test

class NotifyLogicTest {
    @Test fun aKindTurnedOffInThePhoneSaysOff() = assertEquals("Off", NotifyLogic.state(NotificationManager.IMPORTANCE_NONE, true))
    @Test fun aLoudKindSaysOn() = assertEquals("On", NotifyLogic.state(NotificationManager.IMPORTANCE_HIGH, true))
    @Test fun theQuietNoticeSaysQuiet() = assertEquals("Quiet", NotifyLogic.state(NotificationManager.IMPORTANCE_MIN, true))
    @Test fun nothingRingsWhenTheAppIsBlocked() = assertEquals("Off for Hearth", NotifyLogic.state(NotificationManager.IMPORTANCE_HIGH, false))
    @Test fun aKindNotCreatedYetSaysSo() = assertEquals("Not set up yet", NotifyLogic.state(null, true))
    @Test fun theSixKindsComeFirstThenTheConnection() = assertEquals(listOf("mentioned", "assigned", "commented", "changed", "due_soon", "approvals", "stream"), Notifier.kindIds)
}
