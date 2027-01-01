package httpapi

import (
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"
)

type fakeLights struct {
	calls []bool
	fail  bool
}

func (f *fakeLights) Headlight(on bool) error {
	f.calls = append(f.calls, on)
	if f.fail {
		return errors.New("bus down")
	}
	return nil
}

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// The headlight is off unless asked for, and an RC session never leaves it on.
func TestRCHeadlightEndsOff(t *testing.T) {
	f := &fakeLights{}
	l := &rcLight{lights: f, log: quietLog()}
	for _, w := range []string{"idle", "left", "forward", "arm"} {
		if l.word(w) {
			t.Errorf("%q taken as a light word", w)
		}
	}
	l.end()
	if len(f.calls) != 0 {
		t.Fatalf("a session that never asked for the light touched it: %v", f.calls)
	}
	if !l.word("light-on") || !l.word("light-off") || !l.word("light-on") {
		t.Fatal("light words not handled")
	}
	l.end()
	if want := []bool{true, false, true, false}; !reflect.DeepEqual(f.calls, want) {
		t.Errorf("calls %v, want %v (on, off, on, then off at the end)", f.calls, want)
	}
	l.end()
	if len(f.calls) != 4 {
		t.Errorf("a second end sent another word: %v", f.calls)
	}
}

// If switching off fails, the session end tries again; with no bus the words are
// swallowed (not ending the session as unknown words would).
func TestRCHeadlightFailures(t *testing.T) {
	f := &fakeLights{}
	l := &rcLight{lights: f, log: quietLog()}
	l.word("light-on")
	f.fail = true
	l.word("light-off")
	f.fail = false
	l.end()
	if want := []bool{true, false, false}; !reflect.DeepEqual(f.calls, want) {
		t.Errorf("calls %v, want %v", f.calls, want)
	}
	none := &rcLight{log: quietLog()}
	if !none.word("light-on") {
		t.Error("with no bus a light word must still be taken (and ignored)")
	}
	none.end()
}
