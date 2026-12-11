package dev.lisurgut.main3

import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.net.Uri
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.Send
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.viewmodel.initializer
import androidx.lifecycle.viewmodel.viewModelFactory
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val client = MainClient(applicationContext)
        setContent {
            val dark = isSystemInDarkTheme()
            val theme = if (Build.VERSION.SDK_INT >= 31) {
                if (dark) dynamicDarkColorScheme(this) else dynamicLightColorScheme(this)
            } else if (dark) darkColorScheme(primary = Color(0xffdcc4fa), primaryContainer = Color(0xff493064))
                else lightColorScheme(primary = Color(0xff664487), primaryContainer = Color(0xfff0dcff))
            val auth = remember {
                val factory = viewModelFactory { initializer { AuthDraft() } }
                ViewModelProvider(this, factory)[AuthDraft::class.java]
            }
            MaterialTheme(colorScheme=theme) { MainApp(client, auth) }
        }
    }
}

private data class Target(val peer: String, val label: String)
private data class EditTarget(val peer: String, val message: Message)
private fun time(sec: Long): String = if (sec <= 0) "" else DateTimeFormatter.ofPattern("HH:mm")
    .withZone(ZoneId.systemDefault()).format(Instant.ofEpochSecond(sec))
class AuthDraft : ViewModel() {
    internal var stage by mutableIntStateOf(0)
    internal var signup by mutableStateOf(false)
    internal var username by mutableStateOf("")
    internal var code by mutableStateOf("")
    internal var password by mutableStateOf("")
    internal var challenge by mutableStateOf("")
    internal var enrollment by mutableStateOf<Enrollment?>(null)

    internal fun start(signup: Boolean) {
        this.signup = signup
        stage = 0
        code = ""
        password = ""
        challenge = ""
        enrollment = null
    }
}

private const val authenticatorPackage = "com.google.android.apps.authenticator2"

private fun openAuthenticator(context: Context, data: Enrollment? = null) {
    val launch = context.packageManager.getLaunchIntentForPackage(authenticatorPackage)
    if (data != null) {
        try {
            context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(data.uri)).setPackage(authenticatorPackage))
            return
        } catch (_: ActivityNotFoundException) {
        }
    }
    if (launch != null) {
        context.startActivity(launch)
        return
    }

    val listing = "details?id=$authenticatorPackage"
    try {
        context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse("market://$listing")).setPackage("com.android.vending"))
    } catch (_: ActivityNotFoundException) {
        context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse("https://play.google.com/store/apps/$listing")))
    }
}

@Composable private fun visibleAvatar(name: String, stamp: Int = 0): Bitmap? {
    val handle = normalize(name)
    var bitmap by remember(handle, stamp) { mutableStateOf<Bitmap?>(null) }
    LaunchedEffect(handle, stamp) {
        if (!handlePattern.matches(handle)) return@LaunchedEffect
        delay(300)
        bitmap = withContext(Dispatchers.IO) { loadAvatar(handle) }
    }
    return bitmap
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable private fun MainApp(client: MainClient, auth: AuthDraft) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val snackbar = remember { SnackbarHostState() }
    var view by remember { mutableStateOf<AccountView?>(null) }
    var loading by remember { mutableStateOf(true) }
    var busy by remember { mutableStateOf(false) }
    var page by rememberSaveable { mutableStateOf("chats") }
    var peer by rememberSaveable { mutableStateOf("") }
    var term by rememberSaveable { mutableStateOf("") }
    var searchUsers by rememberSaveable { mutableStateOf(false) }
    var userMatch by remember { mutableStateOf<Person?>(null) }
    var authStage by auth::stage
    val signup = auth.signup
    val username = auth.username
    var code by auth::code
    var password by auth::password
    var challenge by auth::challenge
    var enrollment by auth::enrollment
    var avatarStamp by remember { mutableIntStateOf(0) }
    var actionDialog by remember { mutableStateOf("") }
    var nick by remember { mutableStateOf("") }
    var currentPassword by remember { mutableStateOf("") }
    var newPassword by remember { mutableStateOf("") }
    var settingsCode by remember { mutableStateOf("") }
    var edit by remember { mutableStateOf<EditTarget?>(null) }
    var remove by remember { mutableStateOf<EditTarget?>(null) }
    var revised by remember { mutableStateOf("") }
    var composeText by rememberSaveable(peer) { mutableStateOf("") }

    fun run(block: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            try { block() }
            catch (cancellation: CancellationException) { throw cancellation }
            catch (error: Exception) { snackbar.currentSnackbarData?.dismiss(); launch { snackbar.showSnackbar(error.message ?: "Не удалось выполнить действие.") } }
            finally { busy = false }
        }
    }

    fun resetLogin() {
        auth.start(signup = false)
    }

    fun openChat(target: String) {
        if(target==view?.me?.username) return
        peer=target
        page="chat"
    }

    fun returnBack() {
        if(view == null) {
            if (busy) return
            if(authStage>0) auth.start(signup)
            else resetLogin()
        } else {
            page="chats"; peer=""; userMatch=null; term=""
        }
    }
    BackHandler(enabled = (view == null && (authStage>0 || signup)) || (view != null && page!="chats")) { returnBack() }

    LaunchedEffect(Unit) {
        try { view = withContext(Dispatchers.IO) { client.restore() } }
        catch (error: Exception) { launch { snackbar.showSnackbar(error.message ?: "Не удалось открыть приложение.") } }
        finally { loading=false }
    }

    LaunchedEffect(view?.me?.username) {
        while(view != null) {
            delay(3500)
            if(!busy) {
                try { view=withContext(Dispatchers.IO) { client.poll() } }
                catch (cancellation: CancellationException) { throw cancellation }
                catch (error: Failure) {
                    if(error.code=="invalid_token") { view=null; resetLogin(); snackbar.showSnackbar(error.message) }
                }
                catch (_: Exception) {}
            }
        }
    }
    LaunchedEffect(page, term, searchUsers) {
        userMatch=null
        val entered=normalize(term)
        if(page=="search" && searchUsers && handlePattern.matches(entered)) {
            delay(380)
            try { userMatch=withContext(Dispatchers.IO) { client.lookup(entered) } }
            catch (cancellation: CancellationException) { throw cancellation }
            catch (_: Exception) {}
        }
    }

    val picker=rememberLauncherForActivityResult(ActivityResultContracts.GetContent()) { uri ->
        if(uri!=null) run { view=withContext(Dispatchers.IO){client.avatar(uri)}; avatarStamp++ }
    }

    Scaffold(
        snackbarHost = { SnackbarHost(snackbar) },
        topBar = {
            if(view!=null) RynetBar(page, view?.people?.get(peer)?.title ?: "@$peer", ::returnBack) {
                page="search"; userMatch=null
            }
        },
        bottomBar = {
            if(view!=null && page in listOf("chats","settings")) NavigationBar {
                NavigationBarItem(selected=page=="chats", onClick={page="chats"}, icon={Icon(Icons.Default.Home,null)}, label={Text("Чаты")})
                NavigationBarItem(selected=false, onClick={searchUsers=true; page="search"}, icon={Icon(Icons.Default.Search,null)}, label={Text("Поиск")})
                NavigationBarItem(selected=page=="settings", onClick={
                    page="settings"; run { view=withContext(Dispatchers.IO){client.updateSelf()} }
                }, icon={Icon(Icons.Default.Settings,null)}, label={Text("Настройки")})
            }
        }
    ) { insets ->
        Box(Modifier.fillMaxSize().padding(insets)) {
            when {
                loading -> CircularProgressIndicator(Modifier.align(Alignment.Center))
                view == null -> {
                    val avatar=visibleAvatar(if(signup) "" else username)
                    Authorization(signup,authStage,username,code,password,enrollment,avatar,busy,
                        userChanged={auth.username=it}, codeChanged={code=it.filter { digit -> digit in '0'..'9' }.take(6)}, passwordChanged={password=it},
                        toggle={auth.start(it)}, back=::returnBack, passwordChallenge=challenge.isNotEmpty(),
                        authenticator={ data -> run { openAuthenticator(context,data) } },
                        copyKey={ data ->
                            val clipboard=context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                            val clip=ClipData.newPlainText("Ключ 2FA",data.key)
                            clip.description.extras=android.os.PersistableBundle().apply { putBoolean("android.content.extra.IS_SENSITIVE",true) }
                            clipboard.setPrimaryClip(clip)
                            scope.launch {
                                snackbar.showSnackbar("В Google Authenticator нажми «+» и выбери «Ввести ключ настройки».")
                            }
                        },
                        next={
                            when {
                                signup && authStage==0 -> run {
                                    val data=withContext(Dispatchers.IO){client.enroll(normalize(username))}
                                    enrollment=data; authStage=1; openAuthenticator(context,data)
                                }
                                signup && authStage==1 -> run {
                                    val data=enrollment ?: return@run
                                    view=withContext(Dispatchers.IO){client.activate(data,code)}
                                    resetLogin(); page="chats"
                                }
                                authStage==0 -> { authStage=1 }
                                authStage==1 -> run {
                                    val result=withContext(Dispatchers.IO){client.step(normalize(username),code)}
                                    if(result.account!=null) { view=result.account; resetLogin(); page="chats" }
                                    else { challenge=result.challenge.orEmpty(); authStage=2 }
                                }
                                authStage==2 -> run {
                                    try {
                                        view=withContext(Dispatchers.IO){client.password(challenge,password)}
                                        resetLogin(); page="chats"
                                    } catch (error: Failure) {
                                        if (error.code == "login_step_expired") {
                                            auth.start(signup = false)
                                            authStage = 1
                                        }
                                        throw error
                                    }
                                }
                            }
                        })
                }
                page=="chat" -> {
                    ConversationScreen(view?.history?.get(peer).orEmpty(), composeText, {composeText=it}, busy,
                        send={
                            val owner=peer
                            val text=composeText.trim()
                            if(text.isNotEmpty()) run {
                                view=withContext(Dispatchers.IO){client.send(owner,text)}
                                if(peer==owner && composeText.trim()==text) composeText=""
                            }
                        },
                        edit={ message -> edit=EditTarget(peer,message); revised=message.text },
                        remove={ message -> remove=EditTarget(peer,message) })
                }
                page=="settings" -> view?.me?.let { me ->
                    val avatar=visibleAvatar(me.username,avatarStamp)
                    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal=16.dp, vertical=8.dp)) {
                        RynetSection {
                            RynetRow(me.title,"ID ${me.id} · @${me.username}",leading={ RynetAvatar(me.username,avatar,48) })
                            RynetRow("Изменить аватарку","Видна на экране входа",onClick={picker.launch("image/*")})
                            if(me.avatar) RynetRow("Убрать аватарку",onClick={run{view=withContext(Dispatchers.IO){client.avatar(null)}; avatarStamp++}})
                            RynetRow("Изменить ник","Имя, которое увидят в профиле",onClick={nick=me.nickname; actionDialog="nickname"})
                        }
                        RynetSection("Конфиденциальность") {
                            RynetRow("Статус «в сети»",trailing={Switch(me.showOnline,
                                onCheckedChange={visible->run{view=withContext(Dispatchers.IO){client.presence(visible)}}},enabled=!busy)})
                            RynetRow(if(me.hasPassword) "Изменить облачный пароль" else "Установить облачный пароль",onClick={
                                currentPassword=""; newPassword=""; settingsCode=""; actionDialog="password"
                            })
                        }
                        RynetSection {
                            RynetRow("Выйти из аккаунта",onClick={actionDialog="logout"})
                            RynetRow("О приложении",onClick={actionDialog="about"})
                        }
                    }
                }
                page=="search" -> {
                    Column(Modifier.fillMaxSize().padding(horizontal=16.dp)) {
                        RynetField(term, {term=it}, if(searchUsers) "Юзернейм или ID" else "Имя или сообщение", Modifier.fillMaxWidth(),
                            icon={Icon(Icons.Default.Search,null)}, trailing={
                                if(term.isNotEmpty()) IconButton(onClick={term=""}) { Icon(Icons.Default.Close,"Очистить") }
                            })
                        SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(vertical=12.dp)) {
                            SegmentedButton(!searchUsers,{searchUsers=false},SegmentedButtonDefaults.itemShape(0,2)) { Text("Переписка") }
                            SegmentedButton(searchUsers,{searchUsers=true},SegmentedButtonDefaults.itemShape(1,2)) { Text("Люди") }
                        }
                        if(searchUsers) {
                            userMatch?.let { found ->
                                val avatar=visibleAvatar(found.username)
                                RynetSection {
                                    RynetRow(found.title,"@${found.username} · ID ${found.id}",leading={RynetAvatar(found.username,avatar)},
                                        trailing={if(found.online==true) Text("в сети", style=MaterialTheme.typography.labelMedium)},
                                        onClick={openChat(found.username)})
                                }
                            }
                            if(userMatch==null && term.isBlank()) EmptyState("Поиск пользователей","Введи точный юзернейм или трёхзначный ID.")
                        } else {
                            val current=view
                            val q=term.trim().removePrefix("@").lowercase(Locale.ROOT)
                            val results=current?.chats.orEmpty().mapNotNull{ chat ->
                                if (q.isEmpty() || chat.username.contains(q) || chat.contact?.title?.lowercase(Locale.ROOT)?.contains(q)==true) chat
                                else current?.history?.get(chat.username)?.lastOrNull{ it.text.lowercase(Locale.ROOT).contains(q) }?.let{chat.copy(latest=it)}
                            }
                            Chats(results,::openChat)
                        }
                    }
                }
                else -> {
                    val chats=view?.chats.orEmpty()
                    if(chats.isEmpty()) Box(Modifier.fillMaxSize(),contentAlignment=Alignment.Center) {
                        EmptyState("Пока нет чатов","Найди собеседника по юзернейму или ID.")
                    }
                    else Column(Modifier.padding(horizontal=16.dp)) { Chats(chats,::openChat) }
                    FloatingActionButton(onClick={page="search"; searchUsers=true},modifier=Modifier.align(Alignment.BottomEnd).padding(16.dp)) {
                        Icon(Icons.Default.Add,"Новый чат")
                    }
                }
            }
        }
    }

    edit?.let { target ->
        AlertDialog(onDismissRequest={edit=null},title={Text("Изменить сообщение")},text={
            RynetField(revised,{revised=it},"Сообщение",Modifier.fillMaxWidth(),singleLine=false)
        },dismissButton={TextButton(onClick={edit=null}){Text("Отмена")}},confirmButton={
            TextButton(enabled=!busy && revised.isNotBlank(),onClick={run {
                view=withContext(Dispatchers.IO){client.edit(target.peer,target.message,revised.trim())}; edit=null
            }}) {Text("Сохранить")}
        })
    }

    remove?.let { target ->
        AlertDialog(onDismissRequest={remove=null},title={Text("Удалить сообщение?")},
            text={Text("Сообщение исчезнет из переписки у обоих участников.")},
            dismissButton={TextButton(onClick={remove=null}){Text("Отмена")}},
            confirmButton={TextButton(enabled=!busy,onClick={run{view=withContext(Dispatchers.IO){client.delete(target.peer,target.message)}; remove=null}}){Text("Удалить")}})
    }

    when(actionDialog) {
        "nickname" -> AlertDialog(onDismissRequest={actionDialog=""},title={Text("Отображаемый ник")},
            text={RynetField(nick,{nick=it.take(32)},"Ник",Modifier.fillMaxWidth(),supporting="Юзернейм для входа останется прежним")},
            dismissButton={TextButton(onClick={actionDialog=""}){Text("Отмена")}},
            confirmButton={TextButton(enabled=!busy,onClick={run{view=withContext(Dispatchers.IO){client.nickname(nick)}; actionDialog=""}}){Text("Сохранить")}})
        "password" -> AlertDialog(onDismissRequest={actionDialog=""},title={Text("Облачный пароль")},
            text={Column(verticalArrangement=Arrangement.spacedBy(10.dp)) {
                if(view?.me?.hasPassword==true) RynetField(currentPassword,{currentPassword=it},"Текущий пароль",Modifier.fillMaxWidth(),kind=KeyboardType.Password)
                RynetField(newPassword,{newPassword=it},"Новый пароль",Modifier.fillMaxWidth(),kind=KeyboardType.Password,
                    supporting=if(view?.me?.hasPassword==true) "Оставь пустым, чтобы убрать пароль" else "Минимум 12 символов")
                RynetField(settingsCode,{settingsCode=it.filter(Char::isDigit).take(6)},"Код 2FA",Modifier.fillMaxWidth(),kind=KeyboardType.Number)
            }},
            dismissButton={TextButton(onClick={actionDialog=""}){Text("Отмена")}},
            confirmButton={TextButton(enabled=!busy && settingsCode.length==6 &&
                (newPassword.length>=12 || (newPassword.isEmpty() && view?.me?.hasPassword==true)),onClick={run {
                    view=withContext(Dispatchers.IO){client.replacePassword(settingsCode,currentPassword,newPassword)}; actionDialog=""
                    settingsCode=""; currentPassword=""; newPassword=""
                }}){Text("Сохранить")}})
        "logout" -> AlertDialog(onDismissRequest={actionDialog=""},title={Text("Выйти из аккаунта?")},
            dismissButton={TextButton(onClick={actionDialog=""}){Text("Отмена")}},
            confirmButton={TextButton(enabled=!busy,onClick={run{view=withContext(Dispatchers.IO){client.logout()};actionDialog="";resetLogin()}}){Text("Выйти")}})
        "about" -> AlertDialog(onDismissRequest={actionDialog=""},title={Text("main 0.3.1")},
            text={Text("Интерфейс на Material 3 в стиле ryNet.")},
            confirmButton={TextButton(onClick={actionDialog=""}){Text("Закрыть")}})
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable private fun RynetBar(page: String, peer: String, back: () -> Unit, search: () -> Unit) {
    val title=when(page) { "chat" -> peer; "settings" -> "Настройки"; "search" -> "Поиск"; else -> "Чаты" }
    TopAppBar(title={Text(title,maxLines=1,overflow=TextOverflow.Ellipsis)}, navigationIcon={
        if(page=="chat" || page=="search") IconButton(onClick=back){Icon(Icons.AutoMirrored.Filled.ArrowBack,"Назад")}
    }, actions={
        if(page=="chats") IconButton(onClick=search){Icon(Icons.Default.Search,"Поиск")}
    })
}

@Composable private fun Authorization(
    signup: Boolean, stage: Int, username: String, code: String, password: String, enrollment: Enrollment?, avatar: Bitmap?,
    busy: Boolean, userChanged: (String) -> Unit, codeChanged: (String) -> Unit, passwordChanged: (String) -> Unit,
    toggle: (Boolean) -> Unit, back: () -> Unit, passwordChallenge: Boolean,
    authenticator: (Enrollment?) -> Unit, copyKey: (Enrollment) -> Unit, next: () -> Unit,
) {
    val title=when { signup && stage==0 -> "Создать аккаунт"; signup -> "Настроить 2FA"; stage==0 -> "Войти в main"
        stage==1 -> "Ввести код"; else -> "Облачный пароль" }
    val supporting=when { signup && stage==0 -> "Выбери юзернейм для входа."
        signup -> "Подтверди настройку шестизначным кодом."; stage==0 -> "Введи свой юзернейм."
        stage==1 -> "Введи код для @${normalize(username)} из Google Authenticator."
        else -> "На аккаунте @${normalize(username)} включён облачный пароль." }
    Column(Modifier.fillMaxSize().imePadding().verticalScroll(rememberScrollState()).padding(horizontal=24.dp, vertical=20.dp),
        horizontalAlignment=Alignment.CenterHorizontally) {
        Row(Modifier.fillMaxWidth(), verticalAlignment=Alignment.CenterVertically) {
            if(stage>0 || signup) IconButton(onClick=back){Icon(Icons.AutoMirrored.Filled.ArrowBack,"Назад")}
        }
        Spacer(Modifier.height(34.dp))
        MainMark()
        Spacer(Modifier.height(24.dp))
        Text(title, style=MaterialTheme.typography.headlineMedium)
        Spacer(Modifier.height(8.dp))
        Text(supporting, style=MaterialTheme.typography.bodyMedium,color=MaterialTheme.colorScheme.onSurfaceVariant)
        Spacer(Modifier.height(26.dp))
        when(stage) {
            0 -> RynetField(username,userChanged,"Юзернейм",Modifier.fillMaxWidth(),
                icon=if(signup) null else { { RynetAvatar(username,avatar,32) } })
            1 -> {
                FilledTonalButton(onClick={authenticator(enrollment)}, enabled=!busy, modifier=Modifier.fillMaxWidth()) {
                    Text("Открыть Google Authenticator")
                }
                if (signup && enrollment != null) {
                    TextButton(onClick={copyKey(enrollment)}, enabled=!busy) { Text("Скопировать ключ") }
                }
                Spacer(Modifier.height(8.dp))
                RynetField(code,codeChanged,"Код 2FA",Modifier.fillMaxWidth(),kind=KeyboardType.Number)
            }
            2 -> RynetField(password,passwordChanged,"Облачный пароль",Modifier.fillMaxWidth(),kind=KeyboardType.Password)
        }
        Spacer(Modifier.height(18.dp))
        val enabled = !busy && when(stage) {
            0 -> handlePattern.matches(normalize(username))
            1 -> code.length==6
            else -> password.isNotEmpty() && passwordChallenge
        }
        RynetAction(if(signup && stage==0) "Создать 2FA" else if(stage==1 && signup) "Подтвердить" else if(stage==2) "Войти" else "Продолжить",
            enabled,next)
        if(busy) CircularProgressIndicator(Modifier.padding(12.dp).size(24.dp),strokeWidth=2.dp)
        if(stage==0) TextButton(onClick={toggle(!signup)}, enabled=!busy) { Text(if(signup) "У меня есть аккаунт" else "Создать аккаунт") }
    }
}

@Composable private fun EmptyState(title:String, supporting:String) {
    Column(Modifier.fillMaxWidth().padding(24.dp),verticalArrangement=Arrangement.spacedBy(8.dp), horizontalAlignment=Alignment.CenterHorizontally) {
        Text(title,style=MaterialTheme.typography.titleLarge)
        Text(supporting,style=MaterialTheme.typography.bodyMedium,color=MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable private fun Chats(chats:List<Conversation>, open:(String)->Unit) {
    LazyColumn(contentPadding=PaddingValues(bottom=78.dp),verticalArrangement=Arrangement.spacedBy(2.dp)) {
        items(chats,key={it.username}) { chat ->
            val avatar=visibleAvatar(chat.username)
            RynetRow(chat.contact?.title ?: "@${chat.username}", (if(chat.latest.mine) "Вы: " else "")+chat.latest.text,
                leading={RynetAvatar(chat.username,avatar)}, trailing={
                    Text(time(chat.latest.time),style=MaterialTheme.typography.labelSmall,
                        color=MaterialTheme.colorScheme.onSurfaceVariant)
                },onClick={open(chat.username)})
        }
    }
}

@Composable private fun ConversationScreen(
    history: List<Message>, draft: String, changed: (String)->Unit, busy: Boolean, send: ()->Unit,
    edit: (Message)->Unit, remove: (Message)->Unit,
) {
    val scroll=rememberLazyListState()
    LaunchedEffect(history.lastOrNull()?.id) {
        if(history.isNotEmpty() && (scroll.firstVisibleItemIndex==0 || !scroll.canScrollForward)) scroll.scrollToItem(history.lastIndex)
    }
    Column(Modifier.fillMaxSize().imePadding()) {
        if(history.isEmpty()) Box(Modifier.weight(1f).fillMaxWidth(),contentAlignment=Alignment.Center) {
            EmptyState("Начало переписки","Сообщения шифруются на твоём устройстве.")
        } else LazyColumn(Modifier.weight(1f),state=scroll,contentPadding=PaddingValues(14.dp),
            verticalArrangement=Arrangement.spacedBy(6.dp)) {
            items(history,key={it.id}) { message ->
                Row(Modifier.fillMaxWidth(), horizontalArrangement=if(message.mine) Arrangement.End else Arrangement.Start){
                    var menu by remember{mutableStateOf(false)}
                    Surface(shape=RoundedCornerShape(18.dp),
                        color=if(message.mine) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceContainerHigh,
                        modifier=Modifier.widthIn(max=316.dp)) {
                        Column(Modifier.padding(start=13.dp,end=12.dp,top=9.dp,bottom=8.dp)) {
                            if(message.mine && !message.pending)
                                Row(verticalAlignment=Alignment.CenterVertically) {
                                    Text(message.text,Modifier.weight(1f,fill=false),style=MaterialTheme.typography.bodyLarge)
                                    Box {
                                        IconButton(onClick={menu=true},modifier=Modifier.size(40.dp)) {Icon(Icons.Default.MoreVert,"Действия с сообщением")}
                                        DropdownMenu(expanded=menu,onDismissRequest={menu=false}) {
                                            DropdownMenuItem(text={Text("Изменить")},onClick={menu=false;edit(message)},leadingIcon={Icon(Icons.Default.Edit,null)})
                                            DropdownMenuItem(text={Text("Удалить")},onClick={menu=false;remove(message)},leadingIcon={Icon(Icons.Default.Delete,null)})
                                        }
                                    }
                                }
                            else Text(message.text,style=MaterialTheme.typography.bodyLarge)
                            val suffix=if(message.pending) " · в очереди" else if(message.edited) " · изменено" else ""
                            Text(time(message.time)+suffix, Modifier.align(Alignment.End).padding(top=3.dp),
                                style=MaterialTheme.typography.labelSmall,color=MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                }
            }
        }
        Surface(color=MaterialTheme.colorScheme.surfaceContainer, tonalElevation=2.dp) {
            Row(Modifier.fillMaxWidth().padding(horizontal=10.dp, vertical=7.dp), verticalAlignment=Alignment.Bottom,
                horizontalArrangement=Arrangement.spacedBy(8.dp)) {
                RynetField(draft,changed,"Сообщение",Modifier.weight(1f),singleLine=false)
                FilledIconButton(onClick=send,enabled=draft.isNotBlank() && !busy,modifier=Modifier.size(48.dp)) {
                    Icon(Icons.AutoMirrored.Filled.Send,"Отправить")
                }
            }
        }
    }
}
