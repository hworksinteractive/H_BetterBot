package com.hworks.hbetterbot.ui

import com.hworks.hbetterbot.H_RunClock
import com.hworks.hbetterbot.net.H_ApiException
import com.hworks.hbetterbot.net.H_CleanMode
import com.hworks.hbetterbot.net.H_Offline
import com.hworks.hbetterbot.net.H_RobotProblem
import com.hworks.hbetterbot.net.H_RobotState
import com.hworks.hbetterbot.net.H_RunDto
import com.hworks.hbetterbot.net.RELAY_NO_ROBOT
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.time.LocalDateTime
import java.time.ZoneId

/** Home's words: the state's detail line, the mode summary, and why the robot can't be reached. */
class H_HomeWordsTest {
    private fun at(y: Int, mo: Int, d: Int, h: Int, mi: Int) =
        LocalDateTime.of(y, mo, d, h, mi).atZone(ZoneId.systemDefault()).toInstant().toEpochMilli()

    private val now = at(2026, 12, 29, 21, 30)

    // the line keeps each part together with no-break spaces
    private fun String.plain() = replace('\u00A0', ' ')

    @Test fun offlineCauses() {
        assertEquals(H_Offline.Home, H_Offline.of(java.net.ConnectException("refused"), away = false))
        assertEquals(H_Offline.Relay, H_Offline.of(java.net.SocketTimeoutException(), away = true))
        assertEquals(H_Offline.RelayNoRobot, H_Offline.of(H_ApiException(502, RELAY_NO_ROBOT, noRobot = true), away = true))
        assertEquals(H_Offline.RobotError, H_Offline.of(H_ApiException(500, "boom"), away = false))
        assertEquals(H_Offline.OtherRobot, H_Offline.of(com.hworks.hbetterbot.net.H_OtherRobotException(), away = false))
    }

    @Test fun modeSummaryUsesFullWords() {
        val m = H_CleanMode(type = "sweep_mop", fanLevel = 2, waterLevel = 2, passes = 1)
        assertEquals("Vac and mop · Standard · Medium water · Once", modeText(m, full = true).plain())
        assertEquals("Vac and mop · Medium", modeText(m).plain())
        assertEquals("Vacuum · Max · Twice", modeText(H_CleanMode(type = "sweep", fanLevel = 4, waterLevel = 3, passes = 2), full = true).plain())
        assertEquals("Vac then mop · Custom", modeText(H_CleanMode(type = "first_sweep_then_mop", waterLevel = 5)).plain())
    }

    @Test fun lastCleanNamesTheDay() {
        val today = H_RunDto(id = "a", started = at(2026, 12, 29, 9, 12), ended = at(2026, 12, 29, 9, 46), seconds = 34 * 60, areaM2 = 41.3)
        assertEquals("Last clean today 09:12 · 34 min · about 41 m²", lastCleanText(today, now).plain())
        val yesterday = today.copy(started = at(2026, 12, 28, 18, 40), areaM2 = 6.25)
        assertEquals("Last clean yesterday 18:40 · 34 min · about 6.3 m²", lastCleanText(yesterday, now).plain())
    }

    @Test fun timesAndDaysFollowThePhone() {
        val run = H_RunDto(id = "a", started = at(2026, 12, 27, 18, 40), seconds = 34 * 60, areaM2 = 41.3)
        assertEquals("Today", dayText(at(2026, 12, 29, 0, 5), now))
        assertEquals("Yesterday", dayText(at(2026, 12, 28, 23, 55), now))
        assertEquals("Sun 27 Dec", dayText(run.started, now))
        assertEquals("Last clean Sun 27 Dec 18:40 · 34 min · about 41 m²", lastCleanText(run, now).plain())
        try {
            H_TimeStyle.is24h = false
            H_TimeStyle.dayFirst = false
            assertEquals("Sun, Dec 27", dayText(run.started, now))
            assertEquals("6:40 PM", clock(run.started))
            assertEquals("Last clean Sun, Dec 27 6:40 PM · 34 min · about 41 m²", lastCleanText(run, now).plain())
        } finally {
            H_TimeStyle.is24h = true
            H_TimeStyle.dayFirst = true
        }
    }

    @Test fun detailLineFollowsTheState() {
        val docked = H_RobotState(state = "docked", charging = true)
        val runs = listOf(
            H_RunDto(id = "old", started = at(2026, 12, 28, 18, 40), ended = at(2026, 12, 28, 19, 0), seconds = 1200),
            H_RunDto(id = "new", started = at(2026, 12, 29, 9, 12), ended = at(2026, 12, 29, 9, 46), seconds = 2040),
        )
        assertEquals("Last clean today 09:12 · 34 min", detailLine(docked, offline = false, clock = null, runs = runs, now = now)?.plain())
        assertEquals("Last known: Charging", detailLine(docked, offline = true, clock = null, runs = runs, now = now))
        val started = now - 12 * 60_000
        assertEquals("12 min so far", detailLine(H_RobotState(state = "cleaning"), false, H_RunClock(started), null, now)?.plain())
        assertEquals("Paused after 5 min", detailLine(H_RobotState(state = "paused"), false, H_RunClock(started, pausedAt = started + 5 * 60_000), null, now)?.plain())
        assertEquals("On the way to the dock", detailLine(H_RobotState(state = "returning"), false, null, null, now))
        // the first minute still has its line, so the card keeps its height
        assertEquals("Just started", detailLine(H_RobotState(state = "cleaning"), false, H_RunClock(now - 20_000), null, now))
        assertEquals("Paused after less than a minute", detailLine(H_RobotState(state = "paused"), false, H_RunClock(now - 50_000, pausedAt = now - 20_000), null, now))
        // not known yet, or a phone clock behind the robot's: left out
        assertNull(detailLine(H_RobotState(state = "cleaning"), false, null, null, now))
        assertNull(detailLine(H_RobotState(state = "cleaning"), false, H_RunClock(now + 60_000), null, now))
        assertNull(detailLine(H_RobotState(state = "error"), false, null, runs, now))
    }

    /** A robot that got stuck keeps its state's word, in red with the triangle; on its dock or on its way a problem can wait. */
    @Test fun aStuckRobotNeedsAHand() {
        val stuck = listOf(H_RobotProblem("Stuck", "Free the robot and put it on flat, open floor."))
        for ((state, word) in listOf("paused" to "Paused", "idle" to "Idle")) {
            val look = H_RobotState(state = state, problems = stuck).look()
            assertEquals(H_StateLook(word, H_Palette.Danger, problem = true), look)
            assertEquals("Offline", H_RobotState(state = state, problems = stuck).look(offline = true).label)
            assertEquals("Driving", H_RobotState(state = state, problems = stuck).look(driving = true).label)
        }
        for (robot in listOf(H_RobotState(state = "docked", docked = true), H_RobotState(state = "cleaning"), H_RobotState(state = "returning"))) {
            assertEquals(robot.look(), robot.copy(problems = stuck).look())
        }
        // a robot build from before the field, and one that has nothing to say
        assertEquals(H_StateLook("Paused", H_Palette.Amber), H_RobotState(state = "paused").look())
        assertEquals(H_StateLook("Paused", H_Palette.Amber), H_RobotState(state = "paused", problems = emptyList()).look())
    }

    @Test fun robotSettingNamesInSentenceCase() {
        assertEquals("Auto-empty dust", sentenceCase("Auto-Empty Dust"))
        assertEquals("AI obstacle avoidance", sentenceCase("AI Obstacle Avoidance"))
        assertEquals("Carpet behavior", sentenceCase("Carpet Behavior"))
        assertEquals("Volume", sentenceCase("Volume"))
    }
}
