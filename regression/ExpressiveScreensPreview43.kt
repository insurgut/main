package dev.kyralabs.pingogram.ui

import android.app.Application
import android.graphics.Bitmap
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.FilledTonalIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.remember
import androidx.compose.ui.res.painterResource
import dev.kyralabs.pingogram.core.ui.R as UiR
import dev.kyralabs.pingogram.core.tdlib.main.Person
import dev.kyralabs.pingogram.core.tdlib.main.ProfileCardData
import dev.kyralabs.pingogram.navigation.peerPresentation
import dev.kyralabs.pingogram.feature.profile.ui.ActionPill
import dev.kyralabs.pingogram.feature.profile.ui.OwnProfilePage
import dev.kyralabs.pingogram.feature.profile.ui.ProfileGroup
import dev.kyralabs.pingogram.feature.profile.ui.ProfileIdentityRow
import dev.kyralabs.pingogram.feature.profile.ui.ProfileRow
import dev.kyralabs.pingogram.feature.profile.ui.UsernameRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import dev.kyralabs.pingogram.core.domain.model.ThemeMode
import dev.kyralabs.pingogram.core.domain.model.TopicColor
import dev.kyralabs.pingogram.core.ui.component.YeChatInlineTextEditor
import dev.kyralabs.pingogram.core.ui.theme.PingogramTheme
import dev.kyralabs.pingogram.core.ui.theme.spacing
import dev.kyralabs.pingogram.feature.calls.AudioRoute
import dev.kyralabs.pingogram.feature.calls.AudioRouteType
import dev.kyralabs.pingogram.feature.calls.ui.CallPerson
import dev.kyralabs.pingogram.feature.calls.ui.CallScreen
import dev.kyralabs.pingogram.feature.calls.ui.CallStage
import dev.kyralabs.pingogram.feature.calls.ui.CallUiState
import kotlinx.collections.immutable.persistentListOf
import dev.kyralabs.pingogram.feature.chat.ui.DiscussionChannel
import dev.kyralabs.pingogram.feature.chat.ui.DiscussionChannelList
import dev.kyralabs.pingogram.feature.chat.ui.topics.TopicIcon
import dev.kyralabs.pingogram.navigation.CreationCard
import dev.kyralabs.pingogram.navigation.VoiceRoomHero
import dev.kyralabs.pingogram.navigation.YeChatServerDirectoryRow
import dev.kyralabs.pingogram.navigation.ServerNameRow
import java.io.File
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(application=Application::class,sdk=[34],qualifiers="ru-rRU-w411dp-h891dp-xxhdpi")
class YeChatUpdatePreviewTest {
    @get:Rule(order=0) val activityRegistration=ActivityRegistration(ComponentActivity::class.java)
    @get:Rule(order=1) val composeRule=createAndroidComposeRule<ComponentActivity>()
    @Test fun available()=capsule("available",false,ThemeMode.Light)
    @Test fun downloading()=capsule("downloading",true,ThemeMode.Light)
    @Test fun downloadingDark()=capsule("downloading-dark",true,ThemeMode.Dark)
    @Test @Config(qualifiers="ru-rRU-w320dp-h640dp-xxhdpi",fontScale=1.5f)
    fun compact()=capsule("compact-large-font",true,ThemeMode.Light)
    @Test fun channelsLight()=channels("channels-light",ThemeMode.Light)
    @Test fun channelsDark()=channels("channels-dark",ThemeMode.Dark)
    @Test fun voiceAndInlineLight()=settings("voice-inline-light",ThemeMode.Light)
    @Test fun voiceAndInlineDark()=settings("voice-inline-dark",ThemeMode.Dark)
    @Test fun callLight()=call("call-light",ThemeMode.Light,false)
    @Test fun callDark()=call("call-dark",ThemeMode.Dark,true)
    @Test fun incomingCallDark()=call("call-incoming-dark",ThemeMode.Dark,false,incoming=true)
    @Test @Config(qualifiers="ru-rRU-w320dp-h640dp-xxhdpi",fontScale=1.5f)
    fun compactCallControls(){
        call("call-compact-large-font",ThemeMode.Dark,false)
        assertCallControls()
    }
    @Test @Config(qualifiers="ru-rRU-w891dp-h411dp-xxhdpi",fontScale=1.3f)
    fun landscapeCallControls(){
        call("call-landscape",ThemeMode.Light,false)
        assertCallControls()
    }
    private fun assertCallControls(){
        for(id in listOf(dev.kyralabs.pingogram.feature.calls.R.string.call_hang_up,
            dev.kyralabs.pingogram.feature.calls.R.string.call_mute,
            dev.kyralabs.pingogram.feature.calls.R.string.call_audio)){
            composeRule.onNodeWithContentDescription(composeRule.activity.getString(id)).assertIsDisplayed()
        }
    }
    private fun call(name:String,theme:ThemeMode,muted:Boolean,incoming:Boolean=false)=capture(name,theme){
        val speaker=AudioRoute("2",AudioRouteType.Speaker)
        val phone=AudioRoute("1",AudioRouteType.Earpiece)
        val headset=AudioRoute("3",AudioRouteType.Bluetooth,"Гарнитура")
        CallScreen(
            state=CallUiState.InCall(
                person=CallPerson(42,"Друг",null),isOutgoing=!incoming,
                stage=if(incoming)CallStage.Ringing else if(muted)CallStage.Reconnecting else CallStage.Connected,
                duration=if(incoming)null else "01:25",isMuted=muted,supportsHold=false,
                route=speaker,routes=persistentListOf(phone,speaker,headset),
            ),onEvent={},onMinimize={},onRequestMicrophone={},onOpenSettings={},
            modifier=Modifier.testTag("preview"),
        )
    }
    @Test fun directoryAndCreation()=capture("directory-create",ThemeMode.Light){
        Column(Modifier.fillMaxWidth().padding(MaterialTheme.spacing.large).testTag("preview"),verticalArrangement=Arrangement.spacedBy(MaterialTheme.spacing.large)){
            Text("Открытые серверы",style=MaterialTheme.typography.headlineSmall)
            YeChatServerDirectoryRow("Комната друзей","friends",true,true,{})
            YeChatServerDirectoryRow("Игровое сообщество","games",false,true,{})
            Text("Создать сервер",style=MaterialTheme.typography.headlineSmall)
            ServerNameRow("Мой сервер",{},false,false,{})
        }
    }

    @Test fun channelCreationLight()=creation("channel-creation-light",ThemeMode.Light)
    @Test @Config(qualifiers="ru-rRU-w320dp-h640dp-xxhdpi",fontScale=1.5f)
    fun channelCreationCompact()=creation("channel-creation-compact",ThemeMode.Dark)
    private fun creation(name:String,theme:ThemeMode)=capture(name,theme){
        Column(Modifier.fillMaxWidth().padding(MaterialTheme.spacing.large).testTag("preview"),
            verticalArrangement=Arrangement.spacedBy(MaterialTheme.spacing.large)){
            CreationCard("Создание канала","Название канала","Новости",true,{},submit={})
            Text("или",color=MaterialTheme.colorScheme.onSurfaceVariant)
            CreationCard("Создание категории","Название категории","Общение",true,{},duplicate=true,submit={})
        }
    }

    @Test fun profileLight()=profile("profile-light",ThemeMode.Light)
    @Test fun profileDark()=profile("profile-dark",ThemeMode.Dark)
    @Test @Config(qualifiers="ru-rRU-w320dp-h640dp-xxhdpi",fontScale=1.5f)
    fun compactProfile(){
        profile("profile-compact-large-font",ThemeMode.Dark)
        composeRule.onNodeWithText("Изменить").assertIsDisplayed()
        composeRule.onNodeWithText("Поделиться").assertIsDisplayed()
    }
    @Test @Config(qualifiers="ru-rRU-w840dp-h600dp-xxhdpi")
    fun wideChannels()=channels("channels-wide",ThemeMode.Light)
    @Test fun profileAvatarBright()=profile("profile-avatar-bright",ThemeMode.Dark,0xFFE5AD50.toInt())
    @Test fun profileAvatarDark()=profile("profile-avatar-dark",ThemeMode.Light,0xFF23558A.toInt())
    private fun profile(name:String,theme:ThemeMode,avatarColor:Int?=null)=capture(name,theme){
        val photo=remember(avatarColor){avatarColor?.let{color->
            Bitmap.createBitmap(64,64,Bitmap.Config.ARGB_8888).apply{eraseColor(color)}
        }}
        val person=remember(avatarColor){Person("example",123,"Профиль",true,true,true,false,photo!=null,
            publicId="A7X9K",status="online",publicUsernames=listOf("example"))}
        val peer=peerPresentation(ProfileCardData(person,true,photo,null),false)
        Box(Modifier.fillMaxSize().testTag("preview")){
            OwnProfilePage(
                id=peer.id,name=peer.name,status=peer.status,onStatus={},
                coverAspect=peer.coverAspect,coverRadius=peer.coverRadius,editing=false,positioning=false,
                snackbar=remember{SnackbarHostState()},
                navigation={FilledTonalIconButton(onClick={}){Icon(painterResource(UiR.drawable.ic_arrow_back),"Назад")}},
                action={FilledTonalIconButton(onClick={}){Icon(painterResource(UiR.drawable.ic_edit),"Редактировать")}},
                artwork=peer.artwork,coverForeground=peer.coverForeground,
                pills={
                    ActionPill(UiR.drawable.ic_edit_filled,"Изменить",{},primary=true)
                    ActionPill(UiR.drawable.ic_share,"Поделиться",{})
                },
            ){
                ProfileGroup(title="Информация",rows=listOf(
                    ProfileRow("handle"){shapes -> UsernameRow("example",shapes,{})},
                    ProfileRow("id"){shapes -> ProfileIdentityRow("A7X9K",shapes)}
                ))
            }
        }
    }

    @Test fun roomReconnecting()=capture("voice-reconnecting",ThemeMode.Dark){
        Column(Modifier.fillMaxWidth().padding(MaterialTheme.spacing.large).testTag("preview")){
            VoiceRoomHero("reconnecting",3)
        }
    }

    private fun capsule(name:String,downloading:Boolean,theme:ThemeMode)=capture(name,theme,"yechat-update-capsule"){
        YeChatUpdateCapsule("0.7.43",downloading,if(downloading)42 else null,false,null,{}, {})
    }
    private fun channels(name:String,theme:ThemeMode)=capture(name,theme){
        val icon=TopicIcon(TopicColor.Green,isGeneral=false)
        DiscussionChannelList("Комната друзей",listOf(
            DiscussionChannel(1,"Общий","Текстовые",icon),
            DiscussionChannel(2,"Новости","Текстовые",icon),
            DiscussionChannel(3,"Голосовой","Голосовые",icon,"voice",voiceCount=3),
            DiscussionChannel(4,"Закрытая комната","Голосовые",icon,"voice",isPrivate=true),
        ),1,select={},info={},manage={},create={},modifier=Modifier.testTag("preview"),categories=listOf("Текстовые","Голосовые"))
    }
    private fun settings(name:String,theme:ThemeMode)=capture(name,theme){
        Column(Modifier.fillMaxWidth().padding(MaterialTheme.spacing.large).testTag("preview"),verticalArrangement=Arrangement.spacedBy(MaterialTheme.spacing.large)){
            VoiceRoomHero("speak",3)
            Text("Заметки",style=MaterialTheme.typography.titleMedium)
            YeChatInlineTextEditor("Встреча в пятницу","Заметка",{},{},true,singleLine=false,onClose={})
        }
    }
    private fun capture(name:String,theme:ThemeMode,tag:String="preview",content:@Composable ()->Unit){
        composeRule.setContent{
            PingogramTheme(themeMode=theme,dynamicColor=false){
                Surface(Modifier.fillMaxSize()){
                    Box(Modifier.fillMaxSize()){content()}
                }
            }
        }
        composeRule.mainClock.autoAdvance=false
        composeRule.mainClock.advanceTimeBy(600)
        composeRule.waitForIdle()
        val bitmap=composeRule.onNodeWithTag(tag).captureToImage().asAndroidBitmap()
        val output=File("build/outputs/yechat-preview/$name.png")
        output.parentFile?.mkdirs()
        output.outputStream().use{assertTrue(bitmap.compress(Bitmap.CompressFormat.PNG,100,it))}
    }
}
