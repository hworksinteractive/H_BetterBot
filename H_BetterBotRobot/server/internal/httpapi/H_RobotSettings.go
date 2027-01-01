package httpapi

import (
	"errors"
	"net/http"

	"github.com/go-fuego/fuego"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/robotsettings"
)

// RobotSetting is one of the robot's own settings: Kind "toggle" (On), "choice" (Value, one of the Options' labels) or
// "number" (Number of Max). Locked: only the SwitchBot app can change it now, because the SwitchBot cloud is on.
type RobotSetting struct {
	Key     string                 `json:"key"`
	Name    string                 `json:"name"`
	Kind    string                 `json:"kind"`
	On      bool                   `json:"on"`
	Value   string                 `json:"value"`
	Number  int                    `json:"number"`
	Max     int                    `json:"max,omitempty"`
	Options []robotsettings.Option `json:"options,omitempty"`
	Locked  bool                   `json:"locked"`
}

// NewValue is what a setting becomes: an option's value, a number, or 1 and 0 for on and off.
type NewValue struct {
	Value int `json:"value"`
}

func (rt routes) settings() ([]RobotSetting, error) {
	now, err := rt.d.Settings.Read()
	out := make([]RobotSetting, 0, len(now))
	for _, c := range now {
		out = append(out, rt.settingShown(c))
	}
	return out, err
}

func (rt routes) setSetting(c fuego.ContextWithBody[NewValue]) (RobotSetting, error) {
	in, err := c.Body()
	if err != nil {
		return RobotSetting{}, err
	}
	now, err := rt.d.Settings.Set(c.PathParam("key"), in.Value)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, robotsettings.ErrLocked) {
			status = http.StatusConflict
		} else if errors.Is(err, robotsettings.ErrUnknown) {
			status = http.StatusNotFound
		}
		return RobotSetting{}, fuego.HTTPError{Err: err, Title: err.Error(), Detail: err.Error(), Status: status}
	}
	return rt.settingShown(now), nil
}

func (rt routes) settingShown(c robotsettings.Current) RobotSetting {
	s := c.Setting
	out := RobotSetting{Key: s.Key, Name: s.Name, Kind: string(s.Kind), On: c.Value != 0, Number: c.Value,
		Max: s.Max, Locked: rt.d.Settings.Locked()}
	if s.Kind == robotsettings.KindChoice {
		out.Value, out.Options = s.LabelOf(c.Value), s.OptionsWith(c.Value)
	}
	return out
}
