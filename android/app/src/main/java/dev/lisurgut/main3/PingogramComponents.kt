package dev.lisurgut.main3

// Original Pingogram components at 5fdc6dfc8d19a695564015ca6982ab583ab5fc3b.
// See android/THIRD_PARTY_NOTICES.md.

import androidx.annotation.DrawableRes
import androidx.annotation.StringRes
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import dev.kyralabs.pingogram.core.ui.theme.spacing

// From upstream ChatListItem.kt
@Composable
internal fun rowInsets(): PaddingValues =
    PaddingValues(horizontal = MaterialTheme.spacing.small, vertical = ListItemDefaults.SegmentedGap / 2)

/**
 * The list item's content padding less [insets]: a row padded by [insets] keeps its content where the list item puts it
 * without them.
 */
internal fun insetContentPadding(insets: PaddingValues): PaddingValues {
    val padding = ListItemDefaults.ContentPadding
    val direction = LayoutDirection.Ltr
    return PaddingValues(
        start = padding.calculateStartPadding(direction) - insets.calculateStartPadding(direction),
        top = padding.calculateTopPadding() - insets.calculateTopPadding(),
        end = padding.calculateEndPadding(direction) - insets.calculateEndPadding(direction),
        bottom = padding.calculateBottomPadding() - insets.calculateBottomPadding(),
    )
}

/**
 * The list item's colors, or its selected colors in place of its resting ones. At rest its container is transparent:
 * it would be the sheet's own `surface` under it, and every row would fill its area once more in every frame of a
 * scroll. It fades in and out from the same color, so a row turning selected looks as it did over its opaque
 * container. A row being swiped draws its container itself ([ChatListItem]), at once.
 */
@Composable
internal fun listItemColors(
    selected: Boolean,
    grouped: Boolean = false,
): ListItemColors {
    val colors = ListItemDefaults.colors()
    return when {
        selected -> {
            colors.copy(
                containerColor = colors.selectedContainerColor,
                contentColor = colors.selectedContentColor,
                leadingContentColor = colors.selectedLeadingContentColor,
                trailingContentColor = colors.selectedTrailingContentColor,
                supportingContentColor = colors.selectedSupportingContentColor,
            )
        }

        // The pinned group's rows rest on a container two tones above the sheet's `surface`: one tone was barely
        // visible in dark theme and vanished with AMOLED, which moves the container ladder down one tone (owner
        // decision 2026-11-07).
        grouped -> {
            colors.copy(containerColor = MaterialTheme.colorScheme.surfaceContainer, contentColor = colors.contentColor)
        }

        else -> {
            colors.copy(containerColor = colors.containerColor.copy(alpha = 0f), contentColor = colors.contentColor)
        }
    }
}

/**
 * The list item's shapes, with its selected shape (`large`) in place of its resting one while [rounded]; at rest the
 * segmented shapes of its place in a group ([segment]).
 */
@Composable
internal fun listItemShapes(
    rounded: Boolean,
    segment: RowSegment? = null,
): ListItemShapes {
    val shapes =
        if (segment !=
            null
        ) {
            ListItemDefaults.segmentedShapes(segment.index, segment.count)
        } else {
            ListItemDefaults.shapes()
        }
    return if (rounded) shapes.copy(shape = shapes.selectedShape) else shapes
}

/** A row's place in a group of [count] rows, from its first ([index] 0): the pinned chats'. */
@Immutable
internal data class RowSegment(
    val index: Int,
    val count: Int,
)

// From upstream ChatPills.kt
@Composable
internal fun DatePill(
    text: String,
    modifier: Modifier = Modifier,
    floating: Boolean = false,
) {
    // The floating pill: surfaceContainerHigh, its text onSurface (§13.5).
    val colors = MaterialTheme.colorScheme
    Text(
        text = text,
        modifier =
            modifier
                .background(
                    if (floating) colors.surfaceContainerHigh else colors.surfaceContainerHighest,
                    CircleShape,
                ).padding(horizontal = MaterialTheme.spacing.medium, vertical = MaterialTheme.spacing.extraSmall),
        color = if (floating) colors.onSurface else colors.onSurfaceVariant,
        maxLines = 1,
        style = MaterialTheme.typography.labelLarge,
    )
}

// From upstream ChatTopBarMenu.kt
@Composable
internal fun TonalBarButton(
    @StringRes label: Int,
    @DrawableRes icon: Int,
    onClick: () -> Unit,
) {
    FilledTonalIconButton(onClick = onClick, shapes = IconButtonDefaults.shapes()) {
        Icon(painter = painterResource(icon), contentDescription = stringResource(label))
    }
}

// From upstream PingogramNavigationBar.kt
@Composable
internal fun PillAndButton(
    gap: Dp,
    buttonWidth: Dp,
    content: @Composable () -> Unit,
) {
    Layout(content = content) { measurables, constraints ->
        val loose = constraints.copy(minWidth = 0, minHeight = 0)
        val pill = measurables[0].measure(loose)
        val button = measurables.getOrNull(1)?.measure(loose)
        val gapPx = gap.roundToPx()
        val width = constraints.maxWidth
        val height = maxOf(pill.height, button?.height ?: 0)
        val centred = (width - pill.width) / 2
        val room = maxOf(button?.width ?: 0, buttonWidth.roundToPx())
        val missing = centred + pill.width + gapPx + room - width
        val pillX = (centred - missing.coerceAtLeast(0)).coerceAtLeast(0)
        layout(width, height) {
            pill.placeRelative(pillX, (height - pill.height) / 2)
            button?.placeRelative(pillX + pill.width + gapPx, (height - button.height) / 2)
        }
    }
}

// From upstream Color.kt
internal val VividAvatarArgb: LongArray =
    longArrayOf(
        0xFFFFB77C,
        0xFF2F1500,
        0xFFFD8B79,
        0xFF410100,
        0xFF5EE0CC,
        0xFF00201C,
        0xFF8FC9FF,
        0xFF001D32,
        0xFFD7B5FF,
        0xFF28084B,
        0xFFFFD25E,
        0xFF251A00,
        0xFFB5C7EF,
        0xFF061B3A,
    )

// From upstream ComposerButtons.kt
@Composable
internal fun composerActionShapes(): IconButtonShapes =
    IconButtonDefaults.shapes(
        shape = IconButtonDefaults.mediumRoundShape,
        pressedShape = IconButtonDefaults.mediumPressedShape,
    )

/**
 * The send button's shapes: a rounded square (`IconButtonDefaults.mediumSquareShape`) beside the round microphone
 * (`docs/DESIGN_SYSTEM.md` §13.5).
 */
@Composable
internal fun sendShapes(): IconButtonShapes =
    IconButtonDefaults.shapes(
        shape = IconButtonDefaults.mediumSquareShape,
        pressedShape = IconButtonDefaults.mediumPressedShape,
    )
