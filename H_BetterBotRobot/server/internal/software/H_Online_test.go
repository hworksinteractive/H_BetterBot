package software

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

// fakeGitHub serves one release: its API answer and its files. Files left out of files are not attached.
type fakeGitHub struct {
	srv     *httptest.Server
	tag     string
	files   map[string][]byte
	fail    atomic.Bool
	answers atomic.Int32
}

func newFakeGitHub(t *testing.T, tag string, files map[string][]byte) *fakeGitHub {
	g := &fakeGitHub{tag: tag, files: files}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/owner/repo/releases/latest" {
			g.answers.Add(1)
			if g.fail.Load() {
				http.Error(w, "down", http.StatusBadGateway)
				return
			}
			type asset struct {
				Name string `json:"name"`
				URL  string `json:"browser_download_url"`
			}
			var assets []asset
			for name := range g.files {
				assets = append(assets, asset{name, g.srv.URL + "/dl/" + name})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": g.tag, "html_url": "https://example.test/r/" + g.tag, "assets": assets})
			return
		}
		if b, ok := g.files[r.URL.Path[len("/dl/"):]]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(g.srv.Close)
	return g
}

// releaseFiles is a signed release of version for this machine, with a real page.
func releaseFiles(t *testing.T, sign func([]byte) []byte, version string) map[string][]byte {
	bin, web := newBinary("build "+version), pageWith(t, "index.html", "page "+version)
	sums := sumsFor(version, bin, web)
	return map[string][]byte{
		"SHA256SUMS":     sums,
		"SHA256SUMS.sig": sign(sums),
		fmt.Sprintf("H_BetterBotRobot-%s-linux-%s", version, runtime.GOARCH): bin,
		robotPage(version): web,
	}
}

func onlineUpdater(t *testing.T, g *fakeGitHub) (*Installer, *atomic.Int32) {
	u := installedUpdater(t)
	u.apiBase = g.srv.URL
	var restarts atomic.Int32
	u.restart = func() { restarts.Add(1) }
	return u, &restarts
}

func TestCheckOffersOnlyAReleaseWithTheRobotFiles(t *testing.T) {
	files := releaseFiles(t, signWith(t), "1.0.4")
	g := newFakeGitHub(t, "v1.0.4", files)
	u, _ := onlineUpdater(t, g)
	st, err := u.Check(context.Background())
	if err != nil || !st.UpdateAvailable || st.LatestVersion != "v1.0.4" || st.ReleaseURL == "" || !st.OnlineUpdates {
		t.Fatalf("a full release: %+v, %v", st, err)
	}
	delete(files, robotPage("1.0.4"))
	if st, _ := u.Check(context.Background()); st.UpdateAvailable {
		t.Fatalf("a release without the robot's page is offered: %+v", st)
	}
}

func TestAFailedCheckKeepsTheLastAnswerAndShowsNoError(t *testing.T) {
	g := newFakeGitHub(t, "v1.0.4", releaseFiles(t, signWith(t), "1.0.4"))
	u, _ := onlineUpdater(t, g)
	first, _ := u.Check(context.Background())
	g.fail.Store(true)
	st, err := u.Check(context.Background())
	if err == nil || !st.UpdateAvailable || st.LatestVersion != "v1.0.4" || st.CheckError == "" {
		t.Fatalf("after a failed check: %+v, %v", st, err)
	}
	if st.State != "idle" || st.Error != "" || !st.CheckedAt.Equal(first.CheckedAt) {
		t.Fatalf("a failed check changed the install state or the last good check: %+v", st)
	}
}

func TestACheckDuringAnInstallLeavesItApplying(t *testing.T) {
	g := newFakeGitHub(t, "v1.0.4", releaseFiles(t, signWith(t), "1.0.4"))
	u, _ := onlineUpdater(t, g)
	if err := u.begin(); err != nil {
		t.Fatal(err)
	}
	if st, _ := u.Check(context.Background()); st.State != "applying" {
		t.Fatalf("state %q after a check, want applying", st.State)
	}
}

func TestOneInstallAtATime(t *testing.T) {
	sign := signWith(t)
	g := newFakeGitHub(t, "v1.0.4", releaseFiles(t, sign, "1.0.4"))
	u, _ := onlineUpdater(t, g)
	if err := u.begin(); err != nil {
		t.Fatal(err)
	}
	if err := u.StartApply(); !errors.Is(err, ErrBusy) {
		t.Fatalf("a second apply: %v, want ErrBusy", err)
	}
	if err := u.ApplyUpload(signedUpload(t, sign, "1.0.4")); !errors.Is(err, ErrBusy) {
		t.Fatalf("an upload during an install: %v, want ErrBusy", err)
	}
	if st := u.Report(); st.State != "applying" || st.Error != "" {
		t.Fatalf("the refused second install touched the running one: %+v", st)
	}
	if got := labelAt(t, u.binLink); got != "v1" {
		t.Fatalf("something was installed: %q", got)
	}
}

func TestApplyInstallsTheSignedReleaseAndRestarts(t *testing.T) {
	g := newFakeGitHub(t, "v1.0.4", releaseFiles(t, signWith(t), "1.0.4"))
	u, restarts := onlineUpdater(t, g)
	stoppedFirst := false
	u.BeforeRestart = func() { stoppedFirst = restarts.Load() == 0 }
	if err := u.applyLatest(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !stoppedFirst {
		t.Fatal("nothing was ended before the restart")
	}
	if got := labelAt(t, u.binLink); got != "build 1.0.4" {
		t.Fatalf("binLink runs %q", got)
	}
	// until the restart replaces the process it still says installing and the old version: a poll in that moment
	// must not read as a finished update
	if st := u.Report(); st.State != "applying" || st.CurrentVersion == "v1.0.4" {
		t.Fatalf("after the install, before the restart: %+v", st)
	}
	if restarts.Load() != 1 {
		t.Fatalf("%d restarts, want 1", restarts.Load())
	}
}

// What an app can start from anywhere is only ever our signed release: one with a changed or an unsigned file stays out.
func TestAChangedOrUnsignedReleaseIsNotInstalled(t *testing.T) {
	sign := signWith(t)
	program := "H_BetterBotRobot-1.0.4-linux-" + runtime.GOARCH
	for name, change := range map[string]func(map[string][]byte){
		"another program": func(f map[string][]byte) { f[program] = newBinary("somebody else's") },
		"another page":    func(f map[string][]byte) { f[robotPage("1.0.4")] = pageWith(t, "index.html", "somebody else's") },
		"another list": func(f map[string][]byte) {
			f[program] = newBinary("somebody else's")
			f["SHA256SUMS"] = sumsFor("1.0.4", f[program], f[robotPage("1.0.4")])
		},
		"no signature": func(f map[string][]byte) { delete(f, "SHA256SUMS.sig") },
	} {
		files := releaseFiles(t, sign, "1.0.4")
		change(files)
		u, restarts := onlineUpdater(t, newFakeGitHub(t, "v1.0.4", files))
		if err := u.applyLatest(context.Background()); err == nil {
			t.Errorf("%s: installed", name)
		}
		if got := labelAt(t, u.binLink); got != "v1" || restarts.Load() != 0 || u.Report().State != "error" {
			t.Errorf("%s: runs %q, %d restarts, %+v", name, got, restarts.Load(), u.Report())
		}
	}
}

func TestStartApplyAnswersAtOnceAndInstallsBehindIt(t *testing.T) {
	g := newFakeGitHub(t, "v1.0.4", releaseFiles(t, signWith(t), "1.0.4"))
	u, restarts := onlineUpdater(t, g)
	if err := u.StartApply(); err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(10 * time.Second)
	for restarts.Load() == 0 && time.Now().Before(end) {
		time.Sleep(20 * time.Millisecond)
	}
	if restarts.Load() != 1 || labelAt(t, u.binLink) != "build 1.0.4" {
		t.Fatalf("not installed behind the answer: restarts %d, %+v", restarts.Load(), u.Report())
	}
}

func TestTheGateIsAskedAgainRightBeforeTheSwitch(t *testing.T) {
	sign := signWith(t)
	g := newFakeGitHub(t, "v1.0.4", releaseFiles(t, sign, "1.0.4"))
	u, restarts := onlineUpdater(t, g)
	u.Gate = func() string { return "The robot is being driven." }
	err := u.applyLatest(context.Background())
	wantRefused(t, err, "being driven")
	if got := labelAt(t, u.binLink); got != "v1" || restarts.Load() != 0 {
		t.Fatalf("installed under a closed gate: %q, restarts %d", got, restarts.Load())
	}
	if st := u.Report(); st.State != "error" || st.Error == "" {
		t.Fatalf("the apps aren't told why: %+v", st)
	}
	err = u.ApplyUpload(signedUpload(t, sign, "1.0.4"))
	wantRefused(t, err, "being driven")
	if got := labelAt(t, u.binLink); got != "v1" {
		t.Fatalf("an upload installed under a closed gate: %q", got)
	}
}

func TestNoOnlineUpdatesWithoutARepository(t *testing.T) {
	u := installedUpdater(t)
	u.github = ""
	u.shown.OnlineUpdates = false
	u.RunChecks(make(chan struct{})) // returns at once without a repository
	wantRefused(t, u.StartApply(), "doesn't update online")
}

func TestAppsCheckingOftenAskGitHubOnce(t *testing.T) {
	g := newFakeGitHub(t, "v1.0.4", releaseFiles(t, signWith(t), "1.0.4"))
	u, _ := onlineUpdater(t, g)
	for i := 0; i < 5; i++ {
		u.CheckSoon(context.Background())
	}
	if n := g.answers.Load(); n != 1 {
		t.Fatalf("GitHub asked %d times, want 1", n)
	}
}

func TestAnOlderOrSameReleaseIsNotInstalled(t *testing.T) {
	g := newFakeGitHub(t, "v1", releaseFiles(t, signWith(t), "1"))
	u, restarts := onlineUpdater(t, g)
	wantRefused(t, u.applyLatest(context.Background()), "already runs")
	if restarts.Load() != 0 || labelAt(t, u.binLink) != "v1" {
		t.Fatal("the same version was installed again")
	}
}
