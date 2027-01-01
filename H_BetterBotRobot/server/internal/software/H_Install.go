package software

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/safefile"
)

// cpuELF is the ELF machine number of this CPU (0 = one we don't know, which skips that check).
var cpuELF = map[string]uint16{"amd64": 62, "arm": 40, "arm64": 183}[runtime.GOARCH]

// checkProgram lets only a 64-bit ELF program for this CPU in: anything else written into the slot would leave
// the boot loop nothing it can start.
func checkProgram(bin []byte) error {
	if len(bin) < 20 || string(bin[:4]) != "\x7fELF" {
		return errors.New("it isn't a Linux program (no ELF header)")
	}
	if bin[4] != 2 {
		return errors.New("it is a 32-bit program")
	}
	if machine := binary.LittleEndian.Uint16(bin[18:20]); cpuELF != 0 && machine != cpuELF {
		return fmt.Errorf("it is built for ELF machine %d, this robot is %d (%s)", machine, cpuELF, runtime.GOARCH)
	}
	return nil
}

// installAs writes the new build into the slot not in use, proves it starts, and only then switches to it. The
// running program is never written over, and everything the boot loop reads is on disk whole before the switch, so
// a power cut at any moment leaves the old build or the new one, never neither. A signed build must report the
// version its release names (want; "" for an unsigned one).
func (u *Installer) installAs(bin, webTarGz []byte, want string) error {
	if err := checkProgram(bin); err != nil {
		return fmt.Errorf("the update's program won't run here: %w", err)
	}
	if err := u.checkSpace(3 * int64(len(bin)+len(webTarGz))); err != nil {
		return err
	}
	running, err := u.runningSlot()
	if err != nil {
		return err
	}
	next := otherSlot(running)
	program := u.binLink + next
	if err := safefile.Write(program, bin, 0o755); err != nil {
		return err
	}
	if err := stopAt("binary"); err != nil {
		return err
	}
	// every slot has its own page beside the installer's shared one, so a rollback (the boot loop knows nothing of
	// pages) brings back the page of the build it goes back to
	if u.pageDir != "" {
		if err := u.installWeb(webTarGz, u.pageDir+next); err != nil {
			return err
		}
	}
	if err := stopAt("web"); err != nil {
		return err
	}
	if u.selfTest != nil {
		version, err := u.selfTest(program)
		if err != nil {
			return fmt.Errorf("the new build doesn't start on this robot: %w", err)
		}
		if want != "" && !sameVersion(version, want) {
			return Refused(fmt.Sprintf("The new build says it is %s, but its signed release says %s, so the robot keeps the one it runs.", version, want))
		}
		// only the build it was made for uses the slot's page: a stick install that writes a new program through
		// the link into this slot gets the stick's shared page (WebFor)
		if u.pageDir != "" && exists(u.pageDir+next) {
			if err := safefile.Write(filepath.Join(u.pageDir+next, webStamp), []byte(version), 0o644); err != nil {
				return err
			}
		}
	}
	// the boot loop reads the marker with cat and links hbetterbot to "hbetterbot<slot>": an empty one would link it to
	// itself for good, so it is written whole or not at all
	if err := safefile.Write(u.markerPath(), []byte(running), 0o644); err != nil {
		return err
	}
	if err := stopAt("marker"); err != nil {
		return err
	}
	if err := relink(u.binLink, program); err != nil {
		_ = safefile.Remove(u.markerPath())
		return err
	}
	return nil
}

// installWeb fills a slot's page from the upload, else with a copy of the page in use. With no page anywhere it
// clears the slot's old one (it belonged to the build just written over), and the new build serves the shared folder.
// The page is made beside the slot and renamed in, so a slot never holds half a page.
func (u *Installer) installWeb(webTarGz []byte, dst string) error {
	inUse := u.ServingWeb
	if inUse == "" {
		inUse = u.pageDir
	}
	if len(webTarGz) == 0 && !exists(inUse) {
		return os.RemoveAll(dst)
	}
	building := dst + ".new"
	os.RemoveAll(building)
	if err := os.MkdirAll(building, 0o755); err != nil {
		return err
	}
	var err error
	if len(webTarGz) > 0 {
		err = unpackPage(webTarGz, building)
		if err == nil && !exists(filepath.Join(building, "index.html")) {
			err = errors.New("the web files have no index.html")
		}
	} else {
		err = copyTree(inUse, building)
	}
	if err == nil {
		err = syncTree(building)
	}
	if err != nil {
		os.RemoveAll(building)
		return err
	}
	os.RemoveAll(dst)
	if err := os.Rename(building, dst); err != nil {
		return err
	}
	safefile.SyncDir(filepath.Dir(dst))
	return nil
}

// SelfTestAnswer is what a build prints for -selftest when it can run here: its version and the page it found.
func SelfTestAnswer(version, web string) string { return "selftest ok " + version + " " + web }

// runSelfTest starts the new build with -selftest. Its answer (SelfTestAnswer) proves it runs on this CPU, reads the
// config and finds its page; a build older than -selftest, or another program, fails.
func (u *Installer) runSelfTest(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	args := []string{"-selftest"}
	if u.ConfigPath != "" {
		args = append(args, "-config", u.ConfigPath)
	}
	out, err := exec.CommandContext(ctx, path, args...).CombinedOutput()
	if f := strings.Fields(string(out)); err == nil && len(f) >= 3 && f[0] == "selftest" && f[1] == "ok" {
		return f[2], nil
	}
	if err == nil {
		err = errors.New("no selftest answer")
	}
	said := strings.TrimSpace(string(out))
	return "", fmt.Errorf("%v %s", err, said[:min(len(said), 200)])
}

// checkSpace refuses an update the disk can't hold with room to spare: the robot's own software shares this disk
// and stops saving its state when it runs full.
func (u *Installer) checkSpace(need int64) error {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(filepath.Dir(u.binLink), &fs); err != nil {
		return nil
	}
	if free := int64(fs.Bavail) * int64(fs.Bsize); free < need {
		return fmt.Errorf("the robot has %d MB free and this update needs %d MB", free>>20, need>>20)
	}
	return nil
}

// reexec replaces this process with the new build, after a moment so the answer to the app goes out first. It works
// with or without a supervisor; a failed exec exits, and the boot loop goes back to the previous build.
func (u *Installer) reexec() {
	go func() {
		time.Sleep(answerFirst)
		u.log.Info("starting the new build")
		// Exec returns only when it failed
		err := syscall.Exec(u.binLink, os.Args, os.Environ())
		u.log.Error("the new build didn't start, exiting so the boot loop goes back", "err", err)
		os.Exit(1)
	}()
}

// answerFirst is how long a restart waits, so the answer to the app goes out before the program is replaced.
const answerFirst = 750 * time.Millisecond
