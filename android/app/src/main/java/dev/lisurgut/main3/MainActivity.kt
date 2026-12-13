package dev.lisurgut.main3

import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.*
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.clickable
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.draw.clip
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.res.painterResource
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
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.viewmodel.initializer
import androidx.lifecycle.viewmodel.viewModelFactory
import androidx.core.content.FileProvider
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.time.Instant
import java.io.File
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlin.math.roundToInt
import dev.kyralabs.pingogram.core.ui.component.TabHeader
import dev.kyralabs.pingogram.core.ui.component.TabHeaderTitle
import dev.kyralabs.pingogram.core.ui.component.tabHeaderActionSize
import dev.kyralabs.pingogram.core.ui.theme.pingogramTypography
import dev.kyralabs.pingogram.core.ui.theme.spacing
import dev.kyralabs.pingogram.feature.chats.ui.PinnedHeader

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) window.isNavigationBarContrastEnforced = false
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
            MaterialExpressiveTheme(colorScheme=theme, typography=pingogramTypography()) { MainApp(client, auth) }
        }
    }
}

private data class Target(val peer: String, val label: String)
private data class EditTarget(val peer: String, val message: Message)
internal fun time(sec: Long): String = if (sec <= 0) "" else DateTimeFormatter.ofPattern("HH:mm")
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

@Composable internal fun visibleAvatar(name: String, stamp: Int = 0): Bitmap? {
    val handle = normalize(name)
    var bitmap by remember(handle, stamp) { mutableStateOf<Bitmap?>(null) }
    LaunchedEffect(handle, stamp) {
        if (!handlePattern.matches(handle)) return@LaunchedEffect
        delay(300)
        bitmap = withContext(Dispatchers.IO) { loadAvatar(handle) }
    }
    return bitmap
}

@Composable private fun visibleBackground(name: String, stamp: Int = 0): Bitmap? {
    val handle = normalize(name)
    var bitmap by remember(handle, stamp) { mutableStateOf<Bitmap?>(null) }
    LaunchedEffect(handle, stamp) {
        if (!handlePattern.matches(handle)) return@LaunchedEffect
        bitmap = withContext(Dispatchers.IO) { loadProfileBackground(handle) }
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
    var folderId by rememberSaveable(view?.me?.username) { mutableIntStateOf(0) }
    var folderBack by rememberSaveable { mutableStateOf("chats") }
    var folderDraft by remember { mutableStateOf<MainFolder?>(null) }
    var folderDraftRevision by remember { mutableLongStateOf(0L) }
    var peer by rememberSaveable { mutableStateOf("") }
    var term by rememberSaveable { mutableStateOf("") }
    var userMatch by remember { mutableStateOf<Person?>(null) }
    var authStage by auth::stage
    val signup = auth.signup
    val username = auth.username
    var code by auth::code
    var password by auth::password
    var challenge by auth::challenge
    var enrollment by auth::enrollment
    var avatarStamp by remember { mutableIntStateOf(0) }
    var backgroundStamp by remember { mutableIntStateOf(0) }
    var actionDialog by remember { mutableStateOf("") }
    var nick by remember { mutableStateOf("") }
    var newHandle by remember { mutableStateOf("") }
    var currentPassword by remember { mutableStateOf("") }
    var newPassword by remember { mutableStateOf("") }
    var settingsCode by remember { mutableStateOf("") }
    var edit by remember { mutableStateOf<EditTarget?>(null) }
    var remove by remember { mutableStateOf<EditTarget?>(null) }
    var removeChat by remember { mutableStateOf<String?>(null) }
    var bulkRemove by remember { mutableStateOf<Set<String>>(emptySet()) }
    var selectedChats by remember { mutableStateOf<Set<String>>(emptySet()) }
    var archivedView by rememberSaveable { mutableStateOf(false) }
    var profileBack by rememberSaveable { mutableStateOf("chats") }
    var revised by remember { mutableStateOf("") }
    var composeText by rememberSaveable(peer) { mutableStateOf("") }
    var replyTo by remember(peer) { mutableStateOf<Message?>(null) }
    var forwardText by remember { mutableStateOf<Message?>(null) }
    var deleteMessages by remember { mutableStateOf<List<EditTarget>>(emptyList()) }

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
        selectedChats=emptySet()
        peer=target
        page="chat"
        scope.launch { view=withContext(Dispatchers.IO){client.rememberPerson(target)} }
    }
    fun openProfile(target:String,origin:String=page){
        peer=target;profileBack=origin;page="profile"
        scope.launch { view=withContext(Dispatchers.IO){client.rememberPerson(target)} }
    }

    fun currentFolderChats(): List<Conversation> {
        val all=view?.chats.orEmpty()
        if(archivedView) return all.filter { it.archived }
        val folder=view?.folders?.folders?.firstOrNull { it.id==folderId }
        return folder?.chats(all) ?: all.filterNot { it.archived }
    }

    fun openFolders(id:Int?=null) {
        val state=view ?: return
        folderBack=page
        val folder=state.folders.folders.firstOrNull { it.id==id }
        folderDraft=folder
        folderDraftRevision=state.folders.revision
        page=if(folder==null)"folders" else "folder-editor"
    }

    fun saveFolders(settings:MainFolders, onSaved:()->Unit={}) {
        run {
            try {
                view=withContext(Dispatchers.IO){client.saveFolders(settings)}
                onSaved()
            } catch (error:Failure) {
                if(error.code=="folder_revision_conflict"){
                    view=withContext(Dispatchers.IO){client.poll()}
                    folderDraftRevision=view?.folders?.revision ?: folderDraftRevision
                }
                throw error
            }
        }
    }

    fun returnBack() {
        if(selectedChats.isNotEmpty()) selectedChats=emptySet()
        else if(archivedView) archivedView=false
        else if(page=="folder-editor"){folderDraft=null;page="folders"}
        else if(page=="folders")page=folderBack
        else if(view == null) {
            if (busy) return
            if(authStage>0) auth.start(signup)
            else resetLogin()
        } else if(page=="profile") page=profileBack
        else {
            page="chats"; peer=""; userMatch=null; term=""
        }
    }
    BackHandler(enabled = selectedChats.isNotEmpty() || archivedView || (view == null && (authStage>0 || signup)) || (view != null && page!="chats")) { returnBack() }

    LaunchedEffect(Unit) {
        try { view = withContext(Dispatchers.IO) { client.restore() } }
        catch (error: Exception) { launch { snackbar.showSnackbar(error.message ?: "Не удалось открыть приложение.") } }
        finally { loading=false }
    }

    LaunchedEffect(view?.me?.username) {
        while(view != null) {
            delay(3500)
            if(!busy) {
                try {
                    val opened = peer.takeIf { page == "chat" }
                    view=withContext(Dispatchers.IO) { client.poll(opened) }
                }
                catch (cancellation: CancellationException) { throw cancellation }
                catch (error: Failure) {
                    if(error.code=="invalid_token") { view=null; resetLogin(); snackbar.showSnackbar(error.message) }
                }
                catch (_: Exception) {}
            }
        }
    }
    LaunchedEffect(page, term) {
        userMatch=null
        val entered=normalize(term)
        if(page=="search" && handlePattern.matches(entered)) {
            delay(380)
            try { userMatch=withContext(Dispatchers.IO) { client.lookup(entered) } }
            catch (cancellation: CancellationException) { throw cancellation }
            catch (_: Exception) {}
        }
    }

    var mediaTarget by rememberSaveable { mutableStateOf("") }
    var mediaPreview by remember { mutableStateOf<Message?>(null) }
    var pendingMedia by rememberSaveable(peer) { mutableStateOf<Uri?>(null) }
    var cameraPhoto by rememberSaveable { mutableStateOf<Uri?>(null) }
    val mediaPicker = rememberLauncherForActivityResult(ActivityResultContracts.GetContent()) { uri ->
        if (uri != null && mediaTarget == peer && page == "chat") pendingMedia=uri
    }
    val camera = rememberLauncherForActivityResult(ActivityResultContracts.TakePicture()) { success ->
        if(success && mediaTarget==peer && page=="chat") pendingMedia=cameraPhoto
        else cameraPhoto?.let { context.contentResolver.delete(it,null,null) }
        cameraPhoto=null
    }
    val recorder = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { result ->
        val uri = result.data?.data
        if (result.resultCode == android.app.Activity.RESULT_OK && uri != null && mediaTarget == peer && page == "chat") pendingMedia=uri
    }
    fun pickMedia(type: String) {
        mediaTarget = peer
        if (type == "record") {
            try {
                recorder.launch(Intent(android.provider.MediaStore.Audio.Media.RECORD_SOUND_ACTION))
            } catch (_: ActivityNotFoundException) {
                mediaPicker.launch("audio/*")
            }
        } else if(type=="camera") {
            val directory=File(context.cacheDir,"camera").apply { mkdirs() }
            val image=File.createTempFile("photo-",".jpg",directory)
            try {
                val uri=FileProvider.getUriForFile(context,"${context.packageName}.files",image)
                cameraPhoto=uri
                camera.launch(uri)
            } catch (_: ActivityNotFoundException) {
                image.delete()
                cameraPhoto=null
                scope.launch { snackbar.showSnackbar("Приложение камеры не найдено") }
            }
        } else mediaPicker.launch(type)
    }
    mediaPreview?.let { MediaViewer(client, it) { mediaPreview = null } }

    val chatsScroll = TopAppBarDefaults.exitUntilCollapsedScrollBehavior(rememberTopAppBarState())
    Scaffold(
        modifier = if(view!=null && page=="chats" && !archivedView) Modifier.nestedScroll(chatsScroll.nestedScrollConnection)
            else Modifier,
        contentWindowInsets = if (view != null && page == "chat") {
            ScaffoldDefaults.contentWindowInsets.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal)
        } else ScaffoldDefaults.contentWindowInsets,
        snackbarHost = { SnackbarHost(snackbar) },
        topBar = {
            if(view!=null && page !in listOf("chat","profile","folders","folder-editor")) {
                if(page=="chats" && selectedChats.isNotEmpty()) {
                    SelectionTopBar(
                        selected=selectedChats.size,
                        allSelected=selectedChats.size==currentFolderChats().size,
                        close={selectedChats=emptySet()},
                        toggleAll={
                            val visible=currentFolderChats().map{it.username}.toSet()
                            selectedChats=if(selectedChats.size==visible.size) emptySet() else visible
                        },
                    )
                } else RynetBar(if(archivedView && page=="chats") "archive" else page, chatsScroll, ::returnBack,
                    profile={view?.me?.let{openProfile(it.username,"chats")}}) {
                    page="search"; userMatch=null; archivedView=false
                }
            }
        },
        bottomBar = {
            if(view!=null && page in listOf("chats","search","settings")) {
                if(page=="chats" && selectedChats.isNotEmpty()) {
                    SelectionActions(
                        archived=archivedView,
                        archive={
                            val targets=selectedChats
                            run {
                                targets.forEach { username -> view=withContext(Dispatchers.IO){client.archiveChat(username,!archivedView)} }
                                selectedChats=emptySet()
                            }
                        },
                        delete={bulkRemove=selectedChats},
                    )
                } else MainNavigation(page,select={ target ->
                    page=target; userMatch=null; selectedChats=emptySet(); archivedView=false
                    if(target=="settings") run { view=withContext(Dispatchers.IO){client.updateSelf()} }
                },newChat={page="search";term="";userMatch=null;selectedChats=emptySet();archivedView=false})
            }
        }
    ) { insets ->
        Box(Modifier.fillMaxSize().padding(insets)) {
          AnimatedContent(targetState=page,transitionSpec={
            val order=mapOf("chats" to 0,"search" to 1,"settings" to 2)
            val forward=(order[targetState]?:0)>=(order[initialState]?:0)
            (slideInHorizontally(spring()){if(forward)it/5 else -it/5}+fadeIn(spring())) togetherWith
                (slideOutHorizontally(spring()){if(forward)-it/5 else it/5}+fadeOut(spring()))
          },label="page-transition") { currentPage ->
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
                currentPage=="chat" -> {
                    val chat = view?.chats?.find { it.username == peer }
                    val enhancedChat = view?.chatStateAvailable == true
                    key(peer) { ConversationScreen(view?.history?.get(peer).orEmpty(), composeText, {composeText=it}, busy,
                        peer, view?.people?.get(peer)?.title ?: "@$peer", visibleAvatar(peer),
                        when(view?.people?.get(peer)?.status){"online"->"В сети";"dnd"->"Не беспокоить";"custom"->view?.people?.get(peer)?.statusEmoji.orEmpty();else->"Не в сети"},
                        peerId=view?.people?.get(peer)?.id?.toLong() ?: peer.hashCode().toLong(),
                        back=::returnBack, profile={openProfile(peer,"chat")}, pick=::pickMedia,attachment=pendingMedia,attachmentChanged={pendingMedia=it},
                        thumbnail={message->withContext(Dispatchers.IO){client.mediaThumbnail(message)}}, preview={ mediaPreview=it },
                        send={
                            val owner=peer
                            val text=composeText.trim()
                            val media=pendingMedia
                            val target=replyTo?.seq ?: 0L
                            if(text.isNotEmpty()||media!=null) run {
                                view=withContext(Dispatchers.IO){if(media!=null)client.sendMedia(owner,media,text,target)else client.send(owner,text,replyTo=target)}
                                if(peer==owner && composeText.trim()==text){composeText="";pendingMedia=null;replyTo=null}
                            }
                        },
                        edit={ message -> edit=EditTarget(peer,message); revised=message.text },
                        remove={ message -> remove=EditTarget(peer,message) },
                        details=view?.chatDetails?.takeIf { it.peer == peer },
                        stateAvailable=enhancedChat,
                        readByPeer=chat?.readByPeer ?: 0L, readByMe=chat?.readByMe ?: 0L, active=page=="chat",
                        replyTo=if(enhancedChat)replyTo else null, reply={replyTo=it},
                        react={message,emoji->
                            val target=peer
                            run{view=withContext(Dispatchers.IO){client.changeReaction(target,message.seq,emoji)}}
                        },
                        pin={message,pinned->
                            val target=peer
                            run{view=withContext(Dispatchers.IO){client.pinMessage(target,message.seq,pinned)}}
                        },
                        markRead={seq->
                            val target=peer
                            if(page=="chat" && !busy) scope.launch {
                                try {
                                    withContext(Dispatchers.IO){client.markRead(target,seq)}
                                    if(!busy && page=="chat" && peer==target) {
                                        val updated=withContext(Dispatchers.IO){client.restore()}
                                        if(!busy) view=updated
                                    }
                                } catch (cancelled:CancellationException) { throw cancelled }
                                catch (_:Exception) {}
                            }
                        },
                        forward={forwardText=it}, bulkRemove={messages->deleteMessages=messages.map{EditTarget(peer,it)}},
                    ) }
                }
                currentPage=="folders" -> view?.let{state->
                    ChatFoldersScreen(state.folders,state.foldersAvailable,busy,back=::returnBack,
                        edit={folder,revision->folderDraft=folder;folderDraftRevision=revision;page="folder-editor"},
                        save={saveFolders(it)})
                }
                currentPage=="folder-editor" -> folderDraft?.let { draft ->
                    ChatFolderEditor(draft,view?.chats.orEmpty(),busy,back=::returnBack,change={folderDraft=it},
                        save={
                            view?.folders?.let { settings ->
                                saveFolders(settings.save(draft).copy(revision=folderDraftRevision)){
                                    folderId=draft.id;folderDraft=null;page="folders"
                                }
                            }
                        })
                }
                currentPage=="settings" -> view?.me?.let { me ->
                    val avatar=visibleAvatar(me.username,avatarStamp)
                    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal=16.dp, vertical=8.dp)) {
                        RynetSection {
                            RynetRow(me.title,"ID ${me.id} · @${me.username}",leading={ RynetAvatar(me.username,avatar,48) },onClick={openProfile(me.username,"settings")})
                            RynetRow("Папки чатов",leading={Icon(painterResource(R.drawable.ic_folder),null)},onClick={openFolders()})
                        }
                        RynetSection("Конфиденциальность") {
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
                currentPage=="search" -> {
                    UnifiedSearch(view,term,{term=it},userMatch,::openChat)
                }
                currentPage=="profile" -> {
                    val person=if(peer==view?.me?.username)view?.me else view?.people?.get(peer)
                    if(person!=null) UserProfile(
                        person=person, avatar=visibleAvatar(person.username,avatarStamp), savedBackground=visibleBackground(person.username,backgroundStamp),
                        own=person.username==view?.me?.username, busy=busy, back=::returnBack,
                        message=if(person.username==view?.me?.username)null else { {openChat(person.username)} },
                        saveProfile={name,handle,ax,ay,nx,ny,ux,uy,newAvatar,backgroundChanged,newBackground,onSaved->run{
                            if(normalize(handle)!=person.username){
                                view=withContext(Dispatchers.IO){client.username(handle)}
                                peer=view?.me?.username ?: peer
                            }
                            if(name.trim()!=person.nickname) view=withContext(Dispatchers.IO){client.nickname(name)}
                            view=withContext(Dispatchers.IO){client.profileLayout(ax,ay,nx,ny,ux,uy)}
                            if(newAvatar!=null){
                                view=withContext(Dispatchers.IO){client.avatar(newAvatar)}
                                avatarStamp++
                            }
                            if(backgroundChanged){
                                view=withContext(Dispatchers.IO){client.profileBackground(newBackground)}
                                backgroundStamp++
                            }
                            onSaved()
                        }},
                    )
                }
                else -> {
                    val state=view
                    val allChats=state?.chats.orEmpty()
                    val archiveCount=allChats.count { it.archived }
                    Surface(Modifier.fillMaxSize(),
                        MaterialTheme.shapes.extraLarge.copy(bottomStart=androidx.compose.foundation.shape.ZeroCornerSize,bottomEnd=androidx.compose.foundation.shape.ZeroCornerSize),
                        color=MaterialTheme.colorScheme.surface) {
                        val chatPage:@Composable (MainFolder?,List<Conversation>,PaddingValues)->Unit={folder,chats,padding->
                            Chats(
                                chats=chats,
                                archivedCount=if(archivedView || folder!=null)0 else archiveCount,
                                selected=selectedChats,
                                open=::openChat,
                                showArchive={archivedView=true;selectedChats=emptySet()},
                                select={chat->selectedChats=if(chat.username in selectedChats)selectedChats-chat.username else selectedChats+chat.username},
                                pin={chat->
                                    if(folder==null)run{view=withContext(Dispatchers.IO){client.pinChat(chat.username,!chat.pinned)}}
                                    else if(chat.profileId>0&&state!=null){
                                        val pins=if(chat.pinned)folder.pinned-chat.profileId else (listOf(chat.profileId)+folder.pinned).take(200)
                                        saveFolders(state.folders.save(folder.copy(pinned=pins)))
                                    }
                                },
                                delete={chat->removeChat=chat.username},
                                contentPadding=padding,
                                emptyTitle=when{folder!=null->"В папке пока нет чатов";archivedView->"Архив пуст";else->"Пока нет чатов"},
                            )
                        }
                        if(state?.foldersAvailable==true&&!archivedView){
                            FolderChatPages(state.folders,allChats,folderId,{folderId=it},selectedChats.isNotEmpty(),
                                edit={openFolders(it)},markRead={chats->
                                    val targets=chats.filter{it.unread>0}.map{it.username}
                                    run{view=withContext(Dispatchers.IO){client.markFoldersRead(targets)}}
                                },content=chatPage)
                        }else chatPage(null,allChats.filter{it.archived==archivedView},PaddingValues(vertical=8.dp))
                    }
                }
            }
          }
        }
    }

    forwardText?.let { message ->
        val targets=view?.chats.orEmpty().filterNot { it.archived }
        AlertDialog(
            onDismissRequest={forwardText=null},
            title={Text("Переслать в чат")},
            text={
                if(targets.isEmpty()) Text("Нет доступных чатов.")
                else LazyColumn(Modifier.heightIn(max=320.dp)){
                    items(targets,key={it.username}){chat->
                        RynetRow(chat.contact?.title ?: "@${chat.username}",onClick={
                            run{
                                view=withContext(Dispatchers.IO){client.send(chat.username,message.text)}
                                forwardText=null
                                snackbar.showSnackbar("Сообщение переслано")
                            }
                        })
                    }
                }
            },
            confirmButton={TextButton({forwardText=null}){Text("Отмена")}},
        )
    }

    if(deleteMessages.isNotEmpty()) AlertDialog(
        onDismissRequest={deleteMessages=emptyList()},
        title={Text("Удалить выбранные сообщения?")},
        text={Text("Они исчезнут у обоих участников чата.")},
        dismissButton={TextButton({deleteMessages=emptyList()}){Text("Отмена")}},
        confirmButton={TextButton(enabled=!busy,onClick={
            run{
                while(deleteMessages.isNotEmpty()){
                    val target=deleteMessages.first()
                    view=withContext(Dispatchers.IO){client.delete(target.peer,target.message)}
                    deleteMessages=deleteMessages.drop(1)
                }
            }
        }){Text("Удалить")}},
    )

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

    removeChat?.let { username ->
        AlertDialog(onDismissRequest={removeChat=null},icon={Icon(Icons.Default.Delete,null)},title={Text("Удалить чат?")},
            text={Text("Переписка исчезнет с этого устройства. Новый входящий месседж снова создаст чат.")},
            dismissButton={TextButton(onClick={removeChat=null}){Text("Отмена")}},
            confirmButton={TextButton(enabled=!busy,onClick={run{view=withContext(Dispatchers.IO){client.deleteChat(username)};removeChat=null}}){Text("Удалить")}})
    }

    if(bulkRemove.isNotEmpty()) {
        AlertDialog(
            onDismissRequest={bulkRemove=emptySet()},
            icon={Icon(Icons.Default.Delete,null)},
            title={Text("Удалить выбранные чаты?")},
            text={Text("Будет удалено чатов: ${bulkRemove.size}. Новое входящее сообщение снова создаст соответствующий чат.")},
            dismissButton={TextButton(onClick={bulkRemove=emptySet()}){Text("Оставить")}},
            confirmButton={TextButton(enabled=!busy,onClick={
                val targets=bulkRemove
                run {
                    targets.forEach { username -> view=withContext(Dispatchers.IO){client.deleteChat(username)} }
                    bulkRemove=emptySet();selectedChats=emptySet()
                }
            }){Text("Удалить")}},
        )
    }

    when(actionDialog) {
        "nickname" -> AlertDialog(onDismissRequest={actionDialog=""},title={Text("Отображаемый ник")},
            text={RynetField(nick,{nick=it.take(32)},"Ник",Modifier.fillMaxWidth(),supporting="Юзернейм для входа останется прежним")},
            dismissButton={TextButton(onClick={actionDialog=""}){Text("Отмена")}},
            confirmButton={TextButton(enabled=!busy,onClick={run{view=withContext(Dispatchers.IO){client.nickname(nick)}; actionDialog=""}}){Text("Сохранить")}})
        "username" -> AlertDialog(onDismissRequest={actionDialog=""},title={Text("Юзернейм")},
            text={RynetField(newHandle,{newHandle=normalize(it).take(32)},"Юзернейм",Modifier.fillMaxWidth(),supporting="От 3 до 32 символов: a–z, 0–9 и _")},
            dismissButton={TextButton(onClick={actionDialog=""}){Text("Отмена")}},
            confirmButton={TextButton(enabled=!busy&&handlePattern.matches(normalize(newHandle)),onClick={run{view=withContext(Dispatchers.IO){client.username(newHandle)};peer=view?.me?.username.orEmpty();actionDialog=""}}){Text("Сохранить")}})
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
        "about" -> AlertDialog(onDismissRequest={actionDialog=""},title={Text("main 0.3.11")},
            text={Text("Интерфейс на Material 3 в стиле ryNet.")},
            confirmButton={TextButton(onClick={actionDialog=""}){Text("Закрыть")}})
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable private fun RynetBar(page: String, chatsScroll: TopAppBarScrollBehavior, back: () -> Unit, profile: () -> Unit, search: () -> Unit) {
    val title=when(page) { "profile" -> "Профиль"; "settings" -> "Настройки"; "search" -> "Поиск"; "archive" -> "Архив"; else -> "Чаты" }
    if(page=="chats") {
        TabHeader(
            scrollBehavior=chatsScroll,
            title={style->TabHeaderTitle(title,style)},
            modifier=Modifier.background(MaterialTheme.colorScheme.surfaceContainer).padding(bottom=MaterialTheme.spacing.small),
            subtitle={},
            subtitleMinHeight=ButtonDefaults.ExtraSmallContainerHeight,
            actions={
                FilledTonalIconButton(onClick=search,modifier=Modifier.size(tabHeaderActionSize()),shapes=IconButtonDefaults.shapes()){
                    Icon(painterResource(R.drawable.ic_ping_search),"Поиск")
                }
                IconButton(onClick=profile,modifier=Modifier.size(tabHeaderActionSize()),shapes=IconButtonDefaults.shapes()){
                    Icon(painterResource(R.drawable.ic_ping_person_filled),"Мой профиль")
                }
            },
        )
        return
    }
    TopAppBar(title={Text(title,maxLines=1,overflow=TextOverflow.Ellipsis)}, navigationIcon={
        if(page=="profile" || page=="archive") IconButton(onClick=back){Icon(Icons.AutoMirrored.Filled.ArrowBack,"Назад")}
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
                capsule=true, icon=if(signup) null else { { RynetAvatar(username,avatar,32) } })
            1 -> {
                FilledTonalButton(onClick={authenticator(enrollment)}, enabled=!busy, modifier=Modifier.fillMaxWidth()) {
                    Text("Открыть Google Authenticator")
                }
                if (signup && enrollment != null) {
                    TextButton(onClick={copyKey(enrollment)}, enabled=!busy) { Text("Скопировать ключ") }
                }
                Spacer(Modifier.height(8.dp))
                RynetField(code,codeChanged,"Код 2FA",Modifier.fillMaxWidth(),kind=KeyboardType.Number,capsule=true)
            }
            2 -> RynetField(password,passwordChanged,"Облачный пароль",Modifier.fillMaxWidth(),kind=KeyboardType.Password,capsule=true)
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

@Composable internal fun EmptyState(title:String, supporting:String) {
    Column(Modifier.fillMaxWidth().padding(24.dp),verticalArrangement=Arrangement.spacedBy(8.dp), horizontalAlignment=Alignment.CenterHorizontally) {
        Text(title,style=MaterialTheme.typography.titleLarge)
        Text(supporting,style=MaterialTheme.typography.bodyMedium,color=MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SelectionTopBar(selected:Int,allSelected:Boolean,close:()->Unit,toggleAll:()->Unit){
    TopAppBar(
        title={Text("$selected выбрано")},
        navigationIcon={FilledIconButton(onClick=close,modifier=Modifier.padding(start=8.dp)){Icon(Icons.Default.Close,"Закрыть")}},
        actions={
            FilledTonalButton(onClick=toggleAll,modifier=Modifier.padding(end=12.dp)){
                Icon(if(allSelected)Icons.Default.RemoveDone else Icons.Default.DoneAll,null)
                Spacer(Modifier.width(8.dp))
                Text(if(allSelected)"Снять" else "Все")
            }
        },
    )
}

@Composable
private fun SelectionActions(archived:Boolean,archive:()->Unit,delete:()->Unit){
    Surface(
        modifier=Modifier.fillMaxWidth().navigationBarsPadding().padding(start=16.dp,end=16.dp,top=8.dp,bottom=12.dp),
        shape=CircleShape,
        color=MaterialTheme.colorScheme.surfaceContainerHigh,
        tonalElevation=3.dp,
        shadowElevation=3.dp,
    ){
        Row(Modifier.fillMaxWidth().height(64.dp).padding(horizontal=12.dp),verticalAlignment=Alignment.CenterVertically){
            FilledTonalButton(onClick=archive,modifier=Modifier.weight(1f).height(48.dp)){
                Icon(if(archived)Icons.Default.Unarchive else Icons.Default.Archive,null)
                Spacer(Modifier.width(8.dp))
                Text(if(archived)"Вернуть" else "Архивировать")
            }
            Spacer(Modifier.width(10.dp))
            FilledIconButton(
                onClick=delete,
                modifier=Modifier.size(48.dp),
                colors=IconButtonDefaults.filledIconButtonColors(containerColor=MaterialTheme.colorScheme.errorContainer,contentColor=MaterialTheme.colorScheme.onErrorContainer),
            ){Icon(Icons.Default.Delete,"Удалить")}
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class,ExperimentalFoundationApi::class)
@Composable
private fun Chats(
    chats:List<Conversation>,
    archivedCount:Int,
    selected:Set<String>,
    open:(String)->Unit,
    showArchive:()->Unit,
    select:(Conversation)->Unit,
    pin:(Conversation)->Unit={},
    delete:(Conversation)->Unit={},
    contentPadding:PaddingValues=PaddingValues(vertical=8.dp),
    emptyTitle:String="Пока нет чатов",
){
    val pinnedCount=chats.count{it.pinned}
    LazyColumn(Modifier.fillMaxSize(),contentPadding=contentPadding,horizontalAlignment=Alignment.CenterHorizontally){
        if(archivedCount>0){
            item(key="archive"){
                Surface(onClick=showArchive,shape=RoundedCornerShape(24.dp),color=MaterialTheme.colorScheme.surfaceContainerHigh,modifier=Modifier.fillMaxWidth().padding(bottom=7.dp)){
                    ListItem(
                        headlineContent={Text("Архив")},
                        supportingContent={Text("$archivedCount ${if(archivedCount==1)"чат" else "чатов"}")},
                        leadingContent={Icon(Icons.Default.Archive,"Архив")},
                        trailingContent={Icon(Icons.Default.ChevronRight,null)},
                        colors=ListItemDefaults.colors(containerColor=Color.Transparent),
                    )
                }
            }
        }
        if(pinnedCount>0) item(key="pinned-heading"){PinnedHeader(Modifier.fillMaxWidth())}
        if(chats.isEmpty()&&archivedCount==0)item(key="empty-folder"){
            Box(Modifier.fillParentMaxHeight(.72f),contentAlignment=Alignment.Center){
                Text(emptyTitle,style=MaterialTheme.typography.titleMediumEmphasized)
            }
        }
        itemsIndexed(chats,key={_,chat->chat.username}){index,chat->
            val shape=when{
                !chat.pinned || pinnedCount==1->RoundedCornerShape(18.dp)
                index==0->RoundedCornerShape(topStart=26.dp,topEnd=26.dp,bottomStart=8.dp,bottomEnd=8.dp)
                index==pinnedCount-1->RoundedCornerShape(topStart=8.dp,topEnd=8.dp,bottomStart=26.dp,bottomEnd=26.dp)
                else->RoundedCornerShape(8.dp)
            }
            val chosen=chat.username in selected
            val chatContent:@Composable ()->Unit={
                PingogramChatListItem(chat,chosen,if(chat.pinned)RowSegment(index,pinnedCount)else null,
                    onClick={if(selected.isEmpty())open(chat.username)else select(chat)},onLongClick={select(chat)})
            }
            if(selected.isNotEmpty()) chatContent()
            else {
                val swipe=key(chat.pinned){rememberSwipeToDismissBoxState(
                    confirmValueChange={value->
                        when(value){
                            SwipeToDismissBoxValue.StartToEnd->pin(chat)
                            SwipeToDismissBoxValue.EndToStart->delete(chat)
                            else->Unit
                        }
                        false
                    },
                    positionalThreshold={it*.32f},
                )}
                val pinDirection=swipe.dismissDirection==SwipeToDismissBoxValue.StartToEnd
                SwipeToDismissBox(
                    state=swipe,
                    backgroundContent={
                        Surface(
                            modifier=Modifier.fillMaxSize(),
                            shape=shape,
                            color=if(pinDirection)MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.errorContainer,
                            contentColor=if(pinDirection)MaterialTheme.colorScheme.onPrimaryContainer else MaterialTheme.colorScheme.onErrorContainer,
                        ){
                            Row(
                                Modifier.fillMaxSize().padding(horizontal=24.dp),
                                horizontalArrangement=if(pinDirection)Arrangement.Start else Arrangement.End,
                                verticalAlignment=Alignment.CenterVertically,
                            ){
                                Icon(if(pinDirection)Icons.Default.PushPin else Icons.Default.Delete,if(pinDirection)"Закрепить" else "Удалить")
                            }
                        }
                    },
                    content={chatContent()},
                )
            }
        }
    }
}


@Composable private fun UnifiedSearch(view:AccountView?,term:String,changed:(String)->Unit,remote:Person?,open:(String)->Unit){
 val c=MaterialTheme.colorScheme
 Column(Modifier.fillMaxSize().padding(horizontal=16.dp)){
  TextField(term,changed,Modifier.fillMaxWidth(),placeholder={Text("Поиск людей и сообщений")},leadingIcon={Icon(Icons.Default.Search,null)},trailingIcon={if(term.isNotEmpty())IconButton({changed("")}){Icon(Icons.Default.Close,"Очистить")}},shape=CircleShape,singleLine=true,colors=TextFieldDefaults.colors(focusedIndicatorColor=Color.Transparent,unfocusedIndicatorColor=Color.Transparent,focusedContainerColor=c.surfaceContainerHigh,unfocusedContainerColor=c.surfaceContainerHigh))
  Spacer(Modifier.height(14.dp))
  if(term.isBlank()){
   if(view?.recent.orEmpty().isEmpty())EmptyState("Найди собеседника","Ищи по имени, юзернейму, ID или тексту сообщения.")
   else LazyColumn(verticalArrangement=Arrangement.spacedBy(6.dp)){items(view?.recent.orEmpty(),key={it.username}){p->SearchPerson(p,true,null){open(p.username)}}}
  }else{
   val q=term.trim().removePrefix("@").lowercase(Locale.ROOT)
   val chats=view?.chats.orEmpty().filter{chat->chat.username.contains(q)||chat.contact?.title?.lowercase(Locale.ROOT)?.contains(q)==true||view?.history?.get(chat.username).orEmpty().any{it.text.lowercase(Locale.ROOT).contains(q)}}
   val remoteOnly=remote?.takeIf{r->chats.none{it.username==r.username}}
   if(chats.isEmpty()&&remoteOnly==null)EmptyState("Ничего не найдено","Проверь запрос или введи точный юзернейм.")
   else LazyColumn(verticalArrangement=Arrangement.spacedBy(6.dp)){remoteOnly?.let{item(key="remote-${it.username}"){SearchPerson(it,false,null){open(it.username)}}};items(chats,key={it.username}){chat->val person=chat.contact?:Person(chat.username,0,"",null,true,false,false,false);SearchPerson(person,false,(if(chat.latest.mine)"Вы: " else "")+chat.latest.text){open(chat.username)}}}
  }
 }
}

@Composable private fun SearchPerson(person:Person,recent:Boolean,subtitle:String?,open:()->Unit){
 val avatar=visibleAvatar(person.username)
 Surface(onClick=open,shape=RoundedCornerShape(22.dp),color=MaterialTheme.colorScheme.surfaceContainer){ListItem(headlineContent={Text(person.title,maxLines=1,overflow=TextOverflow.Ellipsis)},supportingContent={Text(subtitle?:"@${person.username} · ID ${person.id}",maxLines=1,overflow=TextOverflow.Ellipsis)},leadingContent={Box(Modifier.size(48.dp)){RynetAvatar(person.username,avatar,48);if(recent)Surface(Modifier.size(20.dp).align(Alignment.BottomEnd),CircleShape,MaterialTheme.colorScheme.secondaryContainer){Box(contentAlignment=Alignment.Center){Icon(Icons.Default.History,null,Modifier.size(13.dp),tint=MaterialTheme.colorScheme.onSecondaryContainer)}}}},trailingContent={if(person.online==true)Icon(Icons.Default.Circle,"В сети",Modifier.size(10.dp),tint=MaterialTheme.colorScheme.primary)},colors=ListItemDefaults.colors(containerColor=Color.Transparent),modifier=Modifier.heightIn(min=76.dp))}
}

private fun profilePreview(context:Context,uri:Uri):Bitmap? {
 val resolver=context.contentResolver
 val bounds=BitmapFactory.Options().apply { inJustDecodeBounds=true }
 resolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it,null,bounds) }
 if(bounds.outWidth<=0||bounds.outHeight<=0) return null
 var sample=1
 while(maxOf(bounds.outWidth,bounds.outHeight)/sample>1600) sample*=2
 val options=BitmapFactory.Options().apply { inSampleSize=sample }
 return resolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it,null,options) }
}

@Composable private fun UserProfile(
 person:Person, avatar:Bitmap?, savedBackground:Bitmap?, own:Boolean, busy:Boolean, back:()->Unit,
 message:(()->Unit)?,
 saveProfile:(String,String,Float,Float,Float,Float,Float,Float,Uri?,Boolean,Uri?,()->Unit)->Unit,
){
 val eject=remember(person.username){Animatable(0f)}
 val settle=remember(person.username){Animatable(0f)}
 val scroll=rememberScrollState()
 var editing by remember(person.id){mutableStateOf(false)}
 var draftName by remember(person.username,person.nickname){mutableStateOf(person.nickname)}
 var draftHandle by remember(person.id){mutableStateOf(person.username)}
 var ax by remember(person.username,person.avatarX){mutableFloatStateOf(person.avatarX)};var ay by remember(person.username,person.avatarY){mutableFloatStateOf(person.avatarY)}
 var nx by remember(person.username,person.nameX){mutableFloatStateOf(person.nameX)};var ny by remember(person.username,person.nameY){mutableFloatStateOf(person.nameY)}
 var ux by remember(person.username,person.usernameX){mutableFloatStateOf(person.usernameX)};var uy by remember(person.username,person.usernameY){mutableFloatStateOf(person.usernameY)}
 val context=LocalContext.current
 val scope=rememberCoroutineScope()
 var draftAvatar by remember { mutableStateOf<Uri?>(null) }
 var draftAvatarBitmap by remember { mutableStateOf<Bitmap?>(null) }
 var draftBackground by remember { mutableStateOf<Uri?>(null) }
 var draftBackgroundBitmap by remember { mutableStateOf<Bitmap?>(null) }
 var backgroundChanged by remember { mutableStateOf(false) }
 var previewLoading by remember { mutableStateOf(false) }
 var previewError by remember { mutableStateOf(false) }

 fun preview(uri:Uri, onLoaded:(Bitmap)->Unit){
  previewLoading=true
  previewError=false
  scope.launch {
   try {
    val bitmap=withContext(Dispatchers.IO){profilePreview(context,uri)}
    if(bitmap==null) previewError=true else onLoaded(bitmap)
   } catch (cancelled:CancellationException) {
    throw cancelled
   } catch (_:Exception) {
    previewError=true
   } finally {
    previewLoading=false
   }
  }
 }

 val avatarPicker=rememberLauncherForActivityResult(ActivityResultContracts.GetContent()){uri->
  if(editing&&uri!=null) preview(uri){draftAvatar=uri;draftAvatarBitmap=it}
 }
 val backgroundPicker=rememberLauncherForActivityResult(ActivityResultContracts.GetContent()){uri->
  if(editing&&uri!=null) preview(uri){draftBackground=uri;draftBackgroundBitmap=it;backgroundChanged=true}
 }
 val background=if(editing&&backgroundChanged) draftBackgroundBitmap else savedBackground
 val displayedAvatar=if(editing) draftAvatarBitmap?:avatar else avatar
 val accent=remember(displayedAvatar){displayedAvatar?.let{bmp->Color(bmp.getPixel(bmp.width/2,bmp.height/2))}}
 val cardWidth=(LocalConfiguration.current.screenWidthDp.dp-24.dp)
 fun closeEdit(){
  editing=false
  draftAvatar=null;draftAvatarBitmap=null
  draftBackground=null;draftBackgroundBitmap=null;backgroundChanged=false
  previewError=false
 }
 fun cancelEdit(){
  closeEdit()
  draftName=person.nickname;draftHandle=person.username
  ax=person.avatarX;ay=person.avatarY;nx=person.nameX;ny=person.nameY;ux=person.usernameX;uy=person.usernameY
 }
 BackHandler(enabled=editing){if(!busy&&!previewLoading)cancelEdit()}
 LaunchedEffect(person.username){
  eject.animateTo(1f,tween(210))
  settle.animateTo(1f,spring(dampingRatio=.68f,stiffness=260f))
 }
 Column(Modifier.fillMaxSize().verticalScroll(scroll)){
  BoxWithConstraints(
   Modifier.fillMaxWidth().padding(horizontal=12.dp,vertical=10.dp)
    .graphicsLayer{
     alpha=eject.value
     translationY=(-70f*(1f-eject.value));scaleX=.78f+.22f*settle.value;scaleY=.78f+.22f*settle.value;rotationZ=-4f*(1f-settle.value)
    }.clip(RoundedCornerShape(32.dp))
    .background(Brush.linearGradient(listOf(accent?:MaterialTheme.colorScheme.primaryContainer,(accent?:MaterialTheme.colorScheme.tertiaryContainer).copy(alpha=.72f))))
    .height(((if(background!=null)(cardWidth*(background.height.toFloat()/background.width)).coerceIn(310.dp,430.dp)else 360.dp)-(scroll.value/7f).dp).coerceAtLeast(250.dp))
    .clickable(enabled=editing&&!busy&&!previewLoading,onClickLabel="Выбрать фон"){backgroundPicker.launch("image/*")}
  ){
   if(background!=null) Image(background.asImageBitmap(),null,Modifier.fillMaxSize(),contentScale=ContentScale.Crop)
   Box(Modifier.fillMaxSize().background(Brush.verticalGradient(listOf(Color.Black.copy(alpha=.08f),Color.Transparent,Color.Black.copy(alpha=.7f)))))
   IconButton(if(editing)::cancelEdit else back,Modifier.align(Alignment.TopStart).padding(10.dp).background(Color.Black.copy(alpha=.32f),CircleShape),enabled=!busy&&!previewLoading){
    Icon(if(editing)Icons.Default.Close else Icons.AutoMirrored.Filled.ArrowBack,if(editing)"Отменить" else "Назад",tint=Color.White)
   }
   if(own) IconButton({if(editing){saveProfile(draftName,draftHandle,ax,ay,nx,ny,ux,uy,draftAvatar,backgroundChanged,draftBackground,::closeEdit)}else editing=true},Modifier.align(Alignment.TopEnd).padding(10.dp).background(Color.Black.copy(alpha=.32f),CircleShape),enabled=!busy&&!previewLoading&&(!editing||handlePattern.matches(normalize(draftHandle)))){
    Icon(if(editing)Icons.Default.Done else Icons.Default.Edit,if(editing)"Сохранить" else "Изменить профиль",tint=Color.White)
   }
   Box(Modifier.align(Alignment.TopCenter).offset{IntOffset(((ax-.5f)*constraints.maxWidth).roundToInt(),(ay*constraints.maxHeight-56.dp.toPx()).roundToInt())}.then(if(editing)Modifier.pointerInput(constraints.maxWidth,constraints.maxHeight){detectDragGestures{c,d->c.consume();ax=(ax+d.x/constraints.maxWidth).coerceIn(.12f,.88f);ay=(ay+d.y/constraints.maxHeight).coerceIn(.18f,.76f)}}else Modifier)){
    RynetAvatar(person.username,displayedAvatar,112);ProfileStatusBadge(person,Modifier.align(Alignment.BottomEnd));if(editing)FilledTonalIconButton({avatarPicker.launch("image/*")},Modifier.align(Alignment.TopEnd).size(38.dp),enabled=!busy&&!previewLoading){Icon(Icons.Default.PhotoCamera,"Аватар")}
   }
   Text(if(editing)draftName.ifBlank{"@${normalize(draftHandle)}"}else person.title,style=MaterialTheme.typography.headlineMedium,color=Color.White,maxLines=1,modifier=Modifier.align(Alignment.TopCenter).offset{IntOffset(((nx-.5f)*constraints.maxWidth).roundToInt(),(ny*constraints.maxHeight-20.dp.toPx()).roundToInt())}.then(if(editing)Modifier.pointerInput(constraints.maxWidth,constraints.maxHeight){detectDragGestures{c,d->c.consume();nx=(nx+d.x/constraints.maxWidth).coerceIn(.08f,.92f);ny=(ny+d.y/constraints.maxHeight).coerceIn(.12f,.9f)}}else Modifier))
   Text("@${if(editing)normalize(draftHandle)else person.username}",style=MaterialTheme.typography.bodyLarge,color=Color.White.copy(alpha=.82f),modifier=Modifier.align(Alignment.TopCenter).offset{IntOffset(((ux-.5f)*constraints.maxWidth).roundToInt(),(uy*constraints.maxHeight-12.dp.toPx()).roundToInt())}.then(if(editing)Modifier.pointerInput(constraints.maxWidth,constraints.maxHeight){detectDragGestures{c,d->c.consume();ux=(ux+d.x/constraints.maxWidth).coerceIn(.08f,.92f);uy=(uy+d.y/constraints.maxHeight).coerceIn(.12f,.92f)}}else Modifier))
  }
  Column(Modifier.padding(horizontal=16.dp,vertical=12.dp),verticalArrangement=Arrangement.spacedBy(12.dp)){
   RynetSection("Профиль"){
    if(own&&editing)RynetField(draftName,{draftName=it.take(32)},"Имя",Modifier.fillMaxWidth(),icon={Icon(Icons.Default.Edit,null)},supporting="Отображается крупным текстом на карточке")
    else RynetRow("Имя",person.title,leading={Icon(Icons.Default.Person,null)})
    if(own&&editing)RynetField(draftHandle,{draftHandle=normalize(it).take(32)},"Юзернейм",Modifier.fillMaxWidth(),icon={Icon(Icons.Default.AlternateEmail,null)},supporting="От 3 до 32 символов: a–z, 0–9 и _")
    else RynetRow("Юзернейм","@${person.username}",leading={Icon(Icons.Default.AlternateEmail,null)})
    RynetRow("Статус",when(person.status){"online"->"В сети";"dnd"->"Не беспокоить";"custom"->person.statusEmoji;else->"Не в сети"},leading={Icon(Icons.Default.Bedtime,null)})
    if(own&&editing&&(if(backgroundChanged) draftBackground!=null else person.background))
     RynetRow("Удалить фон",leading={Icon(Icons.Default.Delete,null,tint=MaterialTheme.colorScheme.error)},onClick={
      if(!busy&&!previewLoading){draftBackground=null;draftBackgroundBitmap=null;backgroundChanged=true}
     })
    if(editing&&previewError) Text("Не удалось открыть изображение",color=MaterialTheme.colorScheme.error)
    RynetRow("ID",person.id.toString(),leading={Icon(Icons.Default.Badge,null)})
   }
   message?.let{Button(it,Modifier.fillMaxWidth().heightIn(min=48.dp)){Icon(Icons.Default.Chat,null);Spacer(Modifier.width(8.dp));Text("Написать")}}
   Spacer(Modifier.height(12.dp))
  }
 }
}

@Composable private fun ProfileStatusBadge(person:Person,modifier:Modifier=Modifier){
 val c=when(person.status){"online"->Color(0xff35c759);"dnd"->Color(0xffff9f0a);"custom"->MaterialTheme.colorScheme.tertiary;else->Color(0xff8e8e93)}
 Surface(modifier.size(28.dp),CircleShape,MaterialTheme.colorScheme.surface){Box(Modifier.padding(3.dp).fillMaxSize().background(c,CircleShape),contentAlignment=Alignment.Center){when(person.status){"dnd"->Icon(Icons.Default.Bedtime,null,Modifier.size(14.dp),Color.White);"custom"->Text(person.statusEmoji,fontSize=12.sp);"offline"->Icon(Icons.Default.DoNotDisturb,null,Modifier.size(14.dp),Color.White)}}}
}


