package ai.embernet.hearth

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class EmojiLogicTest {
    private fun asset(n: String) = File("src/main/assets/emoji/$n.json").readText()
    private val base by lazy { EmojiLogic.parseBase(asset("base")) }
    private val en by lazy { EmojiLogic.parseRows(asset("en")) }

    @Test fun theWholeSetIsBundledWithAName() {
        assertEquals(9, base.groups.size)
        assertTrue(base.items.size > 1800)
        for (l in EmojiLogic.LANGS) assertEquals("$l rows match the emoji", base.items.size, EmojiLogic.parseRows(asset(l)).size)
    }
    @Test fun searchFindsByNameBestFirst() {
        val r = EmojiLogic.search(base.items, "grinning face", mapOf("en" to en))
        assertEquals("😀", r.first().char)
        assertTrue(r.size > 3)
    }
    @Test fun searchFindsByKeywordAndAccentFree() {
        assertTrue(EmojiLogic.search(base.items, "lol", mapOf("en" to en)).any { it.char == "😂" })
        assertEquals("cafe", EmojiLogic.fold("Café"))
    }
    @Test fun searchInThePersonsLanguage() {
        val es = EmojiLogic.parseRows(asset("es"))
        assertTrue(EmojiLogic.search(base.items, "corazon", mapOf("en" to en, "es" to es)).any { it.char == "❤️" })
    }
    @Test fun aPastedEmojiFindsItself() = assertEquals("🔥", EmojiLogic.search(base.items, "🔥", mapOf("en" to en)).first().char)
    @Test fun nothingMatchesNonsenseAndBlank() {
        assertTrue(EmojiLogic.search(base.items, "zzzqqqxx", mapOf("en" to en)).isEmpty())
        assertTrue(EmojiLogic.search(base.items, "  ", mapOf("en" to en)).isEmpty())
    }
    @Test fun skinTonesApplyOnlyWhereTheyExist() {
        val wave = base.items.first { it.char == "👋" }
        assertEquals(5, wave.tones?.size)
        assertEquals(wave.tones!![2], EmojiLogic.withTone(wave, 3))
        assertEquals("👋", EmojiLogic.withTone(wave, 0))
        val fire = base.items.first { it.char == "🔥" }
        assertEquals("🔥", EmojiLogic.withTone(fire, 4))
    }
    @Test fun languagesComeEnglishFirstAndMapNorwegian() {
        assertEquals(listOf("en", "no", "es"), EmojiLogic.searchLanguages(listOf("nb-NO", "es_MX", "xx", "en-US")))
    }
    @Test fun recentsAndFrequentsAreKeptAndRoundTrip() {
        var p = EmojiLogic.Prefs()
        for (e in listOf("😀", "🔥", "🔥", "👍")) p = EmojiLogic.used(p, e)
        assertEquals(listOf("👍", "🔥", "😀"), p.recent)
        assertEquals("🔥", EmojiLogic.frequent(p).first())
        val back = EmojiLogic.readPrefs(EmojiLogic.writePrefs(p.copy(tone = 3)))
        assertEquals(3, back.tone); assertEquals(p.recent, back.recent); assertEquals(2, back.counts["🔥"])
    }
    @Test fun recentsStopAtThirtyTwo() {
        var p = EmojiLogic.Prefs()
        for (i in 0 until 40) p = EmojiLogic.used(p, "e$i")
        assertEquals(32, p.recent.size); assertEquals("e39", p.recent.first())
    }
    @Test fun badSavedPrefsFallBackToDefaults() {
        assertEquals(EmojiLogic.Prefs(), EmojiLogic.readPrefs("not json"))
        assertFalse(EmojiLogic.readPrefs("{\"tone\":9}").tone == 9)
    }
}
