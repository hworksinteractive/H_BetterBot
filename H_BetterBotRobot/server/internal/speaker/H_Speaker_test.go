package speaker

import (
	"io"
	"log/slog"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// rig is a robot's sound library in a folder, with a player that keeps what it was given.
func rig(t *testing.T) (*Speaker, string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("needs sh")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	put := func(name, data string, mode os.FileMode) string {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	mounts := put("mounts", "/dev/root / ext4 rw 0 0\n", 0o644)
	put("bin/sudo", "#!/bin/sh\nshift\nexec \"$@\"\n", 0o755)
	put("bin/mount", "#!/bin/sh\ncp \"$2\" '"+dir+"/mounted'; echo \"tmpfs $3 tmpfs rw 0 0\" >> '"+mounts+"'\n", 0o755)
	put("bin/umount", "#!/bin/sh\n[ -e '"+dir+"/stuck' ] && [ \"$1\" != -l ] && exit 1\nsed -i '$d' '"+mounts+"'\n", 0o755)
	put("bin/aplay", "#!/bin/sh\necho \"$ALSA_CONFIG_PATH $*\" > '"+dir+"/player'\nexec cat > '"+dir+"/played'\n", 0o755)
	put("bin/amixer", "#!/bin/sh\necho ': values=50,50'; echo '| dBscale-min=-26.00dB,step=0.40dB,mute=0'\n", 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	return &Speaker{
		conf: put("alsa.conf", "files [\n\t\"/etc/asound.conf\"\n\t\"~/.asoundrc\"\n]\n", 0o644), mounts: mounts,
		status: put("status", "closed\n", 0o644), dir: filepath.Join(dir, "sound"), log: quiet(),
	}, dir
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestTheRobotIsSilentWhileTheSpeakerIsOurs(t *testing.T) {
	s, dir := rig(t)
	before := read(t, dir, "alsa.conf")
	for range 2 { // a second drive's Take changes nothing
		if err := s.Take(); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Count(read(t, dir, "mounts"), "alsa.conf"); got != 1 {
		t.Errorf("mounted %d times", got)
	}
	silent := filepath.Join(s.dir, "silent.conf")
	if got := read(t, dir, "mounted"); !strings.Contains(got, "\"~/.asoundrc\"\n\t\t\t\""+silent+"\"\n") {
		t.Errorf("what the robot reads: %q", got)
	}
	if own := read(t, s.dir, "own.conf"); own != before {
		t.Errorf("what our player reads: %q", own)
	}
	s.GiveBack()
	if s.mounted() || s.taken {
		t.Error("the robot did not get its voice back")
	}
	if _, err := os.Stat(s.dir); !os.IsNotExist(err) {
		t.Error("our files are still there")
	}
}

func TestOtherSoundSettingsAreLeftAlone(t *testing.T) {
	s, dir := rig(t)
	if err := os.WriteFile(s.conf, []byte("something else"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s.Take() == nil || s.mounted() {
		t.Error("taken anyway")
	}
	if _, err := s.Talk(); err == nil {
		t.Error("talking without the speaker")
	}
	_ = dir
}

func TestWhatAnEarlierRunLeftIsUndone(t *testing.T) {
	s, _ := rig(t)
	if err := s.Take(); err != nil {
		t.Fatal(err)
	}
	again := &Speaker{conf: s.conf, mounts: s.mounts, status: s.status, dir: s.dir, log: quiet()}
	again.GiveBack()
	if again.mounted() {
		t.Error("still silent after a crash")
	}
}

func TestAProgramReadingTheSettingsDoesNotKeepItSilent(t *testing.T) {
	s, dir := rig(t)
	if err := s.Take(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stuck"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s.GiveBack()
	if s.mounted() || s.taken {
		t.Error("the robot did not get its voice back")
	}
}

func TestTheLastWordIsPlayed(t *testing.T) {
	s, dir := rig(t)
	if err := s.Take(); err != nil {
		t.Fatal(err)
	}
	defer s.GiveBack()
	v, err := s.Talk()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Write(sound(speechLike(Rate/2, 0.05))); err != nil { // half a second at once, as after a gap
		t.Fatal(err)
	}
	v.Close()
	if _, err := v.Write(make([]byte, 640)); err == nil {
		t.Error("more sound after the end")
	}
	select {
	case <-v.(*voice).gone:
	case <-time.After(1500 * time.Millisecond):
		t.Fatal("the player goes on")
	}
	if secs := float64(len(samples([]byte(read(t, dir, "played"))))) / Rate; secs < 0.45 || secs > 0.7 {
		t.Errorf("%.2f of 0.5 seconds played", secs)
	}
}

func TestTalking(t *testing.T) {
	s, dir := rig(t)
	busyWait = 300 * time.Millisecond
	t.Cleanup(func() { busyWait = 5 * time.Second })
	if err := s.Take(); err != nil {
		t.Fatal(err)
	}
	// the robot is still saying something
	if err := os.WriteFile(s.status, []byte("state: RUNNING\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Talk(); err != errBusy {
		t.Errorf("while the robot speaks: %v", err)
	}
	if err := os.WriteFile(s.status, []byte("closed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	first, err := s.Talk()
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Talk()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Write(make([]byte, 640)); err == nil {
		t.Error("the voice before it still plays")
	}
	talk := sound(speechLike(2*Rate, 0.05))
	start := time.Now()
	for i := 0; i < len(talk); i += 1000 { // as the apps send it: in pieces, in time
		if _, err := second.Write(talk[i:min(i+1000, len(talk))]); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Until(start.Add(time.Duration(i) * time.Second / (2 * Rate))))
	}
	time.Sleep(300 * time.Millisecond)
	s.GiveBack()
	if _, err := second.Write(make([]byte, 640)); err == nil {
		t.Error("still talking after the drive")
	}
	if got := read(t, dir, "player"); !strings.HasPrefix(got, filepath.Join(s.dir, "own.conf")+" ") || !strings.Contains(got, "-r 16000 -c 1") {
		t.Errorf("player: %q", got)
	}
	played := samples([]byte(read(t, dir, "played")))
	if secs := float64(len(played)) / Rate; secs < 1.9 || secs > 2.7 {
		t.Errorf("%.1f seconds played", secs)
	}
	if got := db(played[Rate : Rate+Rate/2]); got < -16 || got > -4 {
		t.Errorf("played at %.0f dB", got)
	}
}

// speechLike is something like talking: sounds of changing length, pitch and colour, with pauses between words.
func speechLike(n int, loud float64) []float64 {
	rnd := rand.New(rand.NewSource(1))
	out := make([]float64, 0, n)
	var low [3][2]float64
	pulse := 0.0
	for len(out) < n {
		size := Rate/12 + rnd.Intn(Rate/8)
		pitch, hiss := 90+rnd.Float64()*80, rnd.Intn(4) == 0
		tones := [3]float64{300 + rnd.Float64()*500, 900 + rnd.Float64()*1300, 2300 + rnd.Float64()*1500}
		if hiss {
			tones = [3]float64{2500, 4000, 5500}
		}
		for i := range size {
			in := rnd.NormFloat64() * 0.15
			if pulse += pitch / Rate; pulse >= 1 && !hiss {
				pulse--
				in += 4
			}
			x := 0.0
			for t, hz := range tones {
				y := in*0.1 + 1.94*math.Cos(2*math.Pi*hz/Rate)*low[t][0] - 0.941*low[t][1]
				low[t][1], low[t][0] = low[t][0], y
				x += y
			}
			out = append(out, x*loud*1.2*math.Sin(math.Pi*float64(i)/float64(size)))
		}
		if rnd.Intn(4) == 0 {
			out = append(out, make([]float64, Rate/10+rnd.Intn(Rate/5))...)
		}
	}
	return out[:n]
}

func sound(in []float64) []byte {
	out := make([]byte, 0, 2*len(in))
	for _, x := range in {
		s := int16(max(-1, min(1, x)) * 32767)
		out = append(out, byte(s), byte(s>>8))
	}
	return out
}

func samples(pcm []byte) []float64 {
	out := make([]float64, len(pcm)/2)
	for i := range out {
		out[i] = float64(int16(uint16(pcm[2*i])|uint16(pcm[2*i+1])<<8)) / 32768
	}
	return out
}

func db(in []float64) float64 {
	sum := 0.0
	for _, x := range in {
		sum += x * x
	}
	return 10 * math.Log10(sum/float64(len(in))+1e-12)
}

// through sends a microphone's sound through the robot; path is what of the robot's sound comes back into the
// microphone, as a factor, a third of a second later and with the sound of a room.
func through(mic []float64, path float64) []float64 {
	l, e := newLeveller(0.95), newEchoGuard()
	out := make([]float64, len(mic))
	const late = Rate / 3
	rnd := rand.New(rand.NewSource(3))
	room := []float64{1}
	for i := 1; i < 200; i++ {
		room = append(room, 0.25*rnd.NormFloat64()*math.Exp(-float64(i)/60))
	}
	for at := 0; at+frameSize <= len(mic); at += frameSize {
		var in [frameSize]float64
		for i := range in {
			in[i] = mic[at+i]
			for k, r := range room {
				if from := at + i - late - 13*k; from >= 0 {
					in[i] += path * r * out[from]
				}
			}
		}
		l.room(&in)
		e.clean(&in)
		f := l.frame(&in)
		if f.quiet {
			clear(f.samples[:])
		}
		for i, s := range f.samples {
			out[at+i] = float64(s) / 32768
		}
		e.play(&f.samples)
	}
	return out
}

func TestEveryMicrophoneIsAsLoud(t *testing.T) {
	for _, loud := range []float64{0.02, 0.05, 0.3} {
		got := db(through(speechLike(4*Rate, loud), 0)[2*Rate:])
		if got < -19 || got > -5 {
			t.Errorf("a voice of %.0f dB comes out at %.0f dB", 20*math.Log10(loud), got)
		}
	}
}

func TestTheRoomIsNotPlayed(t *testing.T) {
	rnd := rand.New(rand.NewSource(2))
	mic := make([]float64, 10*Rate)
	for i := range mic {
		mic[i] = rnd.NormFloat64() * 0.0015 // -56 dB: a fan
	}
	talk := speechLike(2*Rate, 0.05)
	for i, x := range talk {
		mic[4*Rate+i] += x
	}
	out := through(mic, 0)
	if got := db(out[2*Rate : 4*Rate]); got > -90 {
		t.Errorf("the room is played at %.0f dB", got)
	}
	if got := db(out[5*Rate : 6*Rate]); got < -16 {
		t.Errorf("the voice comes out at %.0f dB", got)
	}
	if got := db(out[7*Rate:]); got > -90 {
		t.Errorf("the room after the voice is played at %.0f dB", got)
	}
}

func TestNoWordGoesRoundAndRound(t *testing.T) {
	talk := speechLike(6*Rate, 0.05)
	for _, path := range []float64{0, 0.01, 0.03, 0.1, 0.3, 1} { // from far away to right beside the robot, louder than the driver
		mic := make([]float64, 14*Rate)
		copy(mic[Rate:], talk)
		out := through(mic, path)
		if got := db(out[2*Rate : 7*Rate]); path < 0.5 && got < -28 {
			t.Errorf("path %.2f: the driver comes out at %.0f dB", path, got)
		}
		if got := db(out[10*Rate:]); got > -90 {
			t.Errorf("path %.2f: still playing at %.0f dB after the voice", path, got)
		}
	}
}

func TestAToneIsNoTalking(t *testing.T) {
	mic := make([]float64, 8*Rate)
	for i := range mic[Rate:] {
		mic[Rate+i] = 0.2 * math.Sin(2*math.Pi*900*float64(i)/Rate)
	}
	out := through(mic, 0)
	silent := 0
	for i := 4 * Rate; i+frameSize <= len(out); i += frameSize {
		if db(out[i:i+frameSize]) < -90 {
			silent++
		}
	}
	if silent < 50 {
		t.Errorf("only %d of 200 frames are silent", silent)
	}
}

func TestTheVolumeLeavesRoom(t *testing.T) {
	line := func(v string) string {
		return "numid=3\n  : values=" + v + "," + v + "\n  | dBscale-min=-26.00dB,step=0.40dB,mute=0\n"
	}
	for mixer, want := range map[string]float64{line("100"): -14.4, line("65"): -0.4, line("10"): -0.4, "": -14.4} {
		if got := 20 * math.Log10(peakAt(mixer)); math.Abs(got-want) > 0.3 {
			t.Errorf("%q: %.1f dB, want %.1f", mixer, got, want)
		}
	}
}
