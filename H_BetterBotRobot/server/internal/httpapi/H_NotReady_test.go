package httpapi

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/funcapi"
)

// Just after a start the robot's controller hasn't answered yet: the status tells the apps, and a command says so in
// words instead of a bare error.
func TestCommandsBeforeTheRobotAnswers(t *testing.T) {
	srv, _ := newRig(t)
	rec := httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, lanRequest("GET", "/api/robot", nil))
	if !strings.Contains(rec.Body.String(), `"ready":false`) {
		t.Errorf("status before the controller answered: %s, want robot_ready false", rec.Body.String())
	}
	var status RobotInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	token := tokenIn(t, postAs(t, srv, "/api/home/password/first", `{"password":"correct-horse"}`, ""))
	rec = postAs(t, srv, "/api/robot/dock", "", token)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "still starting") {
		t.Errorf("dock before ready: %d %s, want 503 and the still starting sentence", rec.Code, rec.Body.String())
	}
}

// refusingRobot is a terminal whose controller answers every command with a no.
type refusingRobot struct{ port string }

func (r refusingRobot) Ask(string) (string, error) {
	return `{"is_enable_auth": false, "port": ` + r.port + `, "token": ""}`, nil
}

// An edit the robot's controller says no to is not "done": the apps get the reason.
func TestARefusedCommandSaysSo(t *testing.T) {
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"code":1,"payload":{"functionID":1006,"requestID":"1","params":{"0":1}}}`)
	}))
	t.Cleanup(controller.Close)
	_, port, _ := net.SplitHostPort(controller.Listener.Addr().String())
	local, err := funcapi.Acquire(refusingRobot{port}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	srv, d := newRig(t)
	d.Commands.Set(local)
	seedMap(t, d.MapFolder)
	rec := ask(srv, "PUT", "/api/map/rooms/name", `{"id":"ROOM_001","name":"Hall"}`, signedIn(t, d))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "The robot refused that") {
		t.Errorf("a refused rename: %d %s, want 409 and its sentence", rec.Code, rec.Body.String())
	}
}

// What a route leaves of a small body is read before the answer goes out; an upload it refuses is not waited for.
func TestTheRestOfASmallBodyIsRead(t *testing.T) {
	srv, _ := newRig(t)
	for size, left := range map[int]int{2: 0, smallBody: 0, smallBody + 1: smallBody + 1} {
		body := strings.NewReader(strings.Repeat(" ", size))
		answerAfterBody(srv.Mux).ServeHTTP(httptest.NewRecorder(), lanRequest("POST", "/api/no/such/route", body))
		if body.Len() != left {
			t.Errorf("%d bytes sent, %d left unread, want %d", size, body.Len(), left)
		}
	}
}
