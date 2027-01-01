package software

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

// installedUpdater is a robot as the installer leaves it: hbetterbot is a plain file holding "v1".
func installedUpdater(t *testing.T) *Installer {
	t.Helper()
	if cpuELF == 0 {
		t.Skip("this CPU has no ELF machine number here")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "hbetterbot")
	if err := os.WriteFile(bin, newBinary("v1"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := New("owner/repo", "v1", bin, filepath.Join(dir, "web"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	u.selfTest = nil // the test builds are headers, they can't run
	return u
}

// newBinary is an ELF header for this CPU followed by a label the tests read back.
func newBinary(label string) []byte { return append(elfHeader(cpuELF), label...) }

// labelAt is the label of the build at path (following links).
func labelAt(t *testing.T, path string) string {
	t.Helper()
	build, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(build[headerSize:])
}

// slotOf is the slot hbetterbot links to.
func slotOf(t *testing.T, u *Installer) string {
	t.Helper()
	to, err := os.Readlink(u.binLink)
	if err != nil {
		t.Fatalf("hbetterbot is no link: %v", err)
	}
	return filepath.Ext(to)
}

// pending is the slot the marker names, "none" without a marker.
func pending(u *Installer) string {
	slot, err := os.ReadFile(u.markerPath())
	if err != nil {
		return "none"
	}
	return string(slot)
}

func TestTheFirstUpdateAdoptsTheInstallersFile(t *testing.T) {
	u := installedUpdater(t)
	before, _ := os.ReadFile(u.binLink)
	installers, _ := os.Stat(u.binLink)
	if err := u.installUnsigned(newBinary("v2"), nil); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(u.binLink + slotA)
	adopted, _ := os.Stat(u.binLink + slotA)
	switch {
	case !os.SameFile(installers, adopted):
		t.Error("slot A is a copy: the installer's file should get a second name, not take twice the room")
	case slotOf(t, u) != slotB:
		t.Errorf("hbetterbot links to %q, want the new build in %q", slotOf(t, u), slotB)
	case !bytes.Equal(before, after):
		t.Error("the running build in slot A changed")
	case labelAt(t, u.binLink) != "v2" || labelAt(t, u.binLink+slotB) != "v2":
		t.Error("hbetterbot doesn't reach v2")
	case pending(u) != slotA:
		t.Errorf("the marker says %q, want the way back %q", pending(u), slotA)
	}
}

// The rollback itself is the boot hook's (H_HookRollback_test.go): the program only confirms.
func TestMarkGood(t *testing.T) {
	u := installedUpdater(t)
	if err := u.installUnsigned(newBinary("v2"), nil); err != nil {
		t.Fatal(err)
	}
	if pending(u) == "none" {
		t.Fatal("an install left no marker")
	}
	u.MarkGood()
	u.MarkGood() // nothing left to confirm: quiet
	if slotOf(t, u) != slotB || pending(u) != "none" {
		t.Errorf("after the confirm: slot %q, marker %q", slotOf(t, u), pending(u))
	}
}

func TestUpdatesTakeTurnsBetweenTheSlots(t *testing.T) {
	u := installedUpdater(t)
	for i, label := range []string{"v2", "v3", "v4"} {
		if err := u.installUnsigned(newBinary(label), nil); err != nil {
			t.Fatal(err)
		}
		u.MarkGood()
		want := []string{slotB, slotA, slotB}[i]
		if slotOf(t, u) != want || labelAt(t, u.binLink) != label {
			t.Errorf("%s: slot %q build %q, want %q %s", label, slotOf(t, u), labelAt(t, u.binLink), want, label)
		}
	}
}

// A refused program must leave no marker either: the boot loop would roll back a good build.
func TestARefusedProgramChangesNothing(t *testing.T) {
	u := installedUpdater(t)
	if err := u.installUnsigned(newBinary("v2"), nil); err != nil {
		t.Fatal(err)
	}
	u.MarkGood()
	bits32 := newBinary("x")
	bits32[4] = 1
	for name, bad := range map[string][]byte{"empty": nil, "script": []byte("#!/bin/sh\necho hi\n"), "other cpu": elfHeader(0x9999), "32-bit": bits32} {
		if err := u.installUnsigned(bad, nil); err == nil {
			t.Errorf("%s: installed", name)
		}
		if slotOf(t, u) != slotB || labelAt(t, u.binLink) != "v2" || pending(u) != "none" {
			t.Errorf("%s: slot %q, build %q, marker %q", name, slotOf(t, u), labelAt(t, u.binLink), pending(u))
		}
	}
}

// The new page goes into the new slot's own folder; the page in use is never touched, so a rollback by the boot loop
// (which knows nothing about web files) gets the page that belongs to the build it goes back to.
func TestWebGoesIntoTheNewSlotsFolder(t *testing.T) {
	u := installedUpdater(t)
	writeIndex(t, u.pageDir, "old")
	if err := u.installUnsigned(newBinary("v2"), pageWith(t, "index.html", "new")); err != nil {
		t.Fatal(err)
	}
	if got := readIndex(t, u.pageDir+slotB); got != "new" {
		t.Errorf("slot B's web holds %q, want %q", got, "new")
	}
	if got := readIndex(t, u.pageDir); got != "old" {
		t.Errorf("the shared web holds %q, want it untouched (%q)", got, "old")
	}
}

// A new page replaces the page in use whole: none of the old page's files come along.
func TestANewPageBringsNothingOfTheOldOne(t *testing.T) {
	u := installedUpdater(t)
	writeIndex(t, u.pageDir, "old")
	if err := os.WriteFile(filepath.Join(u.pageDir, "old.js"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	u.ServingWeb = u.pageDir
	if err := u.installUnsigned(newBinary("v2"), pageWith(t, "index.html", "new")); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(u.pageDir+slotB, "old.js")) {
		t.Error("the old page's old.js is in the new page")
	}
}

// An upload without web files carries the page in use over to the new slot, instead of an old page left there.
func TestUploadWithoutWebCopiesThePageInUse(t *testing.T) {
	u := installedUpdater(t)
	writeIndex(t, u.pageDir, "shared")
	writeIndex(t, u.pageDir+slotA, "stale")
	if err := u.installUnsigned(newBinary("v2"), pageWith(t, "index.html", "v2 page")); err != nil {
		t.Fatal(err)
	}
	u.ServingWeb = u.pageDir + slotB
	if err := u.installUnsigned(newBinary("v3"), nil); err != nil {
		t.Fatal(err)
	}
	if got := readIndex(t, u.pageDir+slotA); got != "v2 page" {
		t.Errorf("slot A's web holds %q, want the page in use (%q)", got, "v2 page")
	}
}

func TestWebWithoutIndexIsRefused(t *testing.T) {
	u := installedUpdater(t)
	if err := u.installUnsigned(newBinary("v2"), pageWith(t, "other.html", "x")); err == nil {
		t.Fatal("web files without index.html were accepted")
	}
	if _, err := os.Stat(u.markerPath()); err == nil {
		t.Error("a refused update left a pending marker")
	}
	info, err := os.Lstat(u.binLink)
	if err == nil && info.Mode()&os.ModeSymlink != 0 {
		if got := slotOf(t, u); got != slotA {
			t.Errorf("a refused update switched to %q", got)
		}
	}
}

// A new build that doesn't start is never switched to.
func TestFailedSelfTestLeavesTheRunningSlot(t *testing.T) {
	u := installedUpdater(t)
	u.selfTest = func(string) (string, error) { return "", os.ErrInvalid }
	if err := u.installUnsigned(newBinary("v2"), nil); err == nil {
		t.Fatal("a build that failed its self-test was installed")
	}
	if _, err := os.Stat(u.markerPath()); err == nil {
		t.Error("a failed self-test left a pending marker")
	}
	if got := labelAt(t, u.binLink); got != "v1" {
		t.Errorf("binLink resolves to %q, want the running v1", got)
	}
}

// Our boot loop links hbetterbot to "hbetterbot$(cat marker)": the marker must hold the whole slot name and nothing may
// be left half written beside it.
func TestMarkerIsWholeAndNoTempFilesRemain(t *testing.T) {
	u := installedUpdater(t)
	if err := u.installUnsigned(newBinary("v2"), pageWith(t, "index.html", "new")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(u.markerPath())
	if err != nil || string(data) != slotA {
		t.Fatalf("marker holds %q (%v), want %q", data, err, slotA)
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(u.binLink), "*.tmp"))
	news, _ := filepath.Glob(filepath.Join(filepath.Dir(u.binLink), "*.new"))
	if len(left)+len(news) > 0 {
		t.Errorf("left behind: %v %v", left, news)
	}
}

func writeIndex(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readIndex(t *testing.T, dir string) string {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

// A power cut can come at any step of an install. Whatever is on disk then, the boot loop must find a whole build to
// start (the old one), and the next install must still work.
func TestEveryStopLeavesSomethingToStart(t *testing.T) {
	errStop := errors.New("power cut")
	for _, step := range []string{"adopt", "binary", "web", "marker"} {
		t.Run(step, func(t *testing.T) {
			u := installedUpdater(t)
			stopAt = func(s string) error {
				if s == step {
					return errStop
				}
				return nil
			}
			defer func() { stopAt = func(string) error { return nil } }()
			if err := u.installUnsigned(newBinary("v2"), pageWith(t, "index.html", "new")); !errors.Is(err, errStop) {
				t.Fatalf("install returned %v, want the stop", err)
			}
			// the loop starts hbetterbot first and looks at the marker only once it exits
			if got := labelAt(t, u.binLink); got != "v1" {
				t.Errorf("after a stop at %s the loop first starts %q, want v1", step, got)
			}
			bootLoop(t, u)
			if got := labelAt(t, u.binLink); got != "v1" {
				t.Errorf("after a stop at %s the robot starts %q, want v1", step, got)
			}
			stopAt = func(string) error { return nil }
			if err := u.installUnsigned(newBinary("v2"), pageWith(t, "index.html", "new")); err != nil {
				t.Fatalf("the next install after a stop at %s: %v", step, err)
			}
			if got := labelAt(t, u.binLink); got != "v2" {
				t.Errorf("the next install after a stop at %s runs %q, want v2", step, got)
			}
		})
	}
}

// bootLoop does what our boot hook does with a marker it finds at boot: link hbetterbot to the slot it names.
func bootLoop(t *testing.T, u *Installer) {
	t.Helper()
	data, err := os.ReadFile(u.markerPath())
	if os.IsNotExist(err) {
		return
	}
	if err != nil || len(data) == 0 {
		t.Fatalf("the marker is unreadable or empty (%v): the boot loop would link hbetterbot to itself", err)
	}
	if err := relink(u.binLink, u.binLink+string(data)); err != nil {
		t.Fatal(err)
	}
	os.Remove(u.markerPath())
}

// The version the new build reports in its self-test goes into its slot's page folder.
func TestSelfTestStampsTheSlotPage(t *testing.T) {
	u := installedUpdater(t)
	u.selfTest = func(string) (string, error) { return "2.0.0", nil }
	if err := u.installUnsigned(newBinary("v2"), pageWith(t, "index.html", "new")); err != nil {
		t.Fatal(err)
	}
	stamp, err := os.ReadFile(filepath.Join(u.pageDir+slotB, webStamp))
	if err != nil || string(stamp) != "2.0.0" {
		t.Errorf("the slot page's stamp is %q (%v), want 2.0.0", stamp, err)
	}
}

// A build uses its slot's page only when the page was made for it; a build a stick wrote into the slot gets the shared
// page the stick brought.
func TestWebForUsesOnlyThePageMadeForThisBuild(t *testing.T) {
	u := installedUpdater(t)
	u.selfTest = func(string) (string, error) { return "2.0.0", nil }
	if err := u.installUnsigned(newBinary("v2"), pageWith(t, "index.html", "new")); err != nil {
		t.Fatal(err)
	}
	executable = func() (string, error) { return u.binLink, nil }
	defer func() { executable = os.Executable }()
	if got := WebFor(u.pageDir, "2.0.0"); got != u.pageDir+slotB {
		t.Errorf("the build the page was made for gets %q, want its slot's page", got)
	}
	if got := WebFor(u.pageDir, "3.0.0"); got != u.pageDir {
		t.Errorf("another build in the same slot gets %q, want the shared page", got)
	}
	if got := SlotWeb(u.pageDir); got != u.pageDir+slotB {
		t.Errorf("the self-test would check %q, want the new slot's page", got)
	}
}

// A stick install may also replace the link with a plain file. That build gets the shared page (even with the version a
// slot page was stamped for), and the next update adopts it again and keeps it as the way back.
func TestStickThatReplacesTheLink(t *testing.T) {
	u := installedUpdater(t)
	u.selfTest = func(string) (string, error) { return "2.0.0", nil }
	if err := u.installUnsigned(newBinary("v2"), pageWith(t, "index.html", "new")); err != nil {
		t.Fatal(err)
	}
	u.MarkGood()
	if err := os.Remove(u.binLink); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(u.binLink, newBinary("v3"), 0o755); err != nil {
		t.Fatal(err)
	}
	executable = func() (string, error) { return u.binLink, nil }
	defer func() { executable = os.Executable }()
	if got := SlotWeb(u.pageDir); got != u.pageDir {
		t.Errorf("a plain hbetterbot gets %q, want the shared page", got)
	}
	if got := WebFor(u.pageDir, "2.0.0"); got != u.pageDir {
		t.Errorf("a plain hbetterbot with the stamped version gets %q, want the shared page", got)
	}
	u.selfTest = func(string) (string, error) { return "4.0.0", nil }
	if err := u.installUnsigned(newBinary("v4"), nil); err != nil {
		t.Fatal(err)
	}
	if got := labelAt(t, u.binLink); got != "v4" {
		t.Errorf("after the next update hbetterbot runs %q, want v4", got)
	}
	if exists(u.pageDir + slotB) {
		t.Error("v2's old page stayed in the slot v4 went into (and would be stamped as v4's)")
	}
	back, err := os.ReadFile(u.markerPath())
	if err != nil {
		t.Fatal(err)
	}
	if got := labelAt(t, u.binLink+string(back)); got != "v3" {
		t.Errorf("the marker leads back to %q, want the stick's v3", got)
	}
}
