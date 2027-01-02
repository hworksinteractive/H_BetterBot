package speaker

import (
	"encoding/binary"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"sync"
	"time"
)

const (
	Rate      = 16000 // samples a second
	frameTime = 20 * time.Millisecond
	frameSize = Rate / 50 // samples in a frame

	// Sound arrives in bursts, over the internet more than at home. It is played this many frames behind, and further
	// behind after every gap that could be heard.
	waitFirst = 5
	waitMost  = 15
	queueMost = 30
)

var errEnded = errors.New("the voice has ended")

type frame struct {
	samples [frameSize]int16
	quiet   bool // nobody is talking in it
}

// voice is one talk through the speaker, from Talk to its Close.
type voice struct {
	player *exec.Cmd
	pipe   *os.File      // the player's input
	gone   chan struct{} // the player has ended
	log    *slog.Logger

	mu    sync.Mutex
	level leveller
	echo  *echoGuard
	rest  []byte // less than a frame, until the rest of it comes
	queue []frame
	wait  int  // frames to have before playing starts
	dry   bool // waiting for them
	open  float64
	last  bool // nothing more comes, what is there still plays
	ended bool
	gaps  int
}

func startVoice(player *exec.Cmd, peak float64, log *slog.Logger) (*voice, error) {
	out, in, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	player.Stdin = out
	err = player.Start()
	out.Close()
	if err != nil {
		in.Close()
		return nil, err
	}
	v := &voice{player: player, pipe: in, gone: make(chan struct{}), log: log, level: newLeveller(peak), echo: newEchoGuard(), wait: waitFirst, dry: true}
	go func() {
		err := player.Wait()
		if v.end() {
			log.Warn("the player ended by itself", "err", err)
		}
		close(v.gone)
	}()
	go v.play()
	return v, nil
}

// Write takes sound of any length and never waits for the speaker.
func (v *voice) Write(pcm []byte) (int, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.ended || v.last {
		return 0, errEnded
	}
	v.rest = append(v.rest, pcm...)
	for ; len(v.rest) >= 2*frameSize; v.rest = v.rest[2*frameSize:] {
		var in [frameSize]float64
		for i := range in {
			in[i] = float64(int16(binary.LittleEndian.Uint16(v.rest[2*i:]))) / 32768
		}
		v.level.room(&in)
		v.echo.clean(&in)
		f := v.level.frame(&in)
		if !f.quiet {
			// the start of a word is softer than the word: play the two frames before it too
			for i := max(0, len(v.queue)-2); i < len(v.queue); i++ {
				v.queue[i].quiet = false
			}
		}
		v.queue = append(v.queue, f)
	}
	if late := len(v.queue) - queueMost; late > 0 {
		v.queue = v.queue[len(v.queue)-v.wait:]
	}
	return len(pcm), nil
}

// Close lets the last words play and ends the voice.
func (v *voice) Close() error {
	v.mu.Lock()
	v.last = true
	v.mu.Unlock()
	go func() {
		select {
		case <-v.gone:
		case <-time.After(2 * time.Second):
			v.kill()
		}
	}()
	return nil
}

// kill ends the voice at once and returns when the player is gone.
func (v *voice) kill() {
	v.end()
	_ = v.player.Process.Kill()
	<-v.gone
}

// end says whether the voice was still going.
func (v *voice) end() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.ended {
		return false
	}
	v.ended = true
	v.pipe.Close() // the player stops when it has played what it was given
	v.log.Info("the voice through the speaker ended", "gaps", v.gaps)
	return true
}

// play feeds the player in real time, silence included, so it never runs dry and never gets ahead.
func (v *voice) play() {
	start, sent := time.Now(), 0
	tick := time.NewTicker(frameTime)
	defer tick.Stop()
	out := make([]byte, 2*frameSize)
	for range tick.C {
		for due := int(time.Since(start) / frameTime); sent < due; sent++ {
			samples, ok := v.next()
			if !ok {
				v.end()
				return
			}
			for i, s := range samples {
				binary.LittleEndian.PutUint16(out[2*i:], uint16(s))
			}
			_ = v.pipe.SetWriteDeadline(time.Now().Add(time.Second))
			if _, err := v.pipe.Write(out); err != nil {
				v.end()
				return
			}
		}
	}
}

// next is the frame to play now, faded where somebody starts or stops talking. ok is false when there is none any more.
func (v *voice) next() (samples [frameSize]int16, ok bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.ended || v.last && len(v.queue) == 0 {
		return samples, false
	}
	defer func() { v.echo.play(&samples) }()
	// further behind than needed: catch up in a pause, where nobody hears it
	for len(v.queue) > v.wait+1 && v.queue[0].quiet && v.queue[1].quiet && v.open == 0 {
		v.queue = v.queue[1:]
	}
	if len(v.queue) == 0 && !v.dry {
		v.dry = true
		if v.open > 0 {
			v.gaps++
			v.wait = min(v.wait+2, waitMost)
		}
	}
	if v.dry && !v.last && len(v.queue) < v.wait {
		v.open = 0
		return samples, true
	}
	v.dry = false
	f := v.queue[0]
	v.queue = v.queue[1:]
	step := 1.0 / frameSize
	if f.quiet {
		step = -step
	}
	for i, s := range f.samples {
		v.open = min(1, max(0, v.open+step))
		samples[i] = int16(float64(s) * v.open)
	}
	return samples, true
}
