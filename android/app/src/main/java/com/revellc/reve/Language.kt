package com.revellc.reve

import android.app.LocaleManager
import android.content.Context
import android.content.res.Configuration
import android.content.res.Resources
import android.os.Build
import android.os.LocaleList
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.heightIn
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import java.util.Locale

internal fun supportedLanguage(locales: List<Locale>, tags: List<String>): String {
    for (locale in locales) {
        if (locale.language == "zh") {
            val traditional = locale.script == "Hant" ||
                (locale.script.isEmpty() && locale.country in listOf("TW", "HK", "MO"))
            return if (traditional) "zh-Hant" else "zh-Hans"
        }
        if (locale.language in tags) return locale.language
    }
    return "en"
}

private fun Context.preference(): String = if (Build.VERSION.SDK_INT >= 33) {
    getSystemService(LocaleManager::class.java).applicationLocales.toLanguageTags().substringBefore(',')
} else getSharedPreferences("language", Context.MODE_PRIVATE).getString("tag", "").orEmpty()

private fun Context.languageTag(preference: String): String {
    val system = if (Build.VERSION.SDK_INT >= 33) getSystemService(LocaleManager::class.java).systemLocales
        else Resources.getSystem().configuration.locales
    val locales = if (preference.isBlank()) List(system.size()) { system[it] } else listOf(Locale.forLanguageTag(preference))
    return supportedLanguage(locales, resources.getStringArray(R.array.language_tags).toList())
}

private fun Context.localized(tag: String) = createConfigurationContext(
    Configuration(resources.configuration).apply { setLocale(Locale.forLanguageTag(tag)) }
)

internal fun Context.notificationResources(): Resources = localized(languageTag(preference())).resources

private data class Languages(val preference: String, val tag: String, val choose: (String) -> Unit)
private val LocalSystemLabels = staticCompositionLocalOf<Map<String, String>> { emptyMap() }
private val LocalLanguages = compositionLocalOf<Languages> { error("Missing language provider") }

// Handle locale changes in place. Keeping the activity and composition alive
// preserves remembered drafts, camera state and the current workspace model.
@Composable
internal fun AppLanguage(content: @Composable () -> Unit) {
    val context = LocalContext.current
    val configuration = LocalConfiguration.current
    var preference by remember(configuration.locales) { mutableStateOf(context.preference()) }
    val tag = context.languageTag(preference)
    val localized = remember(configuration, tag) { context.localized(tag) }
    val languages = Languages(preference, tag) { value ->
        if (Build.VERSION.SDK_INT >= 33) {
            context.getSystemService(LocaleManager::class.java).applicationLocales = LocaleList.forLanguageTags(value)
        } else {
            context.getSharedPreferences("language", Context.MODE_PRIVATE).edit().putString("tag", value).apply()
        }
        preference = value
    }
    val originals = remember { context.localized("en").resources.getStringArray(R.array.system_messages) }
    val labels = remember(tag) {
        originals.zip(localized.resources.getStringArray(R.array.system_messages)).toMap()
    }
    CompositionLocalProvider(
        LocalSystemLabels provides labels,
        LocalLanguages provides languages,
        LocalResources provides localized.resources,
        LocalConfiguration provides localized.resources.configuration,
        LocalLayoutDirection provides if (tag == "ar") LayoutDirection.Rtl else LayoutDirection.Ltr,
        content = content
    )
}

@Composable
internal fun LanguagePicker() {
    val language = LocalLanguages.current
    val resources = LocalResources.current
    val names = resources.getStringArray(R.array.language_tags).zip(resources.getStringArray(R.array.language_names)).toMap()
    var expanded by remember { mutableStateOf(false) }
    Box {
        OutlinedButton(modifier = Modifier.heightIn(min = 48.dp), onClick = { expanded = true }, border = controlBorder()) {
            Text(stringResource(R.string.ui_language) + " · " + names[language.tag])
        }
        DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
            val choices = mapOf("" to stringResource(R.string.ui_follow_system_language)) + names
            choices.forEach { (tag, name) ->
                val active = if (language.preference.isEmpty()) tag.isEmpty() else tag == language.tag
                DropdownMenuItem(
                    text = { Text(name) },
                    modifier = Modifier.semantics { selected = active },
                    leadingIcon = { RadioButton(selected = active, onClick = null) },
                    onClick = { expanded = false; language.choose(tag) }
                )
            }
        }
    }
}

// Only server feedback and application-owned labels use this lookup. Never
// pass a job title, message body, checklist instructions or notes through it.
@Composable
internal fun systemLabel(value: String): String = localizeSystemLabel(value, LocalSystemLabels.current)

internal fun localizeSystemLabel(value: String, labels: Map<String, String>): String {
    val key = when (value) {
        "manager" -> "Admin"
        "guest_checkin" -> "Guest check-in"
        else -> value.replace('_', ' ').replaceFirstChar { it.uppercase() }
    }
    return labels[value] ?: labels[key] ?: value
}
