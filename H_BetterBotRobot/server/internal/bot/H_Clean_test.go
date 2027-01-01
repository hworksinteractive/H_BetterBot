package bot

import (
	"strings"
	"testing"
)

func TestEveryCleanTypeOptionHasAStoredValue(t *testing.T) {
	for _, label := range CleanTypeOptions {
		wire, ok := CleanTypeFromLabel(label)
		if !ok || CleanTypeLabel(wire) != label {
			t.Fatalf("%q -> %q (%v) -> %q", label, wire, ok, CleanTypeLabel(wire))
		}
	}
}

func TestOldCleanTypeNamesStillWork(t *testing.T) {
	for label, want := range map[string]string{"Vacuum and Mop": "sweep_mop", "Vacuum then Mop": "first_sweep_then_mop"} {
		if got, ok := CleanTypeFromLabel(label); !ok || got != want {
			t.Fatalf("%q -> %q %v", label, got, ok)
		}
	}
	for _, o := range CleanTypeOptions {
		if o == "Vacuum and Mop" || o == "Vacuum then Mop" {
			t.Fatal("an old name is offered to Home Assistant")
		}
	}
	if _, ok := CleanTypeFromLabel("Polish"); ok {
		t.Fatal("an unknown name was taken")
	}
}

func TestAnUnknownStoredTypeShowsAnOfferedLabel(t *testing.T) {
	if got := CleanTypeLabel("something_new"); got != "Vac and mop" {
		t.Fatalf("got %q", got)
	}
}

func TestWaterLevels(t *testing.T) {
	for i, label := range WaterLevelOptions {
		v, ok := WaterLevelFromLabel(label)
		if !ok || v != i+1 || WaterLevelLabel(v) != label {
			t.Fatalf("%q -> %d %v", label, v, ok)
		}
	}
	if WaterLevelLabel(0) != "Low" || WaterLevelLabel(9) != "Low" {
		t.Fatal("an unknown level should show as Low")
	}
}

func TestPasses(t *testing.T) {
	for i, o := range PassesOptions {
		n, ok := PassesFromLabel(o)
		if !ok || n != i+1 || PassesLabel(n) != o {
			t.Fatalf("%q -> %d %v", o, n, ok)
		}
	}
	for _, bad := range []string{"0", "6", "", "03", "two"} {
		if _, ok := PassesFromLabel(bad); ok {
			t.Fatalf("%q was taken as passes", bad)
		}
	}
	if PassesLabel(0) != "1" || PassesLabel(99) != "5" {
		t.Fatal("PassesLabel doesn't keep to 1-5")
	}
}

func TestValidate(t *testing.T) {
	if err := DefaultMode().Check(); err != nil {
		t.Fatalf("the default mode: %v", err)
	}
	ok := CleanMode{Type: "first_sweep_then_mop", FanLevel: 4, WaterLevel: 5, Times: 2}
	if err := ok.Check(); err != nil {
		t.Fatalf("the highest values: %v", err)
	}
	for _, c := range []struct {
		m    CleanMode
		word string
	}{
		{CleanMode{Type: "polish", FanLevel: 2, WaterLevel: 1, Times: 1}, "clean type"},
		{CleanMode{Type: "mop", FanLevel: 0, WaterLevel: 1, Times: 1}, "suction"},
		{CleanMode{Type: "mop", FanLevel: 5, WaterLevel: 1, Times: 1}, "suction"},
		{CleanMode{Type: "mop", FanLevel: 2, WaterLevel: 6, Times: 1}, "water"},
		{CleanMode{Type: "mop", FanLevel: 2, WaterLevel: 1, Times: 3}, "passes"},
	} {
		err := c.m.Check()
		if err == nil || !strings.Contains(err.Error(), c.word) {
			t.Fatalf("%+v: %v, want an error about %s", c.m, err, c.word)
		}
	}
}
