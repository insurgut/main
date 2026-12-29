package dev.kyralabs.pingogram.feature.settings.ui

import android.graphics.Bitmap
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import dev.kyralabs.pingogram.core.domain.model.ChatAppearance
import dev.kyralabs.pingogram.core.domain.model.ThemeMode
import dev.kyralabs.pingogram.core.ui.theme.PingogramTheme
import dev.kyralabs.pingogram.feature.settings.R
import java.io.File
import org.junit.Assert.assertEquals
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
@Config(sdk=[34],qualifiers="ru-rRU-w411dp-h891dp-xxhdpi")
class YeChatAppearancePreviewTest {
    @get:Rule(order=0) val registration=ComponentActivityRegistration()
    @get:Rule(order=1) val rule=createAndroidComposeRule<ComponentActivity>()
    @Test fun light()=capture("appearance-chat-light",ThemeMode.Light)
    @Test fun dark()=capture("appearance-chat-dark",ThemeMode.Dark)
    @Test @Config(qualifiers="ru-rRU-w320dp-h640dp-xxhdpi",fontScale=1.5f)
    fun compact()=capture("appearance-chat-compact",ThemeMode.Dark)

    private fun capture(name:String,theme:ThemeMode){
        val appearance=ChatAppearance()
        rule.setContent{
            PingogramTheme(themeMode=theme,dynamicColor=false,chat=appearance){
                ChatAppearanceScreen(state=ChatAppearanceUiState.Content(appearance),
                    onTextScale={},onBubbleCorners={},onOpenWallpaper={},onBack={},
                    modifier=Modifier.fillMaxSize().testTag("appearance-preview"))
            }
        }
        rule.mainClock.autoAdvance=false
        rule.mainClock.advanceTimeBy(600)
        rule.waitForIdle()
        assertEquals("Какое пиво есть в меню?",rule.activity.getString(R.string.settings_chat_sample_first))
        rule.onNodeWithContentDescription(rule.activity.getString(R.string.settings_chat_preview)).assertIsDisplayed()
        val bitmap=rule.onNodeWithTag("appearance-preview").captureToImage().asAndroidBitmap()
        val output=File("build/outputs/yechat-preview/$name.png")
        output.parentFile?.mkdirs()
        output.outputStream().use{assertTrue(bitmap.compress(Bitmap.CompressFormat.PNG,100,it))}
    }
}
