package dev.lisurgut.main3

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.zIndex
import dev.kyralabs.pingogram.core.domain.repository.FolderTabStyle
import dev.kyralabs.pingogram.core.ui.component.folderIconDrawable
import dev.kyralabs.pingogram.core.ui.component.rememberListReorderState
import dev.kyralabs.pingogram.core.ui.component.dragAfterLongPress
import dev.kyralabs.pingogram.core.ui.component.dragHandle
import dev.kyralabs.pingogram.feature.chats.ui.FolderAppearance
import dev.kyralabs.pingogram.feature.chats.ui.FolderBar
import dev.kyralabs.pingogram.feature.chats.ui.FolderBarSpace
import dev.kyralabs.pingogram.feature.chats.ui.FolderTab
import dev.kyralabs.pingogram.feature.chats.ui.LocalChatSwipes
import kotlinx.collections.immutable.toImmutableList
import kotlinx.coroutines.launch

@Composable
internal fun FolderChatPages(
    settings: MainFolders, all: List<Conversation>, folderId: Int, selectFolder: (Int) -> Unit, selecting: Boolean,
    edit: (Int?) -> Unit, markRead: (List<Conversation>) -> Unit,
    content: @Composable (MainFolder?, List<Conversation>, PaddingValues) -> Unit,
) {
    val order = settings.order
    val groups = remember(settings, all) {
        settings.folders.associate { it.id to it.chats(all) } + (0 to all.filterNot { it.archived })
    }
    val definitions = settings.folders.associateBy { it.id }
    val tabs = order.map { id ->
        val count = groups[id].orEmpty().count { it.unread > 0 }
        val folder = definitions[id]
        if (folder == null) FolderTab.AllChats(count)
        else FolderTab.Folder(folder.id, folder.title, count, iconName = folder.icon)
    }.toImmutableList()
    val space = remember { FolderBarSpace() }
    val scope = rememberCoroutineScope()
    val pager = rememberPagerState(initialPage = order.indexOf(folderId).coerceAtLeast(0)) { order.size }
    LaunchedEffect(order) {
        pager.scrollToPage(order.indexOf(folderId).coerceAtLeast(0))
        if (folderId !in order) selectFolder(0)
    }
    LaunchedEffect(pager.settledPage, order) {
        order.getOrNull(pager.settledPage)?.let(selectFolder)
    }
    val displayId = order.getOrNull(pager.currentPage) ?: 0
    val appearance = FolderAppearance(
        folderTabStyle = when (settings.style) {
            "icon" -> FolderTabStyle.Icon
            "icon_text" -> FolderTabStyle.IconAndText
            else -> FolderTabStyle.Text
        },
        folderCounters = settings.counters, editFoldersButton = settings.editButton,
    )
    Box(Modifier.fillMaxSize()) {
        CompositionLocalProvider(LocalChatSwipes provides appearance) {
            FolderBar(tabs, displayId.takeUnless { it == 0 }, selecting,
                onSelect = { id ->
                    val target = order.indexOf(id ?: 0)
                    if (target >= 0) scope.launch { pager.animateScrollToPage(target) }
                },
                onMarkAllRead = { id -> markRead(groups[id ?: 0].orEmpty()) },
                onEditFolder = edit, space = space,
            )
        }
        HorizontalPager(state = pager, modifier = Modifier.fillMaxSize(), key = { order[it] },
            userScrollEnabled = !selecting) { index ->
            val id = order[index]
            content(definitions[id], groups[id].orEmpty(), space.below(PaddingValues(vertical = 8.dp)))
        }
    }
}

@Composable
internal fun ChatFoldersScreen(
    folders: MainFolders, supported: Boolean, busy: Boolean, back: () -> Unit,
    edit: (MainFolder, Long) -> Unit, save: (MainFolders) -> Unit,
) {
    var pendingDelete by rememberSaveable { mutableStateOf<Int?>(null) }
    val listState = rememberLazyListState()
    val reorder = rememberListReorderState(listState, folders.order, { id -> id }) {
        if (!busy && it != folders.order) save(folders.reorder(it))
    }
    fun create(icon: String = "Folder", title: String = "", unread: Boolean = false) {
        val id = generateSequence { kotlin.random.Random.nextInt(1, Int.MAX_VALUE) }
            .first { candidate -> folders.folders.none { it.id == candidate } }
        edit(MainFolder(id, title, icon, hideRead = unread), folders.revision)
    }
    Column(Modifier.fillMaxSize()) {
        FolderTitle("Папки чатов", back)
        if (!supported) {
            EmptyState("Папки недоступны", "Для синхронизации папок нужен сервер MAIN 0.3.11.")
            return
        }
        LazyColumn(state = listState, contentPadding = PaddingValues(12.dp),
            verticalArrangement = Arrangement.spacedBy(ListItemDefaults.SegmentedGap)) {
            itemsIndexed(reorder.order, key = { _, id -> id }) { index, id ->
                val folder = folders.folders.firstOrNull { it.id == id }
                val dragged = reorder.draggedId == id
                val shapes = ListItemDefaults.segmentedShapes(index, reorder.order.size)
                val color = folder?.color?.takeIf { it >= 0 }?.let { Color(VividAvatarArgb[it * 2]) }
                ListItem(
                    onClick = { if (!busy && folder != null) edit(folder, folders.revision) },
                    enabled = !busy,
                    shapes = if (dragged) shapes.copy(shape = shapes.draggedShape) else shapes,
                    modifier = Modifier.zIndex(if (dragged) 1f else 0f)
                        .graphicsLayer { translationY = if (dragged) reorder.offset else 0f }
                        .then(if (busy) Modifier else Modifier.dragAfterLongPress(reorder, id))
                        .semantics {
                            customActions = buildList {
                                if (!busy && index > 0) add(CustomAccessibilityAction("Выше") { save(folders.move(id,-1)); true })
                                if (!busy && index < folders.order.lastIndex)
                                    add(CustomAccessibilityAction("Ниже") { save(folders.move(id,1)); true })
                            }
                        },
                    leadingContent = { Icon(painterResource(folderIconDrawable(folder?.icon ?: "All")), null,
                        tint = color ?: MaterialTheme.colorScheme.onSurfaceVariant) },
                    trailingContent = {
                        Row {
                            Box((if (busy) Modifier else Modifier.dragHandle(reorder,id)).minimumInteractiveComponentSize(),
                                contentAlignment = Alignment.Center) {
                                Icon(painterResource(R.drawable.ic_drag_indicator), "Переместить папку")
                            }
                            if (id > 0) IconButton({ pendingDelete = id }, enabled = !busy) {
                                Icon(Icons.Default.Delete, "Удалить папку")
                            }
                        }
                    },
                    content = { Text(folder?.title ?: "Все чаты", maxLines = 1, overflow = TextOverflow.Ellipsis) },
                )
            }
            item {
                if (folders.folders.size < 20) Column(Modifier.padding(vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    FilledTonalButton({ create() }, enabled = !busy) {
                        Icon(Icons.Default.Add, null)
                        Spacer(Modifier.width(8.dp))
                        Text("Создать папку")
                    }
                    if (folders.folders.none { it.hideRead && it.includeAll }) {
                        OutlinedButton({ create("Unread", "Непрочитано", unread = true) }, enabled = !busy) {
                            Text("Добавить «Непрочитано»")
                        }
                    }
                }
            }
            item {
                Text("Вкладки папок", Modifier.padding(start = 16.dp, top = 14.dp), style = MaterialTheme.typography.titleSmallEmphasized)
                Row(Modifier.padding(horizontal = 10.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    listOf("text" to "Название", "icon_text" to "Значок и имя", "icon" to "Значок").forEach { (style, title) ->
                        FilterChip(selected = style == folders.style, onClick = { save(folders.copy(style = style)) },
                            enabled = !busy, label = { Text(title) })
                    }
                }
                FolderSwitch("Счётчики непрочитанного", folders.counters, !busy) { save(folders.copy(counters = it)) }
                FolderSwitch("Кнопка «Изменить папки»", folders.editButton, !busy) { save(folders.copy(editButton = it)) }
            }
        }
    }
    pendingDelete?.let { id ->
        AlertDialog(onDismissRequest = { pendingDelete = null }, title = { Text("Удалить папку?") },
            text = { Text("Чаты останутся в списке.") },
            dismissButton = { TextButton({ pendingDelete = null }) { Text("Отмена") } },
            confirmButton = { TextButton({ pendingDelete = null; save(folders.remove(id)) }, enabled = !busy) { Text("Удалить") } })
    }
}

@Composable
internal fun ChatFolderEditor(
    folder: MainFolder, chats: List<Conversation>, busy: Boolean, back: () -> Unit,
    change: (MainFolder) -> Unit, save: () -> Unit,
) {
    var picker by rememberSaveable { mutableStateOf("") }
    val folderIcons = listOf("Folder", "Unread", "Personal", "Work", "Favorite", "Study", "Games", "Travel")
    val colorNames = listOf("Оранжевый", "Красный", "Бирюзовый", "Синий", "Сиреневый", "Золотой", "Серый")
    val selectedIds = when (picker) {
        "Показывать" -> folder.included
        "Исключить" -> folder.excluded
        else -> folder.pinned
    }
    Column(Modifier.fillMaxSize()) {
        FolderTitle("Папка чатов", back) { TextButton(save, enabled = !busy && folder.valid) { Text("Сохранить") } }
        LazyColumn(contentPadding = PaddingValues(horizontal = 12.dp, vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            item {
                OutlinedTextField(folder.title, { next ->
                    if (next.codePointCount(0, next.length) <= 12) change(folder.copy(title = next))
                }, Modifier.fillMaxWidth(), label = { Text("Название папки") }, singleLine = true,
                    supportingText = { Text("${folder.title.codePointCount(0, folder.title.length)}/12") })
                RynetRow("Значок", leading = { Icon(painterResource(folderIconDrawable(folder.icon)), null) },
                    onClick = { picker = "Значок" })
                RynetRow("Цвет папки", if (folder.color >= 0) colorNames[folder.color] else "По умолчанию",
                    onClick = { picker = "Цвет папки" })
                FolderSwitch("Все личные чаты", folder.includeAll, !busy) { change(folder.copy(includeAll = it)) }
                FolderSwitch("Скрыть прочитанные", folder.hideRead, !busy) { change(folder.copy(hideRead = it)) }
                FolderSwitch("Скрыть архивные", folder.hideArchived, !busy) { change(folder.copy(hideArchived = it)) }
                listOf("Показывать" to folder.included, "Исключить" to folder.excluded, "Закрепить" to folder.pinned)
                    .forEach { (label, ids) -> RynetRow(label, ids.size.toString(), onClick = { picker = label }) }
            }
        }
    }
    if (picker.isNotEmpty()) ModalBottomSheet(onDismissRequest = { picker = "" }) {
        Text(picker, Modifier.padding(horizontal = 16.dp, vertical = 8.dp), style = MaterialTheme.typography.titleLargeEmphasized)
        LazyColumn(Modifier.heightIn(max = 400.dp), contentPadding = PaddingValues(bottom = 20.dp)) {
            when (picker) {
                "Значок" -> items(folderIcons) { icon ->
                    val label = when (icon) {
                        "Unread" -> "Непрочитанные"; "Personal" -> "Личные"; "Work" -> "Работа"; "Favorite" -> "Избранное"
                        "Study" -> "Учёба"; "Games" -> "Игры"; "Travel" -> "Путешествия"; else -> "Папка"
                    }
                    ListItem(onClick = { change(folder.copy(icon = icon)); picker = "" }, shapes = ListItemDefaults.shapes(),
                        leadingContent = { Icon(painterResource(folderIconDrawable(icon)), null) }, content = { Text(label) })
                }
                "Цвет папки" -> items((-1..6).toList()) { color ->
                    ListItem(onClick = { change(folder.copy(color = color)); picker = "" }, shapes = ListItemDefaults.shapes(),
                        leadingContent = { Badge(containerColor = if (color < 0) MaterialTheme.colorScheme.outline else Color(VividAvatarArgb[color * 2])) },
                        content = { Text(if (color < 0) "По умолчанию" else colorNames[color]) })
                }
                else -> {
                    val known = chats.filter { it.profileId > 0 }.distinctBy { it.profileId }
                    if (known.isEmpty()) item { Text("Нет доступных чатов", Modifier.padding(16.dp)) }
                    items(known, key = { it.profileId }) { chat ->
                        val checked = chat.profileId in selectedIds
                        fun flip() {
                            val next = if (checked) selectedIds - chat.profileId else selectedIds + chat.profileId
                            change(when (picker) {
                                "Показывать" -> folder.copy(included = next)
                                "Исключить" -> folder.copy(excluded = next)
                                else -> folder.copy(pinned = next)
                            })
                        }
                        ListItem(onClick = ::flip, enabled = checked || selectedIds.size < 200, shapes = ListItemDefaults.shapes(),
                            trailingContent = { Checkbox(checked, onCheckedChange = null) },
                            content = { Text(chat.contact?.title ?: "@${chat.username}") })
                    }
                }
            }
        }
    }
}

@Composable private fun FolderTitle(label: String, back: () -> Unit, actions: @Composable RowScope.() -> Unit = {}) {
    TopAppBar(title = { Text(label, style = MaterialTheme.typography.titleLargeEmphasized) },
        navigationIcon = { IconButton(back) { Icon(Icons.AutoMirrored.Filled.ArrowBack, "Назад") } }, actions = actions,
        windowInsets = WindowInsets(0, 0, 0, 0))
}

@Composable private fun FolderSwitch(label: String, checked: Boolean, enabled: Boolean, onChange: (Boolean) -> Unit) {
    ListItem(onClick = { onChange(!checked) }, enabled = enabled, shapes = ListItemDefaults.shapes(),
        trailingContent = { Switch(checked, onCheckedChange = null, enabled = enabled) }, content = { Text(label) })
}
