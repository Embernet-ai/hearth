package ai.embernet.hearth

import org.junit.Assert.assertEquals
import org.junit.Test

class NoteLogicTest {
    @Test fun aChecklistRoundTripsThroughItsText() {
        val body = "[ ] lock out\n[x] tag out\n\n[ ] sign the log"
        val items = NoteLogic.parse(body)
        assertEquals(listOf(NoteItem(false, "lock out"), NoteItem(true, "tag out"), NoteItem(false, "sign the log")), items)
        assertEquals("[ ] lock out\n[x] tag out\n[ ] sign the log", NoteLogic.join(items))
    }

    @Test fun tickingFlipsOneItemAndLeavesTheRest() {
        assertEquals("[x] a\n[x] b", NoteLogic.tick("[ ] a\n[x] b", 0))
        assertEquals("[ ] a\n[ ] b", NoteLogic.tick("[ ] a\n[x] b", 1))
        assertEquals("[ ] a", NoteLogic.tick("[ ] a", 5))
    }

    @Test fun finishedItemsSortAfterOpenOnesKeepingTheirIndex() {
        val o = NoteLogic.ordered(NoteLogic.parse("[x] done\n[ ] open"))
        assertEquals(listOf(1, 0), o.map { it.first })
    }

    @Test fun aDroppedNoteLandsBetweenItsNeighbours() {
        assertEquals(15.0, NoteLogic.placeBefore(20.0, 10.0), 0.0)
        assertEquals(1010.0, NoteLogic.placeBefore(null, 10.0), 0.0)
    }

    @Test fun aNoteWithNoTitleShowsItsFirstLine() {
        assertEquals("Pump", NoteLogic.headline("Pump", "x"))
        assertEquals("lock out", NoteLogic.headline("", "\n[ ] lock out\n[ ] tag"))
    }
}
