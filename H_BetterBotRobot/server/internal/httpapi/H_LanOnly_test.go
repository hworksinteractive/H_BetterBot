package httpapi

import (
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/remoteaccess"
)

// Requests through the tunnel arrive from 127.0.0.1. The home-only routes
// must refuse them even with a valid robot token; every other route must still
// reach the normal sign-in check; nothing changes for a phone on the LAN.
func TestHomeOnlyRoutesRefuseTheTunnel(t *testing.T) {
	srv, d := newRig(t)
	token := signedIn(t, d)
	routes := specRoutes(t)
	home := 0
	for path, methods := range routes {
		for _, method := range methods {
			isHome := lanOnlyRoute(path)
			if isHome {
				home++
				// with a valid token: refused before any handler runs
				req := lanRequest(method, path, strings.NewReader("{}"))
				req.RemoteAddr = "127.0.0.1:50123"
				req.Header.Set("Authorization", "Bearer "+token)
				rec := serve(srv, req)
				if rec.Code != http.StatusForbidden {
					t.Errorf("%s %s via the tunnel: got %d, want 403", method, path, rec.Code)
				}
			}
			// without a token: the tunnel reaches the sign-in check on every other
			// route, the LAN on every route
			for _, addr := range []string{"127.0.0.1:50123", "[::1]:50123", "192.168.1.20:40000"} {
				req := lanRequest(method, path, strings.NewReader("{}"))
				req.RemoteAddr = addr
				rec := serve(srv, req)
				lan := strings.HasPrefix(addr, "192.")
				if isHome && !lan {
					if rec.Code != http.StatusForbidden {
						t.Errorf("%s %s from %s: got %d, want 403", method, path, addr, rec.Code)
					}
				} else if rec.Code == http.StatusForbidden {
					t.Errorf("%s %s from %s: refused as home-only", method, path, addr)
				}
			}
		}
	}
	// system (cloud, ssh x4, remote), update x3 + upload, mqtt x2, password, setup
	if home < 13 {
		t.Fatalf("only %d home-only routes found", home)
	}
}

func TestLanOnlyRouteSpellings(t *testing.T) {
	for _, c := range []struct {
		path string
		want bool
	}{
		{"/api/home/ssh", true},
		{"/api//home/./ssh", true},
		{"/API/Home/ssh/", true},
		{"/api/home", true},
		{"/api/home/software/upload", true},
		{"/api/home/software/install", true},
		{"/api/home/mqtt", true},
		{"/api/home/password", true},
		{"/api/home/password/first", true},
		{"/api/home/away/options", true},
		{"/api/software", false},
		{"/api/software/check", false},
		{"/api/software/install", false},
		{"/api/session", false},
		{"/api/robot", false},
		{"/api/camera/live", false},
		{"/api/drive", false},
		{"/api/homes", false},
		{"/api/history", false},
	} {
		if got := lanOnlyRoute(c.path); got != c.want {
			t.Errorf("%s: got %v", c.path, got)
		}
	}
}

// A direct caller from a public address (a router port forward to the robot)
// is refused on every route; VPN members (100.64/10) and the LAN are not.
func TestPublicCallersAreRefused(t *testing.T) {
	srv, _ := newRig(t)
	for _, c := range []struct {
		addr   string
		refuse bool
	}{
		{"203.0.113.7:4000", true},
		{"[2001:db8::7]:4000", true},
		{"100.101.102.103:4000", false},
		{"192.168.1.20:4000", false},
		{"[fe80::1]:4000", false},
	} {
		for _, r := range [][2]string{{"GET", "/api/status"}, {"POST", "/api/session/start"}, {"GET", "/api/robot"}} {
			method, p := r[0], r[1]
			req := lanRequest(method, p, strings.NewReader("{}"))
			req.RemoteAddr = c.addr
			rec := serve(srv, req)
			if got := rec.Code == http.StatusForbidden; got != c.refuse {
				t.Errorf("%s %s: got %d, refuse=%v", c.addr, p, rec.Code, c.refuse)
			}
		}
	}
}

func TestPublicCallersCanBeAllowed(t *testing.T) {
	srv, _ := newRigWith(t, func(d *Parts) { d.AllowPublicClients = true })
	req := lanRequest("GET", "/api/robot", nil)
	req.RemoteAddr = "203.0.113.7:4000"
	rec := serve(srv, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("allowed public caller: got %d", rec.Code)
	}
	// let in, but still from outside: no home routes, no camera or wheels without their switches, one login count
	for _, path := range []string{"/api/home/ssh", "/api/camera/live", "/api/drive"} {
		req := lanRequest("GET", path, nil)
		req.RemoteAddr = "[2001:db8::7]:4000"
		if rec := serve(srv, req); rec.Code != http.StatusForbidden {
			t.Errorf("%s from a public address: got %d, want 403", path, rec.Code)
		}
	}
	if key := loginKey(req); key != "remote" {
		t.Errorf("a public address counts its guesses as %q", key)
	}
}

// What the guard and the sign-in check refuse is JSON with its reason, and says so: the page reads it only then.
func TestRefusalsAreJSON(t *testing.T) {
	srv, _ := newRig(t)
	for _, c := range []struct {
		addr string
		code int
		body string
	}{
		{lanCaller, http.StatusUnauthorized, `{"error":"authentication required"}`},
		{"127.0.0.1:5000", http.StatusForbidden, `{"error":"only on the home network"}`},
		{"203.0.113.7:4000", http.StatusForbidden, `{"error":"this robot only answers on the home network or through your VPN"}`},
	} {
		req := lanRequest("GET", "/api/home/ssh", nil)
		req.RemoteAddr = c.addr
		rec := serve(srv, req)
		if rec.Code != c.code || strings.TrimSpace(rec.Body.String()) != c.body || rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf("%s: %d %s %s", c.addr, rec.Code, rec.Header().Get("Content-Type"), rec.Body)
		}
	}
}

// The spec is for the page's build only: the running robot has no route for it.
func TestTheRobotDoesntServeTheSpec(t *testing.T) {
	srv, _ := newRig(t)
	srv.RegisterOpenAPIRoutes(srv) // what fuego does when it starts to serve
	if rec := ask(srv, "GET", "/api/openapi.json", "", ""); rec.Code != http.StatusNotFound {
		t.Errorf("got %d", rec.Code)
	}
}

// The apps ask every few seconds: a line for each would fill the robot's disk.
func TestRequestsAreNotLogged(t *testing.T) {
	var lines strings.Builder
	before := slog.Default()
	defer slog.SetDefault(before)
	slog.SetDefault(slog.New(slog.NewTextHandler(&lines, nil)))
	srv, _ := newRig(t)
	if rec := ask(srv, "GET", "/api/robot", "", ""); rec.Code != http.StatusOK || lines.Len() > 0 {
		t.Errorf("%d, logged %q", rec.Code, lines.String())
	}
}

// A LAN address with a forwarding header came through a proxy: remote.
func TestForwardedCallersCountAsRemote(t *testing.T) {
	srv, _ := newRig(t)
	for _, h := range []string{"X-Forwarded-For", "Forwarded", "X-Real-IP", "CF-Connecting-IP"} {
		req := lanRequest("PUT", "/api/home/ssh", strings.NewReader("{}"))
		req.RemoteAddr = "192.168.1.5:4000"
		req.Header.Set(h, "203.0.113.7")
		rec := serve(srv, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: got %d, want 403", h, rec.Code)
		}
	}
}

type memOptions struct{ o remoteaccess.Options }

func (m *memOptions) Get() remoteaccess.Options        { return m.o }
func (m *memOptions) Set(o remoteaccess.Options) error { m.o = o; return nil }

// From outside the home the camera and the wheels answer only when their
// switch is on; at home they always do.
func TestRemoteCameraAndDriveFollowTheSwitches(t *testing.T) {
	opts := &memOptions{}
	srv, _ := newRigWith(t, func(d *Parts) { d.RemoteOptions = opts })
	status := func(p, addr string) int {
		req := lanRequest("GET", p, nil)
		req.RemoteAddr = addr
		rec := serve(srv, req)
		return rec.Code
	}
	for _, p := range []string{"/api/camera/live", "/api/drive"} {
		if got := status(p, "127.0.0.1:5000"); got != http.StatusForbidden {
			t.Errorf("%s remote, switch off: got %d, want 403", p, got)
		}
		if got := status(p, "192.168.1.20:5000"); got != http.StatusUnauthorized {
			t.Errorf("%s at home: got %d, want 401 (the sign-in check)", p, got)
		}
	}
	opts.o = remoteaccess.Options{Camera: true, Drive: true}
	for _, p := range []string{"/api/camera/live", "/api/drive"} {
		if got := status(p, "127.0.0.1:5000"); got != http.StatusUnauthorized {
			t.Errorf("%s remote, switch on: got %d, want 401 (the sign-in check)", p, got)
		}
	}
}
