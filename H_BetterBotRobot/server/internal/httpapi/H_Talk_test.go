package httpapi

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// fakeSpeaker writes down what happens to it.
type fakeSpeaker struct {
	mu    sync.Mutex
	did   []string
	heard int
	gone  bool // the voice has ended
	broke error
}

func (f *fakeSpeaker) note(what string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.did = append(f.did, what)
}

func (f *fakeSpeaker) saw(what string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.did, what)
}

func (f *fakeSpeaker) Take() error { f.note("take"); return f.broke }

func (f *fakeSpeaker) GiveBack() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.did = append(f.did, "give back")
	f.gone = true
}

func (f *fakeSpeaker) Talk() (io.WriteCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.did = append(f.did, "talk")
	f.gone = false
	return f, f.broke
}

func (f *fakeSpeaker) Write(pcm []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.gone {
		return 0, errors.New("ended")
	}
	f.heard += len(pcm)
	return len(pcm), nil
}

func (f *fakeSpeaker) Close() error { f.note("close"); return nil }

func talkRig(t *testing.T, sp Speaker, signedOut func() bool) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { talk(w, r, sp, signedOut, quietLog()) }))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func stillIn() bool { return false }

// startTalk opens a talk and returns it with the robot's first word.
func startTalk(t *testing.T, url string) (*websocket.Conn, string) {
	t.Helper()
	ws, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.Close() })
	return ws, nextWord(t, ws)
}

func nextWord(t *testing.T, ws *websocket.Conn) string {
	t.Helper()
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, data, err := ws.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestTalkingWhileDriving(t *testing.T) {
	sp := &fakeSpeaker{}
	f, drive := driveRigWith(t, time.Second, driveRobot{speaker: sp}, nil)
	url := talkRig(t, sp, stillIn)
	if why := dialRefused(t, url); !strings.Contains(why, "Arm controls") {
		t.Errorf("before a drive: %q", why)
	}
	ws := dialArm(t, drive, 0)
	if !sp.saw("take") || f.saw("start_remote") != 1 {
		t.Error("the drive started without the speaker")
	}
	talk, word := startTalk(t, url)
	if word != "talking" {
		t.Fatalf("the robot said %q", word)
	}
	for range 3 {
		if err := talk.WriteMessage(websocket.BinaryMessage, make([]byte, 1280)); err != nil {
			t.Fatal(err)
		}
		if word := nextWord(t, talk); word != "heard" {
			t.Errorf("to a piece of sound the robot said %q", word)
		}
	}
	if sp.heard != 3840 {
		t.Errorf("%d bytes arrived", sp.heard)
	}
	send(t, ws, "disarm")
	eventually(t, "the robot's own voice back", func() bool { return sp.saw("give back") })
	if err := talk.WriteMessage(websocket.BinaryMessage, make([]byte, 1280)); err != nil {
		t.Fatal(err)
	}
	if word := nextWord(t, talk); !strings.HasPrefix(word, "ended: The robot stopped") {
		t.Errorf("after the drive: %q", word)
	}
	eventually(t, "the voice to close", func() bool { return sp.saw("close") })
}

func TestADroppedDriverKeepsTheRobotSilent(t *testing.T) {
	sp := &fakeSpeaker{}
	_, drive := driveRigWith(t, 300*time.Millisecond, driveRobot{speaker: sp}, nil)
	dialArm(t, drive, 0).Close()
	eventually(t, "the hold", func() bool { held.mu.Lock(); defer held.mu.Unlock(); return held.conn != nil })
	if sp.saw("give back") {
		t.Error("the robot may speak while the driver is coming back")
	}
	eventually(t, "the end of the hold", func() bool { return sp.saw("give back") })
}

func TestARobotWithABrokenSpeakerStillDrives(t *testing.T) {
	sp := &fakeSpeaker{broke: errors.New("broken")}
	_, drive := driveRigWith(t, time.Second, driveRobot{speaker: sp}, nil)
	defer dialArm(t, drive, 0).Close()
	if _, word := startTalk(t, talkRig(t, sp, stillIn)); !strings.HasPrefix(word, "ended: ") {
		t.Errorf("a talk nobody hears: %q", word)
	}
}

func TestStoppingTheProgramGivesTheVoiceBack(t *testing.T) {
	sp := &fakeSpeaker{}
	_, drive := driveRigWith(t, time.Minute, driveRobot{speaker: sp}, nil)
	dialArm(t, drive, 0).Close()
	eventually(t, "the hold", func() bool { held.mu.Lock(); defer held.mu.Unlock(); return held.conn != nil })
	StopDriving()
	<-driveSlot // for the tests after this one
	if !sp.saw("give back") {
		t.Error("the robot stays silent")
	}
}

func TestWhoMayTalk(t *testing.T) {
	if why := dialRefused(t, talkRig(t, nil, stillIn)); !strings.Contains(why, "speaker") {
		t.Errorf("a robot without a speaker: %q", why)
	}
	sp := &fakeSpeaker{}
	_, drive := driveRigWith(t, time.Second, driveRobot{speaker: sp}, nil)
	defer dialArm(t, drive, 0).Close()
	var out atomic.Bool
	talk, _ := startTalk(t, talkRig(t, sp, out.Load))
	out.Store(true)
	if err := talk.WriteMessage(websocket.BinaryMessage, make([]byte, 1280)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the end for an old password", func() bool { return sp.saw("close") })
	if sp.heard != 0 {
		t.Error("played after the password changed")
	}
}
