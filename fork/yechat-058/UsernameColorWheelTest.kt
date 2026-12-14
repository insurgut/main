package dev.kyralabs.pingogram.navigation

import androidx.compose.ui.graphics.Color
import org.junit.Assert.assertEquals
import org.junit.Test

class UsernameColorWheelTest {
    @Test
    fun `directions match the clockwise sweep shader`() {
        assertEquals(0f, usernameWheelTurn(1f, 0f), .0001f)
        assertEquals(.25f, usernameWheelTurn(0f, 1f), .0001f)
        assertEquals(.5f, usernameWheelTurn(-1f, 0f), .0001f)
        assertEquals(.75f, usernameWheelTurn(0f, -1f), .0001f)
    }

    @Test
    fun `opening and saving an existing color keeps its RGB exactly`() {
        for (rgb in listOf(0x000000, 0xFFFFFF, 0xFF0000, 0x00FF00, 0x0000FF, 0x45A882, 0x18071A, 0x8A5071, 0x616161)) {
            val expected = "#" + rgb.toString(16).padStart(6, '0').uppercase()
            assertEquals(expected, Color(0xFF000000 or rgb.toLong()).toWheelColor().hex())
        }
    }

    @Test
    fun `inner saturation and brightness are independent of hue`() {
        val blue = WheelColor(240f, 1f, 1f)
        assertEquals("#0000FF", blue.hex())
        assertEquals("#FFFFFF", blue.copy(saturation = 0f).hex())
        assertEquals("#000080", blue.copy(value = .5f).hex())
        assertEquals(10f, WheelColor(355f, .8f, .3f).hueBy(15f).hue, .0001f)
    }
}
