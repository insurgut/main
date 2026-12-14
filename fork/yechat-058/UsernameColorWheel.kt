package dev.kyralabs.pingogram.navigation

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.FilledTonalIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.dp
import dev.kyralabs.pingogram.core.ui.R as UiR
import dev.kyralabs.pingogram.core.ui.theme.spacing
import dev.kyralabs.pingogram.feature.settings.ui.ProfilePaletteSwatch
import dev.kyralabs.pingogram.feature.settings.ui.SettingsGroup
import dev.kyralabs.pingogram.feature.settings.ui.StepSlider
import kotlin.math.PI
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.hypot
import kotlin.math.roundToInt
import kotlin.math.sin

internal data class WheelColor(val hue: Float, val saturation: Float, val value: Float) {
    fun color() = Color.hsv(hue.coerceIn(0f, 360f), saturation.coerceIn(0f, 1f), value.coerceIn(0f, 1f))
    fun hex() = "#" + (color().toArgb() and 0xFFFFFF).toString(16).padStart(6, '0').uppercase()
    fun hueBy(degrees: Float) = copy(hue = (hue + degrees + 360f) % 360f)
}

internal fun Color.toWheelColor(): WheelColor {
    val maximum = maxOf(red, green, blue)
    val minimum = minOf(red, green, blue)
    val delta = maximum - minimum
    val step = when {
        delta == 0f -> 0f
        maximum == red -> (green - blue) / delta
        maximum == green -> 2f + (blue - red) / delta
        else -> 4f + (red - green) / delta
    }
    return WheelColor((step * 60f + 360f) % 360f, if (maximum == 0f) 0f else delta / maximum, maximum)
}

// Compose's sweep starts at three o'clock and increases clockwise.
internal fun usernameWheelTurn(dx: Float, dy: Float): Float =
    ((atan2(dy.toDouble(), dx.toDouble()) / (2 * PI) + 1.0) % 1.0).toFloat()

private const val HUE_RADIUS = .425f
private const val SATURATION_RADIUS = .285f
private const val MAX_CUSTOM_COLORS = 3
private enum class Ring { Hue, Saturation }

private fun colorOf(hex: String): Color = Color(0xFF000000 or hex.removePrefix("#").toLong(16))

@Composable
internal fun UsernameCustomPalette(
    colors: List<String>,
    enabled: Boolean,
    onChange: (List<String>) -> Unit,
) {
    var expanded by remember { mutableStateOf(false) }
    var editing by remember { mutableIntStateOf(-1) }
    val default = MaterialTheme.colorScheme.primary.toWheelColor()
    val space = MaterialTheme.spacing

    fun add() {
        if (colors.size >= MAX_CUSTOM_COLORS) return
        val seed = colors.lastOrNull()?.let { colorOf(it).toWheelColor().hueBy(65f).copy(saturation = .65f, value = .9f) }
            ?: default
        onChange(colors + seed.hex())
        expanded = true
    }

    if (!expanded) {
        Row(
            Modifier.padding(horizontal = space.large, vertical = space.small),
            horizontalArrangement = Arrangement.spacedBy(space.small),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            ProfilePaletteSwatch(
                colors = colors.map(::colorOf),
                name = "Свои цвета",
                selected = false,
                onClick = if (enabled) ({
                    if (colors.isEmpty()) add() else expanded = true
                }) else null,
            )
            FilledTonalIconButton(
                onClick = { if (colors.isEmpty()) add() else expanded = true },
                enabled = enabled,
            ) {
                Icon(painterResource(UiR.drawable.ic_add), "Открыть свои цвета")
            }
        }
    } else {
        Surface(
            modifier = Modifier.padding(horizontal = space.large, vertical = space.small),
            shape = CircleShape,
            color = MaterialTheme.colorScheme.surfaceContainerHighest,
        ) {
            Row(
                Modifier.padding(horizontal = space.extraSmall, vertical = space.extraSmall),
                horizontalArrangement = Arrangement.spacedBy(space.extraSmall),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                colors.forEachIndexed { index, hex ->
                    Box(
                        Modifier.size(48.dp).clip(CircleShape)
                            .clickable(enabled = enabled, role = Role.Button) { editing = index }
                            .semantics { contentDescription = "Изменить цвет ${index + 1}: $hex" },
                        contentAlignment = Alignment.Center,
                    ) {
                        Surface(
                            Modifier.size(34.dp).border(1.dp, MaterialTheme.colorScheme.outlineVariant, CircleShape),
                            shape = CircleShape, color = colorOf(hex),
                        ) {}
                    }
                }
                FilledTonalIconButton(
                    onClick = ::add,
                    enabled = enabled && colors.size < MAX_CUSTOM_COLORS,
                ) {
                    Icon(painterResource(UiR.drawable.ic_add), "Добавить цвет")
                }
            }
        }
    }
    if (editing in colors.indices) {
        val index = editing
        UsernameColorDialog(
            initial = colorOf(colors[index]).toWheelColor(),
            onDismiss = { editing = -1 },
            onSave = { hex ->
                onChange(colors.toMutableList().apply { set(index, hex) })
                editing = -1
            },
            onRemove = {
                onChange(colors.filterIndexed { at, _ -> at != index })
                editing = -1
            },
        )
    }
}

@Composable
private fun UsernameColorDialog(
    initial: WheelColor,
    onDismiss: () -> Unit,
    onSave: (String) -> Unit,
    onRemove: () -> Unit,
) {
    var selected by remember(initial) { mutableStateOf(initial) }
    val save = { onSave(selected.hex()) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Выбрать цвет") },
        text = {
            androidx.compose.foundation.layout.Column(
                Modifier.verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(MaterialTheme.spacing.small),
            ) {
                UsernameColorWheel(selected, { selected = it }, save)
                val labels = remember { (0..100).map { "$it%" } }
                SettingsGroup {
                    item { shapes ->
                        StepSlider("Яркость", labels, (selected.value * 100).roundToInt(), shapes, { level ->
                            selected = selected.copy(value = level / 100f)
                        })
                    }
                }
            }
        },
        confirmButton = {
            Button(onClick = save, shapes = ButtonDefaults.shapes()) { Text("Сохранить") }
        },
        dismissButton = {
            Row {
                TextButton(onClick = onRemove) { Text("Удалить") }
                TextButton(onClick = onDismiss) { Text("Отмена") }
            }
        },
    )
}

@Composable
private fun UsernameColorWheel(selected: WheelColor, onChange: (WheelColor) -> Unit, onSave: () -> Unit) {
    val latest by rememberUpdatedState(selected)
    val changed by rememberUpdatedState(onChange)
    val outline = MaterialTheme.colorScheme.outline
    val chosen = selected.color()
    val hueColors = remember { (0..6).map { Color.hsv((it % 6) * 60f, 1f, 1f) } }
    // Gamma and the chosen brightness stay independent of the saturation control.
    val saturationBrush = Brush.sweepGradient(
        listOf(Color.hsv(selected.hue, 0f, 1f), Color.hsv(selected.hue, 1f, 1f)),
    )
    val hueBrush = remember { Brush.sweepGradient(hueColors) }

    Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
        BoxWithConstraints(
            Modifier.widthIn(max = 280.dp).fillMaxWidth().aspectRatio(1f),
            contentAlignment = Alignment.Center,
        ) {
            Canvas(
                Modifier.matchParentSize()
                    .semantics {
                        contentDescription = "Цветовой круг: внешний оттенок, внутренний насыщенность"
                        stateDescription = "${selected.hue.roundToInt()}°, насыщенность ${(selected.saturation * 100).roundToInt()}%"
                        customActions = listOf(
                            CustomAccessibilityAction("Увеличить оттенок") { onChange(latest.hueBy(15f)); true },
                            CustomAccessibilityAction("Уменьшить оттенок") { onChange(latest.hueBy(-15f)); true },
                            CustomAccessibilityAction("Увеличить насыщенность") {
                                onChange(latest.copy(saturation = (latest.saturation + .1f).coerceAtMost(1f))); true
                            },
                            CustomAccessibilityAction("Уменьшить насыщенность") {
                                onChange(latest.copy(saturation = (latest.saturation - .1f).coerceAtLeast(0f))); true
                            },
                        )
                    }.pointerInput(Unit) {
                        awaitEachGesture {
                            val down = awaitFirstDown()
                            val diameter = minOf(size.width, size.height).toFloat()
                            val origin = Offset(size.width / 2f, size.height / 2f)
                            val relative = down.position - origin
                            val radial = hypot(relative.x, relative.y) / diameter
                            val ring = when {
                                radial in .355f..0.51f -> Ring.Hue
                                radial in .20f..0.355f -> Ring.Saturation
                                else -> return@awaitEachGesture
                            }
                            fun apply(position: Offset) {
                                val point = position - origin
                                if (hypot(point.x, point.y) < diameter * .07f) return
                                val turn = usernameWheelTurn(point.x, point.y)
                                changed(if (ring == Ring.Hue) latest.copy(hue = turn * 360f)
                                else latest.copy(saturation = turn.coerceIn(0f, 1f)))
                            }
                            apply(down.position)
                            down.consume()
                            do {
                                val current = awaitPointerEvent().changes.firstOrNull { it.id == down.id } ?: break
                                if (!current.pressed) break
                                apply(current.position)
                                current.consume()
                            } while (true)
                        }
                    },
            ) {
                val diameter = size.minDimension
                drawCircle(hueBrush, radius = diameter * HUE_RADIUS, style = Stroke(diameter * .124f))
                drawCircle(saturationBrush, radius = diameter * SATURATION_RADIUS, style = Stroke(diameter * .103f))
                fun point(radius: Float, turn: Float): Offset {
                    val angle = (2 * PI * turn)
                    return center + Offset(cos(angle).toFloat(), sin(angle).toFloat()) * (diameter * radius)
                }
                listOf(point(HUE_RADIUS, selected.hue / 360f), point(SATURATION_RADIUS, selected.saturation * .999f))
                    .forEach { handle ->
                        drawCircle(Color.White, radius = 7.dp.toPx(), center = handle)
                        drawCircle(Color.Black, radius = 5.dp.toPx(), center = handle, style = Stroke(1.5.dp.toPx()))
                    }
            }
            Surface(
                onClick = onSave,
                modifier = Modifier.size((maxWidth * .34f).coerceAtLeast(48.dp))
                    .border(1.dp, outline, CircleShape),
                shape = CircleShape,
                color = chosen,
                contentColor = if (chosen.luminance() > .179f) Color.Black else Color.White,
            ) {
                Box(contentAlignment = Alignment.Center) {
                    Icon(
                        painterResource(UiR.drawable.ic_check),
                        contentDescription = "Сохранить цвет ${selected.hex()}",
                        modifier = Modifier.size(28.dp),
                    )
                }
            }
        }
    }
}
