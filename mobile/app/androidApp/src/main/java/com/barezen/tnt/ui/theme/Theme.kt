package com.barezen.tnt.ui.theme

import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.barezen.tnt.R

@Immutable
data class TntColors(
    val background: Color,
    val surface: Color,
    val surfaceRaised: Color,
    val surfaceSunken: Color,
    val userBubble: Color,
    val textPrimary: Color,
    val textSecondary: Color,
    val textTertiary: Color,
    val textDisabled: Color,
    val iconMuted: Color,
    val iconDefault: Color,
    val accent: Color,
    val accentPressed: Color,
    val accentSoft: Color,
    val onAccent: Color,
    val link: Color,
    val avatarRing: Color,
    val avatarBackground: Color,
    val success: Color,
    val successText: Color,
    val successSoft: Color,
    val danger: Color,
    val dangerText: Color,
    val dangerSoft: Color,
    val warning: Color,
    val warningSoft: Color,
    val info: Color,
    val infoSoft: Color,
    val inlineCode: Color,
    val divider: Color,
    val inputBorder: Color,
    val composerBorder: Color,
    val scrim: Color,
    val toggleOff: Color,
    val sliderTrack: Color,
    val codeSurface: Color,
    val codeText: Color,
    val codeKeyword: Color,
    val codeAnnotation: Color,
    val codeString: Color,
    val codeType: Color,
    val codeComment: Color,
    val diffAdded: Color,
    val diffAddedBackground: Color,
    val diffRemoved: Color,
    val diffRemovedBackground: Color,
    val diffHunk: Color,
    val snippetBackground: Color,
    val snippetText: Color,
)

val DarkTntColors = TntColors(
    background = Color(0xFF18191B),
    surface = Color(0xFF252629),
    surfaceRaised = Color(0xFF343538),
    surfaceSunken = Color(0xFF111214),
    userBubble = Color(0x1BFFFFFF),
    textPrimary = Color(0xFFE0E1E4),
    textSecondary = Color(0x85FFFFFF),
    textTertiary = Color(0x6FFFFFFF),
    textDisabled = Color(0x59FFFFFF),
    iconMuted = Color(0xFF3E4147),
    iconDefault = Color(0xFFE0E1E4),
    accent = Color(0xFF0870E4),
    accentPressed = Color(0xFF1D61BA),
    accentSoft = Color(0xFF18263C),
    onAccent = Color(0xFFFFFFFF),
    link = Color(0xFF5D93F1),
    avatarRing = Color(0xFF3999FC),
    avatarBackground = Color(0xFF3F3E3F),
    success = Color(0xFF169068),
    successText = Color(0xFF77CDA8),
    successSoft = Color(0xFF182921),
    danger = Color(0xFFE1465E),
    dangerText = Color(0xFFEE7A75),
    dangerSoft = Color(0xFF401A1E),
    warning = Color(0xFFE59408),
    warningSoft = Color(0xFF302412),
    info = Color(0xFF5D93F1),
    infoSoft = Color(0xFF18263C),
    inlineCode = Color(0xFFC68446),
    divider = Color(0x21FFFFFF),
    inputBorder = Color(0x2CFFFFFF),
    composerBorder = Color(0xFF3E4044),
    scrim = Color(0x99000000),
    toggleOff = Color(0x1BFFFFFF),
    sliderTrack = Color(0x0BFFFFFF),
    codeSurface = Color(0x12FFFFFF),
    codeText = Color(0xFFE0E1E4),
    codeKeyword = Color(0xFFFF790D),
    codeAnnotation = Color(0xFF1AC7BE),
    codeString = Color(0xFF13BF86),
    codeType = Color(0xFF6FE3EC),
    codeComment = Color(0xFF898E94),
    diffAdded = Color(0xFF77CDA8),
    diffAddedBackground = Color(0xFF182921),
    diffRemoved = Color(0xFFEE7A75),
    diffRemovedBackground = Color(0xFF401A1E),
    diffHunk = Color(0xFF6E7177),
    snippetBackground = Color(0x12FFFFFF),
    snippetText = Color(0xFFE0E1E4),
)

val LightTntColors = TntColors(
    background = Color(0xFFF8F8F9),
    surface = Color(0xFFFFFFFF),
    surfaceRaised = Color(0xFFEEEFF0),
    surfaceSunken = Color(0xFFE0E1E4),
    userBubble = Color(0x10000000),
    textPrimary = Color(0xFF18191B),
    textSecondary = Color(0x8B000000),
    textTertiary = Color(0x73000000),
    textDisabled = Color(0x73000000),
    iconMuted = Color(0xFFC3C5C9),
    iconDefault = Color(0xFF090909),
    accent = Color(0xFF0870E4),
    accentPressed = Color(0xFF1868CB),
    accentSoft = Color(0xFFD6E3F9),
    onAccent = Color(0xFFFFFFFF),
    link = Color(0xFF1868CB),
    avatarRing = Color(0xFF0870E4),
    avatarBackground = Color(0xFFC3C5C9),
    success = Color(0xFF169068),
    successText = Color(0xFF14835E),
    successSoft = Color(0xFFE6F2EA),
    danger = Color(0xFFC72C49),
    dangerText = Color(0xFFB82D46),
    dangerSoft = Color(0xFFFFE9EA),
    warning = Color(0xFFB07203),
    warningSoft = Color(0xFFF5DEC2),
    info = Color(0xFF1868CB),
    infoSoft = Color(0xFFE9EFFC),
    inlineCode = Color(0xFF9C4C11),
    divider = Color(0x18000000),
    inputBorder = Color(0x2E000000),
    composerBorder = Color(0xFFDCDDE0),
    scrim = Color(0x66000000),
    toggleOff = Color(0x2E000000),
    sliderTrack = Color(0xFFFFFFFF),
    codeSurface = Color(0x0F000000),
    codeText = Color(0xFF090909),
    codeKeyword = Color(0xFF9C4C11),
    codeAnnotation = Color(0xFF097F8E),
    codeString = Color(0xFF14835E),
    codeType = Color(0xFF1D61BA),
    codeComment = Color(0xFF898E94),
    diffAdded = Color(0xFF14835E),
    diffAddedBackground = Color(0xFFE6F2EA),
    diffRemoved = Color(0xFFB82D46),
    diffRemovedBackground = Color(0xFFFFE9EA),
    diffHunk = Color(0xFF898E94),
    snippetBackground = Color(0x0F000000),
    snippetText = Color(0xFF090909),
)

val LocalTntColors = staticCompositionLocalOf { DarkTntColors }

val LocalTntDark = staticCompositionLocalOf { true }

@Composable
fun TntTheme(
    dark: Boolean,
    content: @Composable () -> Unit,
) {
    val colors = if (dark) DarkTntColors else LightTntColors
    CompositionLocalProvider(
        LocalTntColors provides colors,
        LocalTntDark provides dark,
        content = content,
    )
}

val TntFontInter = FontFamily(
    Font(R.font.inter_regular, FontWeight.Normal, FontStyle.Normal),
    Font(R.font.inter_italic, FontWeight.Normal, FontStyle.Italic),
    Font(R.font.inter_medium, FontWeight.Medium, FontStyle.Normal),
    Font(R.font.inter_medium_italic, FontWeight.Medium, FontStyle.Italic),
    Font(R.font.inter_semibold, FontWeight.SemiBold, FontStyle.Normal),
    Font(R.font.inter_bold, FontWeight.Bold, FontStyle.Normal),
)

val TntFontMono = FontFamily(
    Font(R.font.jetbrains_mono_regular, FontWeight.Normal, FontStyle.Normal),
    Font(R.font.jetbrains_mono_italic, FontWeight.Normal, FontStyle.Italic),
    Font(R.font.jetbrains_mono_bold, FontWeight.Bold, FontStyle.Normal),
)

val TntFontBrand = FontFamily(
    Font(R.font.jetbrains_modul, FontWeight.Normal, FontStyle.Normal),
)

object TntType {
    val pageTitle = TextStyle(fontFamily = TntFontInter, fontSize = 16.sp, lineHeight = 18.sp, fontWeight = FontWeight.SemiBold)
    val heroTitle = TextStyle(fontFamily = TntFontInter, fontSize = 20.sp, lineHeight = 26.sp, fontWeight = FontWeight.Bold)
    val topBarTitle = TextStyle(fontFamily = TntFontInter, fontSize = 16.sp, lineHeight = 18.sp, fontWeight = FontWeight.SemiBold)
    val listTitle = TextStyle(fontFamily = TntFontInter, fontSize = 16.sp, lineHeight = 20.sp, fontWeight = FontWeight.Normal)
    val body = TextStyle(fontFamily = TntFontInter, fontSize = 16.sp, lineHeight = 24.sp, fontWeight = FontWeight.Normal)
    val bodyMedium = TextStyle(fontFamily = TntFontInter, fontSize = 15.sp, lineHeight = 20.sp, fontWeight = FontWeight.Normal)
    val bodySmall = TextStyle(fontFamily = TntFontInter, fontSize = 14.sp, lineHeight = 18.sp, fontWeight = FontWeight.Normal)
    val secondary = TextStyle(fontFamily = TntFontInter, fontSize = 14.sp, lineHeight = 20.sp, fontWeight = FontWeight.Normal)
    val label = TextStyle(fontFamily = TntFontInter, fontSize = 13.sp, lineHeight = 18.sp, fontWeight = FontWeight.Medium)
    val labelSmall = TextStyle(fontFamily = TntFontInter, fontSize = 12.sp, lineHeight = 16.sp, fontWeight = FontWeight.Normal)
    val finePrint = TextStyle(fontFamily = TntFontInter, fontSize = 10.sp, lineHeight = 16.sp, fontWeight = FontWeight.Normal)
    val sectionHeader = TextStyle(fontFamily = TntFontInter, fontSize = 12.sp, lineHeight = 16.sp, fontWeight = FontWeight.Medium, letterSpacing = 0.3.sp)
    val button = TextStyle(fontFamily = TntFontInter, fontSize = 13.sp, lineHeight = 16.sp, fontWeight = FontWeight.Medium)
    val chip = TextStyle(fontFamily = TntFontInter, fontSize = 13.sp, lineHeight = 16.sp, fontWeight = FontWeight.Normal)
    val mono = TextStyle(fontFamily = TntFontMono, fontSize = 14.sp, lineHeight = 20.sp, fontWeight = FontWeight.Normal)
    val monoSmall = TextStyle(fontFamily = TntFontMono, fontSize = 13.sp, lineHeight = 18.sp, fontWeight = FontWeight.Normal)
    val monoCode = TextStyle(fontFamily = TntFontMono, fontSize = 14.sp, lineHeight = 20.sp, fontWeight = FontWeight.Normal)
    val monoLarge = TextStyle(fontFamily = TntFontMono, fontSize = 32.sp, lineHeight = 42.sp, fontWeight = FontWeight.Bold)
    val brand = TextStyle(fontFamily = TntFontBrand, fontSize = 33.sp, lineHeight = 33.sp, fontWeight = FontWeight.Normal)
    val brandSmall = TextStyle(fontFamily = TntFontBrand, fontSize = 22.sp, lineHeight = 26.sp, fontWeight = FontWeight.Normal)
}

object TntShapes {
    val card = RoundedCornerShape(12.dp)
    val cardSmall = RoundedCornerShape(8.dp)
    val sheet = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp)
    val dialog = RoundedCornerShape(12.dp)
    val composerCard = RoundedCornerShape(20.dp)
    val pill = RoundedCornerShape(50)
    val chip = RoundedCornerShape(8.dp)
    val sidebarRow = RoundedCornerShape(8.dp)
    val tab = RoundedCornerShape(10.dp)
    val segmented = RoundedCornerShape(10.dp)
    val segmentedThumb = RoundedCornerShape(8.dp)
}

object TntDimens {
    val icon = 16.dp
    val iconSmall = 14.dp
    val iconLarge = 20.dp
    val roundButton = 36.dp
    val avatar = 36.dp
    val topBarHeight = 56.dp
    val tabBarHeight = 48.dp
    val tabHeight = 32.dp
    val sidebarRow = 40.dp
    val sheetTitleBar = 54.dp
    val segmentedHeight = 44.dp
    val composerHeight = 44.dp
    val taskRow = 64.dp
    val settingsRow = 48.dp
    val gutter = 16.dp
    val gap = 8.dp
    val gapSmall = 4.dp
    val radius = 12.dp
}

@Composable
fun linkColors(): TntColors = LocalTntColors.current
