package ai.embernet.hearth

import org.json.JSONArray
import org.json.JSONObject
import java.text.Normalizer

/** One emoji in the picker: its place in the data (names and keywords are rows of the same number), the character, its group, its name, and its five skin tone forms when it has them. */
data class EmojiItem(val i: Int, val char: String, val group: Int, val label: String, val tones: List<String>?)

/**
 * The emoji picker's rules, the web picker's own: the whole Unicode set from the same bundled data (assets/emoji, built from emojibase-data and the CLDR names),
 * searched by name and keyword in the person's language and English, skin tones, recents and frequents. Nothing is fetched from anyone.
 */
object EmojiLogic {
    val LANGS = listOf("en", "es", "fr", "it", "de", "no", "bg", "el", "ko", "ja", "vi", "hi", "zh", "ar")
    val GROUP_LABELS = mapOf(
        "smileys-emotion" to "Smileys and emotion", "people-body" to "People and body", "animals-nature" to "Animals and nature", "food-drink" to "Food and drink",
        "travel-places" to "Travel and places", "activities" to "Activities", "objects" to "Objects", "symbols" to "Symbols", "flags" to "Flags")
    val GROUP_ICONS = mapOf(
        "smileys-emotion" to "😀", "people-body" to "👋", "animals-nature" to "🐻", "food-drink" to "🍔", "travel-places" to "🚗",
        "activities" to "⚽", "objects" to "💡", "symbols" to "❤️", "flags" to "🏁")
    val TONES = listOf("", "🏻", "🏼", "🏽", "🏾", "🏿")
    val TONE_NAMES = listOf("Default", "Light", "Medium light", "Medium", "Medium dark", "Dark")

    /** A language tag to the search language we have for it: nb and nn are no, zh-TW is zh. English is always first. */
    fun searchLanguages(tags: List<String>): List<String> {
        val out = mutableListOf("en")
        for (t in tags) {
            var p = t.lowercase().substringBefore('-').substringBefore('_')
            if (p == "nb" || p == "nn") p = "no"
            if (p in LANGS && p !in out) out += p
        }
        return out
    }

    class Base(val groups: List<String>, val items: List<EmojiItem>)

    fun parseBase(text: String): Base {
        val o = JSONObject(text)
        val g = o.getJSONArray("groups").let { a -> (0 until a.length()).map { a.getString(it) } }
        val e = o.getJSONArray("emojis")
        val items = (0 until e.length()).map { n ->
            val r = e.getJSONArray(n)
            val tones = r.optJSONArray(3)?.let { t -> (0 until t.length()).map { t.getString(it) } }
            EmojiItem(n, r.getString(0), r.getInt(1), r.getString(2), tones)
        }
        return Base(g, items)
    }

    /** A language file: one row per emoji, "name|keyword|keyword...". */
    fun parseRows(text: String): List<String> = JSONArray(text).let { a -> (0 until a.length()).map { a.getString(it) } }

    /** Names and keywords are lower-cased with the accents taken off: a search for "cafe" also finds "café". */
    fun fold(s: String): String = Normalizer.normalize(s.lowercase(), Normalizer.Form.NFD).replace(Regex("\\p{Mn}+"), "")

    /** Emoji matching the query, best first: a name that is it, starts with it, a keyword that is it, a name word that starts with it, then any that contains it. */
    fun search(items: List<EmojiItem>, query: String, rows: Map<String, List<String>>, limit: Int = 400): List<EmojiItem> {
        val terms = fold(query).split(Regex("\\s+")).filter { it.isNotEmpty() }
        if (terms.isEmpty()) return emptyList()
        val scored = mutableListOf<Pair<Int, EmojiItem>>()
        for (it in items) {
            var total = 0
            for (t in terms) {
                var best = 0
                for ((_, list) in rows) {
                    val row = list.getOrNull(it.i) ?: continue
                    val parts = fold(row).split('|')
                    val name = parts[0]
                    best = maxOf(best, when {
                        name == t -> 6
                        name.startsWith(t) -> 5
                        parts.any { p -> p == t } -> 4
                        name.split(Regex("[\\s:,-]+")).any { w -> w.startsWith(t) } -> 3
                        parts.any { p -> p.startsWith(t) } -> 2
                        parts.any { p -> p.contains(t) } -> 1
                        else -> 0
                    })
                }
                if (best == 0 && it.char == query.trim()) best = 6
                if (best == 0) { total = 0; break }
                total += best
            }
            if (total > 0) scored += total to it
        }
        return scored.sortedWith(compareByDescending<Pair<Int, EmojiItem>> { it.first }.thenBy { it.second.i }).take(limit).map { it.second }
    }

    fun withTone(it: EmojiItem, tone: Int): String = if (tone > 0 && it.tones != null) it.tones.getOrNull(tone - 1) ?: it.char else it.char

    /** What this phone remembers: the skin tone chosen last, the recents (newest first, 32) and how often each was used. */
    data class Prefs(val tone: Int = 0, val recent: List<String> = emptyList(), val counts: Map<String, Int> = emptyMap())

    fun readPrefs(json: String?): Prefs = runCatching {
        val p = JSONObject(json ?: "{}")
        val tone = p.optInt("tone", 0).takeIf { it in 0..5 } ?: 0
        val r = p.optJSONArray("recent")?.let { a -> (0 until a.length()).map { a.getString(it) } }.orEmpty().take(32)
        val c = p.optJSONObject("counts")?.let { o -> o.keys().asSequence().associateWith { o.optInt(it) } }.orEmpty()
        Prefs(tone, r, c)
    }.getOrDefault(Prefs())

    fun writePrefs(p: Prefs): String = JSONObject().put("tone", p.tone).put("recent", JSONArray(p.recent)).put("counts", JSONObject(p.counts)).toString()

    fun used(p: Prefs, emoji: String): Prefs =
        p.copy(recent = (listOf(emoji) + p.recent.filter { it != emoji }).take(32), counts = p.counts + (emoji to ((p.counts[emoji] ?: 0) + 1)))

    fun frequent(p: Prefs, n: Int = 16): List<String> =
        p.counts.entries.sortedWith(compareByDescending<Map.Entry<String, Int>> { it.value }.thenBy { p.recent.indexOf(it.key) }).take(n).map { it.key }
}
