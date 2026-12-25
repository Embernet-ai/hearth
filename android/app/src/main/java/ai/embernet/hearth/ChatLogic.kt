package ai.embernet.hearth

/** What the long-press menu on a message offers, in the order the web menu shows it. */
enum class MsgAction { React, ReplyInThread, CopyText, CopyLink, Pin, MarkUnread, Forward, MakeTask, MakeEvent, Edit, Delete }

/** The bell on a conversation: all messages, only when I am named, or off. The words are the web's, the server's modes are all, mentions and off. */
enum class Bell(val mode: String, val label: String, val short: String) {
    All("all", "All messages", "All"),
    Mentions("mentions", "Only when I am named", "Named"),
    Off("off", "Off", "Off");

    companion object { fun of(mode: String): Bell = entries.firstOrNull { it.mode == mode } ?: All }
}

/** The rules of the chat screens that need no phone to check. */
object ChatLogic {
    /** Quick reactions, the same eight the web menu keeps. */
    val quick = listOf("👍", "❤️", "😂", "🎉", "👀", "🙏", "🔥", "✅")

    /** The menu in the web's order. Edit is for the author; Delete is for the author or a member; a deleted message offers only its link. */
    fun actions(mine: Boolean, deleted: Boolean, member: Boolean = true): List<MsgAction> {
        if (deleted) return listOf(MsgAction.CopyLink)
        val l = mutableListOf(MsgAction.React, MsgAction.ReplyInThread, MsgAction.CopyText, MsgAction.CopyLink)
        if (member) l += listOf(MsgAction.Pin, MsgAction.MarkUnread)
        l += listOf(MsgAction.Forward, MsgAction.MakeTask, MsgAction.MakeEvent)
        if (mine) l += MsgAction.Edit
        if (mine || member) l += MsgAction.Delete
        return l
    }

    /** When a timed mute ends: the hours given from [now], or 08:00 the next morning, the web bell's three timed choices. */
    fun muteEnd(choice: String, now: java.time.ZonedDateTime): java.time.ZonedDateTime = when (choice) {
        "1h" -> now.plusHours(1)
        "8h" -> now.plusHours(8)
        else -> now.plusDays(1).withHour(8).withMinute(0).withSecond(0).withNano(0)
    }

    /** The link the web page opens on that message: the conversation with the message picked out. */
    fun link(server: String, channel: String, message: String): String = server.trimEnd('/') + "/chat/" + channel + "?m=" + message

    /** The text a message carries, without the zero width mark an attachment-only message holds. */
    fun text(body: String): String = body.replace("\u200b", "")

    /** The bell's next stop when tapped: all, then only when named, then off, then all again. */
    fun nextBell(b: Bell): Bell = Bell.entries[(b.ordinal + 1) % Bell.entries.size]

    /** "3 replies" under a message that has a thread; nothing when it has none. */
    fun replyLine(n: Int): String = when (n) { 0 -> ""; 1 -> "1 reply"; else -> "$n replies" }

    /** Whether a mute given as an ISO moment is still running. */
    fun muted(until: String): Boolean = until.isNotEmpty() && runCatching { java.time.OffsetDateTime.parse(until).toInstant().isAfter(java.time.Instant.now()) }.getOrDefault(false)

    /** One message as the unread bar sees it: when it was written (ISO 8601, so text order is time order) and whether the person wrote it. */
    data class Line(val at: String, val mine: Boolean)

    /** Where the person had read to, and what came after: the index of the first message not theirs and newer than [lastRead], and how many such messages there are. */
    fun unread(lines: List<Line>, lastRead: String): Pair<Int, Int> {
        if (lastRead.isEmpty()) return -1 to 0
        val idx = lines.indices.filter { !lines[it].mine && lines[it].at > lastRead }
        return (idx.firstOrNull() ?: -1) to idx.size
    }

    /** The conversation Next unread jumps to: the next one after [current] in list order that has unread messages, wrapping to the top. Null when none has. */
    fun nextUnread(order: List<String>, unread: Map<String, Int>, current: String): String? {
        if (order.isEmpty()) return null
        val start = order.indexOf(current)
        for (step in 1..order.size) {
            val id = order[((if (start < 0) -1 else start) + step) % order.size]
            if (id != current && (unread[id] ?: 0) > 0) return id
        }
        return null
    }

    /** The channels Mark all read sends: those with something unread. */
    fun toMarkRead(unread: Map<String, Int>): List<String> = unread.filter { it.value > 0 }.keys.toList()

    /** What the room header offers to start: one Call in a one-on-one direct message, Meeting and Huddle everywhere else. */
    fun startButtons(kind: String, peers: Int): List<String> = if (kind == "dm" && peers == 1) listOf("Call") else listOf("Meeting", "Huddle")

    /** A search hit's excerpt as plain text: the server marks the match with b tags, the phone shows it without them. */
    fun excerpt(html: String): String = html.replace(Regex("<[^>]*>"), "").replace("&amp;", "&").replace("&lt;", "<").replace("&gt;", ">").replace("&quot;", "\"").replace("&#39;", "'").trim()

    /** Why a nickname will not be taken, in the server's own rules, or "" when it is fine: no leading @, at most [max] characters, no angle brackets, slash or control characters. Empty clears it. */
    fun nicknameError(n: String, max: Int = 40): String {
        val t = n.trim()
        return when {
            t.startsWith("@") -> "A nickname cannot start with @."
            t.length > max -> "A nickname can be at most $max characters."
            t.any { it == '<' || it == '>' || it == '/' || it.isISOControl() } -> "A nickname cannot hold < > / or control characters."
            else -> ""
        }
    }

    /** The long-press line that tells whose message it is when a nickname is showing: "Real name: X", or "" when the shown name is the real one. */
    fun realNameLine(shown: String, real: String): String = if (real.isNotBlank() && real != shown) "Real name: $real" else ""

    private val when_ = java.time.format.DateTimeFormatter.ofPattern("yyyy-MM-dd'T'HH:mm")

    /** Why a message cannot become an event yet, or "" when it can: a title, a start the server can read, and an end that is not before it. [ends] may be empty. */
    fun eventError(title: String, starts: String, ends: String): String {
        if (title.isBlank()) return "Give the event a title."
        val s = runCatching { java.time.LocalDateTime.parse(starts.trim(), when_) }.getOrNull() ?: return "Start as 2026-12-31T09:00."
        if (ends.isBlank()) return ""
        val e = runCatching { java.time.LocalDateTime.parse(ends.trim(), when_) }.getOrNull() ?: return "End as 2026-12-31T10:00."
        return if (e.isBefore(s)) "The event cannot end before it starts." else ""
    }

    /** The sharing levels Files offers, the web's labels over the server's words. */
    val shareLevels = listOf("view" to "Viewer", "comment" to "Commenter", "edit" to "Editor")

    /** Why a share cannot go yet, or "": a person, and a last day that is a date when one is given. */
    fun shareError(person: String, expires: String): String = when {
        person.isBlank() -> "Pick who to share it with."
        expires.isNotBlank() && runCatching { java.time.LocalDate.parse(expires.trim()) }.isFailure -> "The last day is a date like 2026-12-31."
        else -> ""
    }
}
