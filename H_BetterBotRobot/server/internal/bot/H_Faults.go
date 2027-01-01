package bot

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// Problem is a fault in plain words: what is wrong and, where a person can fix it, what to do.
type Problem struct {
	Says string
	Help string // "" when there is nothing simple to try
}

// Help lines that several faults share.
const (
	helpFlatFloor = "Put the robot on flat, open floor."
	helpRestart   = "Switch the robot off and on again. If it comes back, ask SwitchBot support."
	helpPairing   = "Pair the robot and the dock again in the SwitchBot app."
)

// problems puts control_center's fault names (its own spelling) into plain words. Trapped, StartOnCliff, LeaveGround,
// RollBrushStucked and CombinedBaseCleanWaterBoxUninstall have been seen on a robot; the rest are from the firmware's list.
var problems = map[string]Problem{
	"Trapped":                        {"Stuck", "Free the robot and put it on flat, open floor."},
	"StartOnCliff":                   {"No floor under a sensor", helpFlatFloor + " A very dark mat or dirty sensors under the robot can look like an edge too."},
	"LeaveGround":                    {"Wheels off the ground", helpFlatFloor},
	"BodyTilt":                       {"Tilted", helpFlatFloor},
	"BlockedByObstacles":             {"Blocked by something", "Clear the floor around the robot."},
	"HostInForbiddenZone":            {"In a no-go zone", "Carry the robot out of the no-go zone."},
	"CanNotStartUpOnCarpet":          {"Can't start on a carpet", "Put the robot on hard floor."},
	"PoseLost":                       {"Lost its place on the map", "Put the robot on its dock and start again."},
	"TeLostPose":                     {"Lost its place on the map", "Put the robot on its dock and start again."},
	"StaticLidarBlocked":             {"Laser sensor covered", "Take away what covers the laser sensor on top of the robot."},
	"RuningLidarBlocked":             {"Laser sensor covered", "Take away what covers the laser sensor on top of the robot."},
	"StaticLidarStucked":             {"Laser sensor stuck", "Free the laser sensor on top of the robot, so that it can turn."},
	"RuningLidarStucked":             {"Laser sensor stuck", "Free the laser sensor on top of the robot, so that it can turn."},
	"PSDBlocked":                     {"Distance sensor covered", "Wipe the sensors around the robot."},
	"RollBrushStucked":               {"Main brush stuck", "Take the main brush out and clean off hair and threads."},
	"SideBrushStucked":               {"Side brush stuck", "Clean hair and threads off the side brush."},
	"WheelStucked":                   {"Wheel stuck", "Clean hair and threads out of the wheels."},
	"BumperStucked":                  {"Bumper stuck", "Press the bumper a few times until it springs back."},
	"RollWipeStucked":                {"Mop roller stuck", "Take the mop roller out, clean it and put it back."},
	"RollWipeUninstalled":            {"Mop roller not fitted", "Put the mop roller in."},
	"WipeUninstalled":                {"Mop not fitted", "Put the mop in."},
	"RollWipeLiftMotoFault":          {"Mop lift motor problem", helpRestart},
	"FanFault":                       {"Suction motor problem", helpRestart},
	"BatteryFault":                   {"Battery problem", helpRestart},
	"CameraException":                {"Camera problem", helpRestart},
	"SystemFault":                    {"Robot system problem", helpRestart},
	"UnkownHardwareFault":            {"Hardware problem", helpRestart},
	"ChargeException":                {"Charging problem", "Wipe the charging contacts of the robot and the dock."},
	"DustBoxUninstalled":             {"Dust bin not fitted", "Put the dust bin in."},
	"WaterTankUninstalled":           {"Water tank not fitted", "Put the water tank in."},
	"SewageBoxFull":                  {"Dirty water tank full", "Empty the robot's dirty water tank."},
	"SewageBoxUninstalled":           {"Dirty water tank not fitted", "Put the robot's dirty water tank in."},
	"SewagePoolUninstalled":          {"Dirty water tray not fitted", "Put the robot's dirty water tray in."},
	"FrontObstacleAvoidanceAbnormal": {"Front obstacle sensor problem", "Wipe the sensors at the front of the robot."},

	"CombinedBaseCleanWaterBoxEmpty":      {"Dock's clean water tank empty", "Fill the dock's clean water tank."},
	"CombinedBaseCleanWaterBoxUninstall":  {"Dock's clean water tank not fitted", "Put the dock's clean water tank in."},
	"CombinedBaseSewageWaterBoxFull":      {"Dock's dirty water tank full", "Empty the dock's dirty water tank."},
	"CombinedBaseSewageWaterBoxUninstall": {"Dock's dirty water tank not fitted", "Put the dock's dirty water tank in."},
	"CombinedBaseDustBagFull":             {"Dock's dust bag full", "Put a new dust bag in."},
	"CombinedBaseDustBagUninstall":        {"Dock's dust bag not fitted", "Put a dust bag in."},
	"CombinedBaseDustLidAlreadyOpened":    {"Dock's dust lid open", "Close the lid over the dust bag."},
	"CombinedBaseAirPressureAbnormal":     {"Air pressure problem in the dock", "Look for a blockage in the dust bag and the dust path."},
	"CombinedBaseLeking":                  {"Water in the dock", "Look for a leak and dry the dock."},
	"CombinedBaseBusy":                    {"Dock busy", ""},
	"FindNotCombinedBase":                 {"Dock not found", "Check that the dock has power and nothing stands in front of it."},
	"HostBlockedOnCombinedBaseArea":       {"The way to the dock is blocked", "Clear the floor in front of the dock."},
	"CombinedBaseNoPairState":             {"Robot and dock not paired", helpPairing},
	"CombinedBaseNoBind":                  {"Robot and dock not paired", helpPairing},
	"CombinedBaseBeUnbind":                {"Robot and dock not paired", helpPairing},
	"CombinedBasePairFail":                {"Pairing with the dock failed", helpPairing},
	"CombinedBasePairTimeoutFailed":       {"Pairing with the dock failed", helpPairing},

	"ExternaleCleanWaterTankEmpety":            {"External clean water tank empty", "Fill the external clean water tank."},
	"ExternaleCleanWaterTankUninstalled":       {"External clean water tank not fitted", "Put the external clean water tank in."},
	"ExternaleSewageTankFull":                  {"External dirty water tank full", "Empty the external dirty water tank."},
	"ExternaleSewageTankUninstalled":           {"External dirty water tank not fitted", "Put the external dirty water tank in."},
	"ExternaleWaterTankCleanWaterPumpAbnormal": {"External water pump problem", "Check the hose of the external water tank."},
}

// ProblemFor gives a fault in plain words. A fault we have no words for is spelled out from its own name:
// "SomeNewFault" reads "Some new fault".
func ProblemFor(fault string) Problem {
	if p, ok := problems[fault]; ok {
		return p
	}
	var said strings.Builder
	for i, ch := range fault {
		if i > 0 && unicode.IsUpper(ch) {
			said.WriteByte(' ')
			ch = unicode.ToLower(ch)
		}
		said.WriteRune(ch)
	}
	return Problem{Says: said.String()}
}

// codeNoWayHome is the error code of a drive home that found no way. It comes without a fault name.
const codeNoWayHome = 3051

// Problems is what the robot reports as wrong, in plain words and each once: it has several names for some faults. Every
// fault has an error code too, so the codes only speak for what has no name.
func (st State) Problems() []Problem {
	var out []Problem
	for _, fault := range st.Faults {
		if p := ProblemFor(fault); !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	switch {
	case slices.Contains(st.ErrorCodes, codeNoWayHome):
		out = append(out, Problem{"No way back to the dock", "Open the doors and clear the floor on the way, or carry the robot to its dock."})
	case len(out) == 0 && len(st.ErrorCodes) > 0:
		out = append(out, Problem{fmt.Sprintf("Problem number %d", st.ErrorCodes[0]), "Look at the robot and its dock. The SwitchBot app says what this number means."})
	}
	return out
}
