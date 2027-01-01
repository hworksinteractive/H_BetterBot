package remoteaccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	chserver "github.com/jpillora/chisel/server"
	"github.com/jpillora/chisel/share/settings"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
}

// chiselServer is a chisel 1.13 server like the VPS's: reverse forwards, one login.
func chiselServer(t *testing.T, seed string) (url, fingerprint string) {
	t.Helper()
	url, fingerprint, _ = chiselServerOn(t, seed, freePort(t))
	return url, fingerprint
}

func chiselServerOn(t *testing.T, seed, port string) (url, fingerprint string, stop func()) {
	t.Helper()
	s, err := chserver.NewServer(&chserver.Config{KeySeed: seed, Auth: "robot:right", Reverse: true})
	if err != nil {
		t.Fatal(err)
	}
	s.Info = false
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := s.StartContext(ctx, "127.0.0.1", port); err != nil {
		t.Fatal(err)
	}
	return "http://127.0.0.1:" + port + "/tunnel", s.GetFingerprint(), func() { cancel(); s.Close() }
}

// robotAPI stands in for the robot's web API.
func robotAPI(t *testing.T, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) }))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

func writeFile(t *testing.T, f File) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tunnel.json")
	data, _ := json.Marshal(f)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// waitListening waits for the VPS side of the forward: the server opens it just
// after it accepts the tunnel.
func waitListening(t *testing.T, addr string) {
	t.Helper()
	waitFor(t, "the forward on "+addr, func() bool {
		c, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			c.Close()
		}
		return err == nil
	})
}

func get(addr string) (string, error) {
	c := &http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + addr + "/api/robot")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

func TestLoadChecksTheFile(t *testing.T) {
	good := File{TunnelURL: "https://vps.example/relay/tunnel", User: "robot", Password: "x",
		Remote: "R:127.0.0.1:41000:127.0.0.1:8080", Fingerprint: "sqIvHCQED2usu+iuaRURYY9UVdtd+/ILVZFfT5H0Rzc="}
	f, r, err := Load(writeFile(t, good))
	if err != nil {
		t.Fatal(err)
	}
	if f.Base != "https://vps.example/relay" || r.Remote() != "127.0.0.1:8080" || !r.Reverse {
		t.Fatalf("base %q remote %+v", f.Base, r)
	}
	if _, _, err := Load(filepath.Join(t.TempDir(), "none.json")); !errors.Is(err, ErrNoFile) {
		t.Fatalf("missing file: %v", err)
	}
	bad := map[string]func(*File){
		"plain http to the internet": func(f *File) { f.TunnelURL = "http://vps.example/tunnel" },
		"no fingerprint":             func(f *File) { f.Fingerprint = "" },
		"md5 fingerprint":            func(f *File) { f.Fingerprint = "a1:b2:c3:d4:e5:f6:a7:b8:c9:d0:e1:f2:a3:b4:c5:d6" },
		"no password":                func(f *File) { f.Password = "" },
		"forward, not reverse":       func(f *File) { f.Remote = "127.0.0.1:41000:127.0.0.1:8080" },
		"target on the LAN":          func(f *File) { f.Remote = "R:127.0.0.1:41000:192.168.1.1:80" },
		"socks":                      func(f *File) { f.Remote = "R:127.0.0.1:41000:socks" },
		"udp":                        func(f *File) { f.Remote = "R:127.0.0.1:41000:127.0.0.1:8080/udp" },
	}
	for name, change := range bad {
		f := good
		change(&f)
		if _, _, err := Load(writeFile(t, f)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestTunnelReachesTheWebAPIOnly(t *testing.T) {
	url, fp := chiselServer(t, "vps-key")
	web := robotAPI(t, "robot api")
	rev := freePort(t)
	a := &Agent{Path: writeFile(t, File{TunnelURL: url, User: "robot", Password: "right",
		Remote: "R:127.0.0.1:" + rev + ":" + web, Fingerprint: fp}), Logger: quiet()}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { a.Run(stop); close(done) }()
	waitFor(t, "connected", func() bool { return a.Status().State == "connected" })
	waitListening(t, "127.0.0.1:"+rev)
	if body, err := get("127.0.0.1:" + rev); err != nil || body != "robot api" {
		t.Fatalf("through the tunnel: %q %v", body, err)
	}
	close(stop)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
	// The VPS side of the forward goes away with the tunnel.
	waitFor(t, "forward closed", func() bool { _, err := get("127.0.0.1:" + rev); return err != nil })
}

// The VPS names the address for each connection it sends down; only the
// allowed one is dialled, whatever it asks for.
func TestTunnelRefusesOtherAddresses(t *testing.T) {
	url, fp := chiselServer(t, "vps-key")
	allowed := robotAPI(t, "robot api")
	other := robotAPI(t, "robot control port")
	rev := freePort(t)
	f := File{TunnelURL: url, User: "robot", Password: "right", Fingerprint: fp, Remote: "R:127.0.0.1:" + rev + ":" + other}
	remote, err := settings.DecodeRemote(f.Remote)
	if err != nil {
		t.Fatal(err)
	}
	a := &Agent{Logger: quiet()}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	up := make(chan struct{})
	go a.connectOnce(ctx, f, remote, allowed, func() { close(up) })
	select {
	case <-up:
	case <-time.After(10 * time.Second):
		t.Fatal("no connection")
	}
	// The VPS side listens (so a failure below is the robot refusing, not a missing forward)...
	waitListening(t, "127.0.0.1:"+rev)
	// ...but nothing comes back from the address it was not allowed to dial.
	if body, err := get("127.0.0.1:" + rev); err == nil {
		t.Fatalf("the tunnel dialled an address it was not allowed: %q", body)
	}
}

func TestTunnelRefusals(t *testing.T) {
	url, fp := chiselServer(t, "vps-key")
	_, otherFP := chiselServer(t, "someone-else")
	web := robotAPI(t, "robot api")
	cases := map[string]struct {
		pass, fp string
		want     string
	}{
		"wrong password":    {"wrong", fp, "refused the robot's login"},
		"wrong fingerprint": {"right", otherFP, "fingerprint changed"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := File{TunnelURL: url, User: "robot", Password: c.pass, Fingerprint: c.fp, Remote: "R:127.0.0.1:" + freePort(t) + ":" + web}
			remote, _ := settings.DecodeRemote(f.Remote)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			err := (&Agent{Logger: quiet()}).connectOnce(ctx, f, remote, remote.Remote(), func() { t.Error("connected") })
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

// Only one client can hold the robot's port on the VPS; a second one is refused
// and waits, the first keeps working.
func TestSecondClientIsRefused(t *testing.T) {
	url, fp := chiselServer(t, "vps-key")
	web := robotAPI(t, "robot api")
	path := writeFile(t, File{TunnelURL: url, User: "robot", Password: "right", Fingerprint: fp, Remote: "R:127.0.0.1:" + freePort(t) + ":" + web})
	first, second := &Agent{Path: path, Logger: quiet()}, &Agent{Path: path, Logger: quiet()}
	stop := make(chan struct{})
	defer close(stop)
	go first.Run(stop)
	waitFor(t, "first connected", func() bool { return first.Status().State == "connected" })
	go second.Run(stop)
	waitFor(t, "second refused", func() bool { return second.Status().State == "waiting" })
	if s := second.Status(); !strings.Contains(s.Error, "refused the tunnel") || s.Retry.IsZero() {
		t.Fatalf("second: %+v", s)
	}
	if first.Status().State != "connected" {
		t.Fatal("the first client lost its tunnel")
	}
}

func TestNoFileIsOff(t *testing.T) {
	a := &Agent{Path: filepath.Join(t.TempDir(), "tunnel.json"), Logger: quiet()}
	stop := make(chan struct{})
	defer close(stop)
	go a.Run(stop)
	waitFor(t, "off", func() bool { return a.Status().State == "off" })
}

// No robot password yet: the tunnel stays down even with a valid login file.
func TestNoPasswordKeepsRemoteAccessOff(t *testing.T) {
	url, fp := chiselServer(t, "vps-key")
	web := robotAPI(t, "robot api")
	rev := freePort(t)
	var ready atomic.Bool
	a := &Agent{Path: writeFile(t, File{TunnelURL: url, User: "robot", Password: "right",
		Remote: "R:127.0.0.1:" + rev + ":" + web, Fingerprint: fp}), Logger: quiet(), Ready: ready.Load}
	stop := make(chan struct{})
	defer close(stop)
	go a.Run(stop)
	waitFor(t, "off without a password", func() bool {
		s := a.Status()
		return s.State == "off" && s.Error == "set the robot's password first"
	})
	if s := a.Status(); s.State == "connected" {
		t.Fatal("connected without a robot password")
	}
}

// cutter forwards TCP to the server and can drop every connection at once,
// the way a relay restart or a Wi-Fi drop looks from the robot.
type cutter struct {
	mu    sync.Mutex
	ln    net.Listener
	conns []net.Conn
}

func (c *cutter) start(t *testing.T, addr, target string) {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.ln = ln
	c.mu.Unlock()
	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", target)
			if err != nil {
				in.Close()
				continue
			}
			c.mu.Lock()
			c.conns = append(c.conns, in, out)
			c.mu.Unlock()
			go func() { io.Copy(out, in); out.Close() }()
			go func() { io.Copy(in, out); in.Close() }()
		}
	}()
}

func (c *cutter) cut() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ln.Close()
	for _, x := range c.conns {
		x.Close()
	}
	c.conns = nil
}

// The link drops (relay restart, Wi-Fi gone): the agent notices, waits and comes back on its own.
func TestReconnectsAfterTheLinkDrops(t *testing.T) {
	url, fp := chiselServer(t, "vps-key")
	server := strings.TrimSuffix(strings.TrimPrefix(url, "http://"), "/tunnel")
	front := "127.0.0.1:" + freePort(t)
	c := &cutter{}
	c.start(t, front, server)
	defer c.cut()
	web := robotAPI(t, "robot api")
	rev := freePort(t)
	a := &Agent{Path: writeFile(t, File{TunnelURL: "http://" + front + "/tunnel", User: "robot", Password: "right",
		Remote: "R:127.0.0.1:" + rev + ":" + web, Fingerprint: fp}), Logger: quiet()}
	stop := make(chan struct{})
	defer close(stop)
	go a.Run(stop)
	waitFor(t, "connected", func() bool { return a.Status().State == "connected" })
	first := a.Status().Since
	c.cut()
	waitFor(t, "noticed the drop", func() bool { return a.Status().State == "waiting" })
	c.start(t, front, server)
	waitFor(t, "connected again", func() bool { s := a.Status(); return s.State == "connected" && s.Since.After(first) })
	waitListening(t, "127.0.0.1:"+rev)
	if body, err := get("127.0.0.1:" + rev); err != nil || body != "robot api" {
		t.Fatalf("after the drop: %q %v", body, err)
	}
}
