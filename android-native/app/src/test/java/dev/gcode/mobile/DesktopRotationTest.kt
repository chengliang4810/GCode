package dev.gcode.mobile

import androidx.compose.ui.geometry.Size
import org.junit.Assert.assertEquals
import org.junit.Test

class DesktopRotationTest {
    @Test fun rotateWideDesktopAndReturn() {
        val portrait = Size(360f, 800f)
        val landscape = Size(800f, 360f)
        val display = Size(1440f, 810f)
        fun size(mode: ScreenScaleMode, room: Size) = mode.contentSize(16f / 9f, room, display)
        assertEquals(Size(360f, 202.5f), size(ScreenScaleMode.Fit, portrait))
        assertEquals(Size(640f, 360f), size(ScreenScaleMode.Fit, landscape))
        assertEquals(Size(800f, 450f), size(ScreenScaleMode.Fill, landscape))
        assertEquals(display, size(ScreenScaleMode.Original, landscape))
        assertEquals(Size(360f, 202.5f), size(ScreenScaleMode.Fit, portrait))
    }
}
