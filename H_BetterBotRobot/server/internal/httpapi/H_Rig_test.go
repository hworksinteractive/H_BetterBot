package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-fuego/fuego"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/access"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/controller"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/device"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/software"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/startup"
)

// The tests' API: a fresh robot with no password yet, nothing behind the robot's parts (a test that reaches the
// robot brings its own), called from a phone at home.

// lanCaller is a phone on the home network; httptest's own caller (192.0.2.1) is a public address the guard refuses.
const lanCaller = "192.168.1.20:40000"

func lanRequest(method, target string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, target, body)
	req.RemoteAddr = lanCaller
	return req
}

func newRig(t *testing.T) (*fuego.Server, Parts) {
	t.Helper()
	return newRigWith(t, nil)
}

// newRigWith builds the API after change has had its say on the parts.
func newRigWith(t *testing.T, change func(*Parts)) (*fuego.Server, Parts) {
	t.Helper()
	logins, err := access.Load(filepath.Join(t.TempDir(), "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	d := Parts{
		Commands:  &controller.API{},
		Robot:     &bot.Robot{},
		Rooms:     func() []bot.Room { return nil },
		MQTT:      noBroker{},
		MapFolder: t.TempDir(),
		System:    &device.System{},
		Update:    &software.Installer{},
		Auth:      logins,
		Tokens:    fuego.NewSecurity(),
		Logger:    quietLog(),
	}
	if change != nil {
		change(&d)
	}
	return New(d), d
}

// postAs sends a JSON body from home, signed in with token when there is one.
func postAs(t *testing.T, srv *fuego.Server, path, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	return ask(srv, "POST", path, body, token)
}

func ask(srv *fuego.Server, method, path, body, token string) *httptest.ResponseRecorder {
	req := lanRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return serve(srv, req)
}

func serve(srv *fuego.Server, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, req)
	return rec
}

// tokenIn is the token a sign-in answered with.
func tokenIn(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var got Token
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Token == "" {
		t.Fatalf("no token in %d %q (%v)", rec.Code, rec.Body.String(), err)
	}
	return got.Token
}

// cookieCalled is the cookie the answer set under name, nil when it set none.
func cookieCalled(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

// specRoutes is every route of the committed openapi.json, so a new route is covered without anyone adding
// it, plus the hidden upload. The drive and the camera are hidden too, and reachable through the relay on purpose:
// tests name them.
func specRoutes(t *testing.T) map[string][]string {
	t.Helper()
	file, err := os.ReadFile("../../openapi.json")
	if err != nil {
		t.Fatalf("read the spec (go run . -openapi makes it): %v", err)
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(file, &spec); err != nil {
		t.Fatal(err)
	}
	all := map[string][]string{"/api/home/software/upload": {"POST"}}
	for route, ops := range spec.Paths {
		for method := range ops {
			all[route] = append(all[route], strings.ToUpper(method))
		}
	}
	return all
}

// noBroker is a bridge with no broker and the default mode.
type noBroker struct{}

func (noBroker) CurrentMQTT() startup.MQTT                   { return startup.MQTT{} }
func (noBroker) BrokerUp() bool                              { return false }
func (noBroker) Reconfigure(startup.MQTT)                    {}
func (noBroker) RoomsEdited()                                {}
func (noBroker) CleanMode() bot.CleanMode                    { return bot.DefaultMode() }
func (noBroker) SetCleanMode(bot.CleanMode) error            { return nil }
func (noBroker) Passes() int                                 { return 1 }
func (noBroker) SetCleanModePasses(bot.CleanMode, int) error { return nil }
