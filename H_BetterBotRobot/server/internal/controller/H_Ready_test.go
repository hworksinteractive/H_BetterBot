package controller

import (
	"errors"
	"testing"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/funcapi"
)

// Commands wait for control_center: until Set they answer ErrNotReady, after it Ready is true.
func TestReadyOnlyAfterSet(t *testing.T) {
	var none *API
	if none.Ready() {
		t.Error("a nil API says ready")
	}
	a := New(nil)
	if a.Ready() {
		t.Error("ready before Set")
	}
	if err := a.Dock(); !errors.Is(err, ErrNotReady) {
		t.Errorf("Dock before Set returned %v, want ErrNotReady", err)
	}
	a.Set(&funcapi.Service{})
	if !a.Ready() {
		t.Error("not ready after Set")
	}
}
