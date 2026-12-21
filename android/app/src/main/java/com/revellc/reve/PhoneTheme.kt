package com.revellc.reve

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp

@Immutable
internal data class PhoneColors(
    val mast: Color,
    val mastInk: Color,
    val mastOutline: Color,
    val blocked: Color,
    val blockedSurface: Color,
    val ready: Color,
    val readySurface: Color
)

private val lightPhone = PhoneColors(
    Color(0xFF2E2540), Color(0xFFF9F5FF), Color(0xFF9380A4),
    Color(0xFF842E13), Color(0xFFFAE2D4), Color(0xFF205A48), Color(0xFFE0EFE5)
)

private val darkPhone = PhoneColors(
    Color(0xFF191420), Color(0xFFF9F2FE), Color(0xFF897398),
    Color(0xFFFFC0A5), Color(0xFF54291C), Color(0xFFADE4C9), Color(0xFF233E32)
)

internal val LocalPhoneColors = staticCompositionLocalOf { lightPhone }

private val light = lightColorScheme(
    primary = Color(0xFF653A98),
    onPrimary = Color.White,
    primaryContainer = Color(0xFFE9DEF7),
    onPrimaryContainer = Color(0xFF262239),
    background = Color(0xFFFBF9F3),
    onBackground = Color(0xFF262239),
    surface = Color(0xFFFBF9F3),
    onSurface = Color(0xFF262239),
    surfaceVariant = Color(0xFFF1EDF5),
    onSurfaceVariant = Color(0xFF5C5267),
    surfaceContainer = Color(0xFFF1EDF5),
    surfaceContainerLow = Color(0xFFFFFDF9),
    outline = Color(0xFF928698),
    outlineVariant = Color(0xFFDCD4DF),
    error = lightPhone.blocked,
    errorContainer = lightPhone.blockedSurface,
    onErrorContainer = lightPhone.blocked
)

private val dark = darkColorScheme(
    primary = Color(0xFFD8B6FA),
    onPrimary = Color(0xFF322043),
    primaryContainer = Color(0xFF463359),
    onPrimaryContainer = Color(0xFFF7EDF9),
    background = Color(0xFF262130),
    onBackground = Color(0xFFF7EDF9),
    surface = Color(0xFF262130),
    onSurface = Color(0xFFF7EDF9),
    surfaceVariant = Color(0xFF2B2435),
    onSurfaceVariant = Color(0xFFD3BED5),
    surfaceContainer = Color(0xFF2B2435),
    surfaceContainerLow = Color(0xFF302938),
    outline = Color(0xFFA192AA),
    outlineVariant = Color(0xFF54475F),
    error = darkPhone.blocked,
    errorContainer = darkPhone.blockedSurface,
    onErrorContainer = darkPhone.blocked
)

private val hanken = FontFamily(
    Font(R.font.hanken_regular, FontWeight.Normal),
    Font(R.font.hanken_semibold, FontWeight.SemiBold),
    Font(R.font.hanken_bold, FontWeight.Bold)
)

private val defaults = Typography()
private val phoneTypography = Typography(
    headlineMedium = defaults.headlineMedium.copy(
        fontFamily = hanken, fontSize = 36.sp, lineHeight = 39.sp,
        letterSpacing = (-1.15).sp, fontWeight = FontWeight.Bold
    ),
    headlineSmall = defaults.headlineSmall.copy(fontFamily = hanken, fontWeight = FontWeight.Bold),
    titleLarge = defaults.titleLarge.copy(fontFamily = hanken, fontWeight = FontWeight.Bold),
    titleMedium = defaults.titleMedium.copy(fontFamily = hanken, fontWeight = FontWeight.Bold),
    titleSmall = defaults.titleSmall.copy(fontFamily = hanken, fontWeight = FontWeight.SemiBold),
    bodyLarge = defaults.bodyLarge.copy(fontFamily = hanken),
    bodyMedium = defaults.bodyMedium.copy(fontFamily = hanken),
    bodySmall = defaults.bodySmall.copy(fontFamily = hanken),
    labelLarge = defaults.labelLarge.copy(fontFamily = hanken, fontWeight = FontWeight.Bold, letterSpacing = 0.sp),
    labelMedium = defaults.labelMedium.copy(fontFamily = hanken, fontWeight = FontWeight.SemiBold, letterSpacing = 0.sp),
    labelSmall = defaults.labelSmall.copy(fontFamily = hanken, letterSpacing = 0.sp)
)

@Composable
internal fun RevePhoneTheme(darkAppearance: Boolean, content: @Composable () -> Unit) {
    CompositionLocalProvider(LocalPhoneColors provides if (darkAppearance) darkPhone else lightPhone) {
        MaterialTheme(colorScheme = if (darkAppearance) dark else light, typography = phoneTypography, content = content)
    }
}
