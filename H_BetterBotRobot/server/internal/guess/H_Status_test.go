package guess

import (
	"testing"
	"time"
)

func TestNoCommandShowsTheReading(t *testing.T) {
	v := NewStatus[string](time.Minute)
	for _, r := range []string{"docked", "cleaning", "docked"} {
		if got := v.Show(r); got != r {
			t.Fatalf("Show(%q) = %q", r, got)
		}
	}
}

func TestGuessHoldsUntilTheRobotMoves(t *testing.T) {
	v := NewStatus[string](time.Minute)
	v.Show("docked")
	v.Sent("cleaning")
	if got := v.Show("docked"); got != "cleaning" {
		t.Fatalf("right after the command: %q, want the guess", got)
	}
	if got := v.Show("cleaning"); got != "cleaning" {
		t.Fatalf("the robot caught up: %q", got)
	}
	// the guess is spent: the next reading shows as it is
	if got := v.Show("docked"); got != "docked" {
		t.Fatalf("after the guess ended: %q", got)
	}
}

func TestAnyOtherReadingEndsTheGuess(t *testing.T) {
	v := NewStatus[string](time.Minute)
	v.Show("docked")
	v.Sent("cleaning")
	if got := v.Show("error"); got != "error" {
		t.Fatalf("an unexpected reading: %q, want it shown", got)
	}
	if got := v.Show("docked"); got != "docked" {
		t.Fatalf("the guess came back: %q", got)
	}
}

func TestGuessEndsWithTheWindow(t *testing.T) {
	v := NewStatus[bool](30 * time.Millisecond)
	v.Show(false)
	v.Sent(true)
	if !v.Show(false) {
		t.Fatal("inside the window the guess should show")
	}
	time.Sleep(60 * time.Millisecond)
	if v.Show(false) {
		t.Fatal("the guess outlived its window")
	}
}

func TestBeforeTheFirstReadingTheZeroValueCounts(t *testing.T) {
	v := NewStatus[int](time.Minute)
	v.Sent(3)
	if got := v.Show(0); got != 3 {
		t.Fatalf("the zero value as the starting reading: %d, want 3", got)
	}
}

func TestANewerCommandReplacesTheGuess(t *testing.T) {
	v := NewStatus[string](time.Minute)
	v.Show("docked")
	v.Sent("cleaning")
	v.Sent("returning")
	if got := v.Show("docked"); got != "returning" {
		t.Fatalf("got %q, want the newest guess", got)
	}
}
