package bot

// The terminal nodes and files of control_center this package uses, as found on
// a live S20 by walking the terminal's tree and reading its dumps.
const (
	// the base station's own routines
	nodeExplore         = "/cc/iot/sim/explore"
	nodeWaterBaseCharge = "/cc/iot/sim/water_base_charge"
	nodeMarkWaterBase   = "/cc/iot/sim/mark_water_base"
	nodeFillHumidifier  = "/cc/iot/sim/fill_hum"

	// JSON dumps: battery, suction, run state, charging and faults
	nodePrintBrain = "/cc/brain/print"
	// JSON dump: the working status number and the cloud connection
	nodePrintIot = "/cc/iot/print"
	// JSON: the clean mode the robot keeps (the SwitchBot app writes the same record)
	nodePrintCleanMode = "/cc/db/print_clean_mode"
	// JSON: the map's room ids, used when the labels file has no rooms
	nodePrintMap = "/cc/db/print_map"
)

// labelsPath is the current map's room names; a variable so tests can point it elsewhere.
var labelsPath = "/data/control_center/current_map/labels.json"
