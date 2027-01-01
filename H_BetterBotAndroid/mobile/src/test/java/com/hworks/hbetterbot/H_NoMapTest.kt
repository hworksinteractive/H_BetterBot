package com.hworks.hbetterbot

import com.hworks.hbetterbot.net.H_ApiException
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** Which answers mean "this robot has no map yet" on the Map tab, and which stay an error. */
class H_NoMapTest {
    @Test fun noMapAnswers() {
        assertTrue(isNoMap(H_ApiException(404, "No map yet. The robot makes it on its first clean.")))
        assertTrue(isNoMap(H_NoMapException()))
    }

    @Test fun realErrorsStayErrors() {
        assertFalse(isNoMap(H_ApiException(500, "Unexpected end of JSON input")))
        assertFalse(isNoMap(H_ApiException(500, "Open /data/runs/x.json: no such file or directory")))
        // the relay's own 404 (the robot's tunnel is down) is not the robot speaking
        assertFalse(isNoMap(H_ApiException(404, "The robot is offline", noRobot = true)))
        assertFalse(isNoMap(java.net.SocketTimeoutException()))
    }
}
