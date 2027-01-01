package software

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/safefile"
)

// Two programs live side by side, hbetterbot.a and hbetterbot.b, and hbetterbot is a link to the one in use, so an install never
// writes over the program that runs. The switch is a rename of the link, which happens whole or not at all.
//
// The marker hbetterbot.update-pending names the slot to go back to. The new build removes it (MarkGood) once it serves
// its page; if it never gets that far, the boot loop links hbetterbot back and starts the old one.
const (
	slotA        = ".a"
	slotB        = ".b"
	markerSuffix = ".update-pending"
)

// markerPath is hbetterbot.update-pending, beside the link.
func (u *Installer) markerPath() string { return u.binLink + markerSuffix }

// runningSlot is the slot hbetterbot links to. A fresh install's plain file is adopted into slot A first.
func (u *Installer) runningSlot() (string, error) {
	info, err := os.Lstat(u.binLink)
	if os.IsNotExist(err) {
		return "", fmt.Errorf("there is no program at %s", u.binLink)
	}
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return slotA, u.adopt()
	}
	to, err := os.Readlink(u.binLink)
	if err != nil {
		return "", err
	}
	if inB := filepath.Base(u.binLink) + slotB; filepath.Base(to) == inB {
		return slotB, nil
	}
	return slotA, nil
}

// adopt gives the installer's plain file a second name in slot A (a hard link, or a copy where the disk has none),
// then the link takes over the plain name in one rename: the boot loop always has a program to start.
func (u *Installer) adopt() error {
	slot := u.binLink + slotA
	os.Remove(slot)
	if os.Link(u.binLink, slot) != nil {
		data, err := os.ReadFile(u.binLink)
		if err == nil {
			err = safefile.Write(slot, data, 0o755)
		}
		if err != nil {
			return fmt.Errorf("moving %s into slot A: %w", u.binLink, err)
		}
	}
	safefile.SyncDir(filepath.Dir(u.binLink))
	if err := stopAt("adopt"); err != nil {
		return err
	}
	return relink(u.binLink, slot)
}

// otherSlot is the slot an install writes into: the one not running.
func otherSlot(running string) string {
	if running != slotA {
		return slotA
	}
	return slotB
}

// relink points link at target. A link can't be changed in place, so a new one is made beside it and renamed over.
func relink(link, target string) error {
	fresh := link + ".swap"
	os.Remove(fresh) // one a power cut left behind
	if err := os.Symlink(filepath.Base(target), fresh); err != nil {
		return err
	}
	if err := os.Rename(fresh, link); err != nil {
		os.Remove(fresh)
		return err
	}
	safefile.SyncDir(filepath.Dir(link))
	return nil
}

// stopAt lets the tests stop an install at each step, as a power cut would.
var stopAt = func(step string) error { return nil }

// MarkGood marks the running build good, once its page is served. Until then the boot loop counts the install as failed.
func (u *Installer) MarkGood() {
	marker := u.markerPath()
	if !exists(marker) {
		return
	}
	if err := safefile.Remove(marker); err != nil {
		u.log.Error("the install marker stays, removing it failed", "err", err)
		return
	}
	u.log.Info("new build confirmed", "version", u.Report().CurrentVersion)
}

// executable is os.Executable; the tests point it at a slot.
var executable = os.Executable

// webStamp, in a slot's page folder, holds the version of the build the page was made for.
const webStamp = ".build-version"

// WebFor is the page of the running build: its slot's own when the install of this very version made one, else the
// shared one the installer made.
func WebFor(base, version string) string {
	if dir := SlotWeb(base); dir != base {
		if stamp, err := os.ReadFile(filepath.Join(dir, webStamp)); err == nil && string(stamp) == version {
			return dir
		}
	}
	return base
}

// SlotWeb is the page folder of the slot this program runs from, when it has a page, else base. The self-test reads
// it: it runs before the folder is stamped.
func SlotWeb(base string) string {
	exe, err := executable()
	if err == nil && base != "" {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil || base == "" {
		return base
	}
	for _, slot := range []string{slotA, slotB} {
		if strings.HasSuffix(exe, slot) && exists(filepath.Join(base+slot, "index.html")) {
			return base + slot
		}
	}
	return base
}
