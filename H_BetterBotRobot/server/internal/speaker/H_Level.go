package speaker

import (
	"math"
	"os/exec"
	"regexp"
	"strconv"
)

// Levels are in dB below the loudest sample there is, for the mean of a frame.
const (
	speech    = -5.0 // how loud talking comes out, below the loudest the speaker takes
	gainMost  = 24.0
	gainLeast = -20.0
	softest   = -58.0 // nothing below this is talking, in the quietest room
	farBelow  = 20.0  // softer than the driver by this much: not the driver
	echoBelow = 12.0  // the same while the robot has just been talking
	echoFor   = 75    // frames in which its sound may come back through the driver's microphone
	holdOpen  = 15    // frames a pause between words may take
	dip       = 9.0   // talking gets softer by this much again and again
	steadyFor = 75    // frames without that: no talking, a tone that feeds itself
	muteFor   = 40    // frames that end it
)

// leveller makes every driver about as loud as the speaker can be without distorting, whatever the microphone, and tells
// talking from the rest. Right after the robot talked only what is about as loud as the driver counts: what the echoGuard
// leaves of the robot's sound in the microphone is softer.
type leveller struct {
	peak   float64 // the loudest sample the speaker takes undistorted, 0 to 1
	voice  float64 // how loud the driver talks
	noise  float64 // how loud the room is
	gain   float64 // in use now, as a factor
	open   int     // frames left until a pause counts as silence
	played int     // frames since the last one that was talking
	top    float64 // the loudest of the last second
	steady int     // frames without a dip
	mute   int     // frames to stay silent
	low    [2]float64
	last   [2]float64
}

func newLeveller(peak float64) leveller {
	return leveller{peak: peak, voice: -35, noise: -60, gain: 1, played: echoFor}
}

// frame is the microphone's sound at the right loudness, marked quiet when nobody is talking in it.
func (l *leveller) frame(in *[frameSize]float64) (f frame) {
	const cut = 0.94 // takes out what is below about 150 Hz: rumble, and sound the small speaker can't play anyway
	sum := 0.0
	for i, x := range in {
		for n := range l.low {
			l.low[n] = cut * (l.low[n] + x - l.last[n])
			l.last[n], x = x, l.low[n]
		}
		in[i] = x
		sum += x * x
	}
	level := 10 * math.Log10(sum/frameSize+1e-12)

	below := farBelow
	if l.played < echoFor {
		below = echoBelow
	}
	l.played++
	if level > max(softest, min(l.noise+9, -30), l.voice-below) {
		l.open = holdOpen
		if level > l.voice {
			l.voice += 0.25 * (level - l.voice)
		} else {
			l.voice += 0.004 * (level - l.voice)
		}
	} else if l.played >= echoFor {
		l.voice = max(l.voice-0.06, -45) // a softer driver, or one who moved away
	}
	if l.top = max(l.top-0.2, level); level < l.top-dip || l.open == 0 {
		l.steady = 0
	} else if l.steady++; l.steady > steadyFor {
		l.steady, l.mute = 0, muteFor
	}
	if l.mute > 0 {
		l.mute--
		l.open = 0
	}
	f.quiet = l.open == 0
	if !f.quiet {
		l.open--
		l.played = 0
	}

	want := min(gainMost, max(gainLeast, 20*math.Log10(l.peak)+speech-l.voice))
	next := math.Pow(10, want/20)
	step := (next - l.gain) / frameSize
	knee := 0.6 * l.peak
	for i, x := range in {
		l.gain += step
		y := x * l.gain
		if over := math.Abs(y) - knee; over > 0 {
			y = math.Copysign(knee+(l.peak-knee)*math.Tanh(over/(l.peak-knee)), y)
		}
		f.samples[i] = int16(y * 32767)
	}
	l.gain = next
	return f
}

// room learns how loud the room is from the microphone as it is: down with every quieter frame, up by 3 dB a second.
func (l *leveller) room(in *[frameSize]float64) {
	sum := 0.0
	for i, x := range in {
		d := x - in[max(0, i-1)] // without the rumble
		sum += d * d
	}
	l.noise = min(l.noise+0.06, max(10*math.Log10(sum/frameSize+1e-12), -75))
}

var volumeScale = regexp.MustCompile(`(?s): values=(\d+).*dBscale-min=(-?[\d.]+)dB,step=([\d.]+)dB`)

// loudest is the peak that comes out of the speaker just undistorted at the robot's volume: above about two thirds of its
// scale that volume makes everything louder than it was.
func loudest() float64 {
	out, _ := exec.Command("amixer", "-c", "0", "cget", "name=Master Playback Volume").Output()
	return peakAt(string(out))
}

func peakAt(mixer string) float64 {
	boost := 14.0 // the most there is, when it can't be read
	if m := volumeScale.FindStringSubmatch(mixer); m != nil {
		at, _ := strconv.ParseFloat(m[1], 64)
		lowest, _ := strconv.ParseFloat(m[2], 64)
		step, _ := strconv.ParseFloat(m[3], 64)
		boost = lowest + at*step
	}
	return 0.95 * math.Pow(10, -max(boost, 0)/20)
}
