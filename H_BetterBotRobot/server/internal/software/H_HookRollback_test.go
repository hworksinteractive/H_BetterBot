package software

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// hookRollback is the rollback step of our boot hook (usb/robot/S99hbetterbot) without the quoting it has inside
// su -c, so the updater is held to what the hook reads. usb/H_InstallRehearsal.py runs the real hook.
const hookRollback = `
if [ -f "$DIR/hbetterbot.update-pending" ]; then
  slot=$(cat "$DIR/hbetterbot.update-pending")
  case "$slot" in
  .a | .b)
    echo "the update did not come up: back to hbetterbot$slot"
    ln -sfn "hbetterbot$slot" "$DIR/hbetterbot"
    ;;
  *) echo "the update marker names no slot ($slot): left as it is" ;;
  esac
  rm -f "$DIR/hbetterbot.update-pending"
fi
`

func runHookRollback(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("sh", "-c", hookRollback)
	cmd.Env = append(os.Environ(), "DIR="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the hook's rollback failed: %v %s", err, out)
	}
}

// The first online update on a robot whose program is still the plain file the stick or SSH put there, and the new
// build never comes up: the hook must land on the old program, as a file that exists.
func TestTheRobotsHookRollsBackOurFirstUpdate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh: runs in the Linux test container")
	}
	u := installedUpdater(t)
	if err := u.installUnsigned(newBinary("v2"), nil); err != nil {
		t.Fatal(err)
	}
	runHookRollback(t, filepath.Dir(u.binLink))
	if got := labelAt(t, u.binLink); got != "v1" {
		t.Fatalf("after the hook's rollback hbetterbot runs %q, want the old v1", got)
	}
	if _, err := os.Stat(u.markerPath()); !os.IsNotExist(err) {
		t.Fatalf("the marker is still there: %v", err)
	}
	// and the next update after that still works from the rolled-back state
	if err := u.installUnsigned(newBinary("v3"), nil); err != nil {
		t.Fatal(err)
	}
	if got := labelAt(t, u.binLink); got != "v3" {
		t.Fatalf("the update after a rollback runs %q", got)
	}
}

// A build that came up confirms itself: the hook then leaves the new one alone.
func TestTheRobotsHookKeepsAConfirmedUpdate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh: runs in the Linux test container")
	}
	u := installedUpdater(t)
	if err := u.installUnsigned(newBinary("v2"), nil); err != nil {
		t.Fatal(err)
	}
	u.MarkGood()
	runHookRollback(t, filepath.Dir(u.binLink))
	if got := labelAt(t, u.binLink); got != "v2" {
		t.Fatalf("a confirmed update was rolled back: %q", got)
	}
}
