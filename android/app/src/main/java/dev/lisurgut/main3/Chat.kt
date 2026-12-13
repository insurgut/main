package dev.lisurgut.main3

import android.content.*
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.icu.text.BreakIterator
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
import androidx.compose.ui.unit.*
import androidx.compose.ui.window.Dialog
import kotlinx.coroutines.*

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

@OptIn(ExperimentalMaterial3Api::class,ExperimentalFoundationApi::class,ExperimentalComposeUiApi::class)
@Composable internal fun ConversationScreen(history:List<Message>,draft:String,changed:(String)->Unit,busy:Boolean,peer:String,title:String,avatar:Bitmap?,status:String,back:()->Unit,profile:()->Unit,pick:(String)->Unit,attachment:Uri?,attachmentChanged:(Uri?)->Unit,thumbnail:suspend(Message)->Bitmap?,preview:(Message)->Unit,send:()->Unit,edit:(Message)->Unit,remove:(Message)->Unit){
 val c=MaterialTheme.colorScheme;val context=LocalContext.current;val keyboard=LocalSoftwareKeyboardController.current;val focus=LocalFocusManager.current;val inputFocus=remember{FocusRequester()};val list=rememberLazyListState();val scope=rememberCoroutineScope();var panel by rememberSaveable{mutableStateOf("")};var menu by remember{mutableStateOf<Message?>(null)};var selected by remember{mutableStateOf(setOf<String>())};var searching by rememberSaveable{mutableStateOf(false)};var query by rememberSaveable{mutableStateOf("")};var category by rememberSaveable{mutableStateOf("Смайлы")};val reactions=remember{mutableStateMapOf<String,String>()};val pins=remember{mutableStateMapOf<String,Boolean>()}
 val shown=if(searching&&query.isNotBlank())history.filter{it.text.contains(query,true)}else history
 LaunchedEffect(history.size,searching){if(!searching&&history.isNotEmpty())list.scrollToItem(history.lastIndex)}
 Column(Modifier.fillMaxSize().imePadding()){
  if(selected.isNotEmpty())SelectionHeader(selected.size,{selected=emptySet()},{selected.forEach{id->history.find{it.id==id&&it.mine}?.let(remove)};selected=emptySet()})
  else if(searching)TextField(query,{query=it},Modifier.fillMaxWidth().padding(12.dp),placeholder={Text("Поиск сообщений")},leadingIcon={IconButton({searching=false}){Icon(Icons.AutoMirrored.Filled.ArrowBack,"Назад")}},shape=CircleShape,singleLine=true)
  else ChatHeader(title,avatar,status,back,profile){panel=if(panel=="actions")"" else "actions"}
  Surface(Modifier.weight(1f).fillMaxWidth(),RoundedCornerShape(topStart=28.dp,topEnd=28.dp),c.surfaceContainerLowest){
   if(shown.isEmpty())Box(Modifier.fillMaxSize(),contentAlignment=Alignment.Center){Text("Напиши первое сообщение",color=c.onSurfaceVariant)}else LazyColumn(state=list,contentPadding=PaddingValues(10.dp),verticalArrangement=Arrangement.spacedBy(4.dp)){items(shown,key={it.id}){m->MessageLine(m,m.id in selected,pins[m.id]==true,reactions[m.id],thumbnail,preview,{if(selected.isNotEmpty())selected=if(m.id in selected)selected-m.id else selected+m.id},{menu=m})}}
  }
  if(selected.isEmpty()){
   attachment?.let{AttachmentDraft(it){attachmentChanged(null)}}
   Composer(draft,changed,busy,attachment!=null,panel=="emoji",inputFocus,{keyboard?.hide();focus.clearFocus();panel=if(panel=="attach")"" else "attach"},{if(panel=="emoji"){panel="";inputFocus.requestFocus();keyboard?.show()}else{keyboard?.hide();focus.clearFocus();panel="emoji"}},{panel=""},{pick("image/gif")},send){pick("record")}
   AnimatedVisibility(panel.isNotEmpty(),enter=expandVertically(spring())+fadeIn(),exit=shrinkVertically(spring())+fadeOut()){
    when(panel){"emoji"->EmojiPanel(category,{category=it},{changed(draft+it)},{if(draft.isNotEmpty())changed(draft.substring(0,BreakIterator.getCharacterInstance().apply{setText(draft);last()}.previous().coerceAtLeast(0)))});"attach"->AttachPanel{panel="";pick(it)};"actions"->ActionPanel({panel="";profile()},{panel="";searching=true},{panel="";scope.launch{if(history.isNotEmpty())list.animateScrollToItem(0)}});else->Spacer(Modifier.height(1.dp))}
   }
  }
  Spacer(
   Modifier.fillMaxWidth()
    .background(if(panel=="emoji"&&selected.isEmpty())c.surfaceContainer else c.surface)
    .windowInsetsBottomHeight(WindowInsets.navigationBars)
  )
 }
 menu?.let{m->MessageMenu(m,{menu=null},{reactions[m.id]=it;menu=null},{changed("↩ ${m.text.take(80)}\n$draft");menu=null},{(context.getSystemService(Context.CLIPBOARD_SERVICE)as ClipboardManager).setPrimaryClip(ClipData.newPlainText("Сообщение",m.text));menu=null},{context.startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT,m.text),"Переслать"));menu=null},{pins[m.id]=pins[m.id]!=true;menu=null},{edit(m);menu=null},{remove(m);menu=null},{selected=setOf(m.id);menu=null})}
}

@Composable private fun ChatHeader(title:String,avatar:Bitmap?,status:String,back:()->Unit,profile:()->Unit,more:()->Unit){val c=MaterialTheme.colorScheme;Row(Modifier.fillMaxWidth().padding(horizontal=12.dp,vertical=8.dp).height(56.dp),verticalAlignment=Alignment.CenterVertically,horizontalArrangement=Arrangement.spacedBy(8.dp)){FilledIconButton(back,Modifier.size(48.dp),colors=IconButtonDefaults.filledIconButtonColors(c.surfaceContainerHigh,c.onSurfaceVariant)){Icon(Icons.AutoMirrored.Filled.ArrowBack,"Назад")};Surface(onClick=profile,modifier=Modifier.weight(1f),shape=RoundedCornerShape(18.dp),color=Color.Transparent){Row(Modifier.fillMaxSize().padding(horizontal=4.dp),verticalAlignment=Alignment.CenterVertically,horizontalArrangement=Arrangement.spacedBy(10.dp)){RynetAvatar(title,avatar,44);Column{Text(title,style=MaterialTheme.typography.titleMedium,maxLines=1);Text(status,style=MaterialTheme.typography.bodySmall,color=c.onSurfaceVariant,maxLines=1)}}};FilledIconButton(more,Modifier.size(48.dp),colors=IconButtonDefaults.filledIconButtonColors(c.surfaceContainerHigh,c.onSurfaceVariant)){Icon(Icons.Default.KeyboardArrowDown,"Действия")}}}
@Composable private fun SelectionHeader(count:Int,close:()->Unit,delete:()->Unit){Row(Modifier.fillMaxWidth().padding(12.dp).height(52.dp),verticalAlignment=Alignment.CenterVertically){FilledIconButton(close){Icon(Icons.Default.Close,"Закрыть")};Text(count.toString(),Modifier.weight(1f).padding(start=12.dp),style=MaterialTheme.typography.titleLarge);FilledIconButton({},colors=IconButtonDefaults.filledIconButtonColors(MaterialTheme.colorScheme.surfaceContainerHigh)){Icon(Icons.AutoMirrored.Filled.Reply,"Ответить")};Spacer(Modifier.width(4.dp));FilledIconButton(delete,colors=IconButtonDefaults.filledIconButtonColors(MaterialTheme.colorScheme.errorContainer,MaterialTheme.colorScheme.onErrorContainer)){Icon(Icons.Default.Delete,"Удалить")}}}

@OptIn(ExperimentalFoundationApi::class)
@Composable private fun MessageLine(m:Message,selected:Boolean,pinned:Boolean,reaction:String?,thumbnail:suspend(Message)->Bitmap?,preview:(Message)->Unit,click:()->Unit,long:()->Unit){val c=MaterialTheme.colorScheme;Row(Modifier.fillMaxWidth().background(if(selected)c.surfaceContainerHigh else Color.Transparent,RoundedCornerShape(20.dp)).padding(horizontal=if(selected)8.dp else 0.dp),horizontalArrangement=if(m.mine)Arrangement.End else Arrangement.Start,verticalAlignment=Alignment.CenterVertically){if(selected)Icon(Icons.Default.CheckBox,null,tint=c.primary);Box{Surface(Modifier.widthIn(max=292.dp).combinedClickable(onClick=click,onLongClick=long),RoundedCornerShape(18.dp),if(m.mine)c.primaryContainer else c.surfaceContainerHigh){Column(Modifier.padding(8.dp)){m.media?.let{media->if(media.optString("mime").startsWith("image/")){val bmp by produceState<Bitmap?>(null,m.id){value=runCatching{thumbnail(m)}.getOrNull()};Surface(onClick={if(!m.pending)preview(m)},shape=RoundedCornerShape(14.dp),color=c.surfaceContainer,modifier=Modifier.fillMaxWidth().heightIn(min=112.dp,max=310.dp)){if(bmp==null)Box(Modifier.height(150.dp),contentAlignment=Alignment.Center){CircularProgressIndicator(Modifier.size(28.dp))}else Image(bmp!!.asImageBitmap(),null,Modifier.fillMaxWidth(),contentScale=ContentScale.FillWidth)}}else FileCard(media.optString("name","Файл"),media.optString("mime")){preview(m)}};if(m.text.isNotBlank()&&m.text!="Медиа")Text(m.text,Modifier.padding(horizontal=3.dp,vertical=2.dp));Row(Modifier.align(Alignment.End),verticalAlignment=Alignment.CenterVertically){if(pinned)Icon(Icons.Default.PushPin,null,Modifier.size(13.dp),c.onSurfaceVariant);if(m.edited)Text("изм. ",style=MaterialTheme.typography.labelSmall,color=c.onSurfaceVariant);Text(if(m.pending)"отправка" else time(m.time),style=MaterialTheme.typography.labelSmall,color=c.onSurfaceVariant);if(m.mine&&!m.pending)Icon(Icons.Default.DoneAll,null,Modifier.size(15.dp),c.onSurfaceVariant)}}};reaction?.let{Surface(Modifier.align(Alignment.BottomEnd).offset(y=14.dp),CircleShape,c.surfaceContainerHighest){Text("$it 1",Modifier.padding(horizontal=9.dp,vertical=3.dp))}}}}}
@Composable private fun FileCard(name:String,mime:String,open:()->Unit){Surface(onClick=open,shape=RoundedCornerShape(14.dp),color=MaterialTheme.colorScheme.surfaceContainer){Row(Modifier.padding(10.dp),verticalAlignment=Alignment.CenterVertically){Icon(Icons.AutoMirrored.Filled.InsertDriveFile,null,tint=MaterialTheme.colorScheme.primary);Spacer(Modifier.width(8.dp));Column(Modifier.weight(1f)){Text(name,maxLines=2,overflow=TextOverflow.Ellipsis);Text(mime,style=MaterialTheme.typography.labelSmall)}}}}

@Composable private fun MessageMenu(m:Message,dismiss:()->Unit,react:(String)->Unit,reply:()->Unit,copy:()->Unit,forward:()->Unit,pin:()->Unit,edit:()->Unit,delete:()->Unit,select:()->Unit){Dialog(onDismissRequest=dismiss){Column(Modifier.width(310.dp),horizontalAlignment=Alignment.Start){Surface(shape=RoundedCornerShape(28.dp),color=MaterialTheme.colorScheme.surfaceContainerHighest,tonalElevation=6.dp,shadowElevation=8.dp){Row(Modifier.padding(5.dp),verticalAlignment=Alignment.CenterVertically){listOf("❤️","👍","👎","🔥","😂").forEach{e->Box(Modifier.size(48.dp).clip(CircleShape).clickable{react(e)},contentAlignment=Alignment.Center){Text(e,fontSize=25.sp)}};Box(Modifier.size(44.dp),contentAlignment=Alignment.Center){Icon(Icons.Default.KeyboardArrowDown,"Ещё")}}};Spacer(Modifier.height(8.dp));Surface(shape=RoundedCornerShape(24.dp),color=MaterialTheme.colorScheme.surfaceContainerHigh,tonalElevation=5.dp,shadowElevation=8.dp){Column(Modifier.padding(vertical=4.dp)){CompactMenuRow("Ответить",Icons.AutoMirrored.Filled.Reply,reply);CompactMenuRow("Копировать",Icons.Default.ContentCopy,copy);CompactMenuRow("Переслать",Icons.AutoMirrored.Filled.Forward,forward);CompactMenuRow("Закрепить",Icons.Default.PushPin,pin);if(m.mine&&m.media==null)CompactMenuRow("Редактировать",Icons.Default.Edit,edit);CompactMenuRow("Выбрать несколько",Icons.Default.CheckBox,select);if(m.mine){HorizontalDivider(Modifier.padding(horizontal=12.dp,vertical=4.dp));CompactMenuRow("Удалить",Icons.Default.Delete,delete,true)}}}}}}
@Composable private fun CompactMenuRow(text:String,icon:ImageVector,click:()->Unit,danger:Boolean=false){val fg=if(danger)MaterialTheme.colorScheme.onErrorContainer else MaterialTheme.colorScheme.onSurface;val bg=if(danger)MaterialTheme.colorScheme.errorContainer else Color.Transparent;Surface(onClick=click,color=bg,contentColor=fg,shape=RoundedCornerShape(14.dp),modifier=Modifier.padding(horizontal=6.dp).fillMaxWidth()){Row(Modifier.height(52.dp).padding(horizontal=14.dp),verticalAlignment=Alignment.CenterVertically){Icon(icon,null,Modifier.size(23.dp));Spacer(Modifier.width(14.dp));Text(text,style=MaterialTheme.typography.bodyLarge)}}}

@Composable private fun AttachmentDraft(uri:Uri,remove:()->Unit){val context=LocalContext.current;val bmp by produceState<Bitmap?>(null,uri){value=withContext(Dispatchers.IO){runCatching{context.contentResolver.openInputStream(uri)?.use{BitmapFactory.decodeStream(it)}}.getOrNull()}};Surface(Modifier.fillMaxWidth().padding(horizontal=10.dp,vertical=4.dp),RoundedCornerShape(22.dp),MaterialTheme.colorScheme.surfaceContainerHigh){Row(Modifier.padding(8.dp),verticalAlignment=Alignment.CenterVertically){if(bmp!=null)Image(bmp!!.asImageBitmap(),null,Modifier.size(64.dp).clip(RoundedCornerShape(14.dp)),contentScale=ContentScale.Crop)else Icon(Icons.AutoMirrored.Filled.InsertDriveFile,null,Modifier.size(48.dp));Spacer(Modifier.width(10.dp));Text(uri.lastPathSegment?:"Вложение",Modifier.weight(1f),maxLines=2,overflow=TextOverflow.Ellipsis);IconButton(remove){Icon(Icons.Default.Close,"Убрать")}}}}
@Composable private fun Composer(draft:String,changed:(String)->Unit,busy:Boolean,hasAttachment:Boolean,emojiOpen:Boolean,focusRequester:FocusRequester,plus:()->Unit,emoji:()->Unit,focused:()->Unit,gif:()->Unit,send:()->Unit,voice:()->Unit){val c=MaterialTheme.colorScheme;Row(Modifier.fillMaxWidth().padding(8.dp),horizontalArrangement=Arrangement.spacedBy(8.dp),verticalAlignment=Alignment.Bottom){TextField(draft,changed,Modifier.weight(1f).focusRequester(focusRequester).onFocusChanged{if(it.isFocused)focused()},shape=RoundedCornerShape(28.dp),maxLines=5,placeholder={Text("Введите сообщение")},leadingIcon={IconButton(plus){Icon(Icons.Default.AddCircleOutline,"Вложение")}},trailingIcon={Row{IconButton(emoji){Icon(if(emojiOpen)Icons.Default.Keyboard else Icons.Default.EmojiEmotions,if(emojiOpen)"Обычная клавиатура" else "Эмодзи")};IconButton(gif){Text("GIF",style=MaterialTheme.typography.labelSmall)}}},colors=TextFieldDefaults.colors(focusedIndicatorColor=Color.Transparent,unfocusedIndicatorColor=Color.Transparent,focusedContainerColor=c.surfaceContainerHigh,unfocusedContainerColor=c.surfaceContainerHigh));FilledIconButton(if(draft.isNotBlank()||hasAttachment)send else voice,Modifier.size(56.dp),enabled=!busy,colors=IconButtonDefaults.filledIconButtonColors(c.primaryContainer,c.onPrimaryContainer)){Icon(if(draft.isNotBlank()||hasAttachment)Icons.AutoMirrored.Filled.Send else Icons.Default.Mic,if(draft.isNotBlank()||hasAttachment)"Отправить" else "Голосовое")}}}

@Composable private fun EmojiPanel(category:String,select:(String)->Unit,add:(String)->Unit,remove:()->Unit){Surface(Modifier.fillMaxWidth().height(410.dp),RoundedCornerShape(topStart=28.dp,topEnd=28.dp),MaterialTheme.colorScheme.surfaceContainer){Column{LazyRow(Modifier.padding(10.dp),horizontalArrangement=Arrangement.spacedBy(4.dp)){items(emojiGroups.keys.toList()){name->FilterChip(category==name,{select(name)},{Text(name)})}};Text(category.uppercase(),Modifier.padding(horizontal=20.dp,vertical=6.dp),style=MaterialTheme.typography.labelLarge,color=MaterialTheme.colorScheme.primary);LazyVerticalGrid(GridCells.Fixed(8),Modifier.weight(1f),contentPadding=PaddingValues(10.dp)){items(emojiGroups[category].orEmpty()){e->Box(Modifier.size(42.dp).clip(CircleShape).clickable{add(e)},contentAlignment=Alignment.Center){Text(e,fontSize=25.sp)}}};Row(Modifier.fillMaxWidth().padding(10.dp),horizontalArrangement=Arrangement.End){FilledTonalIconButton(remove){Icon(Icons.Default.Backspace,"Удалить")}}}}}
@Composable private fun AttachPanel(pick:(String)->Unit){Surface(Modifier.fillMaxWidth(),RoundedCornerShape(topStart=28.dp,topEnd=28.dp),MaterialTheme.colorScheme.surfaceContainer){Row(Modifier.padding(16.dp).fillMaxWidth(),horizontalArrangement=Arrangement.SpaceEvenly){listOf(Triple("Галерея",Icons.Default.Image,"image/*"),Triple("Камера",Icons.Default.PhotoCamera,"camera"),Triple("Файлы",Icons.Default.Folder,"*/*"),Triple("Аудио",Icons.Default.AudioFile,"audio/*")).forEach{(n,i,t)->Column(Modifier.clickable{pick(t)}.padding(8.dp),horizontalAlignment=Alignment.CenterHorizontally){FilledTonalIconButton({pick(t)}){Icon(i,n)};Text(n,style=MaterialTheme.typography.labelMedium)}}}}}
@Composable private fun ActionPanel(profile:()->Unit,search:()->Unit,top:()->Unit){Column(Modifier.padding(16.dp)){RynetSection{RynetRow("Посмотреть профиль",leading={Icon(Icons.Default.Person,null)},onClick=profile);RynetRow("Поиск сообщений",leading={Icon(Icons.Default.Search,null)},onClick=search);RynetRow("В начало",leading={Icon(Icons.Default.VerticalAlignTop,null)},onClick=top)}}}
