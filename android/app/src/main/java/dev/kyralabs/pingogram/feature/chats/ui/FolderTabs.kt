package dev.kyralabs.pingogram.feature.chats.ui

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.ButtonGroup
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FloatingToolbarDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Tab
import androidx.compose.material3.Text
import androidx.compose.material3.ToggleButton
import androidx.compose.material3.ToggleButtonColors
import androidx.compose.material3.ToggleButtonDefaults
import androidx.compose.material3.ToggleButtonShapes
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.boundsInParent
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import dev.kyralabs.pingogram.core.domain.repository.FolderTabStyle
import dev.kyralabs.pingogram.core.ui.component.folderIconDrawable
import dev.kyralabs.pingogram.core.ui.component.rememberTabScroll
import dev.kyralabs.pingogram.core.ui.theme.growInHorizontally
import dev.kyralabs.pingogram.core.ui.theme.popIn
import dev.kyralabs.pingogram.core.ui.theme.popOut
import dev.kyralabs.pingogram.core.ui.theme.shrinkOutHorizontally
import dev.kyralabs.pingogram.core.ui.theme.spacing
import dev.lisurgut.main3.R
import kotlinx.collections.immutable.ImmutableList

/**
 * The folder tabs (`REQUIREMENTS.md` FR-L3, `docs/DESIGN_SYSTEM.md` §6, §13.3; owner decision 2026-11-13): one floating
 * bar over the top of the chat list's sheet, a full pill on `surfaceContainerHigh` with the floating navigation bar's
 * elevation, as wide as its chips and never wider than the sheet. Inside it "All chats" and the user's folders, each
 * with the number of its unread unmuted chats: [ToggleButton] chips in a [ButtonGroup] that scrolls sideways, whatever
 * their number, fading at the bar's edges, `spacing.extraSmall` around them.
 *
 * A long press on a tab (or a right click) opens its menu below it ([FolderTabMenuAnchor]): "Edit folder" ("Edit
 * folders" on "All chats") where [onEditFolder] is given, and "Mark all as read" ([onMarkAllAsRead]) while any of
 * its chats is unread; screen readers get the same as the tab's custom actions. A tab with neither has no menu.
 * The selected chip is a tinted pill with its count in an inverted badge, the others without a container, their
 * labels in `onSurfaceVariant` with a `primary` badge ([folderButtonColors], [chipShapes]). With [onEditFolder], "Edit
 * folders" ([EditFoldersButton]) ends the bar, inside it, opening the folder settings (null), unless Appearance → Chat
 * list turned the button off ([ChatSwipes.editFoldersButton]); the tabs' menus keep it.
 *
 * @param selectedFolderId the folder shown; null for "All chats".
 * @param onSelect called with the folder's id, or null for "All chats".
 * @param enabled false disables every tab and its menu, e.g. in selection mode.
 * @param onMarkAllAsRead called with the folder's id, or null for "All chats".
 * @param onEditFolder called with the folder's id, or null for "All chats"; null leaves "Edit folder" out.
 */
@Suppress("LongParameterList") // The tabs and their selection, and their menu's two actions.
@Composable
internal fun FolderTabs(
    tabs: ImmutableList<FolderTab>,
    selectedFolderId: Int?,
    onSelect: (Int?) -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    onMarkAllAsRead: (Int?) -> Unit = {},
    onEditFolder: ((Int?) -> Unit)? = null,
) {
    val menu = remember { FolderTabMenuState() }
    val canEditFolders = onEditFolder != null
    val onAction: (FolderTab, FolderTabAction) -> Unit = { tab, action ->
        when (action) {
            FolderTabAction.EditFolder -> onEditFolder?.invoke(tab.folderId)
            FolderTabAction.MarkAllAsRead -> onMarkAllAsRead(tab.folderId)
        }
    }
    val haptics = LocalHapticFeedback.current
    val resources = LocalResources.current
    // One instance while nothing it holds changes, so the tabs skip when the list's body composes again.
    val tabMenu =
        remember(menu, canEditFolders, enabled, haptics, resources, onAction) {
            TabMenu(menu, canEditFolders, enabled, haptics, resources, onAction)
        }
    // The floating navigation bar's color, a tonal step above the sheet (docs/DESIGN_SYSTEM.md §13.3).
    val barColor = MaterialTheme.colorScheme.surfaceContainerHigh
    Surface(
        modifier = modifier,
        shape = CircleShape,
        color = barColor,
        contentColor = MaterialTheme.colorScheme.onSurfaceVariant,
        // The floating navigation bar's elevation, so the two floating bars match.
        shadowElevation = FloatingToolbarDefaults.ContainerExpandedElevationWithFab,
    ) {
        // The chips' 40 dp containers 8 dp inside the bar, which sits spacing.small in, so the first starts on the
        // window margin (docs/DESIGN_SYSTEM.md §7); spacing.extraSmall above and below their 48 dp touch targets.
        Row(
            modifier =
                Modifier.padding(horizontal = MaterialTheme.spacing.small, vertical = MaterialTheme.spacing.extraSmall),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            // As wide as its chips, or the room left beside "Edit folders", then scrolling.
            Box(Modifier.weight(1f, fill = false).folderTabMenuContainer(menu)) {
                FolderButtonGroup(tabs, selectedFolderId, onSelect, tabMenu, barColor = barColor)
                if (enabled) FolderTabMenuAnchor(menu, tabs, canEditFolders, onAction)
            }
            if (onEditFolder != null && LocalChatSwipes.current.editFoldersButton) {
                EditFoldersButton(onClick = { onEditFolder(null) }, enabled = enabled)
            }
        }
    }
}

/**
 * The tabs as a [ButtonGroup] of chips with Material 3 Expressive's press physics: a pressed button grows and
 * squeezes its neighbours (`animateWidth`, on the motion scheme's fast spatial spring), and the chips' shapes morph
 * on press and to a pill when checked ([chipShapes]). The selected folder's label is `labelLargeEmphasized`, the
 * others `labelLarge`.
 *
 * In a horizontal scroll the group is measured with an unbounded width, so every button fits: its overflow menu,
 * which would hide folders and their unread counts, never shows (material3 1.5.0-beta01 overflows only past the
 * maximum width). A press shares the width out anew without changing its sum, so the scroll stays put. Each tab still
 * has a menu entry, should the group overflow after all. With animations off (reduced motion) the press and the
 * shapes change at once.
 *
 * The selected tab is always in view ([rememberTabScroll]), and the chips fade into the bar ([barColor]) at an edge
 * they can scroll past ([fadeIntoBar]), so a tab is never cut by the bar's edge without a hint that more follow.
 */
@Composable
private fun FolderButtonGroup(
    tabs: ImmutableList<FolderTab>,
    selectedFolderId: Int?,
    onSelect: (Int?) -> Unit,
    tabMenu: TabMenu,
    barColor: Color,
) {
    val enabled = tabMenu.enabled
    val colors = folderButtonColors()
    val labels = tabs.map { it.label() }
    val counters = LocalChatSwipes.current.folderCounters
    val descriptions = tabs.map { tabDescription(it, counters) }
    val scroll =
        rememberTabScroll(
            tabs.size,
            selectedIndex = tabs.indexOfFirst { it.folderId == selectedFolderId },
            margin = MaterialTheme.spacing.small,
        )
    ButtonGroup(
        // Never measured: the group always fits in its scroll.
        overflowIndicator = {},
        modifier =
            Modifier
                .fadeIntoBar(scroll.state, barColor, MaterialTheme.spacing.extraLarge)
                .horizontalScroll(scroll.state)
                .selectableGroup(),
        // The chips have no container but the selected one's: the gap the design keeps between their labels.
        horizontalArrangement = Arrangement.spacedBy(MaterialTheme.spacing.extraSmall),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        tabs.forEachIndexed { index, tab ->
            val selected = tab.folderId == selectedFolderId
            customItem(
                buttonGroupContent = {
                    val interactionSource = remember { MutableInteractionSource() }
                    FolderButton(
                        tab = tab,
                        label = labels[index],
                        description = descriptions[index],
                        selected = selected,
                        onSelect = onSelect,
                        enabled = enabled,
                        shapes = chipShapes(),
                        colors = colors,
                        interactionSource = interactionSource,
                        modifier =
                            Modifier
                                .animateWidth(interactionSource)
                                .onPlaced { scroll.buttonBounds[index] = it.boundsInParent() }
                                .tabMenu(tabMenu, tab, index),
                    )
                },
                menuContent = { menu ->
                    DropdownMenuItem(
                        text = { Text(descriptions[index]) },
                        onClick = {
                            onSelect(tab.folderId)
                            menu.dismiss()
                        },
                        enabled = enabled,
                    )
                },
            )
        }
    }
}

/** One tab of [FolderButtonGroup]: its [FolderToggleButton], one tab for screen readers. */
@Suppress("LongParameterList") // The tab, its texts and state, and the group's shapes, colors and interactions.
@Composable
private fun FolderButton(
    tab: FolderTab,
    label: String,
    description: String,
    selected: Boolean,
    onSelect: (Int?) -> Unit,
    enabled: Boolean,
    shapes: ToggleButtonShapes,
    colors: ToggleButtonColors,
    interactionSource: MutableInteractionSource,
    modifier: Modifier = Modifier,
) {
    // Tabs rather than check boxes, one always selected (Material's single-select button group sample): screen readers
    // hear a selected tab, without the toggle button's checked state, which TalkBack would read as "Tab, checked".
    Box(
        modifier =
            modifier.clearAndSetSemantics {
                role = Role.Tab
                contentDescription = description
                this.selected = selected
                if (enabled) {
                    onClick {
                        onSelect(tab.folderId)
                        true
                    }
                } else {
                    disabled()
                }
            },
        propagateMinConstraints = true,
    ) {
        FolderToggleButton(tab, label, selected, onSelect, enabled, shapes, colors, interactionSource)
    }
}

/**
 * The button of a [FolderButton], as Appearance → Chat list → "Folder tabs" asks ([ChatSwipes.folderTabStyle]): its
 * label, its icon before its label, or its icon alone, and its unread count in a badge unless "Unread counters" is off
 * ([ChatSwipes.folderCounters]). With icons alone the selected
 * tab still shows its name, as a tab's long press opens its menu rather than a tooltip, and the others carry their
 * count on the icon ([BadgedBox]); screen readers hear every tab's name ([FolderButton]).
 */
@Suppress("LongParameterList") // The tab, its label and state, and the group's shapes, colors and interactions.
@Composable
private fun FolderToggleButton(
    tab: FolderTab,
    label: String,
    selected: Boolean,
    onSelect: (Int?) -> Unit,
    enabled: Boolean,
    shapes: ToggleButtonShapes,
    colors: ToggleButtonColors,
    interactionSource: MutableInteractionSource,
) {
    val style = LocalChatSwipes.current.folderTabStyle
    val unread = if (LocalChatSwipes.current.folderCounters) tab.unreadCount else 0
    ToggleButton(
        checked = selected,
        onCheckedChange = { onSelect(tab.folderId) },
        enabled = enabled,
        shapes = shapes,
        colors = colors,
        interactionSource = interactionSource,
    ) {
        val showsLabel = style != FolderTabStyle.Icon || selected
        val badge = tabBadgeColors(selected, colors)
        if (style != FolderTabStyle.Text) {
            if (showsLabel) {
                TabIcon(tab)
            } else {
                BadgedBox(badge = { TabBadge(unread, badge.first, badge.second, inline = false) }) { TabIcon(tab) }
            }
        }
        if (showsLabel) {
            if (style != FolderTabStyle.Text) {
                Spacer(Modifier.width(ButtonDefaults.iconSpacingFor(ToggleButtonDefaults.MinHeight)))
            }
            val typography = MaterialTheme.typography
            Text(
                text = label,
                modifier = Modifier.clearAndSetSemantics {},
                maxLines = 1,
                style = if (selected) typography.labelLargeEmphasized else typography.labelLarge,
            )
            TabBadge(count = unread, containerColor = badge.first, contentColor = badge.second, inline = true)
        }
    }
}

/**
 * The folder's symbol (`core:ui`'s `folderIconDrawable`; "All chats" takes Telegram's "All", "Keyword alerts" the
 * keyword match bar's tag), decorative.
 */
@Composable
private fun TabIcon(tab: FolderTab) {
    val icon =
        when (tab) {
            is FolderTab.AllChats -> folderIconDrawable(ALL_CHATS_ICON)
            is FolderTab.Folder -> folderIconDrawable(tab.iconName)
            is FolderTab.KeywordAlerts -> R.drawable.ic_sell
        }
    Icon(
        painter = painterResource(icon),
        contentDescription = null,
        modifier = Modifier.size(ButtonDefaults.iconSizeFor(ToggleButtonDefaults.MinHeight)),
    )
}

/** The badge's container and content colors: on the selected button's container the badge inverts them. */
@Composable
@ReadOnlyComposable
private fun tabBadgeColors(
    selected: Boolean,
    colors: ToggleButtonColors,
): Pair<Color, Color> {
    val scheme = MaterialTheme.colorScheme
    return if (selected) {
        colors.checkedContentColor to colors.checkedContainerColor
    } else {
        scheme.primary to scheme.onPrimary
    }
}

/** TDLib's icon name of the main list, the "All chats" tab's symbol. */
private const val ALL_CHATS_ICON = "All"

/**
 * A tab's unread count, [inline] after its name or on its icon (audit MM-07): it pops in and out ([popIn], [popOut]),
 * beside the name with the tab's width growing and shrinking with it, and the count rolls ([RollingCount]). At rest
 * it is the badge alone, or nothing at 0 ([AnimatedOnChange]).
 */
@Composable
private fun TabBadge(
    count: Int,
    containerColor: Color,
    contentColor: Color,
    inline: Boolean,
) {
    val badge: @Composable (Int) -> Unit = { shown ->
        Badge(
            modifier = if (inline) Modifier.padding(start = MaterialTheme.spacing.small) else Modifier,
            containerColor = containerColor,
            contentColor = contentColor,
        ) { RollingCount(shown) { stringResource(R.string.chat_list_unread_count, it) } }
    }
    AnimatedOnChange(
        target = count,
        key = { it > 0 },
        animated = { transition ->
            val motion = MaterialTheme.motionScheme
            transition.AnimatedVisibility(
                visible = { it > 0 },
                // Beside the name the button's width follows the badge; on the icon it pops in place.
                enter = if (inline) growInHorizontally(motion) + popIn(motion) else popIn(motion),
                exit = if (inline) shrinkOutHorizontally(motion) + popOut(motion) else popOut(motion),
            ) { badge(if (transition.targetState > 0) transition.targetState else transition.currentState) }
        },
    ) { if (it > 0) badge(it) }
}

@Composable
@ReadOnlyComposable
private fun FolderTab.label(): String =
    when (this) {
        is FolderTab.AllChats -> stringResource(R.string.chat_list_all_chats)
        is FolderTab.Folder -> title
        is FolderTab.KeywordAlerts -> stringResource(R.string.chat_list_keyword_alerts)
    }

/** "Work, 2 unread chats" for screen readers; the name alone without a count or with [counters] off. */
@Composable
@ReadOnlyComposable
private fun tabDescription(
    tab: FolderTab,
    counters: Boolean,
): String {
    val label = tab.label()
    if (tab.unreadCount == 0 || !counters) return label
    val count = tab.unreadCount
    val unread = LocalResources.current.getQuantityString(R.plurals.chat_list_a11y_unread_chats, count, count)
    return stringResource(R.string.chat_list_a11y_tab, label, unread)
}
