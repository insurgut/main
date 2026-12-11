package dev.lisurgut.main3

import android.graphics.Bitmap
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.Send
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp

@Composable
internal fun ConversationScreen(history: List<Message>, draft: String, changed: (String) -> Unit, busy: Boolean,
    title: String, avatar: Bitmap?, status: String, back: () -> Unit, pick: (String) -> Unit,
    preview: (Message) -> Unit, send: () -> Unit, edit: (Message) -> Unit, remove: (Message) -> Unit) {
    val colors = MaterialTheme.colorScheme
    val dark = isSystemInDarkTheme()
    val frame = if (dark) Color(0xff15121a) else colors.surface
    val panel = if (dark) Color(0xff100c12) else colors.surfaceContainerLow
    val capsule = if (dark) Color(0xff28242e) else colors.surfaceContainerHigh
    val action = if (dark) Color(0xff3d374c) else colors.primaryContainer
    var menu by remember { mutableStateOf("") }
    Surface(color = frame, modifier = Modifier.fillMaxSize()) {
        Column(Modifier.fillMaxSize().imePadding()) {
            Row(Modifier.fillMaxWidth().padding(start=11.dp,end=11.dp,top=24.dp).height(62.dp),
                horizontalArrangement=Arrangement.spacedBy(10.dp), verticalAlignment=Alignment.CenterVertically) {
                FilledIconButton(onClick=back,modifier=Modifier.size(38.dp),
                    colors=IconButtonDefaults.filledIconButtonColors(containerColor=capsule,contentColor=colors.onSurfaceVariant)) {
                    Icon(Icons.AutoMirrored.Filled.ArrowBack,"Назад")
                }
                RynetAvatar(title,avatar,44)
                Column(Modifier.weight(1f)) {
                    Text(title,style=MaterialTheme.typography.titleMedium,maxLines=1)
                    Text(status,style=MaterialTheme.typography.bodySmall,color=colors.onSurfaceVariant,maxLines=1)
                }
                FilledIconButton(onClick={menu="profile"},modifier=Modifier.size(38.dp),
                    colors=IconButtonDefaults.filledIconButtonColors(containerColor=capsule,contentColor=colors.onSurfaceVariant)) {
                    Icon(Icons.Default.KeyboardArrowDown,"Профиль")
                }
            }
            Surface(Modifier.weight(1f).fillMaxWidth(),RoundedCornerShape(topStart=28.dp,topEnd=28.dp),color=panel) {
                LazyColumn(reverseLayout=true,contentPadding=PaddingValues(12.dp),verticalArrangement=Arrangement.spacedBy(6.dp)) {
                    items(history.asReversed(),key={it.id}) { message ->
                        Row(Modifier.fillMaxWidth(),horizontalArrangement=if(message.mine) Arrangement.End else Arrangement.Start) {
                            Surface(shape=RoundedCornerShape(18.dp),color=if(message.mine) colors.primaryContainer else capsule,
                                modifier=Modifier.widthIn(max=300.dp)) {
                                Column(Modifier.padding(10.dp)) {
                                    if(message.media != null) {
                                        val mime=message.media.optString("mime")
                                        val label=when {
                                            mime=="image/gif" -> "GIF"
                                            mime.startsWith("image/") -> "Фото"
                                            mime.startsWith("video/") -> "Видео"
                                            else -> "Аудио"
                                        }
                                        FilledTonalButton(onClick={preview(message)},enabled=!message.pending && !busy) { Text(label) }
                                    } else Text(message.text)
                                    Row(verticalAlignment=Alignment.CenterVertically) {
                                        Text(time(message.time),style=MaterialTheme.typography.labelSmall)
                                        if(message.mine && !message.pending) Box {
                                            IconButton(onClick={menu=message.id}) { Icon(Icons.Default.MoreVert,"Действия") }
                                            DropdownMenu(menu==message.id,{menu=""}) {
                                                if(message.media==null) DropdownMenuItem(text={Text("Изменить")},onClick={menu="";edit(message)})
                                                DropdownMenuItem(text={Text("Удалить")},onClick={menu="";remove(message)})
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
            Row(Modifier.fillMaxWidth().padding(start=7.dp,end=7.dp,top=7.dp,bottom=5.dp),
                horizontalArrangement=Arrangement.spacedBy(7.dp),verticalAlignment=Alignment.CenterVertically) {
                TextField(draft,changed,Modifier.weight(1f),shape=CircleShape,maxLines=4,
                    placeholder={ Text("Введите сообщение",maxLines=1) },
                    leadingIcon={ Box {
                        IconButton(onClick={menu="attach"},enabled=!busy) { Icon(Icons.Default.AddCircle,"Добавить медиа") }
                        DropdownMenu(menu=="attach",{menu=""}) {
                            DropdownMenuItem(text={Text("Фото и GIF")},onClick={menu="";pick("image/*")})
                            DropdownMenuItem(text={Text("Видео")},onClick={menu="";pick("video/*")})
                            DropdownMenuItem(text={Text("Аудио")},onClick={menu="";pick("audio/*")})
                        }
                    }},
                    trailingIcon={ Row {
                        IconButton(onClick={menu="emoji"}) { Icon(Icons.Default.Face,"Эмодзи") }
                        TextButton(onClick={pick("image/gif")},enabled=!busy,contentPadding=PaddingValues(0.dp)) { Text("GIF") }
                    }},
                    colors=TextFieldDefaults.colors(focusedContainerColor=capsule,unfocusedContainerColor=capsule,
                        focusedIndicatorColor=Color.Transparent,unfocusedIndicatorColor=Color.Transparent))
                FilledIconButton(onClick={if(draft.isNotBlank()) send() else pick("record")},enabled=!busy,modifier=Modifier.size(52.dp),
                    colors=IconButtonDefaults.filledIconButtonColors(containerColor=action,contentColor=colors.onSurface)) {
                    if(draft.isNotBlank()) Icon(Icons.AutoMirrored.Filled.Send,"Отправить") else Text("▂▅▇▅▂")
                }
            }
        }
    }
    if(menu=="emoji" || menu=="profile") AlertDialog(onDismissRequest={menu=""},title={Text(if(menu=="emoji") "Эмодзи" else title)},
        text={
            if(menu=="emoji") Row { listOf("😀","😂","❤️","👍","🔥").forEach { emoji ->
                IconButton(onClick={changed(draft+emoji);menu=""}) { Text(emoji) }
            } } else Text(status)
        },confirmButton={TextButton(onClick={menu=""}) { Text("Закрыть") }})
}
