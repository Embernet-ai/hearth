package ai.embernet.hearth

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ChatLogicTest {
    @Test fun mineGetsEditAndDelete() {
        assertTrue(MsgAction.Edit in ChatLogic.actions(mine = true, deleted = false))
        assertTrue(MsgAction.Delete in ChatLogic.actions(mine = true, deleted = false))
    }
    @Test fun othersGetNeither() {
        val a = ChatLogic.actions(mine = false, deleted = false)
        assertFalse(MsgAction.Edit in a)
        assertEquals(listOf(MsgAction.React, MsgAction.ReplyInThread, MsgAction.CopyText, MsgAction.CopyLink, MsgAction.Pin, MsgAction.MarkUnread, MsgAction.Forward, MsgAction.MakeTask, MsgAction.MakeEvent, MsgAction.Delete), a)
    }
    @Test fun nonMemberCannotPinOrDeleteOthers() {
        val a = ChatLogic.actions(mine = false, deleted = false, member = false)
        assertFalse(MsgAction.Pin in a); assertFalse(MsgAction.MarkUnread in a); assertFalse(MsgAction.Delete in a)
    }
    @Test fun muteEnds() {
        val now = java.time.ZonedDateTime.of(2026, 12, 25, 14, 30, 0, 0, java.time.ZoneId.of("UTC"))
        assertEquals(now.plusHours(1), ChatLogic.muteEnd("1h", now)); assertEquals(now.plusHours(8), ChatLogic.muteEnd("8h", now))
        assertEquals(java.time.ZonedDateTime.of(2026, 12, 26, 8, 0, 0, 0, java.time.ZoneId.of("UTC")), ChatLogic.muteEnd("tomorrow", now))
    }
    @Test fun deletedOnlyCopiesTheLink() = assertEquals(listOf(MsgAction.CopyLink), ChatLogic.actions(mine = true, deleted = true))
    @Test fun linkOpensTheMessage() = assertEquals("https://hearth.example/chat/c1?m=m9", ChatLogic.link("https://hearth.example/", "c1", "m9"))
    @Test fun bellWalksAllNamedOff() {
        assertEquals(Bell.Mentions, ChatLogic.nextBell(Bell.All)); assertEquals(Bell.Off, ChatLogic.nextBell(Bell.Mentions)); assertEquals(Bell.All, ChatLogic.nextBell(Bell.Off))
        assertEquals(Bell.All, Bell.of("")); assertEquals(Bell.Off, Bell.of("off"))
    }
    @Test fun textDropsTheMark() = assertEquals("hi", ChatLogic.text("\u200bhi"))
    @Test fun replyLines() { assertEquals("", ChatLogic.replyLine(0)); assertEquals("1 reply", ChatLogic.replyLine(1)); assertEquals("4 replies", ChatLogic.replyLine(4)) }
    @Test fun eightQuickReactions() = assertEquals(8, ChatLogic.quick.size)
    @Test fun muteStillRunning() {
        assertTrue(ChatLogic.muted("2999-01-01T00:00:00-05:00")); assertFalse(ChatLogic.muted("2001-01-01T00:00:00Z")); assertFalse(ChatLogic.muted("")); assertFalse(ChatLogic.muted("junk"))
    }
    @Test fun unreadBar() {
        val l = listOf(ChatLogic.Line("2026-12-25T10:00:00Z", false), ChatLogic.Line("2026-12-25T11:00:00Z", true), ChatLogic.Line("2026-12-25T12:00:00Z", false), ChatLogic.Line("2026-12-25T13:00:00Z", false))
        assertEquals(2 to 2, ChatLogic.unread(l, "2026-12-25T10:30:00Z"))
        assertEquals(-1 to 0, ChatLogic.unread(l, "2026-12-25T13:00:00Z")); assertEquals(-1 to 0, ChatLogic.unread(l, ""))
    }
    @Test fun nextUnreadWraps() {
        val order = listOf("a", "b", "c", "d"); val u = mapOf("a" to 2, "c" to 1)
        assertEquals("c", ChatLogic.nextUnread(order, u, "a")); assertEquals("a", ChatLogic.nextUnread(order, u, "c"))
        assertEquals("a", ChatLogic.nextUnread(order, u, "d")); assertEquals("a", ChatLogic.nextUnread(order, u, "zz"))
        assertEquals(null, ChatLogic.nextUnread(order, mapOf("a" to 1), "a")); assertEquals(null, ChatLogic.nextUnread(emptyList(), u, "a"))
    }
    @Test fun markAllReadNamesOnlyUnread() = assertEquals(setOf("a", "c"), ChatLogic.toMarkRead(mapOf("a" to 2, "b" to 0, "c" to 1)).toSet())
    @Test fun callOnlyInOneOnOne() {
        assertEquals(listOf("Call"), ChatLogic.startButtons("dm", 1)); assertEquals(listOf("Meeting", "Huddle"), ChatLogic.startButtons("dm", 2))
        assertEquals(listOf("Meeting", "Huddle"), ChatLogic.startButtons("channel", 0)); assertEquals(listOf("Meeting", "Huddle"), ChatLogic.startButtons("room", 1))
    }
    @Test fun excerptDropsTheMarks() = assertEquals("Who has the torque spec & more", ChatLogic.excerpt("Who has the <b>torque</b> spec &amp; more"))
    @Test fun nicknameRules() {
        assertEquals("", ChatLogic.nicknameError("")); assertEquals("", ChatLogic.nicknameError("Benji"))
        assertTrue(ChatLogic.nicknameError("@ben").isNotEmpty()); assertTrue(ChatLogic.nicknameError("a".repeat(41)).isNotEmpty())
        assertEquals("", ChatLogic.nicknameError("a".repeat(40))); assertTrue(ChatLogic.nicknameError("b<en").isNotEmpty()); assertTrue(ChatLogic.nicknameError("a/b").isNotEmpty())
    }
    @Test fun realNameOnlyWhenDifferent() { assertEquals("Real name: Ben Proof", ChatLogic.realNameLine("Benji", "Ben Proof")); assertEquals("", ChatLogic.realNameLine("Ben", "Ben")); assertEquals("", ChatLogic.realNameLine("Ben", "")) }
    @Test fun eventNeedsTitleAndSaneTimes() {
        assertEquals("", ChatLogic.eventError("Safety walk", "2026-12-31T09:00", "2026-12-31T10:00"))
        assertEquals("", ChatLogic.eventError("Safety walk", "2026-12-31T09:00", ""))
        assertEquals("Give the event a title.", ChatLogic.eventError(" ", "2026-12-31T09:00", ""))
        assertEquals("Start as 2026-12-31T09:00.", ChatLogic.eventError("x", "tomorrow", ""))
        assertEquals("End as 2026-12-31T10:00.", ChatLogic.eventError("x", "2026-12-31T09:00", "later"))
        assertEquals("The event cannot end before it starts.", ChatLogic.eventError("x", "2026-12-31T09:00", "2026-12-31T08:00"))
    }
    @Test fun shareNeedsAPersonAndARealDay() {
        assertEquals("", ChatLogic.shareError("p1", "")); assertEquals("", ChatLogic.shareError("p1", "2026-12-31"))
        assertEquals("Pick who to share it with.", ChatLogic.shareError("", ""))
        assertEquals("The last day is a date like 2026-12-31.", ChatLogic.shareError("p1", "soon"))
        assertEquals(listOf("view", "comment", "edit"), ChatLogic.shareLevels.map { it.first })
    }
}
