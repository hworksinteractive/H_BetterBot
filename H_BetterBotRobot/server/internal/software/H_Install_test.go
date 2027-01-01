package software

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeBuild is a stand-in for a new build: a shell script that answers -selftest.
func fakeBuild(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	p := filepath.Join(t.TempDir(), "hbetterbot.b")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// The tests swap selfTest, restart and apiBase; a real updater must start with the real ones.
func TestANewUpdaterRunsTheRealChecks(t *testing.T) {
	u := New("owner/repo", "1.0.3", filepath.Join(t.TempDir(), "hbetterbot"), "", slog.New(slog.DiscardHandler))
	st := u.Report()
	if u.apiBase != "https://api.github.com" || u.restart == nil || !st.OnlineUpdates || st.State != "idle" || st.CurrentVersion != "1.0.3" {
		t.Errorf("a new updater: api %q, restart set %v, status %+v", u.apiBase, u.restart != nil, st)
	}
	if u.client.Timeout != 0 {
		t.Errorf("a download is cut off after %v: 27 MB over a weak Wi-Fi take longer", u.client.Timeout)
	}
	if v, err := u.selfTest(fakeBuild(t, "echo '"+SelfTestAnswer("1.0.4", "/web")+"'")); v != "1.0.4" || err != nil {
		t.Errorf("its self-test doesn't start the build: %q %v", v, err)
	}
	if New("", "1.0.3", "hbetterbot", "", slog.New(slog.DiscardHandler)).Report().OnlineUpdates {
		t.Error("online updates without a repository")
	}
}

func TestTheSelfTestReadsTheNewBuildsAnswer(t *testing.T) {
	long := strings.Repeat("y", 300)
	for name, c := range map[string]struct {
		body, config, version, err string
	}{
		"the answer":              {body: "echo '" + SelfTestAnswer("1.2.3", "/data/web.b") + "'", version: "1.2.3"},
		"no page folder":          {body: "echo '" + SelfTestAnswer("1.2.3", "") + "'", version: "1.2.3"},
		"only -selftest":          {body: `[ "$*" = "-selftest" ] && echo selftest ok 1 /w`, version: "1"},
		"the config goes along":   {body: `[ "$*" = "-selftest -config /etc/m.json" ] && echo selftest ok 1 /w`, config: "/etc/m.json", version: "1"},
		"half an answer":          {body: "echo selftest ok", err: "no selftest answer selftest ok"},
		"another program":         {body: "echo hello", err: "no selftest answer hello"},
		"the build finds no page": {body: "echo selftest failed: no web page in /w; exit 1", err: "exit status 1 selftest failed: no web page in /w"},
		"a long failure is cut":   {body: "echo " + long + "; exit 3", err: "exit status 3 " + long[:200]},
	} {
		u := New("", "1", "hbetterbot", "", slog.New(slog.DiscardHandler))
		u.ConfigPath = c.config
		v, err := u.runSelfTest(fakeBuild(t, c.body))
		if got := errString(err); v != c.version || got != c.err {
			t.Errorf("%s: %q %q, want %q %q", name, v, got, c.version, c.err)
		}
	}
	u := New("", "1", "hbetterbot", "", slog.New(slog.DiscardHandler))
	if _, err := u.runSelfTest(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a missing build passed")
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
