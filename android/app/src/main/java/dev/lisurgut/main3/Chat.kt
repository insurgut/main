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
import androidx.compose.ui.graphics.*
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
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
    peer: String, title: String, avatar: Bitmap?, status: String,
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
    var menu by remember { mutableStateOf<Message?>(null) }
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

    BackHandler(enabled = panel.isNotEmpty() || selected.isNotEmpty() || searching) {
        when {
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

    Column(Modifier.fillMaxSize().background(colors.surfaceContainerLowest).imePadding()) {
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
            ChatHeader(title, avatar, status, back, profile) { panel = if (panel == "actions") "" else "actions" }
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
        Surface(Modifier.weight(1f).fillMaxWidth(), RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp), colors.surfaceContainerLowest) {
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
                            long = { menu = m },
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
            Composer(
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
            .background(if (panel == "emoji" && selected.isEmpty()) colors.surfaceContainer else colors.surfaceContainerLowest)
            .windowInsetsBottomHeight(WindowInsets.navigationBars))
    }

    menu?.let { m ->
        val canAct = !busy && stateAvailable && m.seq > 0
        val pinned = details?.pin == m.seq
        MessageMenu(
            m = m, dismiss = { menu = null },
            react = if (canAct) ({ emoji -> react(m, emoji); menu = null }) else null,
            reply = if (canAct) ({ menu = null; answer(m) }) else null,
            copy = { (context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager)
                .setPrimaryClip(ClipData.newPlainText("Сообщение", m.text)); menu = null },
            forward = { forward(m); menu = null },
            pin = if (canAct) ({ pin(m, !pinned); menu = null }) else null,
            pinned = pinned, edit = { edit(m); menu = null },
            delete = { remove(m); menu = null }, select = { selected = setOf(m.id); menu = null },
        )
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
        Surface(shape = CircleShape, color = MaterialTheme.colorScheme.surfaceContainerHigh) {
            Text(label, Modifier.padding(horizontal = 14.dp, vertical = 5.dp), style = MaterialTheme.typography.labelMedium)
        }
    }
}

@Composable
private fun ChatHeader(title: String, avatar: Bitmap?, status: String, back: () -> Unit, profile: () -> Unit, more: () -> Unit) {
    val c = MaterialTheme.colorScheme
    Row(Modifier.fillMaxWidth().background(c.surfaceContainer).padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        FilledTonalIconButton(back) { Icon(Icons.AutoMirrored.Filled.ArrowBack, "Назад") }
        Surface(onClick = profile, modifier = Modifier.weight(1f), shape = RoundedCornerShape(20.dp), color = Color.Transparent) {
            Row(Modifier.heightIn(min = 52.dp).padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                RynetAvatar(title, avatar, 44)
                Column {
                    Text(title, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Text(status, style = MaterialTheme.typography.bodySmall, color = c.onSurfaceVariant, maxLines = 1)
                }
            }
        }
        FilledTonalIconButton(more) { Icon(Icons.Default.MoreVert, "Действия") }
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

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun MessageLine(
    m: Message, selected: Boolean, pinned: Boolean, reactions: List<Reaction>, readByPeer: Long,
    original: Message?, groupedAbove: Boolean, groupedBelow: Boolean, thumbnail: suspend (Message) -> Bitmap?,
    preview: (Message) -> Unit, jump: (Long) -> Unit, click: () -> Unit, long: () -> Unit, react: (String) -> Unit,
) {
    val c = MaterialTheme.colorScheme
    val top = if (groupedAbove) 6.dp else 22.dp
    val bottom = if (groupedBelow) 6.dp else 22.dp
    val shape = if (m.mine) RoundedCornerShape(22.dp, top, bottom, 22.dp)
        else RoundedCornerShape(top, 22.dp, 22.dp, bottom)
    Column(
        Modifier.fillMaxWidth().background(if (selected) c.secondaryContainer.copy(alpha = .45f) else Color.Transparent, RoundedCornerShape(14.dp)),
        horizontalAlignment = if (m.mine) Alignment.End else Alignment.Start,
    ) {
        Surface(
            Modifier.widthIn(max = 306.dp).clip(shape).combinedClickable(onClick = click, onLongClick = long),
            shape, if (m.mine) c.primaryContainer else c.surfaceContainer,
            contentColor = if (m.mine) c.onPrimaryContainer else c.onSurface,
        ) {
            Column(Modifier.padding(horizontal = 10.dp, vertical = 6.dp)) {
                if (m.replyTo > 0) Surface(onClick = { jump(m.replyTo) }, shape = RoundedCornerShape(10.dp),
                    color = c.surfaceContainerHighest, modifier = Modifier.padding(bottom = 4.dp)) {
                    Text(original?.summary() ?: "Сообщение недоступно", Modifier.padding(horizontal = 8.dp, vertical = 5.dp),
                        maxLines = 2, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.labelMedium)
                }
                m.media?.let { media ->
                    if (media.optString("mime").startsWith("image/")) {
                        val bitmap by produceState<Bitmap?>(null, m.id) { value = runCatching { thumbnail(m) }.getOrNull() }
                        val image = bitmap
                        Surface(onClick = { if (!m.pending) preview(m) }, shape = RoundedCornerShape(14.dp),
                            color = c.surfaceContainerHigh, modifier = Modifier.width(240.dp).heightIn(min = 100.dp, max = 286.dp)) {
                            if (image == null) Box(Modifier.height(120.dp), contentAlignment = Alignment.Center) {
                                Icon(Icons.Default.Image, "Открыть изображение")
                            } else Image(image.asImageBitmap(), "Изображение", Modifier.fillMaxWidth(), contentScale = ContentScale.FillWidth)
                        }
                    } else FileCard(media.optString("name", "Файл"), media.optString("mime")) { if (!m.pending) preview(m) }
                }
                if (m.text.isNotBlank() && m.text != "Медиа") Text(m.text, style = MaterialTheme.typography.bodyLarge)
                Row(Modifier.align(Alignment.End).padding(top = 2.dp), horizontalArrangement = Arrangement.spacedBy(4.dp),
                    verticalAlignment = Alignment.CenterVertically) {
                    if (selected) Icon(Icons.Default.Check, "Выбрано", Modifier.size(14.dp))
                    if (pinned) Icon(Icons.Default.PushPin, "Закреплено", Modifier.size(12.dp))
                    if (m.edited) Text("изм.", style = MaterialTheme.typography.labelSmall)
                    Text(time(m.time), style = MaterialTheme.typography.labelSmall)
                    if (m.mine) {
                        val read = m.seq > 0 && m.seq <= readByPeer
                        val icon = if (m.pending) Icons.Default.Schedule else if (read) Icons.Default.DoneAll else Icons.Default.Done
                        Icon(icon, if (m.pending) "Отправляется" else if (read) "Прочитано" else "Отправлено", Modifier.size(14.dp))
                    }
                }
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

@Composable
private fun MessageMenu(
    m: Message, dismiss: () -> Unit, react: ((String) -> Unit)?, reply: (() -> Unit)?,
    copy: () -> Unit, forward: () -> Unit, pin: (() -> Unit)?, pinned: Boolean,
    edit: () -> Unit, delete: () -> Unit, select: () -> Unit,
) {
    var expanded by remember { mutableStateOf(false) }
    Dialog(onDismissRequest = dismiss) {
        Column(Modifier.widthIn(max = 320.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            if (react != null) {
                Surface(shape = RoundedCornerShape(24.dp), color = MaterialTheme.colorScheme.surfaceContainerHighest) {
                    Column(Modifier.padding(4.dp)) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceEvenly) {
                            listOf("❤️", "👍", "🔥", "😂", "😮").forEach { emoji ->
                                IconButton({ react(emoji) }) { Text(emoji, fontSize = 23.sp) }
                            }
                            IconButton({ expanded = !expanded }) {
                                Icon(if (expanded) Icons.Default.ExpandLess else Icons.Default.ExpandMore, "Другие реакции")
                            }
                        }
                        AnimatedVisibility(expanded) {
                            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceEvenly) {
                                listOf("👎", "😢", "🎉", "🤔", "👏").forEach { emoji ->
                                    IconButton({ react(emoji) }) { Text(emoji, fontSize = 23.sp) }
                                }
                            }
                        }
                    }
                }
            }
            Surface(shape = RoundedCornerShape(24.dp), color = MaterialTheme.colorScheme.surfaceContainerHigh, tonalElevation = 4.dp) {
                Column(Modifier.padding(vertical = 5.dp)) {
                    reply?.let { CompactMenuRow("Ответить", Icons.AutoMirrored.Filled.Reply, it) }
                    if (m.text.isNotBlank()) CompactMenuRow("Копировать", Icons.Default.ContentCopy, copy)
                    if (m.text.isNotBlank() && m.media == null && !m.pending) CompactMenuRow("Переслать", Icons.AutoMirrored.Filled.Forward, forward)
                    pin?.let { CompactMenuRow(if (pinned) "Открепить" else "Закрепить", Icons.Default.PushPin, it) }
                    if (m.mine && m.seq > 0 && m.media == null) CompactMenuRow("Редактировать", Icons.Default.Edit, edit)
                    CompactMenuRow("Выбрать несколько", Icons.Default.CheckBox, select)
                    if (m.mine && m.seq > 0) {
                        HorizontalDivider(Modifier.padding(horizontal = 12.dp, vertical = 4.dp))
                        CompactMenuRow("Удалить", Icons.Default.Delete, delete, true)
                    }
                }
            }
        }
    }
}
@Composable private fun CompactMenuRow(text:String,icon:ImageVector,click:()->Unit,danger:Boolean=false){val fg=if(danger)MaterialTheme.colorScheme.onErrorContainer else MaterialTheme.colorScheme.onSurface;val bg=if(danger)MaterialTheme.colorScheme.errorContainer else Color.Transparent;Surface(onClick=click,color=bg,contentColor=fg,shape=RoundedCornerShape(14.dp),modifier=Modifier.padding(horizontal=6.dp).fillMaxWidth()){Row(Modifier.height(52.dp).padding(horizontal=14.dp),verticalAlignment=Alignment.CenterVertically){Icon(icon,null,Modifier.size(23.dp));Spacer(Modifier.width(14.dp));Text(text,style=MaterialTheme.typography.bodyLarge)}}}

@Composable private fun AttachmentDraft(uri:Uri,remove:()->Unit){val context=LocalContext.current;val bmp by produceState<Bitmap?>(null,uri){value=withContext(Dispatchers.IO){runCatching{context.contentResolver.openInputStream(uri)?.use{BitmapFactory.decodeStream(it)}}.getOrNull()}};Surface(Modifier.fillMaxWidth().padding(horizontal=10.dp,vertical=4.dp),RoundedCornerShape(22.dp),MaterialTheme.colorScheme.surfaceContainerHigh){Row(Modifier.padding(8.dp),verticalAlignment=Alignment.CenterVertically){if(bmp!=null)Image(bmp!!.asImageBitmap(),null,Modifier.size(64.dp).clip(RoundedCornerShape(14.dp)),contentScale=ContentScale.Crop)else Icon(Icons.AutoMirrored.Filled.InsertDriveFile,null,Modifier.size(48.dp));Spacer(Modifier.width(10.dp));Text(uri.lastPathSegment?:"Вложение",Modifier.weight(1f),maxLines=2,overflow=TextOverflow.Ellipsis);IconButton(remove){Icon(Icons.Default.Close,"Убрать")}}}}
@Composable
private fun Composer(
    draft: String, changed: (String) -> Unit, busy: Boolean, hasAttachment: Boolean, emojiOpen: Boolean,
    focusRequester: FocusRequester, plus: () -> Unit, emoji: () -> Unit,
    focused: () -> Unit, send: () -> Unit, voice: () -> Unit,
) {
    val c = MaterialTheme.colorScheme
    val hasContent = draft.isNotBlank() || hasAttachment
    Row(Modifier.fillMaxWidth().padding(8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.Bottom) {
        TextField(
            draft, changed, Modifier.weight(1f).focusRequester(focusRequester).onFocusChanged { if (it.isFocused) focused() },
            shape = RoundedCornerShape(26.dp), maxLines = 5, placeholder = { Text("Сообщение") },
            leadingIcon = { IconButton(emoji) {
                Icon(if (emojiOpen) Icons.Default.Keyboard else Icons.Default.EmojiEmotions,
                    if (emojiOpen) "Обычная клавиатура" else "Эмодзи")
            } },
            trailingIcon = { IconButton(plus) { Icon(Icons.Default.AddCircleOutline, "Вложение") } },
            colors = TextFieldDefaults.colors(
                focusedIndicatorColor = Color.Transparent, unfocusedIndicatorColor = Color.Transparent,
                focusedContainerColor = c.surfaceContainerHigh, unfocusedContainerColor = c.surfaceContainer,
            ),
        )
        FilledIconButton(if (hasContent) send else voice, Modifier.size(56.dp), enabled = !busy) {
            Icon(if (hasContent) Icons.AutoMirrored.Filled.Send else Icons.Default.GraphicEq,
                if (hasContent) "Отправить" else "Голосовое")
        }
    }
}

@Composable private fun EmojiPanel(category:String,select:(String)->Unit,add:(String)->Unit,remove:()->Unit){Surface(Modifier.fillMaxWidth().height(410.dp),RoundedCornerShape(topStart=28.dp,topEnd=28.dp),MaterialTheme.colorScheme.surfaceContainer){Column{LazyRow(Modifier.padding(10.dp),horizontalArrangement=Arrangement.spacedBy(4.dp)){items(emojiGroups.keys.toList()){name->FilterChip(category==name,{select(name)},{Text(name)})}};Text(category.uppercase(),Modifier.padding(horizontal=20.dp,vertical=6.dp),style=MaterialTheme.typography.labelLarge,color=MaterialTheme.colorScheme.primary);LazyVerticalGrid(GridCells.Fixed(8),Modifier.weight(1f),contentPadding=PaddingValues(10.dp)){items(emojiGroups[category].orEmpty()){e->Box(Modifier.size(42.dp).clip(CircleShape).clickable{add(e)},contentAlignment=Alignment.Center){Text(e,fontSize=25.sp)}}};Row(Modifier.fillMaxWidth().padding(10.dp),horizontalArrangement=Arrangement.End){FilledTonalIconButton(remove){Icon(Icons.Default.Backspace,"Удалить")}}}}}
@Composable private fun AttachPanel(pick:(String)->Unit){Surface(Modifier.fillMaxWidth(),RoundedCornerShape(topStart=28.dp,topEnd=28.dp),MaterialTheme.colorScheme.surfaceContainer){Row(Modifier.padding(16.dp).fillMaxWidth(),horizontalArrangement=Arrangement.SpaceEvenly){listOf(Triple("Галерея",Icons.Default.Image,"image/*"),Triple("Камера",Icons.Default.PhotoCamera,"camera"),Triple("Файлы",Icons.Default.Folder,"*/*"),Triple("Аудио",Icons.Default.AudioFile,"audio/*")).forEach{(n,i,t)->Column(Modifier.clickable{pick(t)}.padding(8.dp),horizontalAlignment=Alignment.CenterHorizontally){FilledTonalIconButton({pick(t)}){Icon(i,n)};Text(n,style=MaterialTheme.typography.labelMedium)}}}}}
@Composable private fun ActionPanel(profile:()->Unit,search:()->Unit,top:()->Unit){Column(Modifier.padding(16.dp)){RynetSection{RynetRow("Посмотреть профиль",leading={Icon(Icons.Default.Person,null)},onClick=profile);RynetRow("Поиск сообщений",leading={Icon(Icons.Default.Search,null)},onClick=search);RynetRow("В начало",leading={Icon(Icons.Default.VerticalAlignTop,null)},onClick=top)}}}
