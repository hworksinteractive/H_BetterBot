package speaker

import (
	"math"
	"math/bits"
	"math/cmplx"
)

const (
	bands     = 32           // of the spectrum, from 250 Hz to 6 kHz
	backMost  = 120          // frames after which the robot's sound no longer comes back: 2.4 s
	backLeast = 5            // no echo is faster, and what was played just now is the microphone's own sound
	kept      = 2 * backMost // played frames remembered
	fftSize   = 1024

	sameSound = 0.27 // as few bands that differ mean the microphone hears what was played that long ago
	stillSame = 0.45
	echoOver  = 8.0 // the echo counts as this much louder than it was found to be, as a power
)

// echoGuard takes the robot's own sound out of the driver's microphone. At home the microphone hears the robot, sends it
// to the robot, the robot plays it again, louder each time, until it howls.
//
// It works on loudness in bands, not on the sound itself: the two clocks drift apart and a microphone with its own
// volume control changes all the time, which a subtraction doesn't survive. Which bands rose and which fell is compared
// with what was played before, and the time that fits is how late the echo comes. How loud it is in each band is what
// stays there when the driver says nothing. That share is then turned down; what the driver says at the same moment is
// mostly in other bands and comes through.
type echoGuard struct {
	played   [kept]heard
	playedN  int // frames played so far
	heardN   int // frames from the microphone so far
	first    int // what is added to a microphone frame's number for the oldest played frame it is compared with
	drift    float64
	differ   [backMost]float64 // for every delay, how many of the bands differ, as a share
	late     int               // the delay found, -1 = no echo
	share    [bands]float64    // the echo in the microphone, in dB of what was played
	tail     [bands]float64    // what was played, with its reverberation
	speakerA analyser
	micA     analyser
	out      [2 * frameSize]float64
}

// heard is the loudness of one frame in bands.
type heard struct {
	power [bands]float64
	up    uint32 // bands louder than they usually are
	loud  bool   // not silence
}

// analyser turns frames into their spectrum, each together with the one before it.
type analyser struct {
	last  [frameSize]float64
	usual [bands]float64 // dB
	known bool
	bins  [fftSize]complex128
}

func newEchoGuard() *echoGuard {
	e := &echoGuard{late: -1}
	for i := range e.differ {
		e.differ[i] = 0.5
	}
	return e
}

var (
	window   [2 * frameSize]float64
	bandOf   [fftSize/2 + 1]int
	bandBins [bands]float64
)

func init() {
	for i := range window {
		window[i] = math.Sin(math.Pi * (float64(i) + 0.5) / float64(len(window)))
	}
	for i := range bandOf {
		hz := float64(i) * Rate / fftSize
		b := int(math.Floor(bands * math.Log(max(hz, 1)/250) / math.Log(6000.0/250)))
		bandOf[i] = max(0, min(bands-1, b))
		if hz >= 250 && hz <= 6000 {
			bandBins[bandOf[i]]++
		}
	}
}

func (a *analyser) frame(in *[frameSize]float64) (h heard) {
	for i := range a.bins {
		a.bins[i] = 0
	}
	sum := 0.0
	for i := range in {
		a.bins[i] = complex(a.last[i]*window[i], 0)
		a.bins[frameSize+i] = complex(in[i]*window[frameSize+i], 0)
		sum += in[i] * in[i]
	}
	a.last = *in
	fft(a.bins[:], false)
	for i, b := range bandOf {
		if hz := float64(i) * Rate / fftSize; hz >= 250 && hz <= 6000 {
			h.power[b] += real(a.bins[i])*real(a.bins[i]) + imag(a.bins[i])*imag(a.bins[i])
		}
	}
	h.loud = sum/frameSize > 1e-6 // -60 dB
	if !h.loud {
		return h
	}
	for b := range h.power {
		h.power[b] /= bandBins[b]
		db := 10 * math.Log10(h.power[b]+1e-9)
		if !a.known {
			a.usual[b] = db
		}
		if db > a.usual[b] {
			h.up |= 1 << b
		}
		a.usual[b] += 0.04 * (db - a.usual[b])
	}
	a.known = true
	return h
}

// play remembers a frame that goes to the speaker.
func (e *echoGuard) play(samples *[frameSize]int16) {
	var in [frameSize]float64
	for i, s := range samples {
		in[i] = float64(s) / 32768
	}
	e.played[e.playedN%kept] = e.speakerA.frame(&in)
	e.playedN++
}

func (e *echoGuard) at(n int) *heard {
	if n < 0 || n >= e.playedN || n < e.playedN-kept {
		return &heard{}
	}
	return &e.played[n%kept]
}

// clean takes the echo out of a microphone frame. What it gives back is one frame behind.
func (e *echoGuard) clean(in *[frameSize]float64) {
	mic := e.micA.frame(in)
	e.keepUp()
	e.find(&mic)
	e.heardN++

	gain := e.measure(&mic)
	bins := e.micA.bins[:]
	for i := range bandOf {
		// between the middles of two bands the change is gradual
		bins[i] *= complex(gain[bandOf[i]], 0)
		if i > 0 && i < fftSize/2 {
			bins[fftSize-i] = cmplx.Conj(bins[i])
		}
	}
	fft(bins, true)
	for i := range e.out {
		e.out[i] += real(bins[i]) * window[i]
	}
	copy(in[:], e.out[:frameSize])
	copy(e.out[:frameSize], e.out[frameSize:])
	clear(e.out[frameSize:])
}

// keepUp moves the compared time along when the microphone's clock and the robot's drift apart or sound was lost.
func (e *echoGuard) keepUp() {
	now := float64(e.playedN - e.heardN)
	if e.heardN == 0 {
		e.drift, e.first = now, int(now)-backMost
		return
	}
	e.drift += 0.02 * (now - e.drift)
	for by := int(e.drift) - (e.first + backMost); by != 0; {
		step := 1
		if by < 0 {
			step = -1
		}
		by -= step
		e.first += step
		if step > 0 {
			copy(e.differ[:], e.differ[1:])
			e.differ[backMost-1] = 0.5
		} else {
			copy(e.differ[1:], e.differ[:])
			e.differ[0] = 0.5
		}
		if e.late >= 0 {
			e.late = max(0, min(backMost-1, e.late-step))
		}
	}
}

// find looks for the time after which the microphone hears what was played.
func (e *echoGuard) find(mic *heard) {
	if mic.loud {
		for i := range e.differ {
			if p := e.at(e.heardN + e.first + i); p.loud {
				e.differ[i] += 0.04 * (float64(bits.OnesCount32(p.up^mic.up))/bands - e.differ[i])
			}
		}
	}
	best := 0
	for i, d := range e.differ[:backMost-backLeast] {
		if d < e.differ[best] {
			best = i
		}
	}
	switch {
	case e.differ[best] < sameSound:
		if e.late < 0 {
			for b := range e.share {
				e.share[b] = 10 // found out below; loud until then
			}
		}
		e.late = best
	case e.late >= 0 && e.differ[e.late] > stillSame:
		e.late = -1
	}
}

// measure is how much of every band is left when the echo is taken out.
func (e *echoGuard) measure(mic *heard) (gain [bands]float64) {
	for b := range gain {
		gain[b] = 1
	}
	if e.late < 0 {
		clear(e.tail[:])
		return gain
	}
	now := e.heardN - 1 + e.first + e.late
	var echo, all float64
	for b := range gain {
		// it arrives a little early or late, and the room holds it for a while
		p := max(e.at(now - 1).power[b], e.at(now).power[b], e.at(now + 1).power[b])
		e.tail[b] = max(p, 0.55*e.tail[b])
		if e.tail[b] > 1e-4 && mic.loud {
			if db := 10 * math.Log10((mic.power[b]+1e-9)/e.tail[b]); db < e.share[b] {
				e.share[b] -= min(1.5, e.share[b]-db)
			} else {
				e.share[b] += min(0.75, db-e.share[b])
			}
		}
		there := echoOver * e.tail[b] * math.Pow(10, e.share[b]/10)
		gain[b] = math.Sqrt(max(0.0001, 1-there/(mic.power[b]+1e-12)))
		echo += min(there, mic.power[b])
		all += mic.power[b]
	}
	if echo > 0.8*all { // nothing else in it
		clear(gain[:])
	}
	return gain
}

var turns [fftSize / 2]complex128

func init() {
	for i := range turns {
		turns[i] = cmplx.Rect(1, -2*math.Pi*float64(i)/fftSize)
	}
}

// fft is the Fourier transform of fftSize numbers in place, back with its scaling.
func fft(x []complex128, back bool) {
	shift := bits.UintSize - bits.Len(uint(fftSize-1))
	for i := range x {
		if j := int(bits.Reverse(uint(i)) >> shift); j > i {
			x[i], x[j] = x[j], x[i]
		}
	}
	for size := 2; size <= fftSize; size *= 2 {
		half, step := size/2, fftSize/size
		for at := 0; at < fftSize; at += size {
			for i := range half {
				turn := turns[i*step]
				if back {
					turn = cmplx.Conj(turn)
				}
				a, b := x[at+i], x[at+half+i]*turn
				x[at+i], x[at+half+i] = a+b, a-b
			}
		}
	}
	if back {
		for i := range x {
			x[i] /= fftSize
		}
	}
}
