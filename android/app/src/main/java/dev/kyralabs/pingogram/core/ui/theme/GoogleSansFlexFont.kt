package dev.kyralabs.pingogram.core.ui.theme

import android.content.Context
import android.content.res.Configuration
import android.graphics.Paint
import android.graphics.Typeface
import android.graphics.fonts.Font
import android.graphics.fonts.FontFamily
import android.os.Build
import androidx.annotation.RequiresApi
import androidx.compose.material3.Typography
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.AndroidFont
import androidx.compose.ui.text.font.FontListFontFamily
import androidx.compose.ui.text.font.FontLoadingStrategy
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontVariation
import androidx.compose.ui.text.font.FontWeight
import dev.lisurgut.main3.R
import java.util.concurrent.ConcurrentHashMap
import kotlin.math.roundToInt
import android.graphics.fonts.FontStyle as PlatformFontStyle

/**
 * Google Sans Flex at one set of variation settings (`docs/DESIGN_SYSTEM.md` §3), registered in its style's family at
 * [weight] and [style]. Like `Font(R.font.google_sans_flex, …)`, except that its typeface is made once per process
 * ([GoogleSansFlexTypefaces]).
 */
internal class GoogleSansFlexFont(
    override val weight: FontWeight,
    override val style: FontStyle,
    variationSettings: FontVariation.Settings,
) : AndroidFont(FontLoadingStrategy.Blocking, GoogleSansFlexTypefaces, variationSettings) {
    override fun equals(other: Any?): Boolean =
        other is GoogleSansFlexFont &&
            weight == other.weight &&
            style == other.style &&
            variationSettings == other.variationSettings

    override fun hashCode(): Int =
        (weight.hashCode() * HASH_MULTIPLIER + style.hashCode()) * HASH_MULTIPLIER +
            variationSettings.hashCode()

    override fun toString(): String = "GoogleSansFlexFont(weight=$weight, style=$style, $variationSettings)"

    private companion object {
        const val HASH_MULTIPLIER = 31
    }
}

/**
 * Makes the typeface of each [GoogleSansFlexFont] once per process and keeps it.
 *
 * Compose keeps the typefaces it resolves in two caches of 16 entries each, shared by all text. The type scale has 30
 * styles, and the chat list and a conversation together use about as many fonts as those caches hold, so going back
 * and forth evicted some. Compose then loaded them again, and every load made a new typeface, which the platform's text
 * caches (laid out words, rasterized glyphs) are keyed by: text in that style was laid out and rasterized again, as if
 * never drawn, in the frames of the transition. With the same typeface back from here, an eviction costs a lookup.
 *
 * The variation settings apply to the bundled font as Compose applies them (`'wght' 400, 'opsz' 16, …`), with the
 * system's "Bold text" adjustment added to `wght` (Android 12+), which Compose leaves to the loader of an
 * [AndroidFont]. A fresh [Paint] for each typeface: Compose reuses one, and resets it in a way that creates an extra
 * typeface.
 *
 * On Android 10+ each typeface also declares its `wght` and slant as its style, and falls back to the system's
 * sans-serif at that style: text the font has no glyphs for (CJK, Hebrew…) is drawn in the phone's own font at the
 * style's weight, where a typeface made from the file alone declares the file's regular weight, so every style fell
 * back to the script's regular font. All of them share the one parsed font file.
 */
internal object GoogleSansFlexTypefaces : AndroidFont.TypefaceLoader {
    private val typefaces = ConcurrentHashMap<String, Typeface>()

    override fun loadBlocking(
        context: Context,
        font: AndroidFont,
    ): Typeface {
        val adjustment = context.fontWeightAdjustment()
        val settings = font.variationSettings.toAndroidString(adjustment)
        return typefaces.computeIfAbsent(settings) {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                val weight = font.variationSettings.weight(adjustment)
                WeightedFallback.typeface(context, settings, weight, italic = font.style == FontStyle.Italic)
            } else {
                // The font file, which the platform loads once and keeps.
                val file = context.resources.getFont(R.font.google_sans_flex)
                Paint()
                    .apply {
                        typeface = file
                        fontVariationSettings = settings
                    }.typeface
            }
        }
    }

    override suspend fun awaitLoad(
        context: Context,
        font: AndroidFont,
    ): Typeface = loadBlocking(context, font)

    private fun FontVariation.Settings.toAndroidString(weightAdjustment: Int): String =
        settings.joinToString(",") { setting ->
            val value = setting.toVariationValue(null)
            val adjusted =
                if (setting.axisName == WEIGHT_AXIS) {
                    (value + weightAdjustment).coerceIn(MIN_WEIGHT, MAX_WEIGHT)
                } else {
                    value
                }
            "'${setting.axisName}' $adjusted"
        }

    /** The adjusted `wght` of these settings, as [toAndroidString] writes it. */
    private fun FontVariation.Settings.weight(weightAdjustment: Int): Int =
        settings
            .firstOrNull { it.axisName == WEIGHT_AXIS }
            ?.let { (it.toVariationValue(null) + weightAdjustment).coerceIn(MIN_WEIGHT, MAX_WEIGHT).roundToInt() }
            ?: NORMAL_WEIGHT

    private fun Context.fontWeightAdjustment(): Int {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.S) return 0
        val adjustment = resources.configuration.fontWeightAdjustment
        return if (adjustment == Configuration.FONT_WEIGHT_ADJUSTMENT_UNDEFINED) 0 else adjustment
    }

    private const val WEIGHT_AXIS = "wght"

    // The range of the platform's font weights, as Compose clamps the adjusted wght.
    private const val MIN_WEIGHT = 1f
    private const val MAX_WEIGHT = 1000f
    private const val NORMAL_WEIGHT = 400
}

/** Typefaces whose system fallback follows their own weight and slant (Android 10+, see [GoogleSansFlexTypefaces]). */
@RequiresApi(Build.VERSION_CODES.Q)
private object WeightedFallback {
    @Volatile private var file: Font? = null

    fun typeface(
        context: Context,
        settings: String,
        weight: Int,
        italic: Boolean,
    ): Typeface {
        val slant = if (italic) PlatformFontStyle.FONT_SLANT_ITALIC else PlatformFontStyle.FONT_SLANT_UPRIGHT
        val font =
            Font
                .Builder(file(context).buffer)
                .setFontVariationSettings(settings)
                .setWeight(weight)
                .setSlant(slant)
                .build()
        return Typeface
            .CustomFallbackBuilder(FontFamily.Builder(font).build())
            .setSystemFallback(SYSTEM_FALLBACK)
            .setStyle(PlatformFontStyle(weight, slant))
            .build()
    }

    // The font file, parsed once; every typeface shares its buffer.
    private fun file(context: Context): Font =
        file ?: synchronized(this) {
            file ?: Font.Builder(context.resources, R.font.google_sans_flex).build().also { file = it }
        }

    private const val SYSTEM_FALLBACK = "sans-serif"
}

/**
 * Makes the upright typefaces of every style of [pingogramTypography] (the system's "Bold text" adjustment included,
 * standard contrast) ahead of the first text, on the caller's thread: `PingogramApplication` calls it on a background
 * dispatcher at start, so the first frame finds the font file parsed and its typefaces made
 * ([GoogleSansFlexTypefaces]) instead of making them while it measures (`docs/PERFORMANCE.md` §2). A style it misses,
 * or the high-contrast grade, is made when first used, as before.
 */
fun warmUpGoogleSansFlex(context: Context) {
    val adjustment =
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            context.resources.configuration.fontWeightAdjustment
                .takeIf { it != Configuration.FONT_WEIGHT_ADJUSTMENT_UNDEFINED } ?: 0
        } else {
            0
        }
    pingogramTypography(fontWeightAdjustment = adjustment)
        .styles()
        .mapNotNull { it.fontFamily as? FontListFontFamily }
        .flatMap { it.fonts }
        .filterIsInstance<GoogleSansFlexFont>()
        .filter { it.style == FontStyle.Normal }
        .forEach { GoogleSansFlexTypefaces.loadBlocking(context, it) }
}

private fun Typography.styles(): List<TextStyle> =
    listOf(
        displayLarge,
        displayMedium,
        displaySmall,
        headlineLarge,
        headlineMedium,
        headlineSmall,
        titleLarge,
        titleMedium,
        titleSmall,
        bodyLarge,
        bodyMedium,
        bodySmall,
        labelLarge,
        labelMedium,
        labelSmall,
        displayLargeEmphasized,
        displayMediumEmphasized,
        displaySmallEmphasized,
        headlineLargeEmphasized,
        headlineMediumEmphasized,
        headlineSmallEmphasized,
        titleLargeEmphasized,
        titleMediumEmphasized,
        titleSmallEmphasized,
        bodyLargeEmphasized,
        bodyMediumEmphasized,
        bodySmallEmphasized,
        labelLargeEmphasized,
        labelMediumEmphasized,
        labelSmallEmphasized,
    )
