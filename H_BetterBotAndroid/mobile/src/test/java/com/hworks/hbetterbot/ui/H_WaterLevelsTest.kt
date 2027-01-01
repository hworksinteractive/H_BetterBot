package com.hworks.hbetterbot.ui

import com.hworks.hbetterbot.net.H_CustomWater
import com.hworks.hbetterbot.net.H_WaterInfo
import com.hworks.hbetterbot.net.H_WaterLevel
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** The water row and the info sheet follow what the robot reports, never a hard-coded table. */
class H_WaterLevelsTest {
    // GET /api/water of a robot with the tuned table installed.
    private val tunedJson = """{"tuned":true,"levels":[
        {"level":1,"label":"Low","onMs":200,"offMs":40000},{"level":2,"label":"Medium","onMs":200,"offMs":30000},
        {"level":3,"label":"High","onMs":300,"offMs":20000},{"level":4,"label":"Very high","onMs":400,"offMs":10000},
        {"level":5,"label":"Custom","onMs":600,"offMs":5000}]}"""
    private val json = Json { ignoreUnknownKeys = true }

    @Test fun tunedRobotOffersFiveLevels() {
        val water = json.decodeFromString(H_WaterInfo.serializer(), tunedJson)
        assertEquals(listOf(1 to "Low", 2 to "Medium", 3 to "High", 4 to "Very high", 5 to "Custom"), waterChoices(water))
    }

    @Test fun unknownRobotFallsBackToLowMediumHigh() {
        assertEquals(listOf(1 to "Low", 2 to "Medium", 3 to "High"), waterChoices(null))
        assertEquals(listOf(1 to "Low", 2 to "Medium", 3 to "High"), waterChoices(H_WaterInfo(tuned = false, levels = emptyList())))
    }

    @Test fun customWaterIsDecodedWithItsLimits() {
        val w = json.decodeFromString(
            H_WaterInfo.serializer(),
            """{"tuned":true,"levels":[],"custom":{"level":5,"onMs":300,"offMs":9000,"minOnMs":100,"maxOnMs":1000,"minOffMs":6000,"maxOffMs":60000,"minTankMinutes":6.81,"squirtUnits":1,"openUnitsPerSecond":0.84,"tankUnits":77}}""",
        )
        assertEquals(H_CustomWater(5, 300, 9000, 100, 1000, 6000, 60000, 6.81, 1.0, 0.84, 77.0), w.custom)
        assertEquals(0, H_WaterInfo().custom.level)
    }

    @Test fun tankMinutesFollowTheRobotsWaterModel() {
        val c = H_CustomWater()
        // The tank tests the model was fitted to: about 3.5 min at 0.2 s every 3 s, about 2.25 min at 0.5 s every 2 s.
        assertEquals(3.5, c.tankMinutes(200, 3000), 0.3)
        assertEquals(2.25, c.tankMinutes(500, 2000), 0.25)
    }

    // Low and Medium are SwitchBot's own, High and Very high our tuning, Custom the user's
    @Test fun infoLinesSayWhoseLevelItIsWithTheRobotsTiming() {
        val water = H_WaterInfo(
            tuned = true,
            levels = listOf(
                H_WaterLevel(1, "Low", 200, 40000), H_WaterLevel(2, "Medium", 200, 30000), H_WaterLevel(3, "High", 200, 10000),
                H_WaterLevel(4, "Very high", 200, 8000), H_WaterLevel(5, "Custom", 200, 6000),
            ),
            custom = H_CustomWater(level = 5, onMs = 200, offMs = 6000),
        )
        val w = water.levels.map { waterLevelWords(it, water).replace('\u00A0', ' ') }
        assertEquals("The SwitchBot app's one drop: a 0.2 s squirt every 40 s. A full tank lasts about 44 min.", w[0])
        assertEquals("The SwitchBot app's two drops: a 0.2 s squirt every 30 s. A full tank lasts about 33 min.", w[1])
        assertEquals("Our tuning, wetter than the robot's own High: a 0.2 s squirt every 10 s. A full tank lasts about 11 min.", w[2])
        assertEquals(
            "Curated by us, our pick for mopping: a 0.2 s squirt every 8 s. Plenty of water for a really clean floor, and the trips back to refill stay reasonable. A full tank lasts about 9 min.",
            w[3],
        )
        assertTrue(w[4], w[4].startsWith("Your own setting: a 0.2 s squirt every 6 s. Pick it, then tap Change"))
        // before Unlock: the robot's stock High, nothing claimed as ours
        assertEquals(
            "The robot's own setting: a 0.2 s squirt every 50 s. A full tank lasts about 55 min.",
            waterLevelWords(H_WaterLevel(3, "High", 200, 50000), H_WaterInfo(tuned = false)).replace('\u00A0', ' '),
        )
        // and it says so when that High is the drier one
        val stock = H_WaterInfo(tuned = false, levels = listOf(H_WaterLevel(1, "Low", 200, 40000), H_WaterLevel(3, "High", 200, 50000)))
        assertTrue(waterLevelWords(stock.levels[1], stock).contains("less water than Low until you unlock more levels."))
    }
}
