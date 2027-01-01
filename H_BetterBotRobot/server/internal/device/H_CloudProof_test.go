//go:build linux

package device

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The cloud switch proof runs the real switch on a copy of a robot's layout: an S20's (a certificate and a key
// file in /data/bind/certs, modes as read on it) and one without the key file, where SwitchBot keeps the key only in
// cert_info. resolv.conf is a symlink into systemd-resolved's folder. sudo runs the real tee / cp / mv / chmod / rm
// on that copy; systemctl and resolvectl only write down what they were asked. HBB_FAIL makes any command whose line
// contains it fail. A child process (TestCloudChild) is stopped at each step to stand in for a power cut.

const (
	vendorCA = "-----BEGIN CERTIFICATE-----\nSwitchBot's CA list\n-----END CERTIFICATE-----\n"
	certInfo = `{"resultCode":100,"message":"ok","data":{"clientID":"x","cert":{"CertificatePem":"p","CertificateKey":"k"},` +
		`"mqtt":{"address":"a1b2c3-ats.iot.eu-central-1.amazonaws.com","port":8883}}}`
)

// pemSet is a CA and a credential it signed.
type pemSet struct{ ca, cert, key string }

// Real certificates, made once: the local cloud's (twice, as after its files were lost) and SwitchBot's credential.
var testPEMs = sync.OnceValue(func() (sets struct{ local, newLocal, vendor pemSet }) {
	newSet := func(caName, name string) pemSet {
		caKey, _ := rsa.GenerateKey(rand.Reader, 2048)
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: caName}, NotAfter: time.Now().Add(time.Hour),
			IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
		caDER, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &caKey.PublicKey, caKey)
		ca, _ := x509.ParseCertificate(caDER)
		key, _ := rsa.GenerateKey(rand.Reader, 2048)
		der, _ := x509.CreateCertificate(rand.Reader, &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: name},
			NotAfter: time.Now().Add(time.Hour)}, ca, &key.PublicKey, caKey)
		enc := func(kind string, b []byte) string {
			return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: b}))
		}
		return pemSet{enc("CERTIFICATE", caDER), enc("CERTIFICATE", der), enc("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key))}
	}
	sets.local = newSet("H Better Bot local cloud", "H Better Bot local device")
	sets.newLocal = newSet("H Better Bot local cloud", "H Better Bot local device")
	sets.vendor = newSet("Amazon Root CA 1", "x")
	return
})

var offSteps = []string{"ca backup", "ca", "park", "stand-in key", "stand-in credential", "hosts", "resolv backup", "resolv", "flush", "stand-ins", "units"}
var onSteps = []string{"ca back", "credential back", "hosts back", "resolv back", "flush back", "stand-ins released", "units back"}

type cloudProof struct {
	t     *testing.T
	root  string
	local localCloud
	start map[string]string

	forgot      int // how often the stand-in was told to drop its settings
	forgetFails error
}

// pointAt aims the switch at a tree (also in the child process).
func pointAt(root string) {
	cloudFiles.CA = filepath.Join(root, "etc/wlab/ca.pem")
	cloudFiles.CertInfo = filepath.Join(root, "data/bind/certs/cert_info")
	cloudFiles.Cert = filepath.Join(root, "data/bind/certs/certificate.pem.crt")
	cloudFiles.Key = filepath.Join(root, "data/bind/certs/private.key")
	cloudFiles.Hosts = filepath.Join(root, "etc/hosts")
	cloudFiles.Resolv = filepath.Join(root, "etc/resolv.conf")
	otaFIFOs = []string{filepath.Join(root, "data/upgrade/upgrade_request")}
	bagDir = filepath.Join(root, "data/cache/recorder/archive")
}

func localAt(root string) localCloud {
	dir := filepath.Join(root, "..", "local")
	return localCloud{filepath.Join(dir, "ca.pem"), filepath.Join(dir, "client.pem"), filepath.Join(dir, "client.key")}
}

func newCloudProof(t *testing.T, withKey bool) *cloudProof {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "robot")
	bin := filepath.Join(base, "bin")
	log := filepath.Join(base, "commands.log")
	for _, d := range []string{bin, "etc/wlab", "run/systemd/resolve", "data/bind/certs", "data/upgrade", "data/cache/recorder/archive", "../local"} {
		if !filepath.IsAbs(d) {
			d = filepath.Join(root, d)
		}
		os.MkdirAll(d, 0o755)
	}
	files := map[string]struct {
		body string
		mode os.FileMode
	}{
		"etc/hosts":                            {"127.0.0.1\tlocalhost\n::1\tlocalhost ip6-localhost\n", 0o644},
		"etc/wlab/ca.pem":                      {vendorCA, 0o644},
		"run/systemd/resolve/resolv.conf":      {"nameserver 192.168.1.1\nsearch lan\n", 0o644},
		"data/bind/certs/cert_info":            {certInfo, 0o644},
		"data/bind/certs/certificate.pem.crt":  {testPEMs().vendor.cert, 0o600},
		"../local/ca.pem":                      {testPEMs().local.ca, 0o644},
		"../local/client.pem":                  {testPEMs().local.cert, 0o644},
		"../local/client.key":                  {testPEMs().local.key, 0o600},
		"data/cache/recorder/archive/keep.zip": {"", 0o644},
	}
	if withKey {
		files["data/bind/certs/private.key"] = struct {
			body string
			mode os.FileMode
		}{testPEMs().vendor.key, 0o600}
	}
	for name, f := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(f.body), f.mode); err != nil {
			t.Fatal(err)
		}
		os.Chmod(filepath.Join(root, name), f.mode)
	}
	os.Symlink("../run/systemd/resolve/resolv.conf", filepath.Join(root, "etc/resolv.conf"))
	if err := syscall.Mkfifo(filepath.Join(root, "data/upgrade/upgrade_request"), 0o660); err != nil {
		t.Fatal(err)
	}
	fail := `[ -n "$HBB_FAIL" ] && case "$0 $*" in *"$HBB_FAIL"*) echo "refused: $0 $*" >&2; exit 1;; esac` + "\n"
	for name, body := range map[string]string{
		"sudo":       "#!/bin/sh\n" + fail + "exec \"$@\"\n",
		"systemctl":  "#!/bin/sh\nset -- \"$@\"; " + fail + "echo \"systemctl $*\" >> \"$HBB_LOG\"\n",
		"resolvectl": "#!/bin/sh\n" + fail + "echo \"resolvectl $*\" >> \"$HBB_LOG\"\n",
	} {
		os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("HBB_LOG", log)
	t.Setenv("HBB_TREE", root)

	saved := cloudFiles
	savedFIFOs, savedBags, savedStep := otaFIFOs, bagDir, cloudStep
	t.Cleanup(func() { cloudFiles, otaFIFOs, bagDir, cloudStep = saved, savedFIFOs, savedBags, savedStep })
	pointAt(root)
	p := &cloudProof{t: t, root: root, local: localAt(root)}
	p.start = p.tree()
	return p
}

// newLocalCloud gives the local cloud a new CA and credential, as when it finds its own files lost.
func (p *cloudProof) newLocalCloud() {
	n := testPEMs().newLocal
	for path, body := range map[string]string{p.local.CA: n.ca, p.local.Cert: n.cert, p.local.Key: n.key} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			p.t.Fatal(err)
		}
	}
}

func (p *cloudProof) system() *System {
	s := New(nil, nil)
	s.UseLocalCloud(p.local.CA, p.local.Cert, p.local.Key, func() error { p.forgot++; return p.forgetFails })
	p.t.Cleanup(func() { s.fifos.stop(); s.bags.stop() })
	return s
}

// tree describes every entry of the robot copy: kind, mode and content, a symlink's target.
func (p *cloudProof) tree() map[string]string {
	out := map[string]string{}
	filepath.WalkDir(p.root, func(path string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(p.root, path)
		info, _ := os.Lstat(path)
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			target, _ := os.Readlink(path)
			out[rel] = "link -> " + target
		case info.Mode()&fs.ModeNamedPipe != 0:
			out[rel] = "fifo"
		case info.IsDir():
			out[rel] = fmt.Sprintf("dir %o", info.Mode().Perm())
		default:
			body, _ := os.ReadFile(path)
			out[rel] = fmt.Sprintf("file %o %q", info.Mode().Perm(), body)
		}
		return nil
	})
	return out
}

func (p *cloudProof) differences(want map[string]string) string {
	got := p.tree()
	var diff []string
	for k, v := range want {
		if got[k] != v {
			diff = append(diff, fmt.Sprintf("  %s: %s, want %s", k, got[k], v))
		}
	}
	for k, v := range got {
		if _, ok := want[k]; !ok {
			diff = append(diff, fmt.Sprintf("  %s: %s, not there at the start", k, v))
		}
	}
	sort.Strings(diff)
	return strings.Join(diff, "\n")
}

func (p *cloudProof) isStart(what string) {
	p.t.Helper()
	if d := p.differences(p.start); d != "" {
		p.t.Errorf("%s: not the robot as it was:\n%s", what, d)
	}
}

func (p *cloudProof) commands() string {
	b, _ := os.ReadFile(os.Getenv("HBB_LOG"))
	os.Remove(os.Getenv("HBB_LOG"))
	return string(b)
}

func (p *cloudProof) file(rel string) string {
	b, _ := os.ReadFile(filepath.Join(p.root, rel))
	return string(b)
}

// Off, then on, on an S20's layout and on one with a key file: off leaves the robot pointed at the stand-in
// with SwitchBot's files kept aside, on gives back the very same tree, and the services go off and come back.
func TestCloudOffAndOnGiveTheRobotBack(t *testing.T) {
	for _, withKey := range []bool{false, true} {
		t.Run(fmt.Sprintf("key file %v", withKey), func(t *testing.T) {
			p := newCloudProof(t, withKey)
			s := p.system()
			if !cloudOn() {
				t.Fatal("the start reads as off")
			}
			if err := s.SetCloudEnabled(false); err != nil {
				t.Fatal(err)
			}
			local, _ := p.local.read()
			if cloudOn() || p.file("etc/wlab/ca.pem") != string(local.ca) || p.file("etc/wlab/ca.pem.hbb-backup") != vendorCA ||
				p.file("data/bind/certs/certificate.pem.crt") != string(local.cert) || p.file("data/bind/certs/certificate.pem.crt.hbb-disabled") != testPEMs().vendor.cert ||
				p.file("data/bind/certs/private.key") != string(local.key) || p.file("etc/resolv.conf") != string(resolvedStub) ||
				!strings.HasSuffix(p.file("etc/hosts"), "localhost ip6-localhost\n127.0.0.1 a1b2c3-ats.iot.eu-central-1.amazonaws.com # hbetterbot-localcloud\n") {
				t.Fatalf("off is not wired as it should be:\n%s", p.differences(p.start))
			}
			if l, _ := os.Readlink(filepath.Join(p.root, "etc/resolv.conf.hbb-backup")); l != "../run/systemd/resolve/resolv.conf" {
				t.Errorf("resolv.conf's symlink was not kept: %q", l)
			}
			if !writes(otaFIFOs[0]) {
				t.Error("the OTA FIFO has no reader with the cloud off")
			}
			want := "resolvectl flush-caches\n"
			for _, u := range cloudUnits {
				want += "systemctl disable --now " + u.name + "\n"
			}
			if got := p.commands(); got != want+"systemctl restart app.service\n" {
				t.Errorf("off ran:\n%s", got)
			}
			if err := s.SetCloudEnabled(false); err != nil {
				t.Fatalf("off twice: %v", err)
			}
			p.commands()

			if err := s.SetCloudEnabled(true); err != nil {
				t.Fatal(err)
			}
			p.isStart("after on")
			if !cloudOn() || writes(otaFIFOs[0]) {
				t.Error("on: the switch reads off, or the FIFO is still held (update-robotic is its reader again)")
			}
			want = "resolvectl flush-caches\n"
			for _, u := range cloudUnits {
				if u.startAgain {
					want += "systemctl enable --now " + u.name + "\n"
				} else {
					want += "systemctl enable " + u.name + "\n"
				}
			}
			if got := p.commands(); got != want+"systemctl restart app.service\n" {
				t.Errorf("on ran:\n%s", got)
			}
		})
	}
}

// A file step that fails puts every file back and stops: no service is touched, control_center isn't restarted.
func TestAFailedCloudOffChangesNothing(t *testing.T) {
	// numbered, not named: a test's temp folder carries its name, and a name in every path would fail the first command
	for i, fail := range []string{"ca.pem.hbb-new", "etc/hosts.hbb-new", "resolv.conf.hbb-backup", "resolv.conf.hbb-new", "resolvectl"} {
		t.Run(fmt.Sprintf("step %d", i+1), func(t *testing.T) {
			p := newCloudProof(t, false)
			s := p.system()
			t.Setenv("HBB_FAIL", fail)
			if err := s.SetCloudEnabled(false); err == nil || !strings.Contains(err.Error(), "stays on") || !strings.Contains(err.Error(), fail) {
				t.Fatalf("off with %s failing: %v", fail, err)
			}
			t.Setenv("HBB_FAIL", "")
			p.isStart("after the failed off")
			if got := p.commands(); strings.Contains(got, "systemctl") {
				t.Errorf("a failed off touched the services:\n%s", got)
			}
		})
	}
	t.Run("a FIFO that can't be held", func(t *testing.T) {
		p := newCloudProof(t, true)
		saved := openFIFO
		openFIFO = func(string, int, os.FileMode) (*os.File, error) { return nil, os.ErrPermission }
		t.Cleanup(func() { openFIFO = saved })
		if err := p.system().SetCloudEnabled(false); err == nil || !strings.Contains(err.Error(), "stays on") {
			t.Fatalf("off with the OTA FIFO not held: %v", err)
		}
		p.isStart("after the refused off")
		if got := p.commands(); strings.Contains(got, "systemctl") {
			t.Errorf("update-robotic was stopped with nobody reading its FIFO:\n%s", got)
		}
	})
	p := newCloudProof(t, false)
	s := New(nil, nil)
	if err := s.SetCloudEnabled(false); err == nil {
		t.Error("off without the local cloud running")
	}
	p.isStart("off refused without the local cloud")
	if err := os.WriteFile(cloudFiles.CertInfo, []byte(`{"data":{"mqtt":{"address":"evil.example\n10.0.0.1 x"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p.start = p.tree()
	if err := p.system().SetCloudEnabled(false); err == nil || !strings.Contains(err.Error(), "not a host name") {
		t.Errorf("an address that isn't a host name: %v", err)
	}
	p.isStart("off refused for a bad address")
}

// Settings changed here the last time are old once the cloud was on in between, and still count while it is off.
func TestOldSettingsAreForgottenWhenTheCloudGoesOff(t *testing.T) {
	p := newCloudProof(t, true)
	s := p.system()
	count := func(when string, want int) {
		t.Helper()
		if p.forgot != want {
			t.Fatalf("%s: forgotten %d times, want %d", when, p.forgot, want)
		}
	}
	turn := func(on bool) {
		t.Helper()
		if err := s.SetCloudEnabled(on); err != nil {
			t.Fatal(err)
		}
	}
	turn(false)
	count("off", 1)
	turn(false)
	count("off again", 1)
	p.newLocalCloud()
	if err := s.RenewCloudOff(); err != nil {
		t.Fatal(err)
	}
	count("new certificates while off", 1)
	turn(true)
	count("on", 1)
	turn(false)
	count("off after on", 2)
	turn(true)

	p.commands()
	p.forgetFails = os.ErrPermission
	if err := s.SetCloudEnabled(false); !errors.As(err, new(Refused)) {
		t.Errorf("off with the old settings still there: %v", err)
	}
	p.isStart("after the refused off")
	if got := p.commands(); got != "" {
		t.Errorf("the refused off touched the robot:\n%s", got)
	}
}

// A switch can stop at any point (a power cut, a crash). One press of on afterwards must give the robot back; so
// must off pressed again first, for a stopped off, on both layouts.
func TestCloudSwitchStoppedAtEveryStep(t *testing.T) {
	self, _ := os.Executable()
	for _, c := range []struct {
		off   bool
		steps []string
	}{{true, offSteps}, {false, onSteps}} {
		for _, step := range c.steps {
			for _, again := range []bool{false, true} {
				for _, withKey := range []bool{false, true} {
					if again && !c.off {
						continue
					}
					t.Run(fmt.Sprintf("off %v at %s, off again %v, key file %v", c.off, step, again, withKey), func(t *testing.T) {
						p := newCloudProof(t, withKey)
						if !c.off {
							if err := p.system().SetCloudEnabled(false); err != nil {
								t.Fatal(err)
							}
						}
						cmd := exec.Command(self, "-test.run=^TestCloudChild$")
						cmd.Env = append(os.Environ(), "HBB_CLOUD_CHILD=1", "HBB_CLOUD_DIE_AT="+step, fmt.Sprintf("HBB_CLOUD_OFF=%v", c.off))
						out, err := cmd.CombinedOutput()
						if code := cmd.ProcessState.ExitCode(); code != 7 {
							t.Fatalf("the child did not stop at %s (exit %d, %v):\n%s", step, code, err, out)
						}
						if again {
							if err := p.system().SetCloudEnabled(false); err != nil {
								t.Fatalf("off again after the stop: %v", err)
							}
							p.keptAside(withKey)
						}
						if err := p.system().SetCloudEnabled(true); err != nil {
							t.Fatalf("on after the stop: %v", err)
						}
						p.isStart("on after a stop at " + step)
					})
				}
			}
		}
	}
}

// The local cloud makes a new CA and credential while the cloud is off. Off pressed again wires the new ones and
// keeps SwitchBot's files aside, also after an off again cut off between the new key and its certificate; on,
// straight away or after that, gives the robot back with no stand-in left.
func TestANewLocalCloudWhileOff(t *testing.T) {
	self, _ := os.Executable()
	for _, again := range []string{"", "off again", "cut off at the new key, off again", "next start", "cut off at the new key, next start"} {
		for _, withKey := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, key file %v", again, withKey), func(t *testing.T) {
				p := newCloudProof(t, withKey)
				if err := p.system().SetCloudEnabled(false); err != nil {
					t.Fatal(err)
				}
				p.newLocalCloud()
				if strings.HasPrefix(again, "cut off") {
					cmd := exec.Command(self, "-test.run=^TestCloudChild$")
					cmd.Env = append(os.Environ(), "HBB_CLOUD_CHILD=1", "HBB_CLOUD_DIE_AT=stand-in key", "HBB_CLOUD_OFF=true")
					if out, _ := cmd.CombinedOutput(); cmd.ProcessState.ExitCode() != 7 {
						t.Fatalf("the child did not stop at the new key:\n%s", out)
					}
				}
				if again != "" {
					turnOff := func() error { return p.system().SetCloudEnabled(false) }
					if strings.HasSuffix(again, "next start") {
						next := p.system()
						next.SyncStandIns()
						turnOff = next.RenewCloudOff
					}
					if err := turnOff(); err != nil {
						t.Fatal(err)
					}
					p.commands()
					next := p.system()
					next.SyncStandIns() // as at every start of the program
					if err := next.RenewCloudOff(); err != nil || p.commands() != "" {
						t.Error("a start with the right certificates touched the robot", err)
					}
					n := testPEMs().newLocal
					if p.file("etc/wlab/ca.pem") != n.ca || p.file("data/bind/certs/certificate.pem.crt") != n.cert || p.file("data/bind/certs/private.key") != n.key {
						t.Error("off again did not wire the new CA and credential")
					}
					p.keptAside(withKey)
				}
				if err := p.system().SetCloudEnabled(true); err != nil {
					t.Fatal(err)
				}
				p.isStart("on after a new local cloud")
			})
		}
	}
}

// A file that can't be read says nothing about the certificates: the robot's own app must not restart for it.
func TestRenewCloudOffLeavesTheRobotAloneWhenAFileCantBeRead(t *testing.T) {
	p := newCloudProof(t, true)
	s := p.system()
	if err := s.SetCloudEnabled(false); err != nil {
		t.Fatal(err)
	}
	p.commands()
	if err := os.Remove(cloudFiles.CA); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cloudFiles.CA, 0o755); err != nil { // there, and no file to read
		t.Fatal(err)
	}
	if err := s.RenewCloudOff(); err == nil {
		t.Error("an unreadable file went unnoticed")
	}
	if got := p.commands(); got != "" {
		t.Errorf("the robot was touched:\n%s", got)
	}
}

// keptAside checks SwitchBot's own files are where off puts them, untouched.
func (p *cloudProof) keptAside(withKey bool) {
	p.t.Helper()
	key, keyThere := p.file("data/bind/certs/private.key.hbb-disabled"), exists(filepath.Join(p.root, "data/bind/certs/private.key.hbb-disabled"))
	if p.file("etc/wlab/ca.pem.hbb-backup") != vendorCA || p.file("data/bind/certs/certificate.pem.crt.hbb-disabled") != testPEMs().vendor.cert ||
		keyThere != withKey || withKey && key != testPEMs().vendor.key {
		p.t.Errorf("SwitchBot's files are not kept aside as they were:\n%s", p.differences(p.start))
	}
}

func TestCloudChild(t *testing.T) {
	if os.Getenv("HBB_CLOUD_CHILD") == "" {
		t.Skip("helper process for the cloud switch proof")
	}
	root := os.Getenv("HBB_TREE")
	pointAt(root)
	die := os.Getenv("HBB_CLOUD_DIE_AT")
	cloudStep = func(name string) {
		if name == die {
			os.Exit(7)
		}
	}
	s := New(nil, nil)
	l := localAt(root)
	s.UseLocalCloud(l.CA, l.Cert, l.Key, func() error { return nil })
	s.SetCloudEnabled(os.Getenv("HBB_CLOUD_OFF") != "true")
	os.Exit(0)
}
