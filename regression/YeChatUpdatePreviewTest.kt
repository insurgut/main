package dev.kyralabs.pingogram.ui

import android.app.Application
import android.graphics.Bitmap
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.Surface
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import dev.kyralabs.pingogram.core.domain.model.ThemeMode
import dev.kyralabs.pingogram.core.ui.theme.PingogramTheme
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
@Config(application=Application::class,sdk=[34],qualifiers="w411dp-h891dp-xxhdpi")
class YeChatUpdatePreviewTest {
    @get:Rule(order=0) val activityRegistration=ActivityRegistration(ComponentActivity::class.java)
    @get:Rule(order=1) val composeRule=createAndroidComposeRule<ComponentActivity>()
    @Test fun available()=capture("available",false,ThemeMode.Light)
    @Test fun downloading()=capture("downloading",true,ThemeMode.Light)
    @Test fun downloadingDark()=capture("downloading-dark",true,ThemeMode.Dark)

    private fun capture(name:String,downloading:Boolean,theme:ThemeMode){
        composeRule.setContent{
            PingogramTheme(themeMode=theme,dynamicColor=false){
                Surface(Modifier.fillMaxSize()){
                    Column{
                        YeChatUpdateCapsule("0.7.34",downloading,if(downloading)42 else null,false,null,{}, {})
                    }
                }
            }
        }
        composeRule.mainClock.autoAdvance=false
        composeRule.mainClock.advanceTimeBy(600)
        composeRule.waitForIdle()
        val bitmap=composeRule.onNodeWithTag("yechat-update-capsule").captureToImage().asAndroidBitmap()
        val output=File("build/outputs/yechat-preview/$name.png")
        output.parentFile?.mkdirs()
        output.outputStream().use{assertTrue(bitmap.compress(Bitmap.CompressFormat.PNG,100,it))}
    }
}
