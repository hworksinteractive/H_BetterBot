package com.hworks.hbetterbot.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateCentroid
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.snapshots.SnapshotStateList
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.geometry.toRect
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.hworks.hbetterbot.H_AppViewModel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import com.hworks.hbetterbot.net.H_RunDto
import com.hworks.hbetterbot.net.H_TrackDto
import com.hworks.hbetterbot.H_MapUi
import com.hworks.hbetterbot.net.H_MapDto
import com.hworks.hbetterbot.net.H_RoomGeom
import com.hworks.hbetterbot.net.H_Zone
import kotlin.math.abs
import kotlin.math.max
import kotlin.math.min

private enum class H_MapMode(val label: String) { Rooms("Rooms"), Area("Area"), Edit("Edit") }

/** What an editing gesture is working on. */
private sealed interface H_EditStep {
    data object None : H_EditStep
    /** Waiting for the second room to merge with [roomId]. */
    data class PickMerge(val roomId: String) : H_EditStep
    /** Drawing the split line across [roomId]; the line is set by a drag. */
    data class DrawSplit(val roomId: String) : H_EditStep
}

/**
 * A zone being edited: an existing one ([id] set) or a new one of [kind]. Only plain upright rectangles are
 * [editable]: saving any other shape as its bounding box would reshape the zone, so those can only be deleted.
 */
private data class H_ZoneDraft(val id: String?, val kind: String, val rect: H_RectM, val editable: Boolean = true)

/** True for a 4-point polygon whose edges are all horizontal or vertical (what the app can move / resize as is). */
internal fun isUprightRect(g: List<Double>?): Boolean {
    if (g == null || g.size != 8) return false
    val eps = 1e-6
    for (i in 0 until 4) {
        val j = (i + 1) % 4
        val sameX = abs(g[2 * i] - g[2 * j]) < eps
        val sameY = abs(g[2 * i + 1] - g[2 * j + 1]) < eps
        if (sameX == sameY) return false // a diagonal edge, or two points on top of each other
    }
    return true
}

private const val MAX_AREAS = 10
private const val MIN_SIDE = 0.3 // metres

/** An axis-aligned rectangle in world metres (y up, like the robot's map). */
private data class H_RectM(val x1: Double, val y1: Double, val x2: Double, val y2: Double) {
    val minX get() = min(x1, x2)
    val maxX get() = max(x1, x2)
    val minY get() = min(y1, y2)
    val maxY get() = max(y1, y2)
    fun polygon(): List<Double> = listOf(minX, minY, maxX, minY, maxX, maxY, minX, maxY)
    fun contains(x: Double, y: Double) = x in minX..maxX && y in minY..maxY
    fun moved(dx: Double, dy: Double) = H_RectM(x1 + dx, y1 + dy, x2 + dx, y2 + dy)
    /** Corners in order: bottom-left, bottom-right, top-right, top-left (world y up). */
    fun corners(): List<Pair<Double, Double>> = listOf(minX to minY, maxX to minY, maxX to maxY, minX to maxY)

    /** Moves corner [i] to (x, y), keeping the opposite corner fixed; it can't cross it or go under [MIN_SIDE]. */
    fun withCorner(i: Int, x: Double, y: Double): H_RectM {
        val (ox, oy) = corners()[(i + 2) % 4]
        val right = i == 1 || i == 2
        val top = i == 2 || i == 3
        val nx = if (right) max(x, ox + MIN_SIDE) else min(x, ox - MIN_SIDE)
        val ny = if (top) max(y, oy + MIN_SIDE) else min(y, oy - MIN_SIDE)
        return H_RectM(min(ox, nx), min(oy, ny), max(ox, nx), max(oy, ny))
    }

    companion object {
        fun bounds(g: List<Double>?): H_RectM? {
            if (g == null || g.size < 6) return null
            val xs = g.filterIndexed { i, _ -> i % 2 == 0 }
            val ys = g.filterIndexed { i, _ -> i % 2 == 1 }
            return H_RectM(xs.min(), ys.min(), xs.max(), ys.max())
        }
    }
}

/** World metres <-> map pixels, the same transform as the robot's web page (origin bottom-left). */
private class H_MapFrame(val dto: H_MapDto) {
    fun px(x: Double) = ((x - dto.originX) / dto.resolution).toFloat()
    fun py(y: Double) = (dto.height - (y - dto.originY) / dto.resolution).toFloat()
    fun worldX(px: Float) = dto.originX + px * dto.resolution
    fun worldY(py: Float) = dto.originY + (dto.height - py) * dto.resolution

    fun path(g: List<Double>?): Path? {
        if (g == null || g.size < 6) return null
        return Path().apply {
            moveTo(px(g[0]), py(g[1]))
            var i = 2
            while (i + 1 < g.size) { lineTo(px(g[i]), py(g[i + 1])); i += 2 }
            close()
        }
    }

    fun centroid(g: List<Double>?): Pair<Double, Double>? {
        if (g.isNullOrEmpty() || g.size < 2) return null
        var sx = 0.0; var sy = 0.0; var n = 0
        var i = 0
        while (i + 1 < g.size) { sx += g[i]; sy += g[i + 1]; n++; i += 2 }
        return sx / n to sy / n
    }
}

/** The view: map pixels fitted to the canvas, then the user's zoom and pan. */
private class H_MapView(val frame: H_MapFrame, val origin: Offset, val offset: Offset, val k: Float) {
    fun toScreen(x: Double, y: Double) = origin + offset + Offset(frame.px(x), frame.py(y)) * k
    fun toWorld(p: Offset): Pair<Double, Double> {
        val m = (p - origin - offset) / k
        return frame.worldX(m.x) to frame.worldY(m.y)
    }
}

private fun inside(g: List<Double>?, x: Double, y: Double): Boolean {
    if (g == null || g.size < 6) return false
    var hit = false
    val n = g.size / 2
    var j = n - 1
    for (i in 0 until n) {
        val xi = g[2 * i]; val yi = g[2 * i + 1]; val xj = g[2 * j]; val yj = g[2 * j + 1]
        if ((yi > y) != (yj > y) && x < (xj - xi) * (y - yi) / (yj - yi) + xi) hit = !hit
        j = i
    }
    return hit
}

private fun zoneColor(kind: String) = when (kind) {
    "no_go" -> H_Palette.NoGo
    "no_mop" -> H_Palette.NoMop
    "carpet" -> H_Palette.Carpet
    else -> H_Palette.Muted
}

private val ZoneKinds = listOf("no_go", "no_mop", "carpet")

/** Diagonal stripes over [r] (clip them to the shape first): how a no-go zone reads as a barrier, not a choice. */
private fun DrawScope.drawStripes(r: androidx.compose.ui.geometry.Rect, color: Color, gap: Float, width: Float) {
    var x = r.left - r.height
    while (x < r.right) {
        drawLine(color, Offset(x, r.bottom), Offset(x + r.height, r.top), strokeWidth = width)
        x += gap
    }
}

/**
 * What the zone marks on the map are, for the kinds this map has (nothing when it has none): each swatch drawn like
 * its zone. Red never appears here: on the map red is only what will be cleaned (picked rooms, the area box).
 */
@Composable
private fun ZoneLegend(kinds: List<String>) {
    if (kinds.isEmpty()) return
    val shown = ZoneKinds.filter { it in kinds }
    // read out as one line, so its words never stand beside the Edit panel's zone buttons of the same name
    val said = "Zones on the map: " + shown.joinToString(", ") { zoneLabel(it).removeSuffix(" zone") }
    Surface(shape = RoundedCornerShape(50), color = H_Palette.Surface.copy(alpha = 0.92f), modifier = Modifier.clearAndSetSemantics { contentDescription = said }) {
        Row(Modifier.padding(horizontal = 12.dp, vertical = 7.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            shown.forEach { kind ->
                Row(verticalAlignment = Alignment.CenterVertically) {
                    val color = zoneColor(kind)
                    Canvas(Modifier.size(14.dp)) {
                        drawRect(color.copy(alpha = 0.25f))
                        // the stripes start left of the box (see drawStripes), so they are kept inside it
                        if (kind == "no_go") clipRect { drawStripes(size.toRect(), color.copy(alpha = 0.7f), 4.dp.toPx(), 1.dp.toPx()) }
                        drawRect(color, style = Stroke(1.5.dp.toPx(), pathEffect = PathEffect.dashPathEffect(floatArrayOf(3.dp.toPx(), 2.dp.toPx()))))
                    }
                    Spacer(Modifier.width(6.dp))
                    Text(zoneLabel(kind).removeSuffix(" zone"), style = MaterialTheme.typography.labelMedium, color = H_Palette.Text)
                }
            }
        }
    }
}

private fun zoneLabel(kind: String) = when (kind) {
    "no_go" -> "No-go zone"
    "no_mop" -> "No-mop zone"
    "carpet" -> "Carpet"
    else -> "Zone"
}

/** What a finger landed on. */
private sealed interface H_Hit {
    data object Pan : H_Hit
    data class AreaBody(val index: Int) : H_Hit
    data class AreaCorner(val index: Int, val corner: Int) : H_Hit
    data object DraftBody : H_Hit
    data class DraftCorner(val corner: Int) : H_Hit
    data object SplitLine : H_Hit
}

@Composable
fun MapScreen(vm: H_AppViewModel, padding: PaddingValues, onMessageLift: (Dp) -> Unit = {}) {
    val map by vm.map.collectAsState()
    val error by vm.mapError.collectAsState()
    val missing by vm.mapMissing.collectAsState()
    val track by vm.track.collectAsState()
    val robot by vm.robot.collectAsState()
    val busy by vm.busy.collectAsState()
    val roomList by vm.rooms.collectAsState()
    val lifecycle = LocalLifecycleOwner.current.lifecycle

    var mode by rememberSaveable { mutableStateOf(H_MapMode.Rooms) }
    var selectedRooms by rememberSaveable { mutableStateOf(setOf<String>()) }
    var scale by remember { mutableFloatStateOf(1f) }
    var offset by remember { mutableStateOf(Offset.Zero) }
    // the drawn areas outlive a turn of the phone: saved as four numbers each
    val areas = rememberSaveable(saver = listSaver<SnapshotStateList<H_RectM>, Double>(
        save = { list -> list.flatMap { listOf(it.x1, it.y1, it.x2, it.y2) } },
        restore = { n -> mutableStateListOf(*n.chunked(4).map { H_RectM(it[0], it[1], it[2], it[3]) }.toTypedArray()) },
    )) { mutableStateListOf() }
    var activeArea by remember { mutableStateOf<Int?>(null) }
    var draft by remember { mutableStateOf<H_ZoneDraft?>(null) }
    var editRoom by remember { mutableStateOf<String?>(null) }
    var step by remember { mutableStateOf<H_EditStep>(H_EditStep.None) }
    var splitLine by remember { mutableStateOf<Pair<Pair<Double, Double>, Pair<Double, Double>>?>(null) }
    var dialog by remember { mutableStateOf<String?>(null) } // "rename" | "merge:<id>" | "split"
    val runs by vm.runs.collectAsState()
    val runsFailed by vm.runsFailed.collectAsState()
    var historyOpen by remember { mutableStateOf(false) }
    /** A run picked from the history: its path replaces the live one until closed. */
    var shownRun by remember { mutableStateOf<H_RunDto?>(null) }
    val scope = rememberCoroutineScope()
    // After 'Clean area' the areas are locked (no editing) until that run is over, like the SwitchBot app.
    // 0 = not locked; the time it was pressed, so a start that never happens unlocks after 90 s.
    var areaRunSince by rememberSaveable { mutableLongStateOf(0L) }
    var areaRunSeen by rememberSaveable { mutableStateOf(false) }
    val areaLocked = areaRunSince > 0L
    LaunchedEffect(track.running, robot?.state, areaRunSince) {
        if (areaRunSince > 0L) {
            val busy = track.running || robot?.state in setOf("cleaning", "returning", "paused")
            if (busy) areaRunSeen = true
            else if (areaRunSeen) { areaRunSince = 0L; areaRunSeen = false }
            else {
                // Not started yet: wait out the 90 s here (nothing else re-runs this if the robot never moves).
                // A start changes a key first, which cancels this wait.
                delay((90_000 - (System.currentTimeMillis() - areaRunSince)).coerceAtLeast(0L))
                areaRunSince = 0L; areaRunSeen = false
            }
        }
    }

    // a job or an RC drive changes the map under the user's hands: edits wait until the robot is done
    val robotBusy = track.running || robot?.state in setOf("cleaning", "returning", "paused")

    LaunchedEffect(Unit) { vm.loadMap() }
    // the message bar sits above the bottom panel while this tab shows one, back at the bottom when it closes
    DisposableEffect(Unit) { onDispose { onMessageLift(0.dp) } }
    LaunchedEffect(map == null) { if (map == null) onMessageLift(0.dp) }
    // a robot without a map makes one on its first run: look again once a run is over
    var wasRunning by remember { mutableStateOf(false) }
    LaunchedEffect(track.running) {
        if (wasRunning && !track.running && missing) vm.loadMap(force = true)
        wasRunning = track.running
    }
    LaunchedEffect(lifecycle) { lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { vm.pollTrack() } }

    fun clearEdit() {
        draft = null; editRoom = null; step = H_EditStep.None; splitLine = null
    }
    // a run that starts mid-edit closes the edit's dialog and its merge / split step; the pick stays, its buttons wait
    LaunchedEffect(robotBusy) {
        if (robotBusy) { dialog = null; step = H_EditStep.None; splitLine = null }
    }

    val handlePx = with(LocalDensity.current) { 26.dp.toPx() }
    val areaButtonPx = with(LocalDensity.current) { 24.dp.toPx() }
    val areaButtonOffPx = with(LocalDensity.current) { AREA_BUTTON_OFF_DP.dp.toPx() }
    val density = LocalDensity.current
    BoxWithConstraints(Modifier.fillMaxSize().padding(top = padding.calculateTopPadding(), bottom = padding.calculateBottomPadding())) {
        val wide = maxWidth > maxHeight
        val current = map
        var canvasSize by remember { mutableStateOf(IntSize.Zero) }
        // The whole map fitted to the canvas with a margin, then the user's zoom and pan on top.
        val view: H_MapView? = current?.let { c ->
            val dto = c.dto
            val fit = if (canvasSize.width == 0 || dto.width == 0 || dto.height == 0) 1f
            else minOf(canvasSize.width / dto.width.toFloat(), canvasSize.height / dto.height.toFloat()) * 0.9f
            val origin = Offset((canvasSize.width - dto.width * fit) / 2f, (canvasSize.height - dto.height * fit) / 2f)
            H_MapView(H_MapFrame(dto), origin, offset, fit * scale)
        }
        /** The world point in the middle of what is on screen: new areas and zones start there. */
        fun viewCenter(): Pair<Double, Double> = view!!.toWorld(Offset(canvasSize.width / 2f, canvasSize.height / 2f))
        /** Which of the active area's round buttons is under [p]: AREA_DELETE / DONE / MOVE / RESIZE, or null. */
        fun areaButtonAt(i: Int, p: Offset): Int? {
            val r = areas.getOrNull(i) ?: return null
            val v = view ?: return null
            // Buttons sit outside the box (like the SwitchBot app), so a tiny box keeps all four reachable;
            // the nearest one wins where their touch circles overlap.
            val o = areaButtonOffPx
            val spots = listOf(
                AREA_DELETE to v.toScreen(r.minX, r.maxY) + Offset(-o, -o), AREA_DONE to v.toScreen(r.maxX, r.maxY) + Offset(o, -o),
                AREA_MOVE to v.toScreen(r.minX, r.minY) + Offset(-o, o), AREA_RESIZE to v.toScreen(r.maxX, r.minY) + Offset(o, o),
            )
            return spots.map { it.first to (it.second - p).getDistance() }.filter { it.second <= areaButtonPx }.minByOrNull { it.second }?.first
        }
        when {
            current != null && view != null -> {
                val dto = current.dto
                val origin = view.origin
                // Only real rooms can be cleaned or edited: /api/rooms lists the ROOM_ labels.
                val roomIds = roomList.map { it.id }.toSet()
                val rooms = dto.rooms.orEmpty().filter { roomIds.isEmpty() || it.id in roomIds }
                val onTask = robot?.state in setOf("cleaning", "returning", "paused")
                // one way to pick a room, for a tap on the map and for TalkBack's room nodes alike
                val pickRoom: (H_RoomGeom) -> Unit = { r ->
                    when (mode) {
                        H_MapMode.Rooms -> if (!robotBusy) selectedRooms = if (r.id in selectedRooms) selectedRooms - r.id else selectedRooms + r.id
                        H_MapMode.Edit -> when (val s = step) {
                            is H_EditStep.PickMerge -> if (r.id != s.roomId && !robotBusy) dialog = "merge:${r.id}"
                            H_EditStep.None -> { editRoom = r.id; draft = null }
                            else -> {}
                        }
                        H_MapMode.Area -> {}
                    }
                }

                MapCanvas(
                    current = current, view = view,
                    track = shownRun?.let { H_TrackDto(points = it.points, actions = it.actions) } ?: track,
                    docked = robot?.docked == true && shownRun == null, onTask = onTask && shownRun == null,
                    rooms = rooms, selectedRooms = if (mode != H_MapMode.Rooms) setOfNotNull(editRoom) else if (robotBusy) emptySet() else selectedRooms,
                    areas = if (mode == H_MapMode.Area) areas else emptyList(), activeArea = activeArea,
                    draft = if (mode == H_MapMode.Edit) draft else null,
                    splitLine = if (step is H_EditStep.DrawSplit) splitLine else null,
                    onSize = { canvasSize = it },
                    hitTest = { p ->
                        // A corner's grab radius never covers more than a third of the shape, so the middle drags it.
                        fun grab(r: H_RectM): Float {
                            val a = view.toScreen(r.minX, r.minY); val b = view.toScreen(r.maxX, r.maxY)
                            return minOf(handlePx, minOf(abs(b.x - a.x), abs(b.y - a.y)) / 3f)
                        }
                        fun near(a: Offset, b: Offset, radius: Float) = (a - b).getDistance() <= radius
                        when (mode) {
                            H_MapMode.Area -> if (areaLocked) H_Hit.Pan else {
                                val a = activeArea
                                when (a?.let { areaButtonAt(it, p) }) {
                                    AREA_MOVE -> H_Hit.AreaBody(a)
                                    AREA_RESIZE -> H_Hit.AreaCorner(a, 1) // corner 1 = bottom-right on screen
                                    AREA_DELETE, AREA_DONE -> H_Hit.Pan // taps, handled in onTap
                                    else -> {
                                        val (wx, wy) = view.toWorld(p)
                                        val idx = areas.indexOfLast { it.contains(wx, wy) }
                                        if (idx >= 0) H_Hit.AreaBody(idx) else H_Hit.Pan
                                    }
                                }
                            }
                            H_MapMode.Edit -> {
                                val d = draft
                                if (step is H_EditStep.DrawSplit) H_Hit.SplitLine
                                else if (d != null && d.editable) {
                                    val corner = d.rect.corners().indexOfFirst { near(view.toScreen(it.first, it.second), p, grab(d.rect)) }
                                    val (wx, wy) = view.toWorld(p)
                                    if (corner >= 0) H_Hit.DraftCorner(corner) else if (d.rect.contains(wx, wy)) H_Hit.DraftBody else H_Hit.Pan
                                } else H_Hit.Pan
                            }
                            H_MapMode.Rooms -> H_Hit.Pan
                        }
                    },
                    onDrag = { hit, from, to ->
                        when (hit) {
                            H_Hit.Pan -> offset += to - from
                            is H_Hit.AreaBody -> {
                                val (ax, ay) = view.toWorld(from); val (bx, by) = view.toWorld(to)
                                areas[hit.index] = areas[hit.index].moved(bx - ax, by - ay)
                                activeArea = hit.index
                            }
                            is H_Hit.AreaCorner -> {
                                // by the drag distance: the resize button sits outside the corner, so snapping the
                                // corner to the finger would make the box jump on grab
                                val (ax, ay) = view.toWorld(from); val (bx, by) = view.toWorld(to)
                                val (cx, cy) = areas[hit.index].corners()[hit.corner]
                                areas[hit.index] = areas[hit.index].withCorner(hit.corner, cx + (bx - ax), cy + (by - ay))
                            }
                            H_Hit.DraftBody -> draft?.let {
                                val (ax, ay) = view.toWorld(from); val (bx, by) = view.toWorld(to)
                                draft = it.copy(rect = it.rect.moved(bx - ax, by - ay))
                            }
                            is H_Hit.DraftCorner -> draft?.let {
                                val (wx, wy) = view.toWorld(to)
                                draft = it.copy(rect = it.rect.withCorner(hit.corner, wx, wy))
                            }
                            H_Hit.SplitLine -> splitLine = (splitLine?.first ?: view.toWorld(from)) to view.toWorld(to)
                        }
                    },
                    onDragStart = { hit, at -> if (hit == H_Hit.SplitLine) splitLine = view.toWorld(at) to view.toWorld(at) },
                    onZoom = { centroid, pan, zoom ->
                        val newScale = (scale * zoom).coerceIn(0.6f, 12f)
                        val applied = newScale / scale
                        // Keep the point under the fingers still while zooming.
                        offset = centroid - origin - (centroid - origin - offset) * applied + pan
                        scale = newScale
                    },
                    onTap = { p ->
                        val (wx, wy) = view.toWorld(p)
                        val room = rooms.firstOrNull { inside(it.geometry, wx, wy) }
                        when (mode) {
                            H_MapMode.Rooms -> room?.let(pickRoom)
                            H_MapMode.Area -> if (!areaLocked) {
                                val a = activeArea
                                when (a?.let { areaButtonAt(it, p) }) {
                                    AREA_DELETE -> { areas.removeAt(a); activeArea = null }
                                    AREA_DONE -> activeArea = null
                                    AREA_MOVE, AREA_RESIZE -> {}
                                    else -> activeArea = areas.indexOfLast { it.contains(wx, wy) }.takeIf { it >= 0 }
                                }
                            }
                            H_MapMode.Edit -> when (val s = step) {
                                is H_EditStep.PickMerge -> room?.let(pickRoom)
                                is H_EditStep.DrawSplit -> {}
                                H_EditStep.None -> {
                                    val zone = dto.zones.orEmpty().lastOrNull { it.kind in setOf("no_go", "no_mop", "carpet") && inside(it.geometry, wx, wy) }
                                    when {
                                        draft != null && draft!!.rect.contains(wx, wy) -> {}
                                        zone != null -> {
                                            draft = H_RectM.bounds(zone.geometry)?.let { H_ZoneDraft(zone.id, zone.kind, it, editable = isUprightRect(zone.geometry)) }
                                            editRoom = null
                                        }
                                        room != null -> pickRoom(room)
                                        else -> clearEdit()
                                    }
                                }
                            }
                        }
                    },
                    onRoom = pickRoom.takeIf { (mode == H_MapMode.Rooms && !robotBusy) || (mode == H_MapMode.Edit && step !is H_EditStep.DrawSplit) },
                )
            }
            missing -> Column(Modifier.align(Alignment.Center).padding(horizontal = 40.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                Text("No map yet.", style = MaterialTheme.typography.titleMedium, color = H_Palette.Text)
                Spacer(Modifier.height(4.dp))
                Text("The robot makes it on its first clean.", style = MaterialTheme.typography.bodyMedium, color = H_Palette.Muted, textAlign = TextAlign.Center)
            }
            error != null -> Column(Modifier.align(Alignment.Center).padding(24.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                Text("Couldn't load the map", style = MaterialTheme.typography.titleMedium)
                Text(error!!, color = H_Palette.Muted, style = MaterialTheme.typography.bodySmall, textAlign = TextAlign.Center)
                Spacer(Modifier.height(12.dp))
                SmallButton("Try again", { vm.loadMap(force = true) })
            }
            else -> MapLoading(Modifier.align(Alignment.Center))
        }

        // Top: the mode switch and the run chip on the left; history, fit, reload on the right (most used on top).
        // Without a map only reload stays: nothing to pick, fit or draw a path on.
        Row(Modifier.fillMaxWidth().padding(16.dp), verticalAlignment = Alignment.Top) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (current != null) {
                    ModeSwitch(mode) { m -> mode = m; clearEdit(); activeArea = null }
                    RunChip(shownRun, track, atDock = robot?.docked == true) { shownRun = null }
                    ZoneLegend(current.dto.zones.orEmpty().map { it.kind }.filter { it in ZoneKinds }.distinct())
                }
            }
            Spacer(Modifier.width(8.dp))
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (current != null) {
                    RoundIcon(H_Icons.History, "Cleaning history") { historyOpen = true; vm.loadRuns() }
                    RoundIcon(H_Icons.MapRecenter, "Fit the map") { scale = 1f; offset = Offset.Zero }
                }
                RoundIcon(H_Icons.Refresh, "Reload the map") { vm.loadMap(force = true) }
            }
        }
        if (historyOpen) {
            RunsSheet(runs, runsFailed, onRetry = { vm.loadRuns() }, onPick = { picked ->
                historyOpen = false
                scope.launch { vm.fetchRun(picked.id)?.let { shownRun = it } }
            }, onDismiss = { historyOpen = false })
        }

        if (current != null && view != null) {
            val dto = current.dto
            val roomName = { id: String -> dto.rooms.orEmpty().firstOrNull { it.id == id }?.name?.ifBlank { null } ?: "Room" }
            val editing = "map" in busy || robotBusy
            // landscape: a 360 dp panel in the bottom right corner, so the map stays in view beside it
            Panel(
                (if (wide) Modifier.align(Alignment.BottomEnd).width(384.dp) else Modifier.align(Alignment.BottomCenter))
                    .onSizeChanged { onMessageLift(with(density) { it.height.toDp() }) },
            ) {
                when (mode) {
                    H_MapMode.Rooms -> if (robotBusy) {
                        // a run is on (the chip above says which): picks wait until it is over (hidden, kept); Stop is here
                        PanelRow("Rooms can be picked when the robot has finished.") {
                            StopButton(vm, busy)
                        }
                    } else {
                        // a room that was merged away or belongs to an older map is no longer picked
                        val picked = selectedRooms.filter { id -> dto.rooms.orEmpty().any { it.id == id } }
                        val names = picked.map(roomName)
                        PanelRow(if (names.isEmpty()) "Tap rooms to pick them" else names.joinToString(", "), muted = names.isEmpty()) {
                            if (names.isNotEmpty()) {
                                SmallButton("Clear", { selectedRooms = emptySet() })
                                SmallButton("Clean", { vm.cleanRooms(picked); selectedRooms = emptySet() }, enabled = "clean" !in busy, fill = H_Palette.Accent)
                            }
                        }
                    }
                    H_MapMode.Area -> if (areaLocked) {
                        // locked while the robot cleans them (the chip above says so): no editing, just stop
                        PanelRow(if (areas.size > 1) "The areas can be changed when the robot has finished." else "The area can be changed when the robot has finished.") {
                            StopButton(vm, busy)
                        }
                    } else {
                        PanelRow(
                            when {
                                areas.isEmpty() -> "Add an area, then move it and pull its corner to size it"
                                activeArea != null -> "Drag it to move · ✓ when it fits"
                                else -> if (areas.size == 1) "1 area" else "${areas.size} areas"
                            },
                            muted = areas.isEmpty(),
                        ) {}
                        Spacer(Modifier.height(8.dp))
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                            SmallButton("Add an area", {
                                // A 1.5 m square in the middle of what is on screen now.
                                val (cx, cy) = viewCenter()
                                areas.add(H_RectM(cx - 0.75, cy - 0.75, cx + 0.75, cy + 0.75))
                                activeArea = areas.lastIndex
                            }, enabled = areas.size < MAX_AREAS, icon = H_Icons.Plus)
                            Spacer(Modifier.weight(1f))
                            SmallButton(if (areas.size > 1) "Clean ${areas.size} areas" else "Clean area", {
                                // locked at once; a start the robot refuses unlocks again
                                vm.cleanAreas(areas.map { it.polygon() }) { areaRunSince = 0L; areaRunSeen = false }
                                activeArea = null
                                areaRunSince = System.currentTimeMillis(); areaRunSeen = false
                            }, enabled = areas.isNotEmpty() && "clean" !in busy, fill = H_Palette.Accent)
                        }
                    }
                    H_MapMode.Edit -> {
                        val d = draft
                        val r = editRoom
                        if (robotBusy) Text(
                            "The map can be changed when the robot has finished.",
                            style = MaterialTheme.typography.bodySmall, color = H_Palette.Muted, modifier = Modifier.padding(bottom = 8.dp),
                        )
                        when {
                            step is H_EditStep.PickMerge -> PanelRow("Tap the room to merge with ${roomName((step as H_EditStep.PickMerge).roomId)}") {
                                SmallButton("Cancel", { step = H_EditStep.None })
                            }
                            step is H_EditStep.DrawSplit -> PanelRow(if (splitLine == null) "Drag a line across ${roomName((step as H_EditStep.DrawSplit).roomId)}" else "Split along this line?") {
                                SmallButton("Cancel", { step = H_EditStep.None; splitLine = null })
                                SmallButton("Split", { dialog = "split" }, enabled = splitLine != null && !editing, fill = H_Palette.Accent)
                            }
                            d != null -> {
                                PanelRow(
                                    when {
                                        d.id == null -> "New ${zoneLabel(d.kind).lowercase()} · drag it or a corner"
                                        d.editable -> "${zoneLabel(d.kind)} · drag it or a corner"
                                        else -> "${zoneLabel(d.kind)} · this shape can't be moved here (only deleted); reshape it in the SwitchBot app"
                                    },
                                ) {}
                                Spacer(Modifier.height(8.dp))
                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                                    if (d.id != null) SmallButton("Delete", { dialog = "delete" }, enabled = !editing)
                                    Spacer(Modifier.weight(1f))
                                    SmallButton(if (d.editable) "Cancel" else "Close", { clearEdit() })
                                    if (d.editable) SmallButton("Save", {
                                        if (d.id == null) vm.addZone(d.kind, d.rect.polygon()) { clearEdit() }
                                        else vm.updateZone(d.id, d.rect.polygon()) { clearEdit() }
                                    }, enabled = !editing, fill = H_Palette.Accent)
                                }
                            }
                            r != null -> {
                                PanelRow(roomName(r)) {}
                                Spacer(Modifier.height(8.dp))
                                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    val each = Modifier.weight(1f)
                                    SmallButton("Rename", { dialog = "rename" }, each, !editing, inner = 4.dp)
                                    SmallButton("Merge", { step = H_EditStep.PickMerge(r) }, each, !editing, inner = 4.dp)
                                    SmallButton("Split", { step = H_EditStep.DrawSplit(r); splitLine = null }, each, !editing, inner = 4.dp)
                                    SmallButton("Floor", { dialog = "floor" }, each, !editing, inner = 4.dp)
                                }
                            }
                            else -> {
                                // while the robot works the line above says why nothing can change; no hint to tap then
                                if (!robotBusy) {
                                    PanelRow("Tap a zone or a room to edit it, or add a zone", muted = true) {}
                                    Spacer(Modifier.height(8.dp))
                                }
                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    listOf("no_go" to "No-go", "no_mop" to "No-mop", "carpet" to "Carpet").forEach { (kind, label) ->
                                        SmallButton(label, {
                                            val (cx, cy) = viewCenter()
                                            draft = H_ZoneDraft(null, kind, H_RectM(cx - 0.5, cy - 0.5, cx + 0.5, cy + 0.5))
                                            editRoom = null
                                        }, Modifier.weight(1f), !editing, inner = 4.dp)
                                    }
                                }
                            }
                        }
                    }
                }
            }

            // Dialogs for the room edits; the robot answers with its own message if it refuses.
            val dlg = dialog
            if (dlg == "floor" && editRoom != null) {
                val id = editRoom!!
                FloorDialog(roomName(id), dto.rooms.orEmpty().firstOrNull { it.id == id }?.floor.orEmpty(), onDismiss = { dialog = null }) { floor ->
                    dialog = null
                    vm.setRoomFloor(id, floor) { clearEdit() }
                }
            }
            if (dlg == "rename" && editRoom != null) {
                NameDialog("Rename room", roomName(editRoom!!), onDismiss = { dialog = null }) { name ->
                    dialog = null
                    vm.renameRoom(editRoom!!, name) { clearEdit() }
                }
            }
            if (dlg != null && dlg.startsWith("merge:")) {
                val other = dlg.removePrefix("merge:")
                val first = (step as? H_EditStep.PickMerge)?.roomId
                if (first != null) {
                    NameDialog("Merge ${roomName(first)} + ${roomName(other)}", roomName(first), onDismiss = { dialog = null }) { name ->
                        dialog = null
                        vm.mergeRooms(listOf(first, other), name) { clearEdit() }
                    }
                } else LaunchedEffect(Unit) { dialog = null }
            }
            if (dlg == "delete") {
                val d = draft
                if (d?.id != null) {
                    AskDialog("Delete this ${zoneLabel(d.kind).lowercase()}?", "Delete", { dialog = null; vm.deleteZone(d.id) { clearEdit() } }, { dialog = null }) {
                        Text("The robot will forget it. This can't be undone here.")
                    }
                } else LaunchedEffect(Unit) { dialog = null }
            }
            if (dlg == "split") {
                val id = (step as? H_EditStep.DrawSplit)?.roomId
                val line = splitLine
                if (id != null && line != null) {
                    NameDialog("Name of the new part", "${roomName(id)} 2", onDismiss = { dialog = null }) { name ->
                        dialog = null
                        vm.splitRoom(id, listOf(line.first.first, line.first.second, line.second.first, line.second.second), name) { clearEdit() }
                    }
                } else LaunchedEffect(Unit) { dialog = null }
            }
        }
    }
}

/** White with dark words: what stops something, as Disarm controls (red starts something). */
@Composable
private fun StopButton(vm: H_AppViewModel, busy: Set<String>) {
    SmallButton("Stop", { vm.command("cleaning/stop", "Stopped") }, enabled = "cleaning/stop" !in busy, fill = H_Palette.Text, icon = H_Icons.RunStop)
}

@Composable
private fun ModeSwitch(mode: H_MapMode, onChange: (H_MapMode) -> Unit) {
    Surface(shape = RoundedCornerShape(50), color = H_Palette.Surface.copy(alpha = 0.95f)) {
        Row {
            H_MapMode.entries.forEach { m ->
                val on = m == mode
                // the whole 48 dp segment takes the tap; the highlight is the pill 4 dp inside it
                Box(
                    Modifier
                        .heightIn(min = 48.dp)
                        .clip(RoundedCornerShape(50))
                        .clickable { if (!on) onChange(m) }
                        .padding(4.dp)
                        .clip(RoundedCornerShape(50))
                        .background(if (on) H_Palette.AccentDim else Color.Transparent)
                        .padding(horizontal = 14.dp, vertical = 8.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(m.label, style = MaterialTheme.typography.labelLarge, color = if (on) H_Palette.Text else H_Palette.Muted)
                }
            }
        }
    }
}

@Composable
private fun Panel(modifier: Modifier, content: @Composable () -> Unit) {
    // 16 dp from the screen's edges, like the cards on the other tabs
    Surface(modifier.fillMaxWidth().padding(16.dp), shape = MaterialTheme.shapes.large, color = H_Palette.Surface.copy(alpha = 0.97f)) {
        Column(Modifier.padding(horizontal = 16.dp, vertical = 12.dp)) { content() }
    }
}

@Composable
private fun PanelRow(text: String, muted: Boolean = false, actions: @Composable () -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
            text, style = MaterialTheme.typography.bodyMedium, color = if (muted) H_Palette.Muted else H_Palette.Text,
            modifier = Modifier.weight(1f), maxLines = 2, overflow = TextOverflow.Ellipsis,
        )
        Row(Modifier.padding(start = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) { actions() }
    }
}

@Composable
private fun NameDialog(title: String, initial: String, onDismiss: () -> Unit, onConfirm: (String) -> Unit) {
    var value by remember { mutableStateOf(TextFieldValue(initial, selection = TextRange(0, initial.length))) }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    AskDialog(title, "Save", { onConfirm(value.text.trim()) }, onDismiss, enabled = value.text.isNotBlank()) {
        OutlinedTextField(
            value = value,
            onValueChange = { value = if (it.text.length <= 40) it else value },
            singleLine = true,
            label = { Text("Name") },
            colors = fieldColors(),
            shape = FieldShape,
            modifier = Modifier.focusRequester(focus),
        )
    }
}

@Composable
private fun RoundIcon(icon: androidx.compose.ui.graphics.vector.ImageVector, label: String, onClick: () -> Unit) {
    Surface(shape = CircleShape, color = H_Palette.Surface.copy(alpha = 0.92f)) {
        IconButton(onClick = onClick) { Icon(icon, label, tint = H_Palette.Text) }
    }
}

/** While the map loads: the grey outline of a floor plan, pulsing, where the map will be (no spinner). */
@Composable
private fun MapLoading(modifier: Modifier) {
    val pulse = rememberInfiniteTransition(label = "map loading")
    val a by pulse.animateFloat(0.2f, 0.6f, infiniteRepeatable(tween(900), RepeatMode.Reverse), label = "alpha")
    Canvas(modifier.size(220.dp, 150.dp).semantics { contentDescription = "Loading the map" }) {
        val w = size.width
        val h = size.height
        val color = H_Palette.Muted.copy(alpha = a)
        val stroke = Stroke(width = 2.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round, pathEffect = PathEffect.cornerPathEffect(6.dp.toPx()))
        // an L-shaped flat with one inner wall that leaves a doorway
        val outline = Path().apply {
            moveTo(0f, 0f); lineTo(w * 0.6f, 0f); lineTo(w * 0.6f, h * 0.34f); lineTo(w, h * 0.34f)
            lineTo(w, h); lineTo(0f, h); close()
        }
        drawPath(outline, color, style = stroke)
        drawLine(color, Offset(w * 0.6f, h * 0.34f), Offset(w * 0.6f, h * 0.62f), strokeWidth = stroke.width, cap = StrokeCap.Round)
        drawLine(color, Offset(w * 0.6f, h * 0.86f), Offset(w * 0.6f, h), strokeWidth = stroke.width, cap = StrokeCap.Round)
    }
}

@Composable
private fun MapCanvas(
    current: H_MapUi,
    view: H_MapView,
    track: H_TrackDto,
    docked: Boolean,
    onTask: Boolean,
    rooms: List<H_RoomGeom>,
    selectedRooms: Set<String>,
    areas: List<H_RectM>,
    activeArea: Int?,
    draft: H_ZoneDraft?,
    splitLine: Pair<Pair<Double, Double>, Pair<Double, Double>>?,
    onSize: (IntSize) -> Unit,
    hitTest: (Offset) -> H_Hit,
    onDrag: (H_Hit, Offset, Offset) -> Unit,
    onDragStart: (H_Hit, Offset) -> Unit,
    onZoom: (Offset, Offset, Float) -> Unit,
    onTap: (Offset) -> Unit,
    onRoom: ((H_RoomGeom) -> Unit)?,
) {
    val dto = current.dto
    val frame = view.frame
    val zones: List<H_Zone> = dto.zones.orEmpty()
    val roomPaths = remember(dto, rooms) { rooms.associate { it.id to frame.path(it.geometry) } }
    val zonePaths = remember(dto) { zones.filter { it.kind != "base" }.associate { it.id to frame.path(it.geometry) } }
    val trackPaths = remember(dto, track) { H_TrackPaths(frame, track) }
    val measurer = rememberTextMeasurer()
    val handleR = with(LocalDensity.current) { 9.dp.toPx() }
    val buttonR = with(LocalDensity.current) { AREA_BUTTON_R_DP.dp.toPx() }

    // Gesture lambdas live as long as the pointer input; they must always call the newest ones.
    val latestHit by rememberUpdatedState(hitTest)
    val latestDrag by rememberUpdatedState(onDrag)
    val latestDragStart by rememberUpdatedState(onDragStart)
    val latestZoom by rememberUpdatedState(onZoom)
    val latestTap by rememberUpdatedState(onTap)
    var shown by remember { mutableStateOf(IntSize.Zero) }
    val half = with(LocalDensity.current) { 24.dp.toPx() }

    Box(Modifier.fillMaxSize()) {
    Canvas(
        Modifier
            .fillMaxSize()
            .onSizeChanged { shown = it; onSize(it) }
            .pointerInput(dto) {
                val slop = viewConfiguration.touchSlop
                awaitEachGesture {
                    val down = awaitFirstDown(requireUnconsumed = false)
                    var hit = latestHit(down.position)
                    var moved = false
                    var multi = false
                    while (true) {
                        val event = awaitPointerEvent()
                        val pressed = event.changes.filter { it.pressed }
                        if (pressed.isEmpty()) break
                        if (pressed.size >= 2) {
                            // Two fingers always zoom / pan the map, whatever the first finger was on.
                            multi = true; moved = true; hit = H_Hit.Pan
                            latestZoom(event.calculateCentroid(useCurrent = true), event.calculatePan(), event.calculateZoom())
                        } else if (!multi) {
                            val ch = pressed.first()
                            if (!moved && (ch.position - down.position).getDistance() > slop) {
                                moved = true
                                latestDragStart(hit, down.position)
                                latestDrag(hit, down.position, ch.position)
                            } else if (moved) {
                                latestDrag(hit, ch.previousPosition, ch.position)
                            }
                        }
                        event.changes.forEach { it.consume() }
                    }
                    if (!moved) latestTap(down.position)
                }
            }
    ) {
        val k = view.k
        val px = 1f / k // one screen pixel, in map pixels
        withTransform({
            translate(view.origin.x + view.offset.x, view.origin.y + view.offset.y)
            scale(k, k, pivot = Offset.Zero)
        }) {
            current.image?.let {
                drawImage(it, dstSize = IntSize(dto.width, dto.height), filterQuality = FilterQuality.None)
            }
            rooms.forEach { room ->
                val path = roomPaths[room.id] ?: return@forEach
                val on = room.id in selectedRooms
                // Rooms are greys; the picked one turns red.
                val color = if (on) H_Palette.Accent else H_Palette.Rooms[room.colorType.mod(H_Palette.Rooms.size)]
                drawPath(path, color.copy(alpha = if (on) 0.45f else 0.28f))
                clipPath(path) { drawFloor(room, frame, dto.resolution.toFloat(), px) }
                drawPath(path, color.copy(alpha = if (on) 1f else 0.7f), style = Stroke(width = (if (on) 3f else 1.5f) * px))
            }
            zones.forEach { zone ->
                val selected = draft?.id == zone.id
                if (selected && draft?.editable == true) return@forEach // drawn from the draft below
                val path = zonePaths[zone.id] ?: return@forEach
                val color = zoneColor(zone.kind)
                drawPath(path, color.copy(alpha = if (selected) 0.4f else 0.22f))
                if (zone.kind == "no_go") clipPath(path) { drawStripes(path.getBounds(), color.copy(alpha = 0.55f), 9f * px, 1.5f * px) }
                drawPath(path, color, style = if (selected) Stroke(width = 3f * px) else Stroke(width = 1.5f * px, pathEffect = PathEffect.dashPathEffect(floatArrayOf(6f * px, 4f * px))))
            }
            drawPath(trackPaths.driving, Color.White.copy(alpha = 0.28f), style = Stroke(width = 1.2f * px, cap = StrokeCap.Round))
            drawPath(trackPaths.cleaning, Color.White.copy(alpha = 0.92f), style = Stroke(width = 1.8f * px, cap = StrokeCap.Round, join = StrokeJoin.Round))
            val base = zones.firstOrNull { it.kind == "base" }?.geometry
            val dock = if (base != null && base.size >= 2) Offset(frame.px(base[0]), frame.py(base[1])) else null
            dock?.let {
                drawCircle(H_Palette.Muted, radius = 0.14f / dto.resolution.toFloat(), center = it)
                drawCircle(Color.White, radius = 0.14f / dto.resolution.toFloat(), center = it, style = Stroke(1.5f * px))
            }
            // Shown only where it is known: on the dock, or at the newest track point while a task runs.
            val robotAt = if (docked) dock
            else if (onTask && track.running && track.size >= 2) track.points!!.let { p -> Offset(frame.px(p[p.size - 2]), frame.py(p[p.size - 1])) } else null
            robotAt?.let {
                val r = 0.18f / dto.resolution.toFloat() // the S20 is 36.5 cm across
                // red only while it works, white while it rests
                val color = if (onTask) H_Palette.Accent else Color.White
                drawCircle(color.copy(alpha = 0.25f), radius = r * 1.8f, center = it)
                drawCircle(color, radius = r, center = it)
                drawCircle(if (onTask) Color.White else H_Palette.Background, radius = r, center = it, style = Stroke(2f * px))
            }
        }

        // Room names stay readable at any zoom.
        rooms.forEach { room ->
            val (cx, cy) = frame.centroid(room.geometry) ?: return@forEach
            val at = view.toScreen(cx, cy)
            val label = measurer.measure(
                room.name.ifBlank { "Room ${room.id}" },
                TextStyle(color = Color.White, fontSize = 12.sp, fontWeight = FontWeight.SemiBold),
            )
            val topLeft = at - Offset(label.size.width / 2f, label.size.height / 2f)
            drawRoundRect(
                Color.Black.copy(alpha = 0.5f),
                topLeft = topLeft - Offset(6f, 2f),
                size = Size(label.size.width + 12f, label.size.height + 4f),
                cornerRadius = CornerRadius(8f, 8f),
            )
            drawText(label, topLeft = topLeft)
        }

        // Editable shapes in screen space, so their handles stay finger-sized at any zoom.
        fun rectOnScreen(r: H_RectM): Pair<Offset, Size> {
            val a = view.toScreen(r.minX, r.maxY) // top-left on screen (world y up)
            val b = view.toScreen(r.maxX, r.minY)
            return a to Size(b.x - a.x, b.y - a.y)
        }
        fun handles(r: H_RectM, color: Color) = r.corners().forEach { (x, y) ->
            val c = view.toScreen(x, y)
            drawCircle(Color.White, handleR, c)
            drawCircle(H_Palette.Background, handleR, c, style = Stroke(3f))
        }
        areas.forEachIndexed { i, r ->
            val (tl, sz) = rectOnScreen(r)
            val on = i == activeArea
            drawRect(H_Palette.Accent.copy(alpha = if (on) 0.3f else 0.18f), tl, sz)
            drawRect(H_Palette.Accent, tl, sz, style = Stroke(if (on) 2.5f else 3f))
            if (on) {
                // the dashed frame through the buttons, a little outside the box
                val o = buttonR * AREA_BUTTON_OFF_DP / AREA_BUTTON_R_DP
                drawRect(Color.White, tl - Offset(o, o), Size(sz.width + 2 * o, sz.height + 2 * o),
                    style = Stroke(2f, pathEffect = PathEffect.dashPathEffect(floatArrayOf(14f, 10f))))
            }
            if (areas.size > 1) {
                val label = measurer.measure("${i + 1}", TextStyle(color = Color.White, fontSize = 13.sp, fontWeight = FontWeight.Bold))
                drawText(label, topLeft = tl + Offset(8f, 6f))
            }
            if (on) {
                val size = measurer.measure(
                    String.format(java.util.Locale.US, "%.2fm x %.2fm", r.maxX - r.minX, r.maxY - r.minY),
                    TextStyle(color = Color.White, fontSize = 12.sp, fontWeight = FontWeight.SemiBold),
                )
                // under the bottom buttons, so a small box never hides it
                drawText(size, topLeft = Offset(tl.x + sz.width / 2 - size.size.width / 2f, tl.y + sz.height + buttonR * 2.2f))
                areaButtons(tl, sz, buttonR)
            }
        }
        draft?.takeIf { it.editable }?.let { d ->
            val (tl, sz) = rectOnScreen(d.rect)
            val color = zoneColor(d.kind)
            drawRect(color.copy(alpha = 0.3f), tl, sz)
            drawRect(color, tl, sz, style = Stroke(5f))
            handles(d.rect, color)
        }
        splitLine?.let { (a, b) ->
            drawLine(Color.White, view.toScreen(a.first, a.second), view.toScreen(b.first, b.second), strokeWidth = 5f,
                pathEffect = PathEffect.dashPathEffect(floatArrayOf(18f, 10f)), cap = StrokeCap.Round)
        }
    }
    // The drawn rooms for TalkBack (and the phone test): a 48 dp node over each name, with no touch handling of its own,
    // so fingers still reach the map's gestures. Only while a room can be picked, and only rooms whose name is on screen.
    if (onRoom != null) {
        rooms.forEach { room ->
            val (cx, cy) = frame.centroid(room.geometry) ?: return@forEach
            val at = view.toScreen(cx, cy)
            if (at.x >= half && at.x <= shown.width - half && at.y >= half && at.y <= shown.height - half) {
                val name = room.name.ifBlank { "Room ${room.id}" }
                Box(
                    Modifier
                        .offset { IntOffset((at.x - half).toInt(), (at.y - half).toInt()) }
                        .size(48.dp)
                        .semantics {
                            contentDescription = name
                            role = Role.Button
                            selected = room.id in selectedRooms
                            onClick { onRoom(room); true }
                        },
                )
            }
        }
    }
    }
}

/** The robot's path in map pixels: cleaning strokes (edge lap, lines) are drawn bright, driving to and from the work faint. */
private class H_TrackPaths(frame: H_MapFrame, track: H_TrackDto) {
    val cleaning = Path()
    val driving = Path()

    init {
        val pts = track.points.orEmpty()
        val acts = track.actions.orEmpty()
        for (i in 1 until pts.size / 2) {
            val clean = acts.getOrNull(i) in CleaningActions && acts.getOrNull(i - 1) in CleaningActions
            val p = if (clean) cleaning else driving
            p.moveTo(frame.px(pts[2 * i - 2]), frame.py(pts[2 * i - 1]))
            p.lineTo(frame.px(pts[2 * i]), frame.py(pts[2 * i + 1]))
        }
    }
}

/**
 * Plank / tile / tatami lines over a room, like the SwitchBot map, so the floor setting shows. Drawn clipped to the
 * room; sizes are real metres (planks 20 cm wide and 1.2 m long, tiles 60 cm, tatami 90 x 180 cm).
 */
private fun DrawScope.drawFloor(room: H_RoomGeom, frame: H_MapFrame, res: Float, px: Float) {
    val g = room.geometry ?: return
    if (g.size < 6 || room.floor.isBlank()) return
    var x0 = Float.MAX_VALUE; var y0 = Float.MAX_VALUE; var x1 = -Float.MAX_VALUE; var y1 = -Float.MAX_VALUE
    var i = 0
    while (i + 1 < g.size) {
        val x = frame.px(g[i]); val y = frame.py(g[i + 1])
        x0 = minOf(x0, x); x1 = maxOf(x1, x); y0 = minOf(y0, y); y1 = maxOf(y1, y)
        i += 2
    }
    val c = Color.White.copy(alpha = 0.13f)
    val w = 1f * px
    fun m(metres: Float) = metres / res
    fun line(ax: Float, ay: Float, bx: Float, by: Float) = drawLine(c, Offset(ax, ay), Offset(bx, by), strokeWidth = w)
    when (room.floor) {
        "wood_floor_h", "wood_floor_v" -> {
            val across = room.floor == "wood_floor_h"
            val (a0, a1, b0, b1) = if (across) listOf(y0, y1, x0, x1) else listOf(x0, x1, y0, y1)
            var row = 0
            var a = a0
            while (a <= a1) {
                if (across) line(b0, a, b1, a) else line(a, b0, a, b1)
                // staggered joints between this row and the next, like real planks
                var b = b0 + if (row % 2 == 0) 0f else m(0.6f)
                while (b <= b1) {
                    if (across) line(b, a, b, a + m(0.2f)) else line(a, b, a + m(0.2f), b)
                    b += m(1.2f)
                }
                a += m(0.2f); row++
            }
        }
        "ceramic" -> {
            val step = m(0.6f) * 1.4142f
            val h = y1 - y0
            var k = x0 - h
            while (k <= x1) {
                line(k, y0, k + h, y1)
                line(k, y1, k + h, y0)
                k += step
            }
        }
        "tatami" -> {
            var x = x0
            while (x <= x1) { line(x, y0, x, y1); x += m(0.9f) }
            var y = y0
            while (y <= y1) { line(x0, y, x1, y); y += m(1.8f) }
        }
    }
}

// The active area's corner buttons, placed like the SwitchBot app's: delete, done, move, resize.
private const val AREA_DELETE = 0
private const val AREA_DONE = 1
private const val AREA_MOVE = 2
private const val AREA_RESIZE = 3
private const val AREA_BUTTON_R_DP = 15f
private const val AREA_BUTTON_OFF_DP = 16f // how far outside each corner its button sits

/** White round buttons on the area's corners with dark glyphs: ✕ top-left, ✓ top-right, move bottom-left, resize bottom-right. */
private fun DrawScope.areaButtons(tl: Offset, sz: Size, r: Float) {
    val ink = H_Palette.Background
    val w = r * 0.16f
    fun l(c: Offset, ax: Float, ay: Float, bx: Float, by: Float) =
        drawLine(ink, c + Offset(ax * r, ay * r), c + Offset(bx * r, by * r), strokeWidth = w, cap = StrokeCap.Round)
    val o = r * AREA_BUTTON_OFF_DP / AREA_BUTTON_R_DP
    val del = tl + Offset(-o, -o)
    val done = Offset(tl.x + sz.width + o, tl.y - o)
    val move = Offset(tl.x - o, tl.y + sz.height + o)
    val resize = Offset(tl.x + sz.width + o, tl.y + sz.height + o)
    listOf(del, done, move, resize).forEach {
        drawCircle(Color.Black.copy(alpha = 0.25f), r * 1.08f, it + Offset(0f, r * 0.08f))
        drawCircle(Color.White, r, it)
    }
    l(del, -0.38f, -0.38f, 0.38f, 0.38f); l(del, -0.38f, 0.38f, 0.38f, -0.38f)
    l(done, -0.42f, 0.02f, -0.12f, 0.32f); l(done, -0.12f, 0.32f, 0.45f, -0.32f)
    l(move, -0.55f, 0f, 0.55f, 0f); l(move, 0f, -0.55f, 0f, 0.55f)
    for ((dx, dy) in listOf(1f to 0f, -1f to 0f, 0f to 1f, 0f to -1f)) {
        val tx = dx * 0.55f; val ty = dy * 0.55f
        l(move, tx, ty, tx - dx * 0.2f + dy * 0.18f, ty - dy * 0.2f + dx * 0.18f)
        l(move, tx, ty, tx - dx * 0.2f - dy * 0.18f, ty - dy * 0.2f - dx * 0.18f)
    }
    l(resize, -0.45f, -0.1f, -0.45f, -0.45f); l(resize, -0.45f, -0.45f, -0.1f, -0.45f)
    l(resize, 0.45f, 0.1f, 0.45f, 0.45f); l(resize, 0.45f, 0.45f, 0.1f, 0.45f)
}

/** The robot's action codes for actually cleaning: 1 edge lap, 2 back-and-forth lines. */
internal val CleaningActions = setOf(1, 2)
