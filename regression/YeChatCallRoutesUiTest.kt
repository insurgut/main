package dev.kyralabs.pingogram.feature.calls.ui

import android.content.ComponentName
import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.performClick
import dev.kyralabs.pingogram.core.ui.theme.PingogramTheme
import dev.kyralabs.pingogram.feature.calls.AudioRoute
import dev.kyralabs.pingogram.feature.calls.AudioRouteType
import dev.kyralabs.pingogram.feature.calls.R
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.rules.ExternalResource
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(qualifiers="ru-rRU-w320dp-h640dp-xxhdpi",fontScale=1.5f)
class YeChatCallRoutesUiTest {
    @get:Rule(order=0) val registration=object:ExternalResource(){
        override fun before(){
            val app=RuntimeEnvironment.getApplication()
            val pm=shadowOf(app.packageManager)
            val activity=pm.addActivityIfNotPresent(ComponentName(app,ComponentActivity::class.java))
            activity.theme=android.R.style.Theme_Material_Light_NoActionBar
            pm.addOrUpdateActivity(activity)
        }
    }
    @get:Rule(order=1) val rule=createAndroidComposeRule<ComponentActivity>()
    private val phone=AudioRoute("1",AudioRouteType.Earpiece)
    private val speaker=AudioRoute("2",AudioRouteType.Speaker)
    private val wired=AudioRoute("3",AudioRouteType.WiredHeadset)
    private val bluetooth=AudioRoute("4",AudioRouteType.Bluetooth,"Test headset")
    private val events=mutableListOf<AudioRoute>()
    private var selected by mutableStateOf(phone)
    private fun setup(routes:List<AudioRoute>){
        selected=phone
        rule.setContent{
            PingogramTheme(dynamicColor=false){
                RouteButton(selected,routes){route->events+=route;selected=route}
            }
        }
        rule.waitForIdle()
    }
    private fun str(id:Int)=rule.activity.getString(id)
    @Test fun allFourRoutesSelectTheExactAudioDevice(){
        setup(listOf(phone,speaker,wired,bluetooth))
        for((route,label) in listOf(speaker to str(R.string.call_route_speaker),wired to str(R.string.call_route_headset),bluetooth to "Test headset",phone to str(R.string.call_route_phone))){
            rule.onNode(hasContentDescription(str(R.string.call_audio))).performClick()
            rule.onNode(hasContentDescription(str(R.string.call_route_selected))).assertIsDisplayed()
            rule.onNode(hasText(label) and hasClickAction()).assertIsDisplayed().performClick()
            rule.waitForIdle()
            assertEquals(route,selected)
        }
        assertEquals(listOf(speaker,wired,bluetooth,phone),events)
    }
    @Test fun simpleRoutesToggleBetweenPhoneAndSpeaker(){
        setup(listOf(phone,speaker))
        repeat(2){rule.onNode(hasContentDescription(str(R.string.call_speaker))).performClick();rule.waitForIdle()}
        assertEquals(listOf(speaker,phone),events)
    }
    @Test fun singleRouteDoesNotOfferImpossibleSwitch(){
        setup(listOf(phone))
        rule.onNode(hasContentDescription(str(R.string.call_speaker))).assertIsNotEnabled()
    }
}
