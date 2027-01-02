package httpapi

import (
	"cmp"
	"net/http"

	"github.com/go-fuego/fuego"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/passes"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/startup"
)

// RobotStatus is the robot as the apps show it.
type RobotStatus struct {
	DeviceName     string `json:"robotName"`
	State          string `json:"state"`
	BatteryLevel   int    `json:"battery"`
	FanSpeed       string `json:"suction"`
	WorkingStatus  int    `json:"workingStatus"`
	ErrorCode      int    `json:"errorCode"`
	Charging       bool   `json:"charging"`
	Docked         bool   `json:"docked"`
	CloudConnected bool   `json:"cloudConnected"`
	RunState       string `json:"runState"`
	// CanBypass says the RC takes "bypass-on" (Bypass sensors); a program from before it ends the drive at that word.
	CanBypass bool `json:"canBypass"`
	// CanTalk says the driver's voice can be played through the robot (/api/drive/talk).
	CanTalk bool `json:"canTalk"`
	// Problems is what the robot itself reports as wrong, e.g. that it is stuck (absent = nothing).
	Problems []RobotProblem `json:"problems,omitempty"`
	// Passes is a clean of 3 passes or more under way (absent = none).
	Passes *PassesProgress `json:"passes,omitempty"`
	// PassesNote says for 30 minutes why the last such clean stopped early.
	PassesNote string `json:"passesNote,omitempty"`
}

// RobotProblem is one problem in plain words and, where a person can fix it, what to do.
type RobotProblem struct {
	Says string `json:"says"`
	Help string `json:"help,omitempty"`
}

type Room struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// RoomOrder is the room ids in the chosen order; rooms left out follow in their old order.
type RoomOrder struct {
	IDs []string `json:"ids" validate:"required"`
}

type StationAction struct {
	Action int `json:"action"` // 1 wash, 2 dry, 3 stop drying, 4 empty the dust
}

// Mqtt is the broker setup in use. The password never leaves the robot: HasPassword says there is one.
type Mqtt struct {
	Broker          string `json:"broker"`
	Username        string `json:"username"`
	BaseTopic       string `json:"baseTopic"`
	DiscoveryPrefix string `json:"discoveryPrefix"`
	HasPassword     bool   `json:"hasPassword"`
	Connected       bool   `json:"connected"`
}

// MqttChange is a new broker setup. A blank password keeps the saved one, so the page never sends it back.
type MqttChange struct {
	Broker          string `json:"broker"`
	Username        string `json:"username"`
	Password        string `json:"password"`
	BaseTopic       string `json:"baseTopic"`
	DiscoveryPrefix string `json:"discoveryPrefix"`
}

func (rt routes) robot(api *fuego.Server) {
	fuego.Get(api, "/status", noBody(rt.state), fuego.OptionOperationID("getStatus"))
	fuego.Get(api, "/rooms", noBody(rt.rooms), fuego.OptionOperationID("getRooms"))
	// not under /home: the apps reorder rooms away from home too, and the relay refuses /api/home
	fuego.Put(api, "/rooms/order", withBody(rt.setRoomOrder), fuego.OptionOperationID("setRoomOrder"))

	for _, c := range []struct {
		path, id string
		run      func() error
	}{
		{"/robot/dock", "sendHome", rt.d.Commands.Dock},
		{"/robot/locate", "findRobot", rt.d.Commands.Locate},
		{"/cleaning/pause", "pauseCleaning", rt.d.Commands.Pause},
		{"/cleaning/resume", "resumeCleaning", rt.d.Commands.Resume},
		{"/cleaning/stop", "stopCleaning", rt.d.Commands.Stop},
	} {
		fuego.Post(api, c.path, noBody(func() (OK, error) { return done(c.run()) }), fuego.OptionOperationID(c.id))
	}
	fuego.Post(api, "/station", withBody(func(in StationAction) (OK, error) {
		return done(rt.d.Commands.Station(in.Action))
	}), fuego.OptionOperationID("stationAction"))

	fuego.Get(api, "/robot/settings", noBody(rt.settings), fuego.OptionOperationID("getRobotSettings"))
	fuego.Put(api, "/robot/settings/{key}", rt.setSetting, fuego.OptionOperationID("changeRobotSetting"))
}

func (rt routes) drive(api *fuego.Server) {
	rb := driveRobot{control: rt.d.TerminalAddr, lights: rt.d.Lights, wheels: rt.d.Wheels, speaker: rt.d.Speaker}
	if rt.d.Robot != nil {
		rb.read, rb.recent = rt.d.Robot.Read, rt.d.Robot.Recent
	}
	if rt.d.Commands != nil {
		rb.dock = rt.d.Commands.Dock
	}
	if rt.d.Passes != nil {
		rb.armed = func() { rt.d.Passes.Cancel("driven by hand") }
	}
	if rt.d.Update != nil {
		rb.updating = func() bool { return rt.d.Update.Report().State == "applying" }
	}
	if !rt.d.SpecOnly {
		go finishBrokenDrive(rb, rt.d.Logger)
	}
	fuego.Handle(api, "/drive", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rb := rb
		rb.signedOut = rt.passwordChanged()
		remoteDrive(w, r, rb, rt.d.Logger)
	}))
	fuego.Handle(api, "/drive/talk", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		talk(w, r, rt.d.Speaker, rt.passwordChanged(), rt.d.Logger)
	}))
	fuego.Handle(api, "/camera/live", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cameraLive(w, r, rt.passwordChanged(), rt.d.Logger)
	}))
}

func (rt routes) state() (RobotStatus, error) {
	st, err := rt.d.Robot.Read()
	if err != nil {
		return RobotStatus{}, err
	}
	out := RobotStatus{
		DeviceName:     rt.d.RobotName,
		State:          st.HAState,
		BatteryLevel:   st.Battery,
		FanSpeed:       st.FanSpeed,
		WorkingStatus:  st.WorkingStatus,
		ErrorCode:      st.ErrorCode,
		Charging:       st.Charging,
		Docked:         st.Docked,
		CloudConnected: st.CloudConnected,
		RunState:       st.RunState,
		CanBypass:      rt.d.Wheels != nil,
		CanTalk:        rt.d.Speaker != nil,
	}
	for _, p := range st.Problems() {
		out.Problems = append(out.Problems, RobotProblem(p))
	}
	if rt.d.Passes != nil {
		var p *passes.Progress
		p, out.PassesNote = rt.d.Passes.Status()
		out.Passes = (*PassesProgress)(p)
	}
	return out, nil
}

// rooms answers null for no rooms, as the apps have always been sent.
func (rt routes) rooms() ([]Room, error) {
	var out []Room
	for _, r := range rt.d.Rooms() {
		out = append(out, Room(r))
	}
	return out, nil
}

func (rt routes) setRoomOrder(in RoomOrder) ([]Room, error) {
	if rt.d.RoomOrder == nil {
		return nil, fuego.HTTPError{Title: "room order not available", Status: http.StatusServiceUnavailable}
	}
	if err := rt.d.RoomOrder.Save(in.IDs); err != nil {
		return nil, fuego.BadRequestError{Title: err.Error()}
	}
	return rt.rooms()
}

func (rt routes) mqtt(api *fuego.Server) {
	fuego.Get(api, "/home/mqtt", noBody(func() (Mqtt, error) {
		return rt.mqttShown(rt.d.MQTT.CurrentMQTT()), nil
	}), fuego.OptionOperationID("getMqtt"))
	fuego.Put(api, "/home/mqtt", withBody(rt.setMQTT), fuego.OptionOperationID("setMqtt"))
}

func (rt routes) mqttShown(s startup.MQTT) Mqtt {
	return Mqtt{
		Broker:          s.Broker,
		Username:        s.Username,
		BaseTopic:       s.BaseTopic,
		DiscoveryPrefix: s.DiscoveryPrefix,
		HasPassword:     s.Password != "",
		Connected:       rt.d.MQTT.BrokerUp(),
	}
}

// setMQTT saves the setup and reconnects. Blank fields keep what is in use, and the file is written with it filled in.
func (rt routes) setMQTT(in MqttChange) (Mqtt, error) {
	cur := rt.d.MQTT.CurrentMQTT()
	next := startup.MQTT{
		Broker:          in.Broker,
		Username:        in.Username,
		Password:        cmp.Or(in.Password, cur.Password),
		BaseTopic:       cmp.Or(in.BaseTopic, cur.BaseTopic),
		DiscoveryPrefix: cmp.Or(in.DiscoveryPrefix, cur.DiscoveryPrefix),
		ClientID:        cur.ClientID,
	}
	if err := startup.SaveMQTT(rt.d.SavedMQTTFile, next); err != nil {
		return Mqtt{}, err
	}
	rt.d.MQTT.Reconfigure(next)
	return rt.mqttShown(next), nil
}
