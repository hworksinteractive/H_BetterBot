package com.hworks.hbetterbot.ui

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import com.hworks.hbetterbot.net.H_Room
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class H_RoomOrderTest {
    private fun rooms(vararg ids: String) = ids.map { H_Room(it, "name $it") }
    private fun ids(rooms: List<H_Room>) = rooms.map { it.id }

    @Test fun applyMergesWithTheRobotsRooms() {
        assertEquals(listOf("A", "B", "C"), ids(H_RoomOrder.apply(rooms("A", "B", "C"), emptyList())))
        assertEquals(listOf("C", "A", "B"), ids(H_RoomOrder.apply(rooms("A", "B", "C"), listOf("C", "A", "B"))))
        assertEquals("merged away", listOf("C", "A"), ids(H_RoomOrder.apply(rooms("A", "C"), listOf("C", "B", "A"))))
        assertEquals("new rooms after", listOf("B", "A", "C", "D"), ids(H_RoomOrder.apply(rooms("A", "B", "C", "D"), listOf("B", "A"))))
    }

    @Test fun moveShiftsTheOthers() {
        val o = listOf("A", "B", "C", "D")
        assertEquals(listOf("C", "A", "B", "D"), H_RoomOrder.move(o, "C", 0))
        assertEquals(listOf("B", "C", "A", "D"), H_RoomOrder.move(o, "A", 2))
        assertEquals(listOf("A", "B", "C", "D"), H_RoomOrder.move(o, "D", 3))
        assertEquals(listOf("B", "C", "D", "A"), H_RoomOrder.move(o, "A", 99))
        assertEquals(o, H_RoomOrder.move(o, "X", 0))
    }

    @Test fun targetIsTheChipUnderTheFinger() {
        val order = listOf("A", "B", "C")
        val b = mapOf("A" to Rect(0f, 0f, 100f, 40f), "B" to Rect(110f, 0f, 200f, 40f), "C" to Rect(0f, 50f, 80f, 90f))
        assertEquals(1, H_RoomOrder.targetIndex(order, b, Offset(150f, 20f)))
        assertEquals(2, H_RoomOrder.targetIndex(order, b, Offset(40f, 70f)))
        assertNull("between chips", H_RoomOrder.targetIndex(order, b, Offset(105f, 20f)))
    }
}
