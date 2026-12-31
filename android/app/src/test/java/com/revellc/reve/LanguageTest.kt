package com.revellc.reve

import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Test

class LanguageTest {
    private val languages = listOf("en", "es", "fr", "ht", "zh-Hans", "zh-Hant", "ar")

    @Test fun followsFirstSupportedPreference() {
        assertEquals("es", supportedLanguage(listOf(Locale.forLanguageTag("pl"), Locale.forLanguageTag("es-DO")), languages))
        assertEquals("en", supportedLanguage(listOf(Locale.forLanguageTag("fi")), languages))
        assertEquals("en", supportedLanguage(emptyList(), languages))
    }

    @Test fun scriptsTakePriorityOverRegion() {
        for ((tag, expected) in mapOf("zh" to "zh-Hans", "zh-HK" to "zh-Hant", "zh-Hans-TW" to "zh-Hans", "zh-Hant" to "zh-Hant")) {
            assertEquals(expected, supportedLanguage(listOf(Locale.forLanguageTag(tag)), languages))
        }
    }
}
