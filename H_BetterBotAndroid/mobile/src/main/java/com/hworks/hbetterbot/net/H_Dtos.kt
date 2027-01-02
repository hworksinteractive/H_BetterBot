package com.hworks.hbetterbot.net

import com.hworks.hbetterbot.update.H_Updates
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

// Wire shapes of the robot's web API, as its openapi.json describes them.

@Serializable
data class H_TokenDto(val token: String = "")

/** Public, before sign-in. [product] is "H Better Bot" on our robot; anything else isn't ours. */
@Serializable
data class H_AuthStatusDto(
    @SerialName("needsPassword") val setupRequired: Boolean = false,
    val product: String = "",
    val version: String = "",
    /** The robot's own random id: the app pins it after a sign-in. */
    @SerialName("robotId") val robotId: String? = null,
) {
    companion object {
        /** Null when [body] isn't a robot's answer: any web server may stand at the address the app asks. */
        fun read(json: Json, body: String): H_AuthStatusDto? =
            if (body.contains("\"needsPassword\"")) runCatching { json.decodeFromString(serializer(), body) }.getOrNull() else null
    }
}

/**
 * GET /api/software: the robot's own software and what our GitHub release has for it. [online] false = it gets its
 * updates from the Windows app.
 */
@Serializable
data class H_RobotUpdateDto(
    @SerialName("current") val current: String = "",
    @SerialName("latest") val latest: String = "",
    /** What the robot says about its own releases: read [available] instead. */
    @SerialName("available") val reportedAvailable: Boolean = false,
    /** idle | applying | error (the last install failed, [error] says why). */
    val state: String = "idle",
    val error: String? = null,
    @SerialName("online") val online: Boolean = false,
    /** The robot's last look at GitHub got no answer; the answer before it still stands. */
    @SerialName("checkError") val checkError: String? = null,
) {
    /** An update waits: only a robot that updates online offers one. */
    val available: Boolean get() = reportedAvailable && online

    /** From 1.7.0 on the robot takes the go from anywhere; before that only over its home address. */
    val fromAnywhere: Boolean get() = current.isNotBlank() && !H_Updates.isNewer("1.7.0", current)
}

@Serializable
data class H_PasswordDto(val password: String)

@Serializable
data class H_RobotState(
    val state: String = "idle",
    @SerialName("battery") val battery: Int = -1,
    @SerialName("errorCode") val errorCode: Int = 0,
    val charging: Boolean = false,
    val docked: Boolean = false,
    /** RC takes "bypass-on"; a robot build from before it ends the drive at that word. */
    val canBypass: Boolean = false,
    /** RC can play the driver's voice (/api/drive/talk). */
    val canTalk: Boolean = false,
    @SerialName("cloudConnected") val cloudConnected: Boolean = false,
    /** What the robot itself reports as wrong; a robot build from before this field sends none. */
    val problems: List<H_RobotProblem>? = null,
    /** A clean of 3+ passes in progress. */
    val passes: H_PassesProgress? = null,
    /** Why the last such clean stopped early, for 30 minutes (null = nothing to say). */
    @SerialName("passesNote") val passesNote: String? = null,
) {
    /** Something is wrong and the robot stands still away from its dock. On the dock or on its way a problem can wait. */
    val needsAHand: Boolean get() = !problems.isNullOrEmpty() && !docked && state != "cleaning" && state != "returning"
}

/** One problem in the robot's plain words and, where a person can fix it, what to do. */
@Serializable
data class H_RobotProblem(val says: String, val help: String? = null)

/**
 * The robot repeats a clean for 3+ passes (its firmware does 2 per run): [running] passes are under way now, or 0 =
 * back at the dock, the next run waits for [waiting] (dock, wash, battery or start; [needBattery] % for battery).
 */
@Serializable
data class H_PassesProgress(
    val total: Int = 0,
    val done: Int = 0,
    val running: Int = 0,
    val waiting: String? = null,
    @SerialName("needBattery") val needBattery: Int? = null,
)

@Serializable
data class H_Room(val id: String, val name: String = "")

/** PUT /api/rooms/order: room ids in the order the user chose. */
@Serializable
data class H_RoomOrderRequest(val ids: List<String>)

@Serializable
data class H_CleanMode(
    val type: String = "sweep_mop",
    @SerialName("suction") val fanLevel: Int = 2,
    @SerialName("water") val waterLevel: Int = 2,
    /** 1 to [passesMax]: the robot itself runs up to 2, so 3 and more repeat the clean. */
    val passes: Int = 1,
    val passesMax: Int = 5,
) {
    val usesWater: Boolean get() = type != "sweep"
}

/** One water level as the robot runs it: a pump squirt of [onMs], then a pause of [offMs] (0 = unknown). */
@Serializable
data class H_WaterLevel(
    val level: Int,
    val label: String = "",
    @SerialName("onMs") val onMs: Int = 0,
    @SerialName("offMs") val offMs: Int = 0,
)

/**
 * The Custom level's current squirt ([level] 0 = not installed yet), the limits a new one must stay within, and the
 * robot's water model, so the app can say how long a full tank lasts.
 */
@Serializable
data class H_CustomWater(
    val level: Int = 0,
    @SerialName("onMs") val onMs: Int = 0,
    @SerialName("offMs") val offMs: Int = 0,
    @SerialName("minOnMs") val minOnMs: Int = 100,
    @SerialName("maxOnMs") val maxOnMs: Int = 1000,
    @SerialName("minOffMs") val minOffMs: Int = 6000,
    @SerialName("maxOffMs") val maxOffMs: Int = 60000,
    @SerialName("minTankMinutes") val minTankMinutes: Double = 6.8,
    @SerialName("squirtUnits") val squirtUnits: Double = 1.0,
    @SerialName("openUnitsPerSecond") val openUnitsPerSecond: Double = 0.84,
    @SerialName("tankUnits") val tankUnits: Double = 77.0,
) {
    /** Minutes of mopping one full tank lasts with this squirt / pause pair. */
    fun tankMinutes(onMs: Int, offMs: Int): Double {
        if (onMs + offMs <= 0) return 0.0
        val perMinute = 60000.0 / (onMs + offMs) * (squirtUnits + openUnitsPerSecond * onMs / 1000.0)
        return if (perMinute > 0) tankUnits / perMinute else 0.0
    }
}

@Serializable
data class H_CustomWaterRequest(@SerialName("onMs") val onMs: Int, @SerialName("offMs") val offMs: Int)

/** The robot's water levels; Very high and Custom are listed only once the extra levels are installed on the robot. */
@Serializable
data class H_WaterInfo(val tuned: Boolean = false, val levels: List<H_WaterLevel> = emptyList(), val custom: H_CustomWater = H_CustomWater())

@Serializable
data class H_CleanRequest(val rooms: List<String>)

@Serializable
data class H_SelfCleanRequest(val action: Int)

@Serializable
data class H_RoomGeom(
    val id: String,
    val name: String = "",
    @SerialName("colorType") val colorType: Int = 0,
    val geometry: List<Double>? = null,
    /** groundMaterial: wood_floor_h / wood_floor_v (planks across / up-down the map), ceramic (tile), tatami; "" = none. */
    val floor: String = "",
)

@Serializable
data class H_RoomFloorRequest(val id: String, val floor: String)

/** One pick of a setting: what it says and the number the robot keeps. */
@Serializable
data class H_SettingOption(val label: String, val value: Int)

@Serializable
data class H_SettingValue(val value: Int)

/** One of the robot's own settings. */
@Serializable
data class H_RobotSetting(
    val key: String,
    val name: String = "",
    /** toggle / choice / number */
    val kind: String = "",
    val on: Boolean = false,
    val value: String = "",
    val number: Int = 0,
    val max: Int = 0,
    val options: List<H_SettingOption>? = null,
    /** The SwitchBot cloud is on: only the SwitchBot app can change it. */
    val locked: Boolean = true,
) {
    /** This setting at another value: an option's, a number, or 1 and 0 for on and off. */
    fun at(v: Int) = copy(on = v != 0, number = v, value = options?.firstOrNull { it.value == v }?.label ?: value)
}

@Serializable
data class H_Zone(
    val id: String,
    val name: String = "",
    val kind: String = "",
    val geometry: List<Double>? = null,
)

@Serializable
data class H_MapDto(
    val resolution: Double = 0.05,
    @SerialName("originX") val originX: Double = 0.0,
    @SerialName("originY") val originY: Double = 0.0,
    val width: Int = 0,
    val height: Int = 0,
    @SerialName("imagePng") val imagePng: String = "",
    val rooms: List<H_RoomGeom>? = null,
    val zones: List<H_Zone>? = null,
)

/**
 * The robot's path: the running task's, or the last finished run's once the robot has deleted its own (running = false).
 * [actions] holds one code per point: 1 edge lap and 2 back-and-forth lines are cleaning, the rest is driving.
 */
@Serializable
data class H_TrackDto(
    val points: List<Double>? = null,
    val actions: List<Int>? = null,
    val running: Boolean = false,
    @SerialName("runId") val runId: String? = null,
    val started: Long = 0,
    val seconds: Int = 0,
) {
    val size: Int get() = points?.size ?: 0
}

/** One saved cleaning run (`/api/history`, the newest 100 kept on the robot); the list leaves [points] / [actions] empty. */
@Serializable
data class H_RunDto(
    val id: String = "",
    val started: Long = 0,
    val ended: Long = 0,
    val seconds: Int = 0,
    @SerialName("areaM2") val areaM2: Double = 0.0,
    val mode: H_CleanMode? = null,
    val points: List<Double>? = null,
    val actions: List<Int>? = null,
)

/** The robot's SSH access (`/api/home/ssh`): on / off and the keys allowed in. */
@Serializable
data class H_SshKey(val type: String = "", val key: String = "", val comment: String = "")

@Serializable
data class H_SshStatus(
    val enabled: Boolean = false,
    val keys: List<H_SshKey>? = null,
    /** When an open one turns itself off (robot 1.7.1 and later), as ISO 8601. */
    val until: String? = null,
) {
    val untilMs: Long? get() = until?.let { runCatching { java.time.Instant.parse(it).toEpochMilli() }.getOrNull() }
}

@Serializable
data class H_EnabledRequest(val enabled: Boolean)

@Serializable
data class H_KeyRequest(val key: String)

/** Zone clean: each area a flat [x,y,...] polygon in world metres. */
@Serializable
data class H_CleanAreasRequest(val areas: List<List<Double>>)

@Serializable
data class H_AddZoneRequest(val kind: String, val name: String = "", val geometry: List<Double>)

@Serializable
data class H_UpdateZoneRequest(val id: String, val name: String = "", val geometry: List<Double> = emptyList())

@Serializable
data class H_ZoneIdRequest(val id: String)

@Serializable
data class H_RenameRoomRequest(val id: String, val name: String)

@Serializable
data class H_MergeRoomsRequest(val ids: List<String>, val name: String = "")

/** Splits a room along the infinite line through (x1,y1)-(x2,y2), world metres. */
@Serializable
data class H_SplitRoomRequest(val id: String, val line: List<Double>, @SerialName("newName") val newName: String = "")
