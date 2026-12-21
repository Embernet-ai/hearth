package ai.embernet.hearth

/** One line of a checklist note. */
data class NoteItem(val done: Boolean, val text: String)

/** The rules of a Keep-style note that need no phone to check: how a checklist is kept as text, how a dragged note finds its place, and the colors. */
object NoteLogic {
    val colors = listOf("", "red", "orange", "yellow", "green", "teal", "blue", "purple", "pink", "gray")

    /** A checklist keeps its items one to a line, "[ ] text" or "[x] text", the same text the web page keeps. */
    fun parse(body: String): List<NoteItem> = body.split('\n').filter { it.isNotBlank() }.map { l ->
        val done = l.startsWith("[x]", ignoreCase = true)
        NoteItem(done, l.replace(Regex("^\\[( |x|X)\\]\\s?"), ""))
    }

    fun join(items: List<NoteItem>): String = items.filter { it.text.isNotBlank() }.joinToString("\n") { (if (it.done) "[x] " else "[ ] ") + it.text.trim() }

    /** The body with item i ticked or unticked. */
    fun tick(body: String, i: Int): String {
        val items = parse(body).toMutableList()
        if (i !in items.indices) return body
        items[i] = items[i].copy(done = !items[i].done)
        return join(items)
    }

    /** Open items first, finished ones after, as the web page draws them. */
    fun ordered(items: List<NoteItem>): List<Pair<Int, NoteItem>> = items.withIndex().map { it.index to it.value }.sortedBy { it.second.done }

    /** Where a note dropped before another sorts to: halfway between the one above and the one it lands on, or above the first. Higher sorts first. */
    fun placeBefore(above: Double?, target: Double): Double = if (above == null) target + 1000.0 else (above + target) / 2.0

    /** The line a note shows when it has no title. */
    fun headline(title: String, body: String): String = title.ifBlank { body.lineSequence().firstOrNull { it.isNotBlank() }.orEmpty().replace(Regex("^\\[( |x|X)\\]\\s?"), "") }
}
