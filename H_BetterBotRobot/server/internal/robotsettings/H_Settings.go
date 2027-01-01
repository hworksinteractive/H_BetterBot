// Package robotsettings knows the robot's own settings (child lock, drying, volume and the like): their names and values,
// what they are now and how to change one. The apps' list and Home Assistant's entities are both made from it.
package robotsettings

import (
	"fmt"
	"slices"
	"strings"
)

// Kind is how a setting is shown: a switch, a pick from its options or a number in a range.
type Kind string

const (
	KindToggle Kind = "toggle"
	KindChoice Kind = "choice"
	KindNumber Kind = "number"
)

// Option is one pick of a choice: what the user sees and what the robot stores.
type Option struct {
	Label string `json:"label"`
	Value int    `json:"value"`
}

// Setting is one robot property. Default is what shows while the robot hasn't reported it yet.
type Setting struct {
	Key, Name, Icon string
	Kind            Kind
	Prop            int    // its number in a change sent to the robot
	File            string // its name in the robot's own settings file
	Options         []Option
	Min, Max        int
	Default         int
	Unit            string // what the numbers of a choice count, for a value that isn't one of its options

	// yesNo: a choice of two that the robot keeps as false and true; it takes no number for it.
	yesNo bool

	// flipped: the robot stores the opposite of what is shown (Child Lock). Value and Store turn it around, so
	// Default and every caller deal in the shown value only.
	flipped bool
}

// Props reads and writes the robot's properties by id; the local cloud keeps them.
type Props interface {
	Int(id, def int) int
	Bool(id int, def bool) bool
	Put(id int, v any) error
}

// Value is the current value; a toggle reads as 0 or 1.
func (s Setting) Value(p Props) int {
	switch s.Kind {
	case KindToggle:
		return shown(p.Bool(s.Prop, (s.Default != 0) != s.flipped), s.flipped)
	default:
		return p.Int(s.Prop, s.Default)
	}
}

// Store sends v to the robot after checking it: one of the options for a choice, inside Min - Max for a number.
func (s Setting) Store(p Props, v int) error {
	switch s.Kind {
	case KindToggle:
		return p.Put(s.Prop, (v != 0) != s.flipped)
	case KindChoice:
		if !s.Allows(v) {
			return fmt.Errorf("%s: %d is not an option here", s.Key, v)
		}
		if s.yesNo {
			return p.Put(s.Prop, v != 0)
		}
	case KindNumber:
		if v < s.Min || v > s.Max {
			return fmt.Errorf("%s: %d is not within %d-%d", s.Key, v, s.Min, s.Max)
		}
	}
	return p.Put(s.Prop, v)
}

// Allows says whether v is one of the options.
func (s Setting) Allows(v int) bool {
	return slices.ContainsFunc(s.Options, func(o Option) bool { return o.Value == v })
}

// OptionsWith are the options, and v as one more when it isn't among them: the robot can be set to something this list
// doesn't have, and the apps mark what it is set to.
func (s Setting) OptionsWith(v int) []Option {
	if s.Allows(v) {
		return s.Options
	}
	return append(slices.Clone(s.Options), Option{s.LabelOf(v), v})
}

// OptionLabels are the labels in order, for Home Assistant's select.
func (s Setting) OptionLabels() []string {
	shown := make([]string, 0, len(s.Options))
	for _, o := range s.Options {
		shown = append(shown, o.Label)
	}
	return shown
}

// LabelOf names a value of a choice; one the list doesn't know is its number.
func (s Setting) LabelOf(v int) string {
	for _, o := range s.Options {
		if o.Value == v {
			return o.Label
		}
	}
	return strings.TrimSpace(fmt.Sprintf("%d %s", v, s.Unit))
}

// ValueFor is the stored value of the option with this label.
func (s Setting) ValueFor(label string) (int, bool) {
	if i := slices.IndexFunc(s.Options, func(o Option) bool { return o.Label == label }); i >= 0 {
		return s.Options[i].Value, true
	}
	return 0, false
}

// toggle is an on / off property, off until the robot says otherwise.
func toggle(prop int, file, key, name, icon string) Setting {
	return Setting{Prop: prop, File: file, Key: key, Name: name, Icon: icon, Kind: KindToggle}
}

// choice is a property with a fixed set of values; the first is the default.
func choice(prop int, file, key, name, icon string, options ...Option) Setting {
	return Setting{Prop: prop, File: file, Key: key, Name: name, Icon: icon, Kind: KindChoice, Options: options, Default: options[0].Value}
}

// List returns the settings in the order they are shown; a new slice each call. The keys are Home Assistant's
// entity ids, the numbers and file names the robot's own, so none of them may change.
func List() []Setting {
	lock := toggle(1057, "is_enable_key", "child_lock", "Child Lock", "mdi:lock")
	lock.Default, lock.flipped = 1, true // the robot stores this one the other way round: its buttons work
	// after how many minutes of cleaning the dust box is emptied: 0, 1 and 2 are the robot's own steps, from 5 on it
	// takes the number as the minutes
	often := choice(1103, "auto_dust_collection_freq", "dust_freq", "Dust Collection Frequency", "mdi:timer-sand",
		Option{"90 min", 0}, Option{"75 min", 1}, Option{"60 min", 2})
	often.Unit = "min"
	drying := choice(1069, "smart_drying_mode", "dry_duration", "Drying Duration", "mdi:timer", Option{"2 h", 2}, Option{"3 h", 3}, Option{"4 h", 4})
	drying.Unit = "h"
	avoidance := choice(1113, "ai_aggresive_mode", "ai_mode", "AI Avoidance Mode", "mdi:robot-outline", Option{"Standard", 0}, Option{"Agile", 1})
	avoidance.yesNo = true
	return []Setting{
		toggle(1062, "is_dust_collection_enable", "auto_empty", "Auto-Empty Dust", "mdi:delete-empty"),
		toggle(1068, "is_enable_drying", "auto_dry_after_wash", "Auto-Dry After Wash", "mdi:hair-dryer"),
		toggle(1112, "is_first_wetting_fill_water", "dampen_mop", "Dampen Mop First", "mdi:water-percent"),
		toggle(1074, "is_breakpoint_continuation_scan_enabled", "auto_resume", "Auto-Resume After Charge", "mdi:play-pause"),
		toggle(1060, "is_enable_carpet_supercharge_mode", "carpet_boost", "Carpet Boost", "mdi:rug"),
		toggle(1070, "is_ai_enabled", "ai_obstacle", "AI Obstacle Avoidance", "mdi:robot"),
		lock,
		choice(1063, "smart_dust_collection_mode", "smart_dust", "Smart Dust Collection", "mdi:fan", Option{"Normal", 0}, Option{"Fast", 1}, Option{"Super", 2}),
		often,
		drying,
		choice(1061, "carpet_clean_mode", "carpet_clean", "Carpet Behavior", "mdi:rug", Option{"Adapt", 0}, Option{"Avoid", 1}, Option{"Mop too", 2}),
		avoidance,
		{Prop: 1039, File: "volume", Key: "volume", Name: "Volume", Icon: "mdi:volume-high", Kind: KindNumber, Max: 100, Default: 50},
	}
}
