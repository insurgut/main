package dev.lisurgut.main3

import android.graphics.Bitmap
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.input.TextFieldDecorator
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Keyboard
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.kyralabs.pingogram.core.ui.component.avatarInitials
import dev.kyralabs.pingogram.core.ui.theme.sizes
import dev.kyralabs.pingogram.core.ui.theme.spacing

@Composable
internal fun PingogramAvatar(
    title: String, id: Long, photo: Bitmap?, size: Dp, selected: Boolean = false,
) {
    val palette = id.mod(VividAvatarArgb.size / 2) * 2
    Surface(
        Modifier.size(size),
        shape = CircleShape,
        color = if (selected) MaterialTheme.colorScheme.primary else Color(VividAvatarArgb[palette]),
        contentColor = if (selected) MaterialTheme.colorScheme.onPrimary else Color(VividAvatarArgb[palette + 1]),
    ) {
        Box(contentAlignment = Alignment.Center) {
            when {
                selected -> Icon(painterResource(R.drawable.ic_ping_check), null)
                photo != null -> Image(photo.asImageBitmap(), null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
                else -> Text(avatarInitials(title.removePrefix("@")), style = MaterialTheme.typography.titleMedium)
            }
        }
    }
}

/**
 * Port of ChatListItem's clickable ListItem. Keep its three slots, segmented shapes, selected colors and
 * insets; bind MAIN's Conversation, bitmap avatar and delivery state in place of TDLib models.
 */
@Composable
internal fun PingogramChatListItem(
    chat: Conversation,
    selected: Boolean,
    segment: RowSegment?,
    onClick: () -> Unit,
    onLongClick: () -> Unit,
) {
    val title = chat.contact?.title ?: "@${chat.username}"
    val avatar = visibleAvatar(chat.username)
    val typography = MaterialTheme.typography
    val colors = MaterialTheme.colorScheme
    val unread = chat.unread > 0
    val insets = rowInsets()
    ListItem(
        onClick = onClick,
        modifier = Modifier.padding(insets),
        leadingContent = {
            PingogramAvatar(title, chat.contact?.id?.takeIf { it > 0 }?.toLong() ?: chat.username.hashCode().toLong(),
                avatar, MaterialTheme.sizes.avatarRow, selected)
        },
        trailingContent = {
            Column(
                verticalArrangement = Arrangement.spacedBy(MaterialTheme.spacing.extraSmall),
                horizontalAlignment = Alignment.End,
            ) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    if (chat.latest.mine) PingogramDeliveryIcon(chat.latest, chat.readByPeer)
                    Text(time(chat.latest.time), maxLines = 1,
                        style = if (unread) typography.labelSmallEmphasized else typography.labelSmall,
                        color = if (!unread) colors.onSurfaceVariant else if (selected) colors.onSecondaryContainer else colors.primary)
                }
                if (unread) {
                    Badge(containerColor = if (selected) colors.onSecondaryContainer else colors.primary,
                        contentColor = if (selected) colors.secondaryContainer else colors.onPrimary) {
                        Text(if (chat.unread > 99) "99+" else chat.unread.toString())
                    }
                } else if (chat.pinned) {
                    Icon(painterResource(R.drawable.ic_ping_push_pin), "Закреплён",
                        Modifier.size(MaterialTheme.sizes.inlineIconSmall))
                }
            }
        },
        supportingContent = {
            val text = chat.latest.media?.optString("name", "Вложение") ?: chat.latest.text
            Text((if (chat.latest.mine) "Вы: " else "") + text, maxLines = 1, overflow = TextOverflow.Ellipsis)
        },
        onLongClick = onLongClick,
        shapes = listItemShapes(rounded = selected, segment = segment),
        colors = listItemColors(selected, grouped = segment != null),
        contentPadding = insetContentPadding(insets),
        content = {
            Text(title, maxLines = 1, overflow = TextOverflow.Ellipsis,
                style = if (unread) typography.bodyLargeEmphasized else typography.bodyLarge)
        },
    )
}

/** Compact branch of ChatTopBar, with ChatTitle's original Row and the two MAIN title/status lines. */
@Composable
internal fun PingogramChatTopBar(
    title: String, id: Long, avatar: Bitmap?, status: String,
    back: () -> Unit, profile: () -> Unit, more: () -> Unit,
) {
    val barColors = TopAppBarDefaults.topAppBarColors(
        containerColor = MaterialTheme.colorScheme.surfaceContainer,
        scrolledContainerColor = MaterialTheme.colorScheme.surfaceContainer,
    )
    val edgePadding = PaddingValues(start = MaterialTheme.spacing.small, end = MaterialTheme.spacing.small)
    TopAppBar(
        title = {
            Row(
                modifier = Modifier.clickable(onClickLabel = "Открыть профиль", role = Role.Button, onClick = profile)
                    .semantics(mergeDescendants = true) { heading() },
                horizontalArrangement = Arrangement.spacedBy(MaterialTheme.spacing.medium),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                PingogramAvatar(title, id, avatar, MaterialTheme.sizes.avatarSmall)
                Column(horizontalAlignment = Alignment.Start) {
                    Text(title, maxLines = 1, overflow = TextOverflow.Ellipsis,
                        style = MaterialTheme.typography.titleMediumEmphasized)
                    Text(status, maxLines = 1, overflow = TextOverflow.Ellipsis,
                        color = MaterialTheme.colorScheme.onSurfaceVariant, style = MaterialTheme.typography.bodySmall)
                }
            }
        },
        navigationIcon = { TonalBarButton(R.string.ping_back, R.drawable.ic_ping_arrow_back, back) },
        actions = { TonalBarButton(R.string.ping_more, R.drawable.ic_ping_more_vert, more) },
        expandedHeight = 64.dp,
        colors = barColors,
        contentPadding = edgePadding,
        windowInsets = WindowInsets(0, 0, 0, 0),
    )
}

@Composable
internal fun PingogramDeliveryIcon(message: Message, readByPeer: Long) {
    val read = message.seq > 0 && message.seq <= readByPeer
    val icon = when {
        message.pending -> R.drawable.ic_ping_schedule
        read -> R.drawable.ic_ping_done_all
        else -> R.drawable.ic_ping_check
    }
    Icon(painterResource(icon), if (message.pending) "Отправляется" else if (read) "Прочитано" else "Отправлено",
        Modifier.size(MaterialTheme.sizes.inlineIconSmall))
}

/** ArchiveRow's list item, leading tile and unread label from Pingogram. */
@Composable
internal fun PingogramArchiveEntry(unread: Int, enabled: Boolean, onClick: () -> Unit) {
    val colors = MaterialTheme.colorScheme
    val insets = rowInsets()
    ListItem(
        onClick = onClick,
        enabled = enabled,
        modifier = Modifier.padding(insets),
        shapes = listItemShapes(rounded = false),
        colors = listItemColors(selected = false),
        contentPadding = insetContentPadding(insets),
        leadingContent = {
            Box(Modifier.width(MaterialTheme.sizes.avatarRow), contentAlignment = Alignment.Center) {
                val tileModifier = Modifier.size(MaterialTheme.sizes.avatarSmall)
                    .background(colors.surfaceContainerHighest, MaterialTheme.shapes.medium)
                Box(tileModifier, contentAlignment = Alignment.Center) {
                    Icon(painterResource(R.drawable.ic_archive), null, tint = colors.onSurfaceVariant)
                }
            }
        },
        trailingContent = {
            if (unread > 0) Text(if (unread > 99) "99+" else unread.toString(),
                color = colors.onSurfaceVariant, style = MaterialTheme.typography.bodyMedium)
        },
        content = {
            Text("Архив", maxLines = 1, overflow = TextOverflow.Ellipsis,
                style = with(MaterialTheme.typography) { if (unread > 0) titleMediumEmphasized else titleMedium })
        },
    )
}

/** ComposerField and pillDecorator, with a plain draft in place of Telegram's rich ComposerText. */
@Composable
internal fun PingogramComposer(
    draft: String, changed: (String) -> Unit, busy: Boolean, hasAttachment: Boolean, emojiOpen: Boolean,
    focusRequester: FocusRequester, plus: () -> Unit, emoji: () -> Unit,
    focused: () -> Unit, send: () -> Unit, voice: () -> Unit,
) {
    val text = remember { TextFieldState(draft) }
    val currentDraft by rememberUpdatedState(draft)
    val onChange by rememberUpdatedState(changed)
    LaunchedEffect(draft) {
        if (text.text.toString() != draft) text.edit {
            replace(0, length, draft)
            selection = TextRange(length)
        }
    }
    LaunchedEffect(text) {
        snapshotFlow { text.text.toString() }.collect { edited ->
            if (edited != currentDraft) onChange(edited)
        }
    }
    val spacing = MaterialTheme.spacing
    val containerColor = if (androidx.compose.foundation.isSystemInDarkTheme()) {
        MaterialTheme.colorScheme.surfaceContainerLow
    } else MaterialTheme.colorScheme.surfaceContainerHigh
    val colors = TextFieldDefaults.colors(
        focusedContainerColor = containerColor, unfocusedContainerColor = containerColor,
        focusedIndicatorColor = Color.Transparent, unfocusedIndicatorColor = Color.Transparent,
    )
    val interactionSource = remember { MutableInteractionSource() }
    val isFocused by interactionSource.collectIsFocusedAsState()
    val lineLimits = TextFieldLineLimits.MultiLine(maxHeightInLines = 6)
    val shape = MaterialTheme.shapes.extraLarge
    val material = TextFieldDefaults.decorator(
        state = text, enabled = true, lineLimits = lineLimits, outputTransformation = null,
        interactionSource = interactionSource, placeholder = { Text("Сообщение", style = MaterialTheme.typography.bodyLarge) },
        colors = colors, contentPadding = TextFieldDefaults.contentPaddingWithoutLabel(
            start = spacing.extraSmall, top = spacing.medium, end = spacing.extraSmall, bottom = spacing.medium,
        ),
        container = {},
    )
    val decorator = TextFieldDecorator { innerTextField ->
        Box {
            TextFieldDefaults.Container(enabled = true, isError = false, interactionSource = interactionSource,
                modifier = Modifier.matchParentSize(), colors = colors, shape = shape)
            Row(Modifier.padding(spacing.extraSmall), verticalAlignment = Alignment.Bottom) {
                IconButton(emoji, shapes = IconButtonDefaults.shapes()) {
                    if (emojiOpen) Icon(Icons.Default.Keyboard, "Обычная клавиатура")
                    else Icon(painterResource(R.drawable.ic_ping_mood), "Эмодзи")
                }
                Box(Modifier.weight(1f)) { material.Decoration { innerTextField() } }
                IconButton(plus, shapes = IconButtonDefaults.shapes()) {
                    Icon(painterResource(R.drawable.ic_ping_add_circle), "Вложение")
                }
            }
        }
    }
    val hasContent = draft.isNotBlank() || hasAttachment
    Row(Modifier.fillMaxWidth().padding(horizontal = spacing.small, vertical = spacing.small),
        horizontalArrangement = Arrangement.spacedBy(spacing.small), verticalAlignment = Alignment.Bottom) {
        BasicTextField(
            state = text, modifier = Modifier.weight(1f).focusRequester(focusRequester)
                .heightIn(min = MaterialTheme.sizes.composerField).onFocusChanged { if (it.isFocused) focused() },
            textStyle = MaterialTheme.typography.bodyLarge.copy(color = if (isFocused) colors.focusedTextColor else colors.unfocusedTextColor),
            lineLimits = lineLimits, interactionSource = interactionSource, cursorBrush = SolidColor(colors.cursorColor),
            decorator = decorator,
        )
        FilledIconButton(
            onClick = if (hasContent) send else voice,
            modifier = Modifier.size(IconButtonDefaults.mediumContainerSize()),
            enabled = !busy, shapes = if (hasContent) sendShapes() else composerActionShapes(),
        ) {
            Icon(painterResource(if (hasContent) R.drawable.ic_ping_send_filled else R.drawable.ic_ping_graphic_eq),
                if (hasContent) "Отправить" else "Голосовое", Modifier.size(IconButtonDefaults.mediumIconSize))
        }
    }
}
