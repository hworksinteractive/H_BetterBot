package com.hworks.hbetterbot.ui

import com.hworks.hbetterbot.net.H_CleanMode
import com.hworks.hbetterbot.net.H_PassesProgress
import com.hworks.hbetterbot.net.H_RobotApi
import com.hworks.hbetterbot.net.H_RobotState
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Several passes: what is sent to the robot, the summary line, the progress words. */
class H_PassesTest {
    private val json = H_RobotApi(savedPassword = { null }).json

    private fun String.plain() = replace('\u00A0', ' ')

    @Test fun theModeCarriesItsPasses() {
        val m = json.decodeFromString(H_CleanMode.serializer(), """{"type":"sweep","suction":2,"water":1,"passes":2,"passesMax":5}""")
        val four = m.copy(passes = 4)
        val sent = json.encodeToString(H_CleanMode.serializer(), four)
        assertTrue(sent, "\"passes\":4" in sent)
        assertEquals("Vacuum · Standard · 4 passes", modeText(four, full = true).plain())
    }

    @Test fun progressWords() {
        assertEquals("Passes 1 and 2 of 4" to "Back on the dock, the robot washes its mop and goes again.", passesWords(H_PassesProgress(total = 4, running = 2)))
        assertEquals("Pass 5 of 5", passesWords(H_PassesProgress(total = 5, done = 4, running = 1)).first)
        assertEquals("2 of 4 passes done" to "The next starts after the mop wash.", passesWords(H_PassesProgress(total = 4, done = 2, waiting = "wash")))
        assertEquals("The next starts when the battery reaches 40%.", passesWords(H_PassesProgress(total = 3, done = 2, waiting = "battery", needBattery = 40)).second)
        assertEquals("The next starts once the robot is back on its dock.", passesWords(H_PassesProgress(total = 3, done = 2, waiting = "dock")).second)
        assertEquals("The next starts in a moment.", passesWords(H_PassesProgress(total = 3, done = 2, waiting = "start")).second)
        assertEquals("Passes 1 and 2 of 4" to "The battery got low: the robot charges at its dock, then carries on.", passesWords(H_PassesProgress(total = 4, running = 2, waiting = "charge")))
    }

    @Test fun theStateCarriesThePlanOrItsNote() {
        val s = json.decodeFromString(H_RobotState.serializer(), """{"state":"docked","passes":{"total":3,"done":2,"running":0,"waiting":"battery","needBattery":40}}""")
        assertEquals(H_PassesProgress(total = 3, done = 2, running = 0, waiting = "battery", needBattery = 40), s.passes)
        val plain = json.decodeFromString(H_RobotState.serializer(), """{"state":"docked"}""")
        assertNull(plain.passes)
        assertNull(plain.passesNote)
        val note = json.decodeFromString(H_RobotState.serializer(), """{"state":"docked","passesNote":"The robot reports a problem, so the other passes won't run."}""")
        assertEquals("The robot reports a problem, so the other passes won't run.", note.passesNote)
    }
}
