package dev.kyralabs.pingogram.core.ui.component

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.kyralabs.pingogram.core.ui.theme.spacing

/**
 * The horizontal window margin (`docs/DESIGN_SYSTEM.md` §7): [MaterialTheme.spacing]'s `windowMarginCompact` (16 dp)
 * in compact windows, narrower than 600 dp, and `windowMarginMedium` (24 dp) in medium and wider ones. Read it once per
 * screen and pass it down. Only crossing the 600 dp breakpoint recomposes the caller, not every change of the window's
 * size.
 */
@Composable
fun windowMargin(): Dp {
    val windowInfo = LocalWindowInfo.current
    val compact by remember(windowInfo) {
        derivedStateOf { windowInfo.containerDpSize.width < MEDIUM_WIDTH_LOWER_BOUND }
    }
    val spacing = MaterialTheme.spacing
    return if (compact) spacing.windowMarginCompact else spacing.windowMarginMedium
}

/**
 * How far a list's rows sit in from their column on this window, beyond where they sit on a compact one: a row puts
 * its content on the compact margin from its column, so on medium and wider windows it moves in by the difference,
 * putting its content on [windowMargin] as a tab header's title is (`docs/DESIGN_SYSTEM.md` §7). Zero on compact
 * windows. A list caps its rows that much narrower and pads its sides with it, so capped or not they move in.
 */
@Composable
fun listRowInset(): Dp = windowMargin() - MaterialTheme.spacing.windowMarginCompact

/** Where medium windows start, `WindowSizeClass.WIDTH_DP_MEDIUM_LOWER_BOUND` of `androidx.window`. */
private val MEDIUM_WIDTH_LOWER_BOUND = 600.dp
