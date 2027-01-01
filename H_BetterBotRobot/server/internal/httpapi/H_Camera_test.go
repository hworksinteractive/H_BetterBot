package httpapi

import (
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The camera streams on past the web server's time limit, and ends for a viewer whose password was changed.
func TestTheCameraStreamsUntilThePasswordChanges(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-ins for the robot's camera programs are shell scripts")
	}
	programs := t.TempDir()
	for name, script := range map[string]string{
		"fuser":    "exit 1", // nobody has the camera open
		"v4l2-ctl": "while head -c 460800 /dev/zero; do sleep 0.05; done",
	} {
		if err := os.WriteFile(filepath.Join(programs, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", programs+":"+os.Getenv("PATH"))
	srv, d := updateRig(t)
	srv.Config.WriteTimeout = 300 * time.Millisecond
	srv.Start()
	if err := d.Auth.SetFirst("correct-horse"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/camera/live", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+signedIn(t, d))
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	kind, boundary, _ := strings.Cut(resp.Header.Get("Content-Type"), "; boundary=")
	if resp.StatusCode != http.StatusOK || kind != "multipart/x-mixed-replace" {
		t.Fatalf("got %d %s", resp.StatusCode, kind)
	}
	frames := multipart.NewReader(resp.Body, boundary)
	for started := time.Now(); time.Since(started) < time.Second; {
		if _, err := frames.NextPart(); err != nil {
			t.Fatalf("the stream ended after %v: %v", time.Since(started), err)
		}
	}
	if err := d.Auth.Change("correct-horse", "battery-staple"); err != nil {
		t.Fatal(err)
	}
	for err == nil {
		_, err = frames.NextPart()
	}
	if err != io.EOF {
		t.Fatalf("the stream went on after the password changed: %v", err)
	}
}
