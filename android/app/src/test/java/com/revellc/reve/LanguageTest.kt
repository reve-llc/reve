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

    @Test fun translatesKnownSystemValuesWithoutRewritingUnknownData() {
        val labels = mapOf("Admin" to "Administrador", "Inspector" to "Inspecteur",
            "Guest check-in" to "Llegada", "In progress" to "En curso")
        assertEquals("Administrador", localizeSystemLabel("manager", labels))
        assertEquals("Inspecteur", localizeSystemLabel("inspector", labels))
        assertEquals("Llegada", localizeSystemLabel("guest_checkin", labels))
        assertEquals("En curso", localizeSystemLabel("in_progress", labels))
        assertEquals("future_state", localizeSystemLabel("future_state", labels))
    }

    @Test fun scriptsTakePriorityOverRegion() {
        for ((tag, expected) in mapOf("zh" to "zh-Hans", "zh-HK" to "zh-Hant", "zh-Hans-TW" to "zh-Hans", "zh-Hant" to "zh-Hant")) {
            assertEquals(expected, supportedLanguage(listOf(Locale.forLanguageTag(tag)), languages))
        }
    }
}
