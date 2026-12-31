package dev.gcode.mobile

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.unit.dp
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import kotlinx.coroutines.runBlocking
import org.junit.Test

class VisualSystemTest {
    private fun contrast(ink: Color, surface: Color): Float {
        val a = ink.luminance()
        val b = surface.luminance()
        return (maxOf(a, b) + .05f) / (minOf(a, b) + .05f)
    }

    @Test fun originalPalettePreservesBothAppearances() {
        fun check(role: Dyn, light: Long, dark: Long) {
            assertEquals(hex(light), role.light)
            assertEquals(hex(dark), role.dark)
        }
        with(Theme.P) {
            check(background, 0xffffff, 0x1a1a1e)
            check(grouped, 0xf4f4f6, 0x1a1a1e)
            check(primary, 0x45474e, 0xc6c8ce)
            check(mutedForeground, 0x85858d, 0x8b8b94)
            check(input, 0xe3e3e8, 0x333339)
            check(destructive, 0xd64545, 0xf28b82)
            check(Theme.Status.P.waiting, 0xae7d53, 0xcba887)
            check(Theme.Status.P.done, 0x5b8a74, 0x7ba791)
            check(Theme.Status.P.failed, 0xa9605a, 0xc98a84)
            check(Theme.Status.P.merged, 0x786ba3, 0x9e94c2)
            for (dark in listOf(false, true)) {
                assertEquals(border.resolve(dark), input.resolve(dark))
                assertEquals(primary.resolve(dark), Theme.Deck.mic.resolve(dark))
                assertEquals(secondary.resolve(dark), chatUser.resolve(dark))
            }
        }
    }

    @Test fun bothAppearancesKeepBodyAndActionTextLegible() {
        with(Theme.P) {
            for (dark in listOf(false, true)) {
                fun check(fg: Dyn, bg: Dyn) {
                    val ratio = contrast(fg.resolve(dark), bg.resolve(dark))
                    assertTrue("dark=$dark: ${fg.resolve(dark)} over ${bg.resolve(dark)} has contrast $ratio", ratio >= 4.5f)
                }
                for (surface in listOf(background, grouped, card, popover, muted)) {
                    check(foreground, surface)
                    check(fg2, surface)
                    check(primary, surface)
                    check(ctlFg, surface)
                }
                check(ctlFg, surfaceCard)
                check(ctlFg, surfaceCardPicked)
                check(chatUserForeground, chatUser)
                check(primaryForeground, primary)
                check(primary, selection)
                check(Theme.Status.P.failed, card)
            }
        }
    }

    @Test fun composerAndPressMotionStayBounded() {
        assertEquals(20.dp, ComposerBarLayout.cardRadius)
        assertTrue(ComposerBarLayout.actionSize >= 48.dp)
        assertEquals(18.dp, Theme.Radius.bubble)
        assertEquals(0, ComposerBarLayout.spec<Float>(true).durationMillis)
        assertEquals(200, ComposerBarLayout.spec<Float>(false).durationMillis)
        for (curve in listOf(Motion.enter, Motion.move)) {
            var previous = 0f
            for (i in 0..100) {
                val value = curve.transform(i / 100f)
                assertTrue(value in previous..1f)
                previous = value
            }
            assertEquals(1f, previous, 0f)
        }
    }

    @Test fun reducedSheetUsesItsFinalPositionAndStillFollowsDrag() = runBlocking {
        val sheet = SheetMotion(false, { true }) { true }
        sheet.rests(hidden = 900f, medium = 420f, large = 40f)
        assertEquals(420f, sheet.top, 0f)
        sheet.open()
        assertTrue(!sheet.flying)
        assertEquals(60f, sheet.drag(60f), 0f)
        assertEquals(480f, sheet.top, 0f)
        sheet.hide()
        assertEquals(900f, sheet.top, 0f)
        assertTrue(sheet.closed)
        sheet.show()
        assertEquals(420f, sheet.top, 0f)
        assertTrue(!sheet.closed)
    }
}
