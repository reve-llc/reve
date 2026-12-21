package com.revellc.reve

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Shapes
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

internal val phoneWidth = 440.dp
internal val phoneInset = 16.dp
internal val compactInset = 12.dp
internal enum class PhoneDesign(val label: String) {
    ServiceHandover("Service Handover"), Orchard("Orchard")
}

internal val LocalPhoneDesign = staticCompositionLocalOf { PhoneDesign.ServiceHandover }
@Composable
internal fun controlBorder(enabled: Boolean = true): BorderStroke {
    val scheme = MaterialTheme.colorScheme
    return BorderStroke(1.dp, if (enabled) scheme.outline else scheme.onSurface.copy(alpha = 0.12f))
}

internal val filterShape = RoundedCornerShape(10.dp)
private val phoneShapes = Shapes(
    extraSmall = RoundedCornerShape(8.dp),
    small = RoundedCornerShape(8.dp),
    medium = RoundedCornerShape(12.dp),
    large = RoundedCornerShape(14.dp)
)

@Immutable
internal data class PhoneColors(
    val surface: Color,
    val panel: Color,
    val rail: Color,
    val ink: Color,
    val secondary: Color,
    val line: Color,
    val active: Color,
    val activeInk: Color,
    val selected: Color,
    val mast: Color,
    val mastInk: Color,
    val mastOutline: Color,
    val blocked: Color,
    val blockedSurface: Color,
    val ready: Color,
    val readySurface: Color,
    val brand: Color,
    val outline: Color
) {
    fun material(dark: Boolean) = (if (dark) darkColorScheme() else lightColorScheme()).copy(
        primary = active, onPrimary = activeInk,
        primaryContainer = selected, onPrimaryContainer = ink,
        secondaryContainer = selected, onSecondaryContainer = ink,
        background = surface, onBackground = ink,
        surface = surface, onSurface = ink,
        surfaceVariant = rail, onSurfaceVariant = secondary,
        surfaceContainer = rail, surfaceContainerLow = panel,
        outline = outline, outlineVariant = line,
        error = blocked, errorContainer = blockedSurface, onErrorContainer = blocked
    )
}

private val handoverLight = PhoneColors(
    surface = Color(0xFFFBF9F3),
    panel = Color(0xFFFFFDF9),
    rail = Color(0xFFF1EDF5),
    ink = Color(0xFF262239),
    secondary = Color(0xFF5C5267),
    line = Color(0xFFDCD4DF),
    active = Color(0xFF653A98),
    activeInk = Color(0xFFFFFFFF),
    selected = Color(0xFFE9DEF7),
    mast = Color(0xFF2E2540),
    mastInk = Color(0xFFF9F5FF),
    mastOutline = Color(0xFF9380A4),
    blocked = Color(0xFF842E13),
    blockedSurface = Color(0xFFFAE2D4),
    ready = Color(0xFF205A48),
    readySurface = Color(0xFFE0EFE5),
    brand = Color(0xFFDFC7FC),
    outline = Color(0xFF827588)
)

private val handoverDark = PhoneColors(
    surface = Color(0xFF262130),
    panel = Color(0xFF302938),
    rail = Color(0xFF2B2435),
    ink = Color(0xFFF7EDF9),
    secondary = Color(0xFFD3BED5),
    line = Color(0xFF54475F),
    active = Color(0xFFD8B6FA),
    activeInk = Color(0xFF322043),
    selected = Color(0xFF463359),
    mast = Color(0xFF191420),
    mastInk = Color(0xFFF9F2FE),
    mastOutline = Color(0xFF897398),
    blocked = Color(0xFFFFC0A5),
    blockedSurface = Color(0xFF54291C),
    ready = Color(0xFFADE4C9),
    readySurface = Color(0xFF233E32),
    brand = Color(0xFFDFC7FC),
    outline = Color(0xFFA192AA)
)

private val orchardLight = PhoneColors(
    surface = Color(0xFFF0F7FB),
    panel = Color(0xFFFFFFFF),
    rail = Color(0xFFDEEDF4),
    ink = Color(0xFF122E40),
    secondary = Color(0xFF425C69),
    line = Color(0xFFB9CED8),
    active = Color(0xFF005770),
    activeInk = Color(0xFFFFFFFF),
    selected = Color(0xFFD7F187),
    mast = Color(0xFF113647),
    mastInk = Color(0xFFF3FCFF),
    mastOutline = Color(0xFF8BB0BC),
    blocked = Color(0xFF932D20),
    blockedSurface = Color(0xFFFFE5DC),
    ready = Color(0xFF125B44),
    readySurface = Color(0xFFD3F2E4),
    brand = Color(0xFFD7F187),
    outline = Color(0xFF587781)
)

private val orchardDark = PhoneColors(
    surface = Color(0xFF0D212B),
    panel = Color(0xFF183440),
    rail = Color(0xFF132C39),
    ink = Color(0xFFE3F4FC),
    secondary = Color(0xFFB2CDD8),
    line = Color(0xFF365463),
    active = Color(0xFF94D9F4),
    activeInk = Color(0xFF052F40),
    selected = Color(0xFF334D15),
    mast = Color(0xFF091B23),
    mastInk = Color(0xFFE3F4FC),
    mastOutline = Color(0xFF82A8B7),
    blocked = Color(0xFFFFBAAE),
    blockedSurface = Color(0xFF552320),
    ready = Color(0xFFA1E3C9),
    readySurface = Color(0xFF153F36),
    brand = Color(0xFFD7F187),
    outline = Color(0xFF88AAB5)
)

internal val LocalPhoneColors = staticCompositionLocalOf { handoverLight }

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
    labelMedium = defaults.labelMedium.copy(fontFamily = hanken, fontFeatureSettings = "tnum", fontWeight = FontWeight.SemiBold, letterSpacing = 0.sp),
    labelSmall = defaults.labelSmall.copy(fontFamily = hanken, letterSpacing = 0.sp)
)

private val bitter = FontFamily(Font(R.font.bitter_bold, FontWeight.Bold))
private val orchardTypography = phoneTypography.copy(
    headlineMedium = phoneTypography.headlineMedium.copy(
        fontFamily = bitter, fontSize = 32.sp, lineHeight = 38.sp, letterSpacing = (-0.6).sp
    ),
    headlineSmall = phoneTypography.headlineSmall.copy(fontFamily = bitter),
    titleLarge = phoneTypography.titleLarge.copy(fontFamily = bitter)
)

@Composable
internal fun RevePhoneTheme(design: PhoneDesign, darkAppearance: Boolean, content: @Composable () -> Unit) {
    val orchard = design == PhoneDesign.Orchard
    val colors = when (design) {
        PhoneDesign.ServiceHandover -> if (darkAppearance) handoverDark else handoverLight
        PhoneDesign.Orchard -> if (darkAppearance) orchardDark else orchardLight
    }
    CompositionLocalProvider(LocalPhoneColors provides colors, LocalPhoneDesign provides design) {
        MaterialTheme(
            colorScheme = remember(colors) { colors.material(darkAppearance) },
            typography = if (orchard) orchardTypography else phoneTypography,
            shapes = phoneShapes,
            content = content
        )
    }
}
