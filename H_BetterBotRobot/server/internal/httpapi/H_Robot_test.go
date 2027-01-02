package httpapi

import (
	"bufio"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
)

// robotSaying is a robot whose terminal answers with these texts, by command.
func robotSaying(t *testing.T, answers map[string]string) *bot.Robot {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				conn.Write([]byte("welcome\r\n"))
				for lines := bufio.NewScanner(conn); lines.Scan(); {
					conn.Write([]byte(answers[strings.TrimSpace(lines.Text())] + "\r\n# "))
				}
			}()
		}
	}()
	term := bot.NewClient(ln.Addr().String(), time.Second, 20*time.Millisecond)
	t.Cleanup(func() { term.Close() })
	return bot.New(term)
}

// statusOf is the status the apps get while the robot's own dump says this and its working status is number.
func statusOf(t *testing.T, dump, number string) map[string]any {
	t.Helper()
	srv, _ := newRigWith(t, func(d *Parts) {
		d.Robot = robotSaying(t, map[string]string{
			"/cc/brain/print": dump,
			"/cc/iot/print":   `{"srv":{"state":` + number + `},"cloud_conn":{"is_connected":true}}`,
		})
	})
	token := tokenIn(t, postAs(t, srv, "/api/home/password/first", `{"password":"correct-horse"}`, ""))
	rec := ask(srv, "GET", "/api/status", "", token)
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusOK || err != nil {
		t.Fatalf("status: %d %s (%v)", rec.Code, rec.Body, err)
	}
	return got
}

// The apps say why a robot stands still. Its state stays what it is: Stop, Resume and Dock go by it.
func TestStatusSaysWhatIsWrong(t *testing.T) {
	got := statusOf(t, `{"error_code_set":[2009],"faults":{"HandHeldFault":null,"HostFault":["Trapped"],"SystemFault":null},
"status":{"battery_percent":98,"curr_running_state":"Pause"}}`, "11")
	said, _ := json.Marshal(got["problems"])
	if want := `[{"help":"Free the robot and put it on flat, open floor.","says":"Stuck"}]`; string(said) != want {
		t.Errorf("problems %s, want %s", said, want)
	}
	if got["state"] != "paused" || got["errorCode"] != float64(0) {
		t.Errorf("state %v, error code %v; want paused, 0", got["state"], got["errorCode"])
	}
}

func TestStatusWithoutProblemsLeavesThemOut(t *testing.T) {
	got := statusOf(t, `{"error_code_set":[],"faults":{"HostFault":null},"status":{"battery_percent":98}}`, "2")
	if said, there := got["problems"]; there {
		t.Errorf("problems %v; want none in the answer", said)
	}
}

// An app offers Bypass sensors and Talk only to a robot that knows them: an older program ends the drive at the word.
func TestStatusSaysWhatADriverCanUse(t *testing.T) {
	for _, can := range []bool{false, true} {
		srv, _ := newRigWith(t, func(d *Parts) {
			d.Robot = robotSaying(t, map[string]string{"/cc/brain/print": `{"status":{"battery_percent":98}}`, "/cc/iot/print": `{"srv":{"state":2}}`})
			if can {
				d.Wheels, d.Speaker = &fakeWheels{}, &fakeSpeaker{}
			}
		})
		token := tokenIn(t, postAs(t, srv, "/api/home/password/first", `{"password":"correct-horse"}`, ""))
		var got RobotStatus
		if err := json.Unmarshal(ask(srv, "GET", "/api/status", "", token).Body.Bytes(), &got); err != nil || got.CanBypass != can || got.CanTalk != can {
			t.Errorf("canBypass %v, canTalk %v (%v), want %v", got.CanBypass, got.CanTalk, err, can)
		}
	}
}
