// Package speaker plays the driver's voice through the robot's own loudspeaker.
//
// Only one program can use the speaker at a time, and the robot's own one doesn't survive finding it in use: it
// crashes and starts again. So a drive takes the speaker first. From then on the sound library sends whatever the robot
// wants to say to nowhere, and only our player, which reads its own copy of the library's settings, reaches the speaker.
package speaker

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	errNotTaken = errors.New("the speaker is not ours")
	errBusy     = errors.New("the speaker is in use")
)

// busyWait is how long Talk waits for the robot to finish what it was saying when the drive began.
var busyWait = 5 * time.Second

// Speaker is the robot's loudspeaker. Its methods may be called from anywhere.
type Speaker struct {
	conf   string // the sound library's settings, read by every program that opens the speaker
	mounts string // the mounted files, one a line
	status string // the speaker's state: "closed" when nobody uses it
	dir    string // our settings files while the speaker is ours
	log    *slog.Logger

	mu    sync.Mutex
	taken bool
	voice *voice
}

// Find returns this robot's speaker, or nil when it has none that can be used. Whatever an earlier run of this program
// left behind is undone.
func Find(log *slog.Logger) *Speaker {
	s := &Speaker{
		conf: "/usr/share/alsa/alsa.conf", mounts: "/proc/mounts", status: "/proc/asound/card0/pcm0p/sub0/status",
		dir: filepath.Join(os.TempDir(), "hbetterbot-sound"), log: log,
	}
	if _, err := exec.LookPath("aplay"); err != nil {
		return nil
	}
	for _, file := range []string{s.conf, s.status} {
		if _, err := os.Stat(file); err != nil {
			return nil
		}
	}
	s.GiveBack()
	return s
}

// lastUserFile is the last settings file the library loads on top of its own; ours has to come after it.
const lastUserFile = `"~/.asoundrc"`

// Take silences the robot's own voice until GiveBack. A mount over the library's settings does it: a running program
// reads them again when that file is another one, and they are untouched once it is gone.
func (s *Speaker) Take() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.taken {
		return nil
	}
	conf, err := os.ReadFile(s.conf)
	if err != nil {
		return err
	}
	silent := filepath.Join(s.dir, "silent.conf")
	muted := bytes.Replace(conf, []byte(lastUserFile), []byte(lastUserFile+"\n\t\t\t\""+silent+"\""), 1)
	if len(muted) == len(conf) {
		return errors.New("the sound settings of this robot look different")
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	for name, data := range map[string][]byte{"own.conf": conf, "silent.conf": []byte("pcm.!default { type null }\n"), "muted.conf": muted} {
		if err := os.WriteFile(filepath.Join(s.dir, name), data, 0o644); err != nil {
			return err
		}
	}
	if err := root("mount", "--bind", filepath.Join(s.dir, "muted.conf"), s.conf); err != nil {
		return err
	}
	s.taken = true
	return nil
}

// GiveBack ends the driver's voice and lets the robot speak again.
func (s *Speaker) GiveBack() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.voice != nil {
		s.voice.kill() // gone before the robot may reach for the speaker
		s.voice = nil
	}
	var err error
	for tries := 1; s.mounted(); tries++ {
		undo := []string{"umount", s.conf}
		if tries == 4 { // refused while a program is just reading the settings: this way that one finishes by itself
			undo = []string{"umount", "-l", s.conf}
		}
		if tries > 4 {
			s.log.Warn("the robot's own voice stays off", "err", err)
			return
		}
		if err = root(undo...); err != nil {
			time.Sleep(200 * time.Millisecond)
		}
	}
	s.taken = false
	_ = os.RemoveAll(s.dir)
}

func (s *Speaker) mounted() bool {
	data, _ := os.ReadFile(s.mounts)
	for line := range strings.Lines(string(data)) {
		if f := strings.Fields(line); len(f) > 1 && f[1] == s.conf {
			return true
		}
	}
	return false
}

// Talk starts playing. What is written to it is the driver's voice: 16-bit mono sound at 16 kHz, as it comes in. A voice
// that was still playing ends; writing to one that ended is an error.
func (s *Speaker) Talk() (io.WriteCloser, error) {
	for giveUp := time.Now().Add(busyWait); ; time.Sleep(50 * time.Millisecond) {
		v, err := s.talk()
		if err == nil {
			return v, nil
		}
		if !errors.Is(err, errBusy) || time.Now().After(giveUp) {
			return nil, err
		}
	}
}

func (s *Speaker) talk() (*voice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.taken {
		return nil, errNotTaken
	}
	if s.voice != nil {
		s.voice.kill()
		s.voice = nil
	}
	if state, _ := os.ReadFile(s.status); strings.TrimSpace(string(state)) != "closed" {
		return nil, errBusy
	}
	// the player takes its own 80 ms before it starts, then the sound is always that far ahead
	cmd := exec.Command("aplay", "-q", "-t", "raw", "-f", "S16_LE", "-r", fmt.Sprint(Rate), "-c", "1", "-D", "plug:default",
		"-B", "200000", "-F", "20000", "-R", "80000", "-")
	cmd.Env = append(os.Environ(), "ALSA_CONFIG_PATH="+filepath.Join(s.dir, "own.conf"))
	v, err := startVoice(cmd, loudest(), s.log)
	if err != nil {
		return nil, err
	}
	s.voice = v
	return v, nil
}

func root(command ...string) error {
	out, err := exec.Command("sudo", append([]string{"-n"}, command...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", command[0], err, bytes.TrimSpace(out))
	}
	return nil
}
