package dev.lisurgut.main3

import android.graphics.Bitmap
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.grid.*
import androidx.compose.foundation.lazy.rememberLazyListState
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
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.*
import kotlinx.coroutines.launch

private val emoji=listOf("😀","😃","😄","😁","😆","😅","😂","🤣","😊","😇","🙂","🙃","😉","😍","🥰","😘","😋","😛","😜","🤪","🤨","🧐","🤓","😎","🤩","🥳","😏","😒","😞","😔","😟","😕","🙁","☹️","😣","😖","😫","😩","🥺","😢","😭","😤","😠","😡","🤬","🤯","😳","🥵","🥶","😱","😨","😰","🤗","🤔","🫣","🤭","🫡","🤫","🫠","😶","😐","😬","🙄","😮","😲","😴","👋","🤚","✋","👌","✌️","🤞","🤟","🤘","🤙","👍","👎","✊","👏","🙌","🫶","🤝","🙏","💪","🫂","👀","❤️","🩷","🧡","💛","💚","💙","🩵","💜","🖤","🤍","💔","💕","💞","💓","💗","💖","💘","💋","🌹","✨","⭐","🔥","💥","🎉","🐱","🐶","🦊","🐻","🐼","🐸","🌈","☀️","🌙","⚡","❄️","🍓","🍒","🍉","🍕","🍔","☕","⚽","🎮","🎧","🚗","✈️","🚀","📱","💻","📷","🎁","✅","❌","❗","❓","💯")

@OptIn(ExperimentalMaterial3Api::class)
@Composable internal fun ConversationScreen(history:List<Message>,draft:String,changed:(String)->Unit,busy:Boolean,peer:String,title:String,avatar:Bitmap?,status:String,back:()->Unit,profile:()->Unit,pick:(String)->Unit,thumbnail:suspend(Message)->Bitmap?,preview:(Message)->Unit,send:()->Unit,edit:(Message)->Unit,remove:(Message)->Unit){
 val c=MaterialTheme.colorScheme;val state=rememberLazyListState();val scope=rememberCoroutineScope();var sheet by remember{mutableStateOf("")};var itemMenu by remember{mutableStateOf("")};var searching by rememberSaveable{mutableStateOf(false)};var query by rememberSaveable{mutableStateOf("")};val shown=if(searching&&query.isNotBlank())history.filter{it.text.contains(query,true)||it.media?.optString("name")?.contains(query,true)==true}else history
 LaunchedEffect(history.size,searching){if(!searching&&history.isNotEmpty())state.scrollToItem(history.lastIndex)}
 Column(Modifier.fillMaxSize().imePadding()){
  if(searching)TextField(query,{query=it},Modifier.fillMaxWidth().padding(12.dp),placeholder={Text("Поиск сообщений")},leadingIcon={IconButton({searching=false;query=""}){Icon(Icons.AutoMirrored.Filled.ArrowBack,"Назад")}},trailingIcon={if(query.isNotEmpty())IconButton({query=""}){Icon(Icons.Default.Close,"Очистить")}},shape=CircleShape,singleLine=true,colors=TextFieldDefaults.colors(focusedIndicatorColor=Color.Transparent,unfocusedIndicatorColor=Color.Transparent))
  else Row(Modifier.fillMaxWidth().padding(horizontal=12.dp,vertical=8.dp).height(56.dp),verticalAlignment=Alignment.CenterVertically,horizontalArrangement=Arrangement.spacedBy(8.dp)){
   FilledIconButton(back,Modifier.size(48.dp),colors=IconButtonDefaults.filledIconButtonColors(c.surfaceContainerHigh,c.onSurfaceVariant)){Icon(Icons.AutoMirrored.Filled.ArrowBack,"Назад")}
   Surface(onClick=profile,modifier=Modifier.weight(1f),shape=RoundedCornerShape(18.dp),color=Color.Transparent){Row(Modifier.fillMaxSize().padding(horizontal=4.dp),verticalAlignment=Alignment.CenterVertically,horizontalArrangement=Arrangement.spacedBy(10.dp)){RynetAvatar(title,avatar,44);Column{Text(title,style=MaterialTheme.typography.titleMedium,maxLines=1);Text(status,style=MaterialTheme.typography.bodySmall,color=c.onSurfaceVariant,maxLines=1)}}}
   FilledIconButton({sheet="actions"},Modifier.size(48.dp),colors=IconButtonDefaults.filledIconButtonColors(c.surfaceContainerHigh,c.onSurfaceVariant)){Icon(Icons.Default.MoreVert,"Действия")}
  }
  Surface(Modifier.weight(1f).fillMaxWidth(),RoundedCornerShape(topStart=28.dp,topEnd=28.dp),c.surfaceContainerLowest){if(shown.isEmpty())Box(Modifier.fillMaxSize(),contentAlignment=Alignment.Center){Text(if(searching)"Ничего не найдено" else "Напиши первое сообщение",color=c.onSurfaceVariant)}else LazyColumn(state=state,contentPadding=PaddingValues(10.dp),verticalArrangement=Arrangement.spacedBy(4.dp)){items(shown,key={it.id}){m->Row(Modifier.fillMaxWidth(),horizontalArrangement=if(m.mine)Arrangement.End else Arrangement.Start){Surface(Modifier.widthIn(max=292.dp),RoundedCornerShape(16.dp),if(m.mine)c.primaryContainer else c.surfaceContainerHigh){Column(Modifier.padding(8.dp)){
   m.media?.let{media->val mime=media.optString("mime");if(mime.startsWith("image/")){val bmp by produceState<Bitmap?>(null,m.id){value=runCatching{thumbnail(m)}.getOrNull()};Surface(onClick={if(!m.pending&&!busy)preview(m)},shape=RoundedCornerShape(12.dp),color=c.surfaceContainer,modifier=Modifier.fillMaxWidth().heightIn(min=112.dp,max=310.dp)){if(bmp==null)Box(Modifier.height(150.dp),contentAlignment=Alignment.Center){CircularProgressIndicator(Modifier.size(28.dp))}else Image(bmp!!.asImageBitmap(),media.optString("name"),Modifier.fillMaxWidth(),contentScale=ContentScale.FillWidth)}}else Surface(onClick={preview(m)},shape=RoundedCornerShape(12.dp),color=c.surfaceContainer){Row(Modifier.padding(10.dp),verticalAlignment=Alignment.CenterVertically){Icon(Icons.AutoMirrored.Filled.InsertDriveFile,null,tint=c.primary);Spacer(Modifier.width(8.dp));Column(Modifier.weight(1f)){Text(media.optString("name","Файл"),maxLines=2,overflow=TextOverflow.Ellipsis);Text(media.optString("mime"),style=MaterialTheme.typography.labelSmall,color=c.onSurfaceVariant)}}};Spacer(Modifier.height(4.dp))}
   if(m.media==null)Text(m.text);Row(Modifier.align(Alignment.End),verticalAlignment=Alignment.CenterVertically){if(m.edited)Text("изм. ",style=MaterialTheme.typography.labelSmall,color=c.onSurfaceVariant);Text(if(m.pending)"отправка" else time(m.time),style=MaterialTheme.typography.labelSmall,color=c.onSurfaceVariant);if(m.mine&&!m.pending)Box{IconButton({itemMenu=m.id},Modifier.size(32.dp)){Icon(Icons.Default.MoreVert,"Действия",Modifier.size(18.dp))};DropdownMenu(itemMenu==m.id,{itemMenu=""}){if(m.media==null)DropdownMenuItem({Text("Изменить")},{itemMenu="";edit(m)},leadingIcon={Icon(Icons.Default.Edit,null)});DropdownMenuItem({Text("Удалить")},{itemMenu="";remove(m)},leadingIcon={Icon(Icons.Default.Delete,null)})}}}
  }}}}}}
  Row(Modifier.fillMaxWidth().padding(8.dp),horizontalArrangement=Arrangement.spacedBy(8.dp),verticalAlignment=Alignment.Bottom){TextField(draft,changed,Modifier.weight(1f),shape=RoundedCornerShape(24.dp),maxLines=5,placeholder={Text("Введите сообщение")},leadingIcon={IconButton({sheet="attach"}){Icon(Icons.Default.AttachFile,"Вложение")}},trailingIcon={Row{IconButton({sheet="emoji"}){Icon(Icons.Default.EmojiEmotions,"Эмодзи")};TextButton({pick("image/gif")}){Text("GIF")}}},colors=TextFieldDefaults.colors(focusedIndicatorColor=Color.Transparent,unfocusedIndicatorColor=Color.Transparent,focusedContainerColor=c.surfaceContainerHigh,unfocusedContainerColor=c.surfaceContainerHigh));FilledIconButton({if(draft.isNotBlank())send()else pick("record")},Modifier.size(56.dp),enabled=!busy,colors=IconButtonDefaults.filledIconButtonColors(c.primaryContainer,c.onPrimaryContainer)){Icon(if(draft.isNotBlank())Icons.AutoMirrored.Filled.Send else Icons.Default.Mic,if(draft.isNotBlank())"Отправить" else "Голосовое")}}
 }
 if(sheet.isNotEmpty())ModalBottomSheet({sheet=""}){when(sheet){"actions"->Column(Modifier.padding(16.dp)){Text("Действия",style=MaterialTheme.typography.titleLarge,modifier=Modifier.padding(8.dp));RynetSection{RynetRow("Посмотреть профиль",leading={Icon(Icons.Default.Person,null)},onClick={sheet="";profile()});RynetRow("Поиск сообщений",leading={Icon(Icons.Default.Search,null)},onClick={sheet="";searching=true});RynetRow("В начало",leading={Icon(Icons.Default.VerticalAlignTop,null)},onClick={sheet="";if(history.isNotEmpty())scope.launch{state.animateScrollToItem(0)}})}};"attach"->Column(Modifier.padding(16.dp)){Text("Прикрепить",style=MaterialTheme.typography.titleLarge,modifier=Modifier.padding(8.dp));RynetSection{RynetRow("Фото или GIF",leading={Icon(Icons.Default.Image,null)},onClick={sheet="";pick("image/*")});RynetRow("Любой файл",leading={Icon(Icons.Default.AttachFile,null)},onClick={sheet="";pick("*/*")});RynetRow("Видео",leading={Icon(Icons.Default.Videocam,null)},onClick={sheet="";pick("video/*")});RynetRow("Аудио",leading={Icon(Icons.Default.AudioFile,null)},onClick={sheet="";pick("audio/*")})}};"emoji"->Column(Modifier.fillMaxWidth().height(480.dp)){Text("Эмодзи",style=MaterialTheme.typography.titleLarge,modifier=Modifier.padding(20.dp));LazyVerticalGrid(GridCells.Adaptive(44.dp),Modifier.weight(1f),contentPadding=PaddingValues(10.dp)){items(emoji){e->Box(Modifier.size(44.dp).clip(CircleShape).clickable{changed(draft+e)},contentAlignment=Alignment.Center){Text(e,fontSize=25.sp)}}}}};Spacer(Modifier.height(16.dp))}
}
