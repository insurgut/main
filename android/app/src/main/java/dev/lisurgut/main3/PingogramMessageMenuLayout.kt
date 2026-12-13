package dev.lisurgut.main3

// MenuLayout from Pingogram's MessageActionsMenu.kt. Rect is supplied by MAIN's message row.
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.positionInWindow
import androidx.compose.ui.unit.Constraints
import dev.kyralabs.pingogram.core.ui.theme.spacing
import kotlin.math.min
import kotlin.math.roundToInt

@Composable
internal fun MenuLayout(
    anchor: Rect,
    alignRight: Boolean,
    move: () -> Float,
    onFit: (Int) -> Unit,
    modifier: Modifier = Modifier,
    content: @Composable () -> Unit,
) {
    val gap = MaterialTheme.spacing.small
    Layout(content, modifier) { measurables, constraints ->
        val (barMeasurable, messageMeasurable, menuMeasurable) = measurables
        val width = constraints.maxWidth
        val height = constraints.maxHeight
        val gapPx = gap.roundToPx()
        val loose = constraints.copy(minWidth = 0, minHeight = 0)
        val bar = barMeasurable.measure(loose)
        val barSpace = if (bar.height > 0) bar.height + gapPx else 0
        val anchorWidth = anchor.width.roundToInt().coerceIn(0, width)
        // The menu leaves the message at least a share of the height; a taller menu scrolls.
        val reserved = min(anchor.height.roundToInt(), height / MESSAGE_SHARE)
        val menuMax = (height - barSpace - gapPx - reserved).coerceAtLeast(0)
        val menu = menuMeasurable.measure(loose.copy(maxHeight = menuMax))
        val messageMax = (height - barSpace - gapPx - menu.height).coerceAtLeast(0)
        val message = messageMeasurable.measure(Constraints(anchorWidth, anchorWidth, 0, messageMax))
        layout(width, height) {
            val origin = coordinates?.positionInWindow() ?: Offset.Zero
            val left = (anchor.left - origin.x).roundToInt()
            val top = (anchor.top - origin.y).roundToInt()
            val blockTop = top - barSpace
            val blockBottom = top + message.height + gapPx + menu.height
            val fit =
                when {
                    blockTop < 0 -> -blockTop
                    blockBottom > height -> height - blockBottom
                    else -> 0
                }
            onFit(fit)
            val y = top + (fit * move()).roundToInt()

            fun x(childWidth: Int): Int {
                val aligned = if (alignRight) left + anchorWidth - childWidth else left
                return aligned.coerceIn(0, (width - childWidth).coerceAtLeast(0))
            }
            bar.place(x(bar.width), y - barSpace)
            message.place(left.coerceIn(0, (width - message.width).coerceAtLeast(0)), y)
            menu.place(x(menu.width), y + message.height + gapPx)
        }
    }
}

private const val MESSAGE_SHARE = 4
