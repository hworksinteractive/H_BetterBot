// Package software installs new builds of the robot program: one uploaded from the Windows app (ApplyUpload) or, when
// the build knows our repository, the latest GitHub release (Apply). A release carries
// H_BetterBotRobot-<version>-linux-<arch> (the program), H_BetterBotRobot-<version>-web.tar.gz (the page),
// SHA256SUMS and its signature SHA256SUMS.sig (H_Signature.go). A new build goes into the other slot, proves it
// starts, and only then takes over (H_Slots.go).
package software

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Report is what the apps show of updates.
type Report struct {
	CurrentVersion  string    `json:"current_version"`
	LatestVersion   string    `json:"latest_version"`
	UpdateAvailable bool      `json:"update_available"`
	State           string    `json:"state"` // idle | applying | error (the last install failed, Error says why)
	Error           string    `json:"error,omitempty"`
	CheckedAt       time.Time `json:"last_checked"` // the last check that reached the releases
	// OnlineUpdates: this build knows our release repository, so it checks and installs by itself. Without it only
	// signed uploads go in.
	OnlineUpdates bool `json:"online_updates"`
	// CheckError: the last check got no answer (no internet, GitHub down). The answer before it still stands.
	CheckError string `json:"check_error,omitempty"`
	// ReleaseURL is the GitHub page of LatestVersion, with its notes.
	ReleaseURL string `json:"release_url,omitempty"`
}

// ErrBusy: an install is running already (both apps can press Update, and an upload can come in meanwhile).
var ErrBusy = Refused("An update is already being installed. Wait a minute, then look again.")

const (
	firstCheckAfter = 2 * time.Minute
	checkEvery      = 24 * time.Hour
	checkReuse      = 10 * time.Minute // GitHub answers 60 questions an hour per address without a login
	applyFor        = 10 * time.Minute
	noAnswer        = "The robot couldn't reach GitHub to look for updates."
)

// Installer checks for and installs new builds, one install at a time.
type Installer struct {
	github  string // our releases on GitHub, "owner/name"; "" = no online updates
	apiBase string // GitHub's API; tests point it at their own server
	binLink string // hbetterbot, the link the boot loop starts (a plain file until the first install)
	pageDir string // the installer's shared page; each slot keeps its own beside it
	log     *slog.Logger
	client  *http.Client // without a time limit of its own: each request's context has one

	// ConfigPath goes to the new build's -selftest. ServingWeb is the page in use, copied into the new slot when an
	// upload brings no page of its own.
	ConfigPath string
	ServingWeb string
	// AllowUnsigned (hbetterbot.json allowUnsignedUpdates, for people who build the program themselves) installs builds
	// without a signature, and older versions. A signature that is there must still be right.
	AllowUnsigned bool
	// Gate, set by the web API, says why the robot must not restart into a new build now ("" = it may). It is asked
	// again right before the switch: a download can take a while.
	Gate func() string
	// BeforeRestart, set by the web API, ends what must not be cut off by the restart (a drive).
	BeforeRestart func()

	// selfTest runs a new build before anything points at it and returns its version; restart starts the new build.
	// Tests swap both: their builds aren't real programs.
	selfTest func(path string) (string, error)
	restart  func()

	mu      sync.Mutex
	shown   Report
	lastTry time.Time
}

// New is an updater for the program at program whose running version is version, with its page in page. repo ""
// = signed uploads only.
func New(repo, version, program, page string, log *slog.Logger) *Installer {
	u := &Installer{
		github:  repo,
		apiBase: "https://api.github.com",
		binLink: program,
		pageDir: page,
		log:     log,
		client:  &http.Client{},
		shown:   Report{CurrentVersion: version, State: "idle", OnlineUpdates: repo != ""},
	}
	u.selfTest = u.runSelfTest
	u.restart = u.reexec
	return u
}

// Report is the update state as the apps see it now.
func (u *Installer) Report() Report {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.shown
}

// edit changes the shown state under the lock.
func (u *Installer) edit(change func(*Report)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	change(&u.shown)
}

// Pending says an update hasn't proved itself yet: the boot loop goes back to the previous build if this one exits.
func (u *Installer) Pending() bool { return exists(u.markerPath()) }

// StartApply starts installing the latest release and returns at once. The robot restarts into it at the end, which
// would cut an answer short, so the apps follow Report instead.
func (u *Installer) StartApply() error {
	if u.github == "" {
		return Refused("This robot's H Better Bot doesn't update online. Install the update from the Windows app.")
	}
	if err := u.begin(); err != nil {
		return err
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), applyFor)
		defer cancel()
		_ = u.apply(ctx)
	}()
	return nil
}

// ApplyUpload installs a build sent from the Windows app once checkSigned lets it in. A Refused error is the
// robot's own decision, for the user to read; after any error the robot keeps the build it runs.
func (u *Installer) ApplyUpload(up Upload) error {
	if err := u.begin(); err != nil {
		return err
	}
	return u.installSigned(up)
}

// installSigned is the end every install shares: the signature, the gate once more, the slot, the restart.
func (u *Installer) installSigned(up Upload) error {
	version, err := u.checkSigned(up)
	if err == nil {
		err = u.gate()
	}
	if err == nil {
		err = u.installAs(up.Bin, up.Web, version)
	}
	if err != nil {
		return u.giveUp(err)
	}
	// State stays "applying" until the process is replaced: the apps tell a good install from a rollback only by the
	// version the restarted program reports
	u.log.Info("update installed, restarting", "version", version)
	if u.BeforeRestart != nil {
		u.BeforeRestart()
	}
	u.restart()
	return nil
}

// begin takes the one install at a time. ErrBusy while another runs, whose state stays as it is.
func (u *Installer) begin() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.shown.State == "applying" {
		return ErrBusy
	}
	u.shown.State, u.shown.Error = "applying", ""
	return nil
}

func (u *Installer) gate() error {
	if u.Gate != nil {
		if why := u.Gate(); why != "" {
			return Refused(why)
		}
	}
	return nil
}

// giveUp ends an install with err, for the apps to show.
func (u *Installer) giveUp(err error) error {
	u.edit(func(s *Report) { s.State, s.Error = "error", err.Error() })
	u.log.Error("install stopped", "err", err)
	return err
}

// Newer says whether version a is newer than b, number by number ("v1.10.0" is newer than "1.9.2"). A version that
// isn't numbers is never newer.
func Newer(a, b string) bool {
	na, nb := versionNumbers(a), versionNumbers(b)
	if na == nil {
		return false
	}
	for i := range max(len(na), len(nb)) {
		x, y := at(na, i), at(nb, i)
		if x != y {
			return x > y
		}
	}
	return false
}

func at(n []int, i int) int {
	if i < len(n) {
		return n[i]
	}
	return 0
}

// versionNumbers is "v1.2.3-rc1" as [1 2 3]; nil when a part isn't a number.
func versionNumbers(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if end := strings.IndexAny(v, "-+ "); end >= 0 {
		v = v[:end]
	}
	var out []int
	for part := range strings.SplitSeq(v, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}
