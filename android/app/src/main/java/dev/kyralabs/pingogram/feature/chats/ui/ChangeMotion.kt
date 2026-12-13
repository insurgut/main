package dev.kyralabs.pingogram.feature.chats.ui

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.animation.togetherWith
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import dev.kyralabs.pingogram.core.ui.theme.popIn
import dev.kyralabs.pingogram.core.ui.theme.popOut

/**
 * An unread count as [text] says it, [unreadCountText] unless told (`docs/DESIGN_SYSTEM.md` §5, audit MM-04 and
 * MM-07): a new count rolls in on the motion scheme's fast spatial spring, up from below when it grows and down from
 * above when it shrinks, the old one rolling out the other way, each fading on the fast effects spring, clipped to the
 * badge. At rest it is the text alone ([AnimatedOnChange]).
 */
@Composable
internal fun RollingCount(
    count: Int,
    text: @Composable (Int) -> String = { it.toString() },
) {
    AnimatedOnChange(
        target = count,
        animated = { transition ->
            val motion = MaterialTheme.motionScheme
            transition.AnimatedContent(
                modifier = Modifier.clipToBounds(),
                transitionSpec = {
                    val sign = if (targetState > initialState) 1 else -1
                    val enter =
                        slideInVertically(motion.fastSpatialSpec()) { it * sign } +
                            fadeIn(motion.fastEffectsSpec())
                    val exit =
                        slideOutVertically(motion.fastSpatialSpec()) { -it * sign } +
                            fadeOut(motion.fastEffectsSpec())
                    enter togetherWith exit using SizeTransform(clip = false) { _, _ -> motion.fastSpatialSpec() }
                },
            ) { Text(text(it)) }
        },
    ) { Text(text(it)) }
}

/**
 * [content] while [shown]: it pops in and out in place ([popIn], [popOut]) when [shown] changes, or comes and goes as
 * [enter] and [exit] say; at rest it is [content] alone or nothing ([AnimatedOnChange]).
 */
@Composable
internal fun ShownOnChange(
    shown: Boolean,
    enter: EnterTransition? = null,
    exit: ExitTransition? = null,
    content: @Composable () -> Unit,
) {
    AnimatedOnChange(
        target = shown,
        animated = { transition ->
            val motion = MaterialTheme.motionScheme
            transition.AnimatedVisibility(
                visible = { it },
                enter = enter ?: popIn(motion),
                exit = exit ?: popOut(motion),
            ) { content() }
        },
    ) { if (it) content() }
}
