package robotsettings

import (
	"fmt"
	"testing"
)

type store map[int]any

func (s store) Put(id int, v any) error { s[id] = v; return nil }

func (s store) Int(id, def int) int {
	switch v := s[id].(type) {
	case int:
		return v
	case bool:
		return shown(v, false)
	}
	return def
}

func (s store) Bool(id int, def bool) bool {
	if v, ok := s[id].(bool); ok {
		return v
	}
	return def
}

func setting(t *testing.T, key string) Setting {
	t.Helper()
	for _, s := range List() {
		if s.Key == key {
			return s
		}
	}
	t.Fatalf("no setting %q", key)
	return Setting{}
}

// Home Assistant's entity ids, the robot's property numbers and the labels (as SwitchBot's app shows them) are
// what other systems hold on to: any change here is a change for them.
func TestTheTableAsOthersSeeIt(t *testing.T) {
	want := []string{
		"auto_empty 1062 toggle 0 []",
		"auto_dry_after_wash 1068 toggle 0 []",
		"dampen_mop 1112 toggle 0 []",
		"auto_resume 1074 toggle 0 []",
		"carpet_boost 1060 toggle 0 []",
		"ai_obstacle 1070 toggle 0 []",
		"child_lock 1057 toggle 1 []",
		"smart_dust 1063 choice 0 [Normal Fast Super]",
		"dust_freq 1103 choice 0 [90 min 75 min 60 min]",
		"dry_duration 1069 choice 2 [2 h 3 h 4 h]",
		"carpet_clean 1061 choice 0 [Adapt Avoid Mop too]",
		"ai_mode 1113 choice 0 [Standard Agile]",
		"volume 1039 number 50 []",
	}
	all := List()
	if len(all) != len(want) {
		t.Fatalf("%d settings, want %d", len(all), len(want))
	}
	for i, s := range all {
		if got := fmt.Sprint(s.Key, " ", s.Prop, " ", s.Kind, " ", s.Default, " ", s.OptionLabels()); got != want[i] {
			t.Errorf("setting %d is %q, want %q", i, got, want[i])
		}
	}
	if v := setting(t, "volume"); v.Min != 0 || v.Max != 100 {
		t.Errorf("volume range %d-%d", v.Min, v.Max)
	}
}

func TestNothingStoredReadsTheDefault(t *testing.T) {
	for _, s := range List() {
		if got := s.Value(store{}); got != s.Default {
			t.Errorf("%s reads %d with nothing stored, want %d", s.Key, got, s.Default)
		}
	}
}

func TestToggleWritesAndReadsBack(t *testing.T) {
	st, s := store{}, setting(t, "carpet_boost")
	for _, v := range []int{1, 0, 7} {
		if err := s.Store(st, v); err != nil {
			t.Fatal(err)
		}
		if st[1060] != (v != 0) || s.Value(st) != min(v, 1) {
			t.Errorf("wrote %d: stored %v, read %d", v, st[1060], s.Value(st))
		}
	}
}

// The robot keeps Child Lock the other way round; only the stored value shows it.
func TestChildLockIsStoredTheOtherWayRound(t *testing.T) {
	st, s := store{}, setting(t, "child_lock")
	for _, c := range []struct {
		shown  int
		stored bool
	}{{1, false}, {0, true}} {
		if err := s.Store(st, c.shown); err != nil {
			t.Fatal(err)
		}
		if st[1057] != c.stored || s.Value(st) != c.shown {
			t.Errorf("shown %d: stored %v, read back %d", c.shown, st[1057], s.Value(st))
		}
	}
}

func TestWriteRefusesWhatTheRobotWouldNotTake(t *testing.T) {
	for _, c := range []struct {
		key string
		v   int
		err string
	}{
		{"dry_duration", 5, "dry_duration: 5 is not an option here"},
		{"dust_freq", 10, "dust_freq: 10 is not an option here"},
		{"volume", -1, "volume: -1 is not within 0-100"},
		{"volume", 101, "volume: 101 is not within 0-100"},
	} {
		st := store{}
		if err := setting(t, c.key).Store(st, c.v); err == nil || err.Error() != c.err {
			t.Errorf("%s %d: error %v, want %q", c.key, c.v, err, c.err)
		}
		if len(st) != 0 {
			t.Errorf("%s %d was stored anyway", c.key, c.v)
		}
	}
	st := store{}
	if err := setting(t, "volume").Store(st, 100); err != nil || st[1039] != 100 {
		t.Errorf("volume 100: %v, stored %v", err, st[1039])
	}
}

func TestLabelsAndValues(t *testing.T) {
	for _, s := range List() {
		for _, o := range s.Options {
			if v, ok := s.ValueFor(o.Label); !ok || v != o.Value || s.LabelOf(o.Value) != o.Label || !s.Allows(o.Value) {
				t.Errorf("%s: %q and %d don't map to each other", s.Key, o.Label, o.Value)
			}
		}
	}
	if _, ok := setting(t, "smart_dust").ValueFor("Turbo"); ok {
		t.Error("an unknown label was accepted")
	}
}

// The robot can be set to a value this list doesn't have: it shows as what it is, never as one of the options.
func TestAValueTheListDoesNotHave(t *testing.T) {
	for _, c := range []struct {
		key   string
		v     int
		label string
	}{{"dust_freq", 45, "45 min"}, {"dry_duration", 6, "6 h"}, {"smart_dust", 9, "9"}} {
		s := setting(t, c.key)
		shown := s.OptionsWith(c.v)
		if s.LabelOf(c.v) != c.label || len(shown) != len(s.Options)+1 || shown[len(s.Options)] != (Option{c.label, c.v}) {
			t.Errorf("%s %d shows as %q, options %v", c.key, c.v, s.LabelOf(c.v), shown)
		}
		if err := s.Store(store{}, c.v); err == nil {
			t.Errorf("%s: %d was accepted", c.key, c.v)
		}
	}
	if s := setting(t, "dust_freq"); len(s.OptionsWith(1)) != len(s.Options) || s.LabelOf(1) != "75 min" {
		t.Errorf("a value the list has: %v", s.OptionsWith(1))
	}
}

// The robot keeps the avoidance mode as false and true and ignores a number.
func TestTheAvoidanceModeIsSentAsYesOrNo(t *testing.T) {
	st, s := store{}, setting(t, "ai_mode")
	for _, v := range []int{1, 0} {
		if err := s.Store(st, v); err != nil || st[1113] != (v != 0) || s.Value(st) != v {
			t.Errorf("%d: %v, stored %v, read back %d", v, err, st[1113], s.Value(st))
		}
	}
}

func TestAllIsANewListEachTime(t *testing.T) {
	a := List()
	a[0].Name = "changed"
	a[7].Options[0].Label = "changed"
	if b := List(); b[0].Name == "changed" || b[7].Options[0].Label == "changed" {
		t.Error("a caller's change to List() reached the next caller")
	}
}
