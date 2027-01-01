package ai.embernet.hearth

import java.time.ZoneId
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ZonesTest {
    private val before = Zones.id
    @After fun restore() { Zones.id = before }

    @Test fun oneInstantReadsOnEachPersonsOwnClock() {
        val at = "2026-12-21T15:00:00Z"
        Zones.id = ZoneId.of("America/New_York"); assertEquals("2026-12-21 10:00", Zones.show(at))
        Zones.id = ZoneId.of("America/Mexico_City"); assertEquals("2026-12-21 09:00", Zones.show(at))
        Zones.id = ZoneId.of("America/Argentina/Buenos_Aires"); assertEquals("2026-12-21 12:00", Zones.show(at))
    }

    @Test fun daylightSavingIsReadFromTheZoneOnThatDay() {
        Zones.id = ZoneId.of("America/New_York")
        assertEquals("2027-03-13 09:00", Zones.show("2027-03-13T14:00:00Z")) // the day before the change: UTC-5
        assertEquals("2027-03-14 10:00", Zones.show("2027-03-14T14:00:00Z")) // after the clocks move: UTC-4
        Zones.id = ZoneId.of("America/Mexico_City") // no daylight saving since 2022: the same offset on both days
        assertEquals("2027-03-13 08:00", Zones.show("2027-03-13T14:00:00Z"))
        assertEquals("2027-03-14 08:00", Zones.show("2027-03-14T14:00:00Z"))
    }

    @Test fun aPhoneNobodySetSaysNothing() {
        assertTrue(Zones.meaningless("UTC")); assertTrue(Zones.meaningless("Etc/UTC"))
        assertTrue(!Zones.meaningless("America/Mexico_City"))
    }

    @Test fun textThatIsNotAnInstantIsLeftReadable() {
        assertEquals("2026-12-21 09:30", Zones.show("2026-12-21T09:30"))
    }
}
