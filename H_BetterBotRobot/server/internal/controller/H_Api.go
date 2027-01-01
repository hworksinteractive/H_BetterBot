// Package controller sends commands to control_center, the robot's own
// controller, through its local funcRequest API, and reads the map files it
// keeps. A clean or a dock started this way runs exactly as one started from
// the vendor app: the controller leaves the dock, relocates, washes the mop
// afterwards and so on by itself.
package controller

import (
	"errors"
	"strconv"
	"sync/atomic"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/funcapi"
)

// Function ids of the funcRequest API.
const (
	FuncStartTask    = 1001 // "0" what to clean, "1" the task
	FuncUpdateLabels = 1006 // "0" every room as JSON text, "1" the map id
	FuncUpdateMarker = 1007 // "0" every zone as JSON text, "1" the map id
	FuncTaskControl  = 1009 // "0" pause, resume or stop
	FuncFindDevice   = 1019
	FuncRecharge     = 1022
	FuncSelfClean    = 1039 // "0" one of the Station actions below
	FuncUpdateMode   = 1043 // "0" the clean mode the robot keeps
)

// What FuncSelfClean has the base station do.
const (
	StationWashMop   = 1
	StationDryOn     = 2
	StationDryOff    = 3
	StationEmptyDust = 4
)

// ErrNotReady is the answer to a command sent before control_center answered.
var ErrNotReady = errors.New("the robot's controller isn't answering yet, try again in a moment")

// Command is what a watcher sees of a call: the function and its action, such
// as "pause", "clean_rooms" or a self-clean number ("" when it has none).
type Command struct {
	FuncID int
	Action string
}

// API sends the commands. It exists from the start, so the web page and Home
// Assistant can come up before the controller does; until Set every command
// fails with ErrNotReady.
type API struct {
	// Allow is asked for every clean's mode; a clean it refuses goes nowhere, not even to Watch. nil allows all.
	// Set it before the first command.
	Allow func(bot.CleanMode) error

	send  atomic.Pointer[sender]
	watch atomic.Pointer[func(Command)]
}

type sender func(funcID int, params map[string]any) error

// New makes the API; local may be nil and handed over later with Set.
func New(local *funcapi.Service) *API {
	a := &API{}
	a.Set(local)
	return a
}

// Set hands over control_center's local API once it answers (nil takes it back).
func (a *API) Set(local *funcapi.Service) {
	if local != nil {
		send := sender(local.Call)
		a.send.Store(&send)
	} else {
		a.send.Store(nil)
	}
}

// Ready reports whether commands can reach the robot now; false on a nil API.
func (a *API) Ready() bool { return a != nil && a.send.Load() != nil }

// Watch hands every command to fn before it goes out, whoever sends it (the
// web page, Home Assistant, remote access), so the extra passes notice a Stop
// or a Dock from any of them. fn must not block or call back into the API.
func (a *API) Watch(fn func(Command)) { a.watch.Store(&fn) }

// call tells the watcher first, even when the controller isn't answering: a
// Stop that couldn't be sent still means no more passes.
func (a *API) call(funcID int, action string, params map[string]any) error {
	if fn := a.watch.Load(); fn != nil {
		(*fn)(Command{FuncID: funcID, Action: action})
	}
	send := a.send.Load()
	if send == nil {
		return ErrNotReady
	}
	return (*send)(funcID, params)
}

// task is the "1" parameter of FuncStartTask. The controller gets the fields in
// this order; the tests hold the exact bytes.
type task struct {
	Areas      []area        `json:"areas,omitempty"`
	ForceOrder bool          `json:"force_order"`
	Mode       bot.CleanMode `json:"mode"`
	Rooms      []room        `json:"rooms,omitempty"`
}

type area struct {
	Mode    bot.CleanMode `json:"mode"`
	Polygon [][2]float64  `json:"polygon"`
}

type room struct {
	Mode bot.CleanMode `json:"mode"`
	ID   string        `json:"room_id"`
}

func (a *API) start(action string, mode bot.CleanMode, detail any) error {
	if a.Allow != nil {
		if err := a.Allow(mode); err != nil {
			return err
		}
	}
	return a.call(FuncStartTask, action, map[string]any{"0": action, "1": detail})
}

// CleanWholeMap cleans the whole map.
func (a *API) CleanWholeMap(mode bot.CleanMode) error {
	return a.start("clean_all", mode, task{Mode: mode})
}

// CleanRooms cleans the rooms in the order given, as the vendor app does.
func (a *API) CleanRooms(rooms []string, mode bot.CleanMode) error {
	if len(rooms) == 0 {
		return errors.New("no rooms")
	}
	t := task{ForceOrder: true, Mode: mode}
	for _, r := range rooms {
		t.Rooms = append(t.Rooms, room{Mode: mode, ID: r})
	}
	return a.start("clean_rooms", mode, t)
}

// CleanAreas cleans zones given as polygons of world points in metres.
func (a *API) CleanAreas(zones [][][2]float64, mode bot.CleanMode) error {
	if len(zones) == 0 {
		return errors.New("no areas")
	}
	t := task{Mode: mode}
	for _, z := range zones {
		t.Areas = append(t.Areas, area{Mode: mode, Polygon: z})
	}
	return a.start("clean_areas", mode, t)
}

// CleanHere cleans around where the robot stands.
func (a *API) CleanHere(mode bot.CleanMode) error {
	return a.start("clean_here", mode, struct {
		Mode bot.CleanMode `json:"mode"`
	}{mode})
}

func (a *API) control(action string) error {
	return a.call(FuncTaskControl, action, map[string]any{"0": action})
}

func (a *API) Pause() error  { return a.control("pause") }
func (a *API) Resume() error { return a.control("resume") }
func (a *API) Stop() error   { return a.control("stop") }

func (a *API) Dock() error   { return a.call(FuncRecharge, "", map[string]any{}) }
func (a *API) Locate() error { return a.call(FuncFindDevice, "", map[string]any{}) }

// StoreMode stores the mode the robot uses when a clean names none.
func (a *API) StoreMode(mode bot.CleanMode) error {
	return a.call(FuncUpdateMode, "", map[string]any{"0": mode})
}

// Station has the base station run one of the Station actions.
func (a *API) Station(action int) error {
	return a.call(FuncSelfClean, strconv.Itoa(action), map[string]any{"0": action})
}
