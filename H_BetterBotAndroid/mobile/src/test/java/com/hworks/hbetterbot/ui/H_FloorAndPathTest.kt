package com.hworks.hbetterbot.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The floor values and path codes the app relies on, as the robot uses them (captured on a real robot). */
class H_FloorAndPathTest {
    @Test fun floorChoicesAreTheRobotsValues() {
        // the robot refuses anything else
        assertEquals(listOf("wood_floor_h", "wood_floor_v", "ceramic", "tatami"), FloorChoices.map { it.first })
    }

    @Test fun onlyEdgeLapAndLinesCountAsCleaning() {
        assertTrue(1 in CleaningActions && 2 in CleaningActions)
        // 10 = back to the breakpoint after a refill, 23 = a hop between blocks inside an area (seen on a real run)
        for (driving in listOf(0, 3, 5, 6, 10, 23, 26)) assertFalse("$driving is driving", driving in CleaningActions)
    }

    /** RC sessions and Dock trips write a live path too; without a cleaning stroke it is not "Cleaning now". */
    @Test fun liveChipSaysCleaningOnlyOnceItCleans() {
        val rc = com.hworks.hbetterbot.net.H_TrackDto(points = listOf(0.0, 0.0, 0.0, -0.5), actions = listOf(0, 0), running = true, seconds = 13)
        assertEquals("On the way · 13\u00A0s", runChipText(null, rc, atDock = false))
        val cleaning = rc.copy(actions = listOf(3, 2))
        assertEquals("Cleaning now · 13\u00A0s", runChipText(null, cleaning, atDock = false))
        assertEquals("At the dock mid-run · 13\u00A0s", runChipText(null, cleaning, atDock = true))
        assertEquals(null, runChipText(null, com.hworks.hbetterbot.net.H_TrackDto(), atDock = false))
    }

    @Test fun durationsReadNaturally() {
        assertEquals("45\u00A0s", duration(45))
        assertEquals("3\u00A0min", duration(200))
        assertEquals("1\u00A0h 5\u00A0min", duration(3900))
    }
}
