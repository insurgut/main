package dev.lisurgut.main3

import android.content.*
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.icu.text.BreakIterator
import androidx.activity.compose.BackHandler
import androidx.compose.animation.*
import androidx.compose.animation.core.spring
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.lazy.grid.*
import androidx.compose.foundation.shape.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.*
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.blur
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.*
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.layoutId
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.*
import androidx.compose.ui.window.Dialog
import kotlinx.coroutines.*
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import dev.kyralabs.pingogram.core.ui.theme.messageBubble
import dev.kyralabs.pingogram.core.ui.theme.sizes
import dev.kyralabs.pingogram.core.ui.theme.spacing
import dev.kyralabs.pingogram.feature.chat.ui.ReplyQuoteLayoutId
import dev.kyralabs.pingogram.feature.chat.ui.TextLayoutHolder
import dev.kyralabs.pingogram.feature.chat.ui.rememberTextBubbleMeasurePolicy
import dev.kyralabs.pingogram.feature.chat.ui.rememberMediaBubbleMeasurePolicy

private val emojiGroups=linkedMapOf(
 "Смайлы" to listOf("😀","😃","😄","😁","😆","😅","😂","🤣","😊","😇","🙂","🙃","😉","😍","🥰","😘","😋","😜","🤪","🤨","🧐","🤓","😎","🤩","🥳","😏","😒","🥺","😭","😤","😠","🤬","🤯","😳","🥵","🥶","😱","🤗","🤔","🫣","🤭","🤫","🫠","😴"),
 "Люди" to listOf("👋","🤚","✋","👌","✌️","🤞","🤟","🤘","🤙","👍","👎","✊","👏","🙌","🫶","🤝","🙏","💪","🫂","👀","🧑","👩","👨","👶","👵","👴"),
 "Природа" to listOf("🐱","🐶","🦊","🐻","🐼","🐸","🦁","🐯","🐨","🐰","🌹","🌻","🌈","☀️","🌙","⚡","❄️","🔥","✨","⭐"),
 "Еда" to listOf("🍓","🍒","🍉","🍇","🍎","🍕","🍔","🍟","🌭","🍿","🍰","🍩","☕","🍺","🥤","🍣","🍜","🥐"),
 "Спорт" to listOf("⚽","🏀","🏈","⚾","🎾","🏐","🎱","🏓","🏸","🥊","🎮","🎧","🎯","🏆","🥇","🚴","🏊","⛷️"),
 "Места" to listOf("🚗","🚕","🚌","🚎","🏎️","✈️","🚀","🚁","🚂","🚢","🏠","🏙️","🌉","🏖️","🏕️","🗽","🗼","🏰"),
 "Объекты" to listOf("📱","💻","⌚","📷","🎁","💡","🔦","🔑","🧸","🎈","📌","✏️","📚","💰","💎","❤️","💔","💯"),
 "Символы" to listOf("✅","❌","❗","❓","⚠️","♻️","➕","➖","➡️","⬅️","⬆️","⬇️","▶️","⏸️","🔁","♾️","☮️","☯️"),
 "Флаги" to listOf("🏁","🚩","🏳️","🏴","🏳️‍🌈","🏳️‍⚧️","🇷🇺","🇫🇮","🇵🇱","🇺🇦","🇺🇸","🇬🇧","🇩🇪","🇫🇷","🇮🇹","🇪🇸","🇯🇵","🇨🇳"))

@OptIn(ExperimentalMaterial3Api::class, ExperimentalFoundationApi::class, ExperimentalComposeUiApi::class)
@Composable
internal fun ConversationScreen(
    history: List<Message>, draft: String, changed: (String) -> Unit, busy: Boolean,
    peer: String, title: String, avatar: Bitmap?, status: String, peerId: Long,
    back: () -> Unit, profile: () -> Unit, pick: (String) -> Unit, attachment: Uri?,
    attachmentChanged: (Uri?) -> Unit, thumbnail: suspend (Message) -> Bitmap?, preview: (Message) -> Unit,
    send: () -> Unit, edit: (Message) -> Unit, remove: (Message) -> Unit,
    details: ChatDetails?, stateAvailable: Boolean, readByPeer: Long, readByMe: Long, active: Boolean,
    replyTo: Message?, reply: (Message?) -> Unit, react: (Message, String) -> Unit,
    pin: (Message, Boolean) -> Unit, markRead: (Long) -> Unit,
    forward: (Message) -> Unit, bulkRemove: (List<Message>) -> Unit,
) {
    val colors = MaterialTheme.colorScheme
    val context = LocalContext.current
    val keyboard = LocalSoftwareKeyboardController.current
    val focus = LocalFocusManager.current
    val inputFocus = remember { FocusRequester() }
    val list = rememberLazyListState(initialFirstVisibleItemIndex = history.lastIndex.coerceAtLeast(0))
    val scope = rememberCoroutineScope()
    var panel by rememberSaveable { mutableStateOf("") }
    var menu by remember { mutableStateOf<LiftedMessage?>(null) }
    var selected by remember { mutableStateOf(setOf<String>()) }
    var searching by rememberSaveable { mutableStateOf(false) }
    var query by rememberSaveable { mutableStateOf("") }
    var category by rememberSaveable { mutableStateOf("Смайлы") }
    val shown = if (searching && query.isNotBlank()) history.filter { it.text.contains(query, true) } else history
    val bySequence = remember(history) { history.filter { it.seq > 0 }.associateBy { it.seq } }
    val currentRead by rememberUpdatedState(markRead)
    val latestIncoming = history.lastOrNull { !it.mine }?.seq ?: 0L
    val atEnd by remember { derivedStateOf { !list.canScrollForward } }
    var previousCount by remember { mutableIntStateOf(history.size) }

    LaunchedEffect(history.size, searching) {
        val wasAtEnd = (list.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: previousCount) >= previousCount - 1
        if (!searching && history.isNotEmpty() &&
            (previousCount == 0 || wasAtEnd || (history.size > previousCount && history.last().mine))) {
            list.scrollToItem(history.lastIndex)
        }
        previousCount = history.size
    }
    LaunchedEffect(peer, latestIncoming, atEnd, searching, stateAvailable, readByMe, busy, active) {
        if (active && !busy && stateAvailable && latestIncoming > readByMe && atEnd && !searching) {
            delay(450)
            currentRead(latestIncoming)
        }
    }

    BackHandler(enabled = menu != null || panel.isNotEmpty() || selected.isNotEmpty() || searching) {
        when {
            menu != null -> menu = null
            panel.isNotEmpty() -> panel = ""
            selected.isNotEmpty() -> selected = emptySet()
            else -> { searching = false; query = "" }
        }
    }

    fun jump(sequence: Long) {
        val index = shown.indexOfFirst { it.seq == sequence }
        if (index >= 0) scope.launch { list.animateScrollToItem(index) }
    }
    fun answer(message: Message) {
        reply(message)
        panel = ""
        inputFocus.requestFocus()
        keyboard?.show()
    }

    Box(Modifier.fillMaxSize()) {
    Column(Modifier.fillMaxSize().then(if(menu!=null)Modifier.blur(9.dp)else Modifier).background(colors.surface).imePadding()) {
        val selectedMessages = history.filter { it.id in selected }
        if (selected.isNotEmpty()) {
            SelectionHeader(selectedMessages.size, { selected = emptySet() },
                delete = { bulkRemove(selectedMessages); selected = emptySet() },
                canDelete = selectedMessages.isNotEmpty() && selectedMessages.all { it.mine && it.seq > 0 })
        } else if (searching) {
            TextField(query, { query = it }, Modifier.fillMaxWidth().padding(12.dp),
                placeholder = { Text("Поиск по переписке") },
                leadingIcon = { IconButton({ searching = false; query = "" }) { Icon(Icons.AutoMirrored.Filled.ArrowBack, "Назад") } },
                shape = CircleShape, singleLine = true)
        } else {
            PingogramChatTopBar(title, peerId, avatar, status, back, profile) { panel = if (panel == "actions") "" else "actions" }
        }

        if (!searching) details?.pin?.let(bySequence::get)?.let { pinned ->
            Surface(onClick = { jump(pinned.seq) }, shape = RoundedCornerShape(18.dp),
                color = colors.secondaryContainer, modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp)) {
                Row(Modifier.padding(10.dp), verticalAlignment = Alignment.CenterVertically) {
                    Icon(Icons.Default.PushPin, null, Modifier.padding(end = 10.dp).size(20.dp))
                    Column {
                        Text("Закреплённое сообщение", style = MaterialTheme.typography.labelMedium)
                        Text(pinned.summary(), maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
        }
        Surface(Modifier.weight(1f).fillMaxWidth(), RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp), colors.surface) {
            when {
                history.isEmpty() -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    Text("Напиши первое сообщение", color = colors.onSurfaceVariant)
                }
                shown.isEmpty() -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    Text("Сообщения не найдены", color = colors.onSurfaceVariant)
                }
                else -> LazyColumn(
                    state = list, modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                    verticalArrangement = Arrangement.spacedBy(3.dp, Alignment.Bottom),
                ) {
                    itemsIndexed(shown, key = { _, m -> m.id }) { index, m ->
                        val previous = shown.getOrNull(index - 1)
                        val next = shown.getOrNull(index + 1)
                        val day = messageDay(m.time)
                        val firstOfDay = previous == null || messageDay(previous.time) != day
                        if (firstOfDay) DateChip(day)
                        MessageLine(
                            m, m.id in selected, details?.pin == m.seq && m.seq > 0,
                            details?.reactions?.get(m.seq).orEmpty(), readByPeer,
                            original = bySequence[m.replyTo],
                            groupedAbove = !firstOfDay && previous != null && previous.mine == m.mine && m.time - previous.time < 300,
                            groupedBelow = next != null && next.mine == m.mine && next.time - m.time < 300 && messageDay(next.time) == day,
                            thumbnail = thumbnail, preview = preview, jump = ::jump,
                            click = { if (selected.isNotEmpty()) selected = if (m.id in selected) selected - m.id else selected + m.id },
                            long = { anchor ->
                                menu = LiftedMessage(m, anchor,
                                    !firstOfDay && previous != null && previous.mine == m.mine && m.time - previous.time < 300,
                                    next != null && next.mine == m.mine && next.time - m.time < 300 && messageDay(next.time) == day)
                            },
                            react = { emoji -> if (!busy && stateAvailable) react(m, emoji) },
                        )
                    }
                }
            }
        }

        if (selected.isEmpty()) {
            replyTo?.let { target ->
                Surface(shape = RoundedCornerShape(16.dp), color = colors.secondaryContainer,
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 3.dp)) {
                    Row(Modifier.padding(start = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                        Icon(Icons.AutoMirrored.Filled.Reply, null, Modifier.padding(end = 10.dp))
                        Column(Modifier.weight(1f)) {
                            Text(if (target.mine) "Ответ себе" else "Ответ · $title", style = MaterialTheme.typography.labelMedium)
                            Text(target.summary(), maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                        IconButton({ reply(null) }) { Icon(Icons.Default.Close, "Убрать ответ") }
                    }
                }
            }
            attachment?.let { AttachmentDraft(it) { attachmentChanged(null) } }
            PingogramComposer(
                draft, changed, busy, attachment != null, panel == "emoji", inputFocus,
                plus = { keyboard?.hide(); focus.clearFocus(); panel = if (panel == "attach") "" else "attach" },
                emoji = {
                    if (panel == "emoji") { panel = ""; inputFocus.requestFocus(); keyboard?.show() }
                    else { keyboard?.hide(); focus.clearFocus(); panel = "emoji" }
                },
                focused = { panel = "" }, send = send, voice = { pick("record") },
            )
            AnimatedVisibility(panel.isNotEmpty(), enter = expandVertically(spring()) + fadeIn(), exit = shrinkVertically(spring()) + fadeOut()) {
                when (panel) {
                    "emoji" -> EmojiPanel(category, { category = it }, { changed(draft + it) }, {
                        if (draft.isNotEmpty()) {
                            val iterator = BreakIterator.getCharacterInstance().apply { setText(draft); last() }
                            changed(draft.substring(0, iterator.previous().coerceAtLeast(0)))
                        }
                    })
                    "attach" -> AttachPanel { panel = ""; pick(it) }
                    "actions" -> ActionPanel({ panel = ""; profile() }, { panel = ""; searching = true }, {
                        panel = ""
                        scope.launch { if (shown.isNotEmpty()) list.animateScrollToItem(0) }
                    })
                    else -> Spacer(Modifier.height(1.dp))
                }
            }
        }
        Spacer(Modifier.fillMaxWidth()
            .background(if (panel == "emoji" && selected.isEmpty()) colors.surfaceContainer else colors.surface)
            .windowInsetsBottomHeight(WindowInsets.navigationBars))
    }

    menu?.let { lifted ->
        val m=lifted.message
        val canAct = !busy && stateAvailable && m.seq > 0
        val pinned = details?.pin == m.seq
        MessageMenu(
            m = m, bounds=lifted.bounds, dismiss = { menu = null },
            react = if (canAct) ({ emoji -> react(m, emoji); menu = null }) else null,
            reply = if (canAct) ({ menu = null; answer(m) }) else null,
            copy = { (context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager)
                .setPrimaryClip(ClipData.newPlainText("Сообщение", m.text)); menu = null },
            forward = { forward(m); menu = null },
            pin = if (canAct) ({ pin(m, !pinned); menu = null }) else null,
            pinned = pinned, edit = { edit(m); menu = null },
            delete = { remove(m); menu = null }, select = { selected = setOf(m.id); menu = null },
        ){
            MessageLine(m, false, pinned, details?.reactions?.get(m.seq).orEmpty(), readByPeer,
                bySequence[m.replyTo], lifted.joinsBefore,lifted.joinsAfter,
                thumbnail, {menu=null;preview(it)}, {menu=null;jump(it)}, {}, {}, {emoji->menu=null;react(m,emoji)})
        }
    }
    }
}

private fun Message.summary(): String = text.ifBlank { media?.optString("name", "Вложение") ?: "Сообщение" }

private fun messageDay(epoch: Long): LocalDate =
    Instant.ofEpochSecond(epoch).atZone(ZoneId.systemDefault()).toLocalDate()

@Composable
private fun DateChip(day: LocalDate) {
    val today = LocalDate.now()
    val label = when (day) {
        today -> "Сегодня"
        today.minusDays(1) -> "Вчера"
        else -> day.format(DateTimeFormatter.ofPattern("d MMMM", Locale.getDefault()))
    }
    Box(Modifier.fillMaxWidth().padding(vertical = 8.dp), contentAlignment = Alignment.Center) {
        DatePill(label)
    }
}


@Composable
private fun SelectionHeader(count: Int, close: () -> Unit, delete: () -> Unit, canDelete: Boolean) {
    Row(Modifier.fillMaxWidth().padding(12.dp).height(52.dp), verticalAlignment = Alignment.CenterVertically) {
        FilledTonalIconButton(close) { Icon(Icons.Default.Close, "Закрыть") }
        Text("Выбрано: $count", Modifier.weight(1f).padding(start = 12.dp), style = MaterialTheme.typography.titleMedium)
        if (canDelete) FilledTonalIconButton(delete) { Icon(Icons.Default.Delete, "Удалить выбранные") }
    }
}

/** The original PaddedBubble / MediaBubble slot order from MessageBubble.kt, bound to MAIN messages. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun MessageLine(
    m: Message, selected: Boolean, pinned: Boolean, reactions: List<Reaction>, readByPeer: Long,
    original: Message?, groupedAbove: Boolean, groupedBelow: Boolean, thumbnail: suspend (Message) -> Bitmap?,
    preview: (Message) -> Unit, jump: (Long) -> Unit, click: () -> Unit, long: (Rect) -> Unit, react: (String) -> Unit,
) {
    val c = MaterialTheme.colorScheme
    val shape = MaterialTheme.shapes.messageBubble(m.mine, groupedAbove, groupedBelow)
    val dark = isSystemInDarkTheme()
    val fill = when {
        selected -> c.secondaryContainer
        m.mine -> c.primaryContainer
        dark -> c.surfaceContainerLow
        else -> c.surfaceContainerHigh
    }
    val foreground = if (selected) c.onSecondaryContainer else if (m.mine) c.onPrimaryContainer else c.onSurface
    val subtle = if (m.mine || selected) foreground else c.onSurfaceVariant
    val sizes = MaterialTheme.sizes
    val textLayout = remember { TextLayoutHolder() }
    var bounds by remember { mutableStateOf(Rect.Zero) }
    val media = m.media
    val showText = m.text.isNotBlank() && m.text != "Медиа"
    val header: @Composable () -> Unit = {
        if (m.replyTo > 0) Surface(onClick = { jump(m.replyTo) }, shape = MaterialTheme.shapes.small,
            color = c.surfaceContainerHighest, modifier = Modifier.layoutId(ReplyQuoteLayoutId)) {
            Text(original?.summary() ?: "Сообщение недоступно", Modifier.padding(horizontal = 8.dp, vertical = 5.dp),
                maxLines = 2, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.labelMedium)
        }
    }
    val text: @Composable () -> Unit = {
        if (showText) Text(m.text, style = MaterialTheme.typography.bodyLarge, color = foreground,
            onTextLayout = { textLayout.result = it })
    }
    val meta: @Composable () -> Unit = {
        if (!groupedBelow || m.pending || selected || pinned) Row(
            horizontalArrangement = Arrangement.spacedBy(MaterialTheme.spacing.extraSmall),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (selected) Icon(painterResource(R.drawable.ic_ping_check), "Выбрано", Modifier.size(sizes.inlineIconSmall), tint = subtle)
            if (pinned) Icon(painterResource(R.drawable.ic_ping_push_pin), "Закреплено", Modifier.size(sizes.inlineIconSmall), tint = subtle)
            if (m.edited) Text("изм.", style = MaterialTheme.typography.labelSmall, color = subtle)
            Text(time(m.time), style = MaterialTheme.typography.labelSmall, color = subtle, maxLines = 1)
            if (m.mine) CompositionLocalProvider(LocalContentColor provides subtle) { PingogramDeliveryIcon(m, readByPeer) }
        }
    }
    Column(
        Modifier.fillMaxWidth().background(if (selected) c.secondaryContainer.copy(alpha = .45f) else Color.Transparent),
        horizontalAlignment = if (m.mine) Alignment.End else Alignment.Start,
    ) {
        val bubble = Modifier.layout { measurable, constraints ->
            val maxWidth = minOf((constraints.maxWidth * sizes.bubbleMaxWidthFraction).toInt(), sizes.bubbleMaxWidth.roundToPx())
                .coerceAtLeast(constraints.minWidth)
            val placeable = measurable.measure(constraints.copy(maxWidth = maxWidth))
            layout(placeable.width, placeable.height) { placeable.placeRelative(0, 0) }
        }.onGloballyPositioned { bounds=it.boundsInWindow() }
            .clip(shape).background(fill).combinedClickable(onClick = click, onLongClick = { if(bounds.width>0)long(bounds) })
        CompositionLocalProvider(LocalContentColor provides foreground) {
            if (media != null && media.optString("mime").startsWith("image/")) {
                Layout(
                    contents = listOf(
                        header,
                        {
                            val image by produceState<Bitmap?>(null, m.id) { value = runCatching { thumbnail(m) }.getOrNull() }
                            Surface(onClick = { if (!m.pending) preview(m) }, color = c.surfaceContainerHigh,
                                modifier = Modifier.width(240.dp).heightIn(min = 100.dp, max = 286.dp)) {
                                val bitmap = image
                                if (bitmap == null) Box(Modifier.height(120.dp), contentAlignment = Alignment.Center) {
                                    Icon(Icons.Default.Image, "Открыть изображение")
                                } else Image(bitmap.asImageBitmap(), "Изображение", Modifier.fillMaxWidth(), contentScale = ContentScale.FillWidth)
                            }
                        },
                        { if (!showText) Surface(shape = CircleShape, color = fill) { Box(Modifier.padding(4.dp)) { meta() } } },
                        text,
                        {},
                        { if (showText) meta() },
                    ),
                    modifier = bubble,
                    measurePolicy = rememberMediaBubbleMeasurePolicy(textLayout),
                )
            } else {
                Layout(
                    contents = listOf(
                        {
                            header()
                            if (media != null) FileCard(media.optString("name", "Файл"), media.optString("mime")) { if (!m.pending) preview(m) }
                        },
                        text,
                        {},
                        meta,
                    ),
                    modifier = bubble,
                    measurePolicy = rememberTextBubbleMeasurePolicy(textLayout),
                )
            }
        }
        if (reactions.isNotEmpty()) Row(Modifier.padding(top = 2.dp, bottom = 3.dp), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            reactions.groupBy { it.emoji }.forEach { (emoji, items) ->
                val selectedReaction = items.any { it.mine }
                FilterChip(selected = selectedReaction, onClick = { react(if (selectedReaction) "" else emoji) },
                    label = { Text("$emoji ${items.size}") }, shape = CircleShape)
            }
        }
    }
}
@Composable private fun FileCard(name:String,mime:String,open:()->Unit){Surface(onClick=open,shape=RoundedCornerShape(14.dp),color=MaterialTheme.colorScheme.surfaceContainer){Row(Modifier.padding(10.dp),verticalAlignment=Alignment.CenterVertically){Icon(Icons.AutoMirrored.Filled.InsertDriveFile,null,tint=MaterialTheme.colorScheme.primary);Spacer(Modifier.width(8.dp));Column(Modifier.weight(1f)){Text(name,maxLines=2,overflow=TextOverflow.Ellipsis);Text(mime,style=MaterialTheme.typography.labelSmall)}}}}

private data class LiftedMessage(val message: Message, val bounds: Rect, val joinsBefore: Boolean, val joinsAfter: Boolean)
private data class MessageMenuAction(val label: String, val icon: ImageVector, val click: () -> Unit)

@Composable
private fun MessageMenu(
    m: Message, bounds: Rect, dismiss: () -> Unit, react: ((String) -> Unit)?, reply: (() -> Unit)?,
    copy: () -> Unit, forward: () -> Unit, pin: (() -> Unit)?, pinned: Boolean,
    edit: () -> Unit, delete: () -> Unit, select: () -> Unit,
    message: @Composable () -> Unit,
) {
    var expanded by remember { mutableStateOf(false) }
    val motion = MaterialTheme.motionScheme
    val move = remember { androidx.compose.animation.core.Animatable(0f) }
    val visible = remember { androidx.compose.animation.core.Animatable(0f) }
    LaunchedEffect(Unit) {
        launch { visible.animateTo(1f, motion.defaultEffectsSpec()) }
        launch { move.animateTo(1f, motion.defaultSpatialSpec()) }
    }
    val spacing = MaterialTheme.spacing
    val isRtl = LocalLayoutDirection.current == LayoutDirection.Rtl
    val ordinary = buildList {
        reply?.let { add(MessageMenuAction("Ответить", Icons.AutoMirrored.Filled.Reply, it)) }
        if (m.text.isNotBlank()) add(MessageMenuAction("Копировать", Icons.Default.ContentCopy, copy))
        if (m.text.isNotBlank() && m.media == null && !m.pending)
            add(MessageMenuAction("Переслать", Icons.AutoMirrored.Filled.Forward, forward))
        pin?.let { add(MessageMenuAction(if (pinned) "Открепить" else "Закрепить", Icons.Default.PushPin, it)) }
        if (m.mine && m.seq > 0 && m.media == null) add(MessageMenuAction("Редактировать", Icons.Default.Edit, edit))
        add(MessageMenuAction("Выбрать несколько", Icons.Default.CheckBox, select))
    }
    val destructive = if (m.mine && m.seq > 0) listOf(MessageMenuAction("Удалить", Icons.Default.Delete, delete)) else emptyList()
    val groups = listOf(ordinary, destructive).filter { it.isNotEmpty() }

    Box(Modifier.fillMaxSize()) {
        Scrim(contentDescription = "Закрыть меню", onClick = dismiss, alpha = { visible.value })
        MenuLayout(anchor = bounds, alignRight = m.mine != isRtl, move = { move.value }, onFit = {},
            modifier = Modifier.fillMaxSize().imePadding().padding(spacing.small)) {
            Box {
                if (react != null) {
                    Surface(shape = CircleShape, color = MenuDefaults.groupStandardContainerColor,
                        shadowElevation = MenuDefaults.ShadowElevation) {
                        Row(Modifier.padding(spacing.extraSmall), horizontalArrangement = Arrangement.spacedBy(spacing.extraSmall)) {
                            Row(
                                Modifier.weight(1f, fill = false).horizontalScroll(rememberScrollState()),
                                horizontalArrangement = Arrangement.spacedBy(spacing.extraSmall),
                            ) {
                                val emoji = if (expanded) listOf("👎", "😢", "🎉", "🤔", "👏") else listOf("❤️", "👍", "🔥", "😂", "😮")
                                emoji.forEach { value -> IconButton({ react(value) }, shapes = IconButtonDefaults.shapes()) { Text(value, fontSize = 23.sp) } }
                            }
                            IconButton({ expanded = !expanded }, shapes = IconButtonDefaults.shapes()) {
                                Icon(if (expanded) Icons.Default.ExpandLess else Icons.Default.ExpandMore, "Другие реакции")
                            }
                        }
                    }
                }
            }
            Column(Modifier.verticalScroll(rememberScrollState())) { message() }
            Column(
                Modifier.width(IntrinsicSize.Max).verticalScroll(rememberScrollState()).padding(bottom = spacing.small),
                verticalArrangement = Arrangement.spacedBy(MenuDefaults.GroupSpacing),
            ) {
                groups.forEachIndexed { index, group ->
                    DropdownMenuGroup(shapes = MenuDefaults.groupShape(index, groups.size)) {
                        group.forEachIndexed { position, action ->
                            val danger = action in destructive
                            val error = MaterialTheme.colorScheme.error
                            DropdownMenuItem(
                                text = { Text(action.label) }, onClick = action.click,
                                shape = MenuDefaults.itemShape(position, group.size).shape,
                                modifier = Modifier.fillMaxWidth(),
                                leadingIcon = { Icon(action.icon, null) },
                                colors = if (danger) MenuDefaults.itemColors(textColor = error, leadingIconColor = error) else MenuDefaults.itemColors(),
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable private fun AttachmentDraft(uri:Uri,remove:()->Unit){val context=LocalContext.current;val bmp by produceState<Bitmap?>(null,uri){value=withContext(Dispatchers.IO){runCatching{context.contentResolver.openInputStream(uri)?.use{BitmapFactory.decodeStream(it)}}.getOrNull()}};Surface(Modifier.fillMaxWidth().padding(horizontal=10.dp,vertical=4.dp),RoundedCornerShape(22.dp),MaterialTheme.colorScheme.surfaceContainerHigh){Row(Modifier.padding(8.dp),verticalAlignment=Alignment.CenterVertically){if(bmp!=null)Image(bmp!!.asImageBitmap(),null,Modifier.size(64.dp).clip(RoundedCornerShape(14.dp)),contentScale=ContentScale.Crop)else Icon(Icons.AutoMirrored.Filled.InsertDriveFile,null,Modifier.size(48.dp));Spacer(Modifier.width(10.dp));Text(uri.lastPathSegment?:"Вложение",Modifier.weight(1f),maxLines=2,overflow=TextOverflow.Ellipsis);IconButton(remove){Icon(Icons.Default.Close,"Убрать")}}}}

@Composable private fun EmojiPanel(category:String,select:(String)->Unit,add:(String)->Unit,remove:()->Unit){Surface(Modifier.fillMaxWidth().height(410.dp),RoundedCornerShape(topStart=28.dp,topEnd=28.dp),MaterialTheme.colorScheme.surfaceContainer){Column{LazyRow(Modifier.padding(10.dp),horizontalArrangement=Arrangement.spacedBy(4.dp)){items(emojiGroups.keys.toList()){name->FilterChip(category==name,{select(name)},{Text(name)})}};Text(category.uppercase(),Modifier.padding(horizontal=20.dp,vertical=6.dp),style=MaterialTheme.typography.labelLarge,color=MaterialTheme.colorScheme.primary);LazyVerticalGrid(GridCells.Fixed(8),Modifier.weight(1f),contentPadding=PaddingValues(10.dp)){items(emojiGroups[category].orEmpty()){e->Box(Modifier.size(42.dp).clip(CircleShape).clickable{add(e)},contentAlignment=Alignment.Center){Text(e,fontSize=25.sp)}}};Row(Modifier.fillMaxWidth().padding(10.dp),horizontalArrangement=Arrangement.End){FilledTonalIconButton(remove){Icon(Icons.Default.Backspace,"Удалить")}}}}}
@Composable private fun AttachPanel(pick:(String)->Unit){Surface(Modifier.fillMaxWidth(),RoundedCornerShape(topStart=28.dp,topEnd=28.dp),MaterialTheme.colorScheme.surfaceContainer){Row(Modifier.padding(16.dp).fillMaxWidth(),horizontalArrangement=Arrangement.SpaceEvenly){listOf(Triple("Галерея",Icons.Default.Image,"image/*"),Triple("Камера",Icons.Default.PhotoCamera,"camera"),Triple("Файлы",Icons.Default.Folder,"*/*"),Triple("Аудио",Icons.Default.AudioFile,"audio/*")).forEach{(n,i,t)->Column(Modifier.clickable{pick(t)}.padding(8.dp),horizontalAlignment=Alignment.CenterHorizontally){FilledTonalIconButton({pick(t)}){Icon(i,n)};Text(n,style=MaterialTheme.typography.labelMedium)}}}}}
@Composable private fun ActionPanel(profile:()->Unit,search:()->Unit,top:()->Unit){Column(Modifier.padding(16.dp)){RynetSection{RynetRow("Посмотреть профиль",leading={Icon(Icons.Default.Person,null)},onClick=profile);RynetRow("Поиск сообщений",leading={Icon(Icons.Default.Search,null)},onClick=search);RynetRow("В начало",leading={Icon(Icons.Default.VerticalAlignTop,null)},onClick=top)}}}
