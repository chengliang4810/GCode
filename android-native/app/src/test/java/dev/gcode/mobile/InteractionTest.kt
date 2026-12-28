package dev.gcode.mobile

import org.junit.Assert.*
import org.junit.Test

class InteractionTest {
    @Test fun pageGestureKeepsTheLeadingHalf() {
        assertFalse(canRevealActions(40f, 320, false))
        assertTrue(canRevealActions(280f, 320, false))
        assertTrue(canRevealActions(40f, 320, true))
        assertFalse(canRevealActions(280f, 320, true))
    }

    @Test fun centeredPageKeepsReadingSize() {
        assertEquals(1f, threadPageScale(0f), 0f)
        assertTrue(threadPageScale(.3f) > threadPageScale(.7f))
        assertEquals(threadPageScale(.5f), threadPageScale(-.5f), 0f)
        assertEquals(threadPageScale(1f), threadPageScale(2f), 0f)
    }

    @Test fun pairingLengthAllowsDisplaySeparators() {
        assertTrue(hasPairingCodeLength(" ABCD-23_4 5 "))
        assertFalse(hasPairingCodeLength("ABC-1234"))
        assertFalse(hasPairingCodeLength(""))
    }
}
