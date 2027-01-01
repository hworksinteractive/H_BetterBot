package httpapi

import (
	"errors"
	"fmt"

	"github.com/go-fuego/fuego"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/passes"
)

// Mode is a clean mode as the apps send and show it.
type Mode struct {
	Type       string `json:"type"`
	FanLevel   int    `json:"suction"`
	WaterLevel int    `json:"water"`
	// Passes is 1 to PassesMax. The robot itself runs at most 2, so 3 and up repeat the clean.
	Passes int `json:"passes"`
	// PassesMax is the most passes a clean can have. An app reads it and needn't send it.
	PassesMax int `json:"passesMax,omitempty"`
}

// RoomCleaning cleans the rooms named, or the whole home when there are none.
type RoomCleaning struct {
	Rooms []string `json:"rooms"`
	// Mode is this clean's own mode; absent = the saved one.
	Mode *Mode `json:"mode,omitempty"`
}

// Water is what each water level really does on this robot, read from its pump table.
type Water struct {
	Tuned  bool         `json:"tuned"`
	Levels []WaterLevel `json:"levels"`
	Custom CustomWater  `json:"custom"`
	// Notice tells of a change undone at the start ("" = nothing to tell).
	Notice string `json:"notice,omitempty"`
}

// WaterLevel is one level's squirt and pause, 0 when the pump table couldn't be read.
type WaterLevel struct {
	Level int    `json:"level"`
	Label string `json:"label"`
	OnMs  int    `json:"onMs"`
	OffMs int    `json:"offMs"`
}

// CustomWater is the Custom level's step (Level 0 = not installed) and the limits a new one keeps to. With the
// water model an app shows how long a full tank lasts:
// minutes = tank_units / (squirts per minute * (squirt_units + open_units_per_second * seconds open)).
type CustomWater struct {
	Level              int     `json:"level"`
	OnMs               int     `json:"onMs"`
	OffMs              int     `json:"offMs"`
	MinOnMs            int     `json:"minOnMs"`
	MaxOnMs            int     `json:"maxOnMs"`
	MinOffMs           int     `json:"minOffMs"`
	MaxOffMs           int     `json:"maxOffMs"`
	MinTankMinutes     float64 `json:"minTankMinutes"`
	SquirtUnits        float64 `json:"squirtUnits"`
	OpenUnitsPerSecond float64 `json:"openUnitsPerSecond"`
	TankUnits          float64 `json:"tankUnits"`
}

type CustomWaterChange struct {
	OnMs  int `json:"onMs"`
	OffMs int `json:"offMs"`
}

func (rt routes) cleaning(api *fuego.Server) {
	fuego.Post(api, "/cleaning/rooms", withBody(func(in RoomCleaning) (OK, error) {
		return rt.clean(passes.Target{Rooms: in.Rooms}, in.Mode)
	}), fuego.OptionOperationID("cleanRooms"))
	fuego.Post(api, "/cleaning/areas", withBody(func(in AreaCleaning) (OK, error) {
		areas, err := areaPolygons(in.Areas)
		if err != nil {
			return OK{}, fuego.BadRequestError{Title: err.Error()}
		}
		return rt.clean(passes.Target{Areas: areas}, in.Mode)
	}), fuego.OptionOperationID("cleanAreas"))
	// ends a clean of 3 passes and more after the run under way (Stop ends that one)
	fuego.Post(api, "/cleaning/passes/cancel", noBody(func() (OK, error) {
		if rt.d.Passes != nil {
			rt.d.Passes.Cancel("canceled in an app")
		}
		return done(nil)
	}), fuego.OptionOperationID("cancelPasses"))

	fuego.Get(api, "/mode", noBody(func() (Mode, error) { return rt.mode(), nil }), fuego.OptionOperationID("getMode"))
	fuego.Put(api, "/mode", withBody(rt.setMode), fuego.OptionOperationID("setMode"))

	fuego.Get(api, "/water", noBody(func() (Water, error) { return waterLevels(rt.d), nil }), fuego.OptionOperationID("getWater"))
	// High and Very high become real steps up from Medium, and Custom can be set
	fuego.Post(api, "/water/extra-levels", noBody(func() (Water, error) {
		if w := waterLevels(rt.d); w.Tuned {
			return w, nil
		}
		return changePumpTable(rt.d, bot.ExtraLevels)
	}), fuego.OptionOperationID("addExtraWaterLevels"))
	fuego.Put(api, "/water/custom", withBody(rt.setCustomWater), fuego.OptionOperationID("setCustomWater"))
	fuego.Post(api, "/water/original", noBody(func() (Water, error) {
		return restoreOriginalWater(rt.d)
	}), fuego.OptionOperationID("restoreOriginalWater"))
}

// clean starts t in the mode asked for, else the saved one. 3 passes and more go through the passes runner.
func (rt routes) clean(t passes.Target, asked *Mode) (OK, error) {
	mode, n := rt.d.MQTT.CleanMode(), rt.d.MQTT.Passes()
	if asked != nil {
		m, an, err := modeFromDTO(*asked)
		if err != nil {
			return OK{}, fuego.BadRequestError{Title: err.Error()}
		}
		mode, n = m, an
	}
	// a mopping run needs a water level the pump table allows (never the soak entries)
	if err := bot.CheckModeWater(mode, rt.d.PumpTablePath); err != nil {
		return OK{}, fuego.BadRequestError{Title: err.Error()}
	}
	if rt.d.Passes != nil {
		return done(rt.d.Passes.Start(t, mode, n))
	}
	mode.Times = min(n, bot.RobotPassesMax)
	switch {
	case len(t.Rooms) > 0:
		return done(rt.d.Commands.CleanRooms(t.Rooms, mode))
	case len(t.Areas) > 0:
		return done(rt.d.Commands.CleanAreas(t.Areas, mode))
	}
	return done(rt.d.Commands.CleanWholeMap(mode))
}

func (rt routes) mode() Mode {
	m := rt.d.MQTT.CleanMode()
	return Mode{Type: m.Type, FanLevel: m.FanLevel, WaterLevel: m.WaterLevel, Passes: rt.d.MQTT.Passes(), PassesMax: bot.PassesMax}
}

func (rt routes) setMode(in Mode) (Mode, error) {
	m, n, err := modeFromDTO(in)
	if err != nil {
		return Mode{}, fuego.BadRequestError{Title: err.Error()}
	}
	if err := rt.d.MQTT.SetCleanModePasses(m, n); err != nil {
		if errors.Is(err, bot.ErrPumpTable) {
			return Mode{}, fuego.BadRequestError{Title: err.Error()}
		}
		return Mode{}, err
	}
	return rt.mode(), nil
}

// modeFromDTO is a mode and its passes from an app.
func modeFromDTO(in Mode) (bot.CleanMode, int, error) {
	n := in.Passes
	if n < 1 || n > bot.PassesMax {
		return bot.CleanMode{}, 0, fmt.Errorf("passes %d is outside 1-%d", n, bot.PassesMax)
	}
	m := bot.CleanMode{Type: in.Type, FanLevel: in.FanLevel, WaterLevel: in.WaterLevel, Times: min(n, bot.RobotPassesMax)}
	return m, n, m.Check()
}

// setCustomWater sets the Custom level's squirt and pause, once the extra levels are in.
func (rt routes) setCustomWater(in CustomWaterChange) (Water, error) {
	if err := bot.ValidateCustom(in.OnMs, in.OffMs); err != nil {
		return Water{}, fuego.BadRequestError{Title: err.Error()}
	}
	if !waterLevels(rt.d).Tuned {
		return Water{}, fuego.ConflictError{Title: "Install the extra water levels first."}
	}
	step := bot.PumpStep{Duty: bot.DefaultCustomStep.Duty, OnMs: in.OnMs, OffMs: in.OffMs}
	return changePumpTable(rt.d, map[int]bot.PumpStep{bot.CustomLevel: step})
}
