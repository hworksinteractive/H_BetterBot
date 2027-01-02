// Package device does the robot-wide jobs the robot's page asks for: the SwitchBot cloud switch and the stand-ins it
// needs, SSH access, and the pump table. The program runs as wlab; what needs root goes through sudo, which the
// installer grants wlab without a password.
package device

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
)

type System struct {
	robot *bot.Robot
	lg    *slog.Logger

	cloudMu sync.Mutex   // one cloud switch at a time
	local   localCloud   // the stand-in's files; empty while it isn't running
	forget  func() error // drops the settings the stand-in kept from the last time the cloud was off
	fifos   fifoHold
	bags    bagPrune

	sshMu   sync.Mutex // one change of authorized_keys or sshd_config at a time
	sshSeen time.Time  // since when this program knows SSH open

	pumpNoticeMu sync.Mutex
	pumpNotice   string // a pump table change undone at start, for the page to show once
}

func New(r *bot.Robot, log *slog.Logger) *System {
	lg := slog.Default()
	if log != nil {
		lg = log
	}
	return &System{robot: r, lg: lg, fifos: fifoHold{lg: lg}, bags: bagPrune{lg: lg}}
}

// runCmd runs a command and waits; when it fails, what it printed goes into the error.
func runCmd(name string, args ...string) error {
	return runWith(nil, name, args...)
}

func runWith(stdin []byte, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out bytes.Buffer
	cmd.Stderr = &out
	if stdin == nil {
		cmd.Stdout = &out
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(out.String()))
	}
	return nil
}

// writeAsRoot replaces a root file in one step: the content goes into a file beside it with the old file's mode
// (0644 for a new one), onto the disk, and is renamed over it, so a power cut leaves the old file or the new one,
// never half of each. A symlink at path is replaced by the file, never written through.
func writeAsRoot(path string, data []byte) error {
	mode := os.FileMode(0o644)
	if fi, err := os.Lstat(path); err == nil && fi.Mode().IsRegular() {
		mode = fi.Mode().Perm()
	}
	tmp := path + ".hbb-new"
	err := runWith(data, "sudo", "tee", tmp)
	for _, step := range [][]string{
		{"sudo", "chmod", fmt.Sprintf("%o", mode), tmp},
		{"sync"},
		{"sudo", "mv", "-f", tmp, path},
		{"sync"},
	} {
		if err == nil {
			err = runCmd(step[0], step[1:]...)
		}
	}
	if err != nil {
		runCmd("sudo", "rm", "-f", tmp)
	}
	return err
}

// removeAsRoot removes a file from a root folder, for good before it returns. No file is no error.
func removeAsRoot(path string) error {
	if err := runCmd("sudo", "rm", "-f", path); err != nil {
		return err
	}
	return runCmd("sync")
}

// exists is true for anything at path, a broken symlink too.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
