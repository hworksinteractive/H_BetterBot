package httpapi

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/go-fuego/fuego"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/software"
)

// updateBatteryMin is the charge an update waits for: the robot must not run flat while H Better Bot restarts.
const updateBatteryMin = 20

// errOnlineUpdatesOff answers a build without our release repository (one built by hand): signed uploads only.
var errOnlineUpdatesOff = refusal("This robot's H Better Bot doesn't update online. Install updates from the Windows app.", http.StatusForbidden)

// refusal is an answer the apps show as it is.
func refusal(why string, status int) fuego.HTTPError {
	return fuego.HTTPError{Title: why, Detail: why, Status: status}
}

// updateGate says why H Better Bot must not restart into a new build now ("" = it may). An update restarts the
// program, never the robot, but that ends a drive or a passes plan and leaves the apps without the robot for a
// minute. A robot whose state doesn't come back may update: that is often what fixes it.
func updateGate(d Parts) string {
	if driving() {
		return "The robot is being driven. Stop driving first: H Better Bot restarts during the update."
	}
	if d.Update != nil && d.Update.Pending() {
		return "The last update is still being checked. Try again in a minute."
	}
	if d.Passes != nil {
		if plan, _ := d.Passes.Status(); plan != nil {
			return "A clean with several passes is under way. Update when it has finished."
		}
	}
	if d.Robot == nil {
		return ""
	}
	// Read never fails: FaultsRead says the robot's status really came back
	st, err := d.Robot.Read()
	switch {
	case err != nil || !st.FaultsRead:
		return ""
	case st.HAState == "cleaning" || st.HAState == "returning" || st.HAState == "paused":
		return "The robot is cleaning. Update when it is back on its dock."
	case !st.Docked:
		return "Put the robot on its dock first: H Better Bot restarts during the update."
	case st.Battery >= 0 && st.Battery < updateBatteryMin:
		return fmt.Sprintf("The battery is at %d%%. Let it charge to %d%% first.", st.Battery, updateBatteryMin)
	}
	return ""
}

func (rt routes) updates(api *fuego.Server) {
	up := rt.d.Update
	if up != nil {
		// the updater asks once more right before it switches, after the download
		up.Gate = func() string { return updateGate(rt.d) }
		up.BeforeRestart = StopDriving
	}
	fuego.Get(api, "/software", noBody(func() (Software, error) {
		return Software(up.Report()), nil
	}), fuego.OptionOperationID("getSoftware"))
	check := func(c fuego.ContextNoBody) (Software, error) {
		if !up.Report().OnlineUpdates {
			return Software{}, errOnlineUpdatesOff
		}
		return Software(up.CheckSoon(c.Context())), nil
	}
	// answers at once; the apps follow GET /api/software: "applying", then the new version once the robot is back, or
	// "error" with the reason
	install := noBody(func() (Software, error) {
		if !up.Report().OnlineUpdates {
			return Software{}, errOnlineUpdatesOff
		}
		if why := updateGate(rt.d); why != "" {
			return Software{}, refusal(why, http.StatusConflict)
		}
		if err := up.StartApply(); err != nil {
			return Software{}, refusal(err.Error(), http.StatusConflict)
		}
		return Software(up.Report()), nil
	})
	// From anywhere, through a relay too: the caller only says "now". What gets installed is our newest signed release,
	// fetched by the robot itself. An upload brings its own files, so that one stays at home.
	fuego.Post(api, "/software/check", check, fuego.OptionOperationID("checkSoftware"))
	fuego.Post(api, "/software/install", install, fuego.OptionOperationID("installSoftware"))
	// the names apps before 1.7.0 use, at home only as they always were
	fuego.Post(api, "/home/software/check", check, fuego.OptionOperationID("checkSoftwareAtHome"))
	fuego.Post(api, "/home/software/install", install, fuego.OptionOperationID("installSoftwareAtHome"))
	// a plain handler: a multipart upload isn't part of the typed API
	fuego.Handle(api, "/home/software/upload", http.HandlerFunc(rt.upload))
}

// uploadWithin is how long an upload and its install may take: some 30 MB over a weak Wi-Fi.
const uploadWithin = 10 * time.Minute

// maxUpload is the most an upload may bring in all (a variable for the tests).
var maxUpload int64 = 256 << 20

// upload installs a build sent from the Windows app: the form's "binary" (the program), "web" (the page's tar.gz,
// optional), "sums" and "sig" (the release's SHA256SUMS and its signature, see software.checkSigned).
func (rt routes) upload(w http.ResponseWriter, r *http.Request) {
	if rt.d.Update == nil {
		http.Error(w, "this robot takes no updates", http.StatusServiceUnavailable)
		return
	}
	// the online update's rules, before the upload is read (and again right before the switch)
	if why := updateGate(rt.d); why != "" {
		http.Error(w, why, http.StatusConflict)
		return
	}
	connection := http.NewResponseController(w)
	_ = connection.SetReadDeadline(time.Now().Add(uploadWithin))
	_ = connection.SetWriteDeadline(time.Now().Add(uploadWithin))
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	bin, err := formFile(r, "binary")
	if err != nil {
		http.Error(w, "the upload has no 'binary' file", http.StatusBadRequest)
		return
	}
	web, _ := formFile(r, "web")
	sums, _ := formFile(r, "sums")
	sig, _ := formFile(r, "sig")
	err = rt.d.Update.ApplyUpload(software.Upload{Bin: bin, Web: web, Sums: sums, Sig: sig})
	var refused software.Refused
	switch {
	case err == nil:
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	case errors.Is(err, software.ErrBusy):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.As(err, &refused):
		http.Error(w, refused.Error(), http.StatusForbidden)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func formFile(r *http.Request, name string) ([]byte, error) {
	f, _, err := r.FormFile(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}
