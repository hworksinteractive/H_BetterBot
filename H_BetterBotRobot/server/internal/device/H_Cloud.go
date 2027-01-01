package device

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
)

// The SwitchBot cloud switch. Off: the robot's cloud address points at this robot, where the localcloud package
// answers; its CA replaces the robot's trust store; SwitchBot's client certificate is parked with a stand-in in its
// place; the services that reach SwitchBot by themselves are stopped, with stand-ins for the two jobs the robot
// can't do without (H_StandIns.go). On: all of it goes back. The robot's real key lives in cert_info, so it is the
// trust store that keeps the robot off SwitchBot's servers while the cloud is off.

// cloudFiles are the robot files the switch touches (a var so the tests can point them at a copy).
var cloudFiles = struct{ CA, CertInfo, Cert, Key, Hosts, Resolv string }{
	CA:       "/etc/wlab/ca.pem",
	CertInfo: "/data/bind/certs/cert_info", // written at binding: names the robot's own cloud address
	Cert:     "/data/bind/certs/certificate.pem.crt",
	Key:      "/data/bind/certs/private.key", // not on every robot: the stand-in key then goes in new
	Hosts:    "/etc/hosts",
	Resolv:   "/etc/resolv.conf", // a symlink to systemd-resolved's file
}

// The names our copies and our hosts line carry while the cloud is off; On looks for exactly these.
const (
	backupSuffix = ".hbb-backup"
	parkedSuffix = ".hbb-disabled"
	hostsMarker  = "# hbetterbot-localcloud"
)

// control_center reads resolv.conf itself rather than through nsswitch, so the hosts line alone doesn't reach it;
// systemd-resolved's stub answers from /etc/hosts and needs no port of ours.
var resolvedStub = []byte("nameserver 127.0.0.53\n")

// cloudUnits reach SwitchBot by themselves, apart from control_center's cloud session. Disable and enable only,
// never mask: their unit files are in the overlay's lower layer, and unmasking would leave a whiteout that hides the
// unit for good. The always-running ones start again with the cloud; frpc (remote access, idle until SwitchBot asks
// for it) waits for the next boot.
var cloudUnits = []struct {
	name       string
	startAgain bool
}{
	{"debug_log_push.service", true},
	{"frpc.service", false},
	{"update-robotic.service", true}, // the only reader of the OTA request FIFOs
	{"upload-recorder.service", true},
	{"upload_image.service", true},
}

// control_center keeps the trust store and the cloud address it read at start: a switch takes effect at its restart.
const appUnit = "app.service"

// cloudStep marks each step of a switch; the tests stop a switch there.
var cloudStep = func(string) {}

// localCloud is where the stand-in keeps the CA the robot must trust and the credential the robot shows it.
type localCloud struct{ CA, Cert, Key string }

// UseLocalCloud tells the switch the stand-in is running. Without it the cloud can't be turned off: the robot
// would not clean. forget drops the settings it keeps for the robot: see cloudOff.
func (s *System) UseLocalCloud(ca, cert, key string, forget func() error) {
	s.cloudMu.Lock()
	defer s.cloudMu.Unlock()
	s.local, s.forget = localCloud{ca, cert, key}, forget
}

// CloudState is the cloud switch and what the robot says about its SwitchBot link.
type CloudState struct {
	Enabled   bool `json:"enabled"`
	Connected bool `json:"connected"`
	Bound     bool `json:"bound"`
}

// cloudOn and switchedOff read the switch from the files alone, so it is known at start before control_center answers.
// Neither is true on a robot that was never bound: it has no certificate, and SwitchBot's services run on it.
func cloudOn() bool     { return exists(cloudFiles.Cert) && !switchedOff() }
func switchedOff() bool { return exists(cloudFiles.Cert + parkedSuffix) }

func (s *System) Cloud() CloudState {
	says := func(query string) bool { // false too when the robot doesn't answer
		reply, err := s.robot.Command(query)
		return err == nil && strings.HasPrefix(strings.TrimSpace(reply), "true")
	}
	return CloudState{
		Enabled:   cloudOn(),
		Connected: says("/cc/iot/cloud_conn/is_connect"),
		Bound:     says("/cc/iot/cloud_conn/is_bind"),
	}
}

// CloudOff says whether the robot listens to the local cloud instead of SwitchBot's.
func (s *System) CloudOff() bool { return switchedOff() }

func (s *System) SetCloudEnabled(on bool) error {
	s.cloudMu.Lock()
	defer s.cloudMu.Unlock()
	if on {
		return s.cloudBack()
	}
	return s.cloudOff()
}

// RenewCloudOff turns the cloud off once more when the local cloud had to make new certificates (its files were lost)
// while the cloud is off: the robot still trusts the old ones and can't clean without its cloud.
func (s *System) RenewCloudOff() error {
	s.cloudMu.Lock()
	defer s.cloudMu.Unlock()
	if !switchedOff() {
		return nil
	}
	local, err := s.local.read()
	if err != nil {
		return err
	}
	same := true
	for path, ours := range map[string][]byte{cloudFiles.CA: local.ca, cloudFiles.Cert: local.cert, cloudFiles.Key: local.key} {
		there, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err // unknown, and a guess would restart the robot's own app at every start of ours
		}
		same = same && bytes.Equal(there, ours)
	}
	if same {
		return nil
	}
	s.lg.Info("the local cloud has new certificates, handing them to the robot")
	return s.cloudOff()
}

// Refused is a cloud off that changed nothing: every file is back and the SwitchBot cloud stays on.
type Refused struct{ Err error }

func (r Refused) Error() string { return r.Err.Error() }
func (r Refused) Unwrap() error { return r.Err }

// cloudOff checks everything it needs first, then changes the files; a file step that fails puts them back, and
// as control_center reads them only at its restart, it never saw the half. The stand-ins take over before the
// services stop, so the FIFOs always have a reader, and control_center restarts last, with everything in place.
func (s *System) cloudOff() error {
	if s.local == (localCloud{}) {
		return Refused{errors.New("the local cloud isn't running, and without it the robot can't clean: the SwitchBot cloud stays on")}
	}
	local, err := s.local.read()
	if err != nil {
		return Refused{err}
	}
	endpoint, err := cloudEndpoint(cloudFiles.CertInfo)
	if err != nil {
		return Refused{err}
	}
	if !switchedOff() {
		// Changed in the SwitchBot app since: the stand-in would send the robot its old values again.
		if err := s.forget(); err != nil {
			return Refused{err}
		}
	}
	if err := wire(endpoint, local); err != nil {
		if back := unwire(local); back != nil {
			s.lg.Error("cloud off failed and not every file went back", "err", back)
		}
		return Refused{fmt.Errorf("the SwitchBot cloud stays on: %w", err)}
	}
	if err := s.fifos.start(); err != nil {
		s.fifos.stop()
		if back := unwire(local); back != nil {
			s.lg.Error("cloud off failed and not every file went back", "err", back)
		}
		return Refused{fmt.Errorf("the SwitchBot cloud stays on: %w", err)}
	}
	s.bags.start()
	cloudStep("stand-ins")
	var errs []error
	for _, u := range cloudUnits {
		if err := runCmd("sudo", "systemctl", "disable", "--now", u.name); err != nil {
			errs = append(errs, err)
		}
	}
	cloudStep("units")
	if err := runCmd("sudo", "systemctl", "restart", appUnit); err != nil {
		errs = append(errs, err)
	}
	s.lg.Info("SwitchBot cloud off", "problems", len(errs))
	if len(errs) > 0 {
		return fmt.Errorf("the SwitchBot cloud is off, but: %w", errors.Join(errs...))
	}
	return nil
}

// cloudBack runs every step even when one fails: getting the robot back to SwitchBot matters more than stopping
// at the first problem.
func (s *System) cloudBack() error {
	local, _ := s.local.read() // missing: our files are still known by their certificate names
	errs := []error{unwire(local)}
	s.fifos.stop()
	s.bags.stop()
	cloudStep("stand-ins released")
	for _, u := range cloudUnits {
		args := []string{"systemctl", "enable", u.name}
		if u.startAgain {
			args = []string{"systemctl", "enable", "--now", u.name}
		}
		errs = append(errs, runCmd("sudo", args...))
	}
	cloudStep("units back")
	errs = append(errs, runCmd("sudo", "systemctl", "restart", appUnit))
	err := errors.Join(errs...)
	s.lg.Info("SwitchBot cloud on", "err", err)
	if err != nil {
		return fmt.Errorf("the SwitchBot cloud is back, but: %w", err)
	}
	return nil
}
