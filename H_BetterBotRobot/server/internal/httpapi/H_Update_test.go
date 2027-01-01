package httpapi

import (
	"bytes"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-fuego/fuego"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/software"
)

// A build without our release repository has no online updates: both routes refuse with one sentence the apps
// show, and the status says so (the apps then offer the Windows app's install instead).
func TestOnlineUpdatesAreRefusedWithoutARepository(t *testing.T) {
	srv, d := newRig(t)
	token := signedIn(t, d)
	for _, path := range []string{"/api/software/check", "/api/software/install", "/api/home/software/check", "/api/home/software/install"} {
		rec := postAs(t, srv, path, "{}", token)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "doesn't update online") {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	rec := ask(srv, "GET", "/api/software", "", token)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"online":false`) {
		t.Errorf("GET /api/software: %d %s", rec.Code, rec.Body.String())
	}
}

// The upload answers a refused build with 403 and one sentence the apps show as it is, and installs nothing.
func TestUploadRefusesAnUnsignedOrWronglySignedBuild(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "hbetterbot")
	if err := os.WriteFile(bin, []byte("running build"), 0o755); err != nil {
		t.Fatal(err)
	}
	srv, d := newRigWith(t, func(d *Parts) {
		d.Update = software.New("", "1.0.0", bin, filepath.Join(dir, "web"), slog.New(slog.NewTextHandler(io.Discard, nil)))
		// the stub robot has no connection to poll; with none the dock check is skipped, as for a robot that does not answer
		d.Robot = nil
	})
	token := signedIn(t, d)
	send := func(fields map[string]string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		for name, content := range fields {
			part, _ := form.CreateFormFile(name, name)
			_, _ = part.Write([]byte(content))
		}
		_ = form.Close()
		req := lanRequest("POST", "/api/home/software/upload", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+token)
		return serve(srv, req)
	}
	for _, c := range []struct {
		fields map[string]string
		words  string
	}{
		{map[string]string{"binary": "\x7fELF another program"}, "isn't signed"},
		{map[string]string{"binary": "\x7fELF another program", "sums": "list", "sig": "not a signature"}, "signature doesn't match"},
	} {
		rec := send(c.fields)
		text := strings.TrimSpace(rec.Body.String())
		if rec.Code != http.StatusForbidden || !strings.Contains(text, c.words) || len(text) >= 200 {
			t.Errorf("%v: %d %q", c.fields, rec.Code, text)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("the refused uploads left files: %d entries", len(entries))
	}
	if got, _ := os.ReadFile(bin); string(got) != "running build" {
		t.Errorf("the running build was changed: %q", got)
	}
}

// updateRig is the API of a robot whose program is a plain file in a folder of its own, called from home over a real
// connection (httptest's own calls come from loopback, which counts as away).
func updateRig(t *testing.T) (*httptest.Server, Parts) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "hbetterbot")
	if err := os.WriteFile(bin, []byte("running build"), 0o755); err != nil {
		t.Fatal(err)
	}
	api, d := newRigWith(t, func(d *Parts) {
		d.Update = software.New("", "1.0.0", bin, "", quietLog())
		d.Robot = nil
	})
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = lanCaller
		api.Mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, d
}

// sendBuild uploads size bytes as the program, waiting in the middle of them, and returns the answer.
func sendBuild(t *testing.T, srv *httptest.Server, token string, size int, wait time.Duration) (int, string) {
	t.Helper()
	body, form := io.Pipe()
	parts := multipart.NewWriter(form)
	go func() {
		part, _ := parts.CreateFormFile("binary", "binary")
		_, _ = part.Write(make([]byte, size/2))
		time.Sleep(wait)
		_, _ = part.Write(make([]byte, size-size/2))
		_ = parts.Close()
		_ = form.Close()
	}()
	req, err := http.NewRequest("POST", srv.URL+"/api/home/software/upload", body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", parts.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := srv.Client().Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	said, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(said)
}

// An upload over a weak Wi-Fi takes longer than the web server gives any other request.
func TestASlowUploadGetsItsTime(t *testing.T) {
	srv, d := updateRig(t)
	srv.Config.ReadTimeout, srv.Config.WriteTimeout = 200*time.Millisecond, 200*time.Millisecond
	srv.Start()
	if code, said := sendBuild(t, srv, signedIn(t, d), 1000, 600*time.Millisecond); code != http.StatusForbidden || !strings.Contains(said, "isn't signed") {
		t.Fatalf("got %d %q, want the signature's refusal", code, said)
	}
}

func TestATooLargeUploadIsCutOff(t *testing.T) {
	old := maxUpload
	defer func() { maxUpload = old }()
	maxUpload = 100_000
	srv, d := updateRig(t)
	srv.Start()
	if code, said := sendBuild(t, srv, signedIn(t, d), 200_000, 0); code != http.StatusBadRequest || !strings.Contains(said, "too large") {
		t.Fatalf("got %d %q", code, said)
	}
}

// The build before the last update is the way back until the new one has proved itself: nothing is written over it.
func TestNoInstallWhileTheLastUpdateProvesItself(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "hbetterbot")
	if err := os.WriteFile(bin+".update-pending", []byte(".a"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv, d := newRigWith(t, func(d *Parts) { d.Update = software.New("owner/repo", "1.0.0", bin, "", quietLog()) })
	for _, path := range []string{"/api/home/software/upload", "/api/home/software/install", "/api/software/install"} {
		rec := postAs(t, srv, path, "{}", signedIn(t, d))
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "still being checked") {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	if st := d.Update.Report(); st.State != "idle" {
		t.Errorf("the refused install changed the state: %+v", st)
	}
}

// From away (the tunnel's address) an update can be started by somebody who signed in, when the robot can take one: the
// robot itself says no off its dock, whatever an app shows. Files of the caller's own never get in that way.
func TestAnUpdateFromAway(t *testing.T) {
	rig := func(repo, status string) (*fuego.Server, Parts) {
		return newRigWith(t, func(d *Parts) {
			d.Update = software.New(repo, "1.0.0", filepath.Join(t.TempDir(), "hbetterbot"), "", quietLog())
			d.Robot = robotSaying(t, map[string]string{"/cc/brain/print": `{"status":{` + status + `}}`})
		})
	}
	away := func(srv *fuego.Server, path, token string) *httptest.ResponseRecorder {
		req := lanRequest("POST", path, strings.NewReader("{}"))
		req.RemoteAddr = "127.0.0.1:50123"
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		return serve(srv, req)
	}
	for _, c := range []struct{ status, why string }{
		{`"battery_percent":80`, "on its dock first"},
		{`"battery_percent":12,"is_on_charge_base":true`, "battery is at 12%"},
	} {
		srv, d := rig("owner/repo", c.status)
		token := signedIn(t, d)
		for _, path := range []string{"/api/software/check", "/api/software/install"} {
			for _, wrong := range []string{"", "not-a-token"} {
				if rec := away(srv, path, wrong); rec.Code != http.StatusUnauthorized {
					t.Errorf("%s without a sign-in: %d %s", path, rec.Code, rec.Body)
				}
			}
		}
		if rec := away(srv, "/api/software/install", token); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), c.why) {
			t.Errorf("%s: %d %s", c.status, rec.Code, rec.Body)
		}
		for _, path := range []string{"/api/home/software/upload", "/api/home/software/install", "/api/home/software/check"} {
			if rec := away(srv, path, token); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "home network") {
				t.Errorf("%s from away: %d %s", path, rec.Code, rec.Body)
			}
		}
		if st := d.Update.Report(); st.State != "idle" {
			t.Errorf("a refused install changed the state: %+v", st)
		}
	}
	// signed in, on its dock: the call gets through to the updater (this one has no repository to look in)
	srv, d := rig("", `"battery_percent":80,"is_on_charge_base":true`)
	if rec := away(srv, "/api/software/install", signedIn(t, d)); !strings.Contains(rec.Body.String(), "doesn't update online") {
		t.Errorf("docked: %d %s", rec.Code, rec.Body)
	}
}

// The API ties the two together: an install in progress refuses a drive, and the restart stops one.
func TestAnInstallKeepsTheDriveOff(t *testing.T) {
	srv, d := newRigWith(t, func(d *Parts) {
		d.Update = software.New("", "1.0.0", filepath.Join(t.TempDir(), "hbetterbot"), "", quietLog())
		d.Robot = nil
	})
	d.Update.AllowUnsigned = true
	if d.Update.Gate == nil || d.Update.BeforeRestart == nil {
		t.Fatal("the updater doesn't ask the API")
	}
	var during *httptest.ResponseRecorder
	d.Update.Gate = func() string {
		during = ask(srv, "GET", "/api/drive", "", signedIn(t, d))
		return "not now"
	}
	if err := d.Update.ApplyUpload(software.Upload{Bin: []byte("a build")}); err == nil || during == nil {
		t.Fatalf("the gate wasn't asked: %v", err)
	}
	if during.Code != http.StatusForbidden || !strings.Contains(during.Body.String(), "update is being installed") {
		t.Errorf("a drive during the install: %d %s", during.Code, during.Body)
	}
	if rec := ask(srv, "GET", "/api/drive", "", signedIn(t, d)); rec.Code != http.StatusBadRequest { // no websocket: gorilla's answer
		t.Errorf("a drive after it: %d %s", rec.Code, rec.Body)
	}
}
