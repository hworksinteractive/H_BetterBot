package com.hworks.hbetterbot.ui

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import com.hworks.hbetterbot.net.H_Room

/** The room layout the user drags into place (the robot stores it; the app and the web page show it). */
object H_RoomOrder {
    /** [rooms] in the order of [ids]; ids that no longer exist are skipped, rooms not in [ids] keep their order after them. */
    fun apply(rooms: List<H_Room>, ids: List<String>): List<H_Room> {
        if (ids.isEmpty() || rooms.size < 2) return rooms
        val byId = rooms.associateBy { it.id }
        val first = ids.distinct().mapNotNull { byId[it] }
        val placed = first.map { it.id }.toSet()
        return first + rooms.filter { it.id !in placed }
    }

    /** [order] with [id] moved to [to] (the others shift up / down). */
    fun move(order: List<String>, id: String, to: Int): List<String> {
        val from = order.indexOf(id)
        if (from < 0) return order
        val out = order.toMutableList()
        out.removeAt(from)
        out.add(to.coerceIn(0, out.size), id)
        return out
    }

    /** The chip under [point] (in the row's coordinates), or null between chips: the dragged one then stays put. */
    fun targetIndex(order: List<String>, bounds: Map<String, Rect>, point: Offset): Int? {
        val hit = order.indexOfFirst { bounds[it]?.contains(point) == true }
        return hit.takeIf { it >= 0 }
    }
}
