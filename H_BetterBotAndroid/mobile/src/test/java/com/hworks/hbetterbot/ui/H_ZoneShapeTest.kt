package com.hworks.hbetterbot.ui

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** Guards real zones: only a plain upright rectangle may be moved / resized (saved as its bounding box). */
class H_ZoneShapeTest {
    @Test fun uprightRectanglesAreEditable() {
        assertTrue(isUprightRect(listOf(1.0, 1.0, 3.0, 1.0, 3.0, 2.0, 1.0, 2.0)))
        assertTrue(isUprightRect(listOf(1.0, 1.0, 1.0, 2.0, 3.0, 2.0, 3.0, 1.0))) // other winding
    }

    @Test fun everythingElseIsDeleteOnly() {
        assertFalse(isUprightRect(listOf(6.0, 5.0, 7.0, 5.5, 6.6, 6.4, 5.6, 5.9))) // rotated
        assertFalse(isUprightRect(listOf(0.0, 0.0, 1.0, 0.0, 0.5, 1.0))) // triangle
        assertFalse(isUprightRect(listOf(0.0, 0.0, 2.0, 0.0, 2.0, 1.0, 1.0, 1.5, 0.0, 1.0))) // five points
        assertFalse(isUprightRect(listOf(0.0, 0.0, 0.0, 0.0, 1.0, 1.0, 1.0, 1.0))) // repeated points
        assertFalse(isUprightRect(null))
    }
}
