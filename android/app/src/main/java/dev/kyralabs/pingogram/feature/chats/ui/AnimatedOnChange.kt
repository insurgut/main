package dev.kyralabs.pingogram.feature.chats.ui

import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.Transition
import androidx.compose.animation.core.rememberTransition
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import dev.kyralabs.pingogram.core.ui.transition.isReducedMotion

/**
 * [content] for [target], with a transition composed only once [target] changed (`docs/PERFORMANCE.md` §4): a row
 * whose value never changed, at rest or composed as the list scrolls, is [content] alone, with no transition to
 * compose, remember or measure. The first change of [target] whose [key] differs while this is composed runs
 * [animated] on a transition from the value before to the new one, and [animated] stays, following every later
 * change: going back to [content] once it settled would lay out the new value a second time. Under reduced motion
 * ([isReducedMotion]) no transition starts.
 */
@Composable
internal fun <T> AnimatedOnChange(
    target: T,
    animated: @Composable (transition: Transition<T>) -> Unit,
    key: (T) -> Any? = { it },
    content: @Composable (T) -> Unit,
) {
    val change = remember { ChangeState(target) }
    val state = change.update(target, key, animate = !isReducedMotion())
    if (state == null) content(target) else animated(rememberTransition(state, label = "animatedOnChange"))
}

/**
 * The value [AnimatedOnChange] last showed and its transition once one started; plain fields, written as composition
 * decides what to show, since only that composition reads them.
 */
private class ChangeState<T>(
    private var last: T,
) {
    private var running: MutableTransitionState<T>? = null

    /** The transition to show [target] with, or null for the plain content until [key] tells [target] from the last. */
    fun update(
        target: T,
        key: (T) -> Any?,
        animate: Boolean,
    ): MutableTransitionState<T>? {
        var state = running
        if (state == null && animate && key(target) != key(last)) state = MutableTransitionState(last)
        last = target
        state?.targetState = target
        running = state
        return state
    }
}
