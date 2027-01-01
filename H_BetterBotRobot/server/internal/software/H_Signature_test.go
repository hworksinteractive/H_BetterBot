package software

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// signWith swaps the built-in release key for a fresh one for the test and returns the signer.
func signWith(t *testing.T) func([]byte) []byte {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	old := releaseKey
	releaseKey = func() (*ecdsa.PublicKey, error) { return &priv.PublicKey, nil }
	t.Cleanup(func() { releaseKey = old })
	return func(data []byte) []byte {
		digest := sha256.Sum256(data)
		sig, err := ecdsa.SignASN1(rand.Reader, priv, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		return sig
	}
}

func hexSum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func sumsFor(version string, bin, web []byte) []byte {
	return []byte(fmt.Sprintf("%s  H_BetterBotRobot-%s-linux-%s\n%s  H_BetterBotRobot-%s-web.tar.gz\n",
		hexSum(bin), version, runtime.GOARCH, hexSum(web), version))
}

// signedUpload is a release of [version] signed with the test key.
func signedUpload(t *testing.T, sign func([]byte) []byte, version string) Upload {
	bin, web := newBinary("build "+version), []byte("page "+version)
	sums := sumsFor(version, bin, web)
	return Upload{Bin: bin, Web: web, Sums: sums, Sig: sign(sums)}
}

func wantRefused(t *testing.T, err error, words string) {
	t.Helper()
	var r Refused
	if !errors.As(err, &r) {
		t.Fatalf("got %v, want a refusal", err)
	}
	if !strings.Contains(string(r), words) {
		t.Fatalf("refusal %q, want it to say %q", r, words)
	}
	if len(r) >= 200 {
		t.Fatalf("refusal is %d characters: the apps show only shorter ones as they are", len(r))
	}
}

func TestSignedReleaseIsLetIn(t *testing.T) {
	u := installedUpdater(t) // runs "v1"
	sign := signWith(t)
	v, err := u.checkSigned(signedUpload(t, sign, "1.2.0"))
	if err != nil || v != "1.2.0" {
		t.Fatalf("got %q, %v", v, err)
	}
	up := signedUpload(t, sign, "1.2.0")
	up.Web = nil // a release without a page is still the signed program
	if _, err := u.checkSigned(up); err != nil {
		t.Fatal(err)
	}
}

func TestUnsignedUploadIsRefusedUnlessTheDeveloperSettingIsOn(t *testing.T) {
	u := installedUpdater(t)
	signWith(t)
	up := Upload{Bin: newBinary("self-built"), Web: []byte("page")}
	_, err := u.checkSigned(up)
	wantRefused(t, err, "isn't signed")
	up.Sums = []byte("x")
	_, err = u.checkSigned(up) // a list without its signature counts as unsigned
	wantRefused(t, err, "isn't signed")

	u.AllowUnsigned = true
	if v, err := u.checkSigned(Upload{Bin: newBinary("self-built")}); err != nil || v != "" {
		t.Fatalf("with the setting on: got %q, %v", v, err)
	}
}

func TestDeveloperSettingStillRefusesAWrongSignature(t *testing.T) {
	u := installedUpdater(t)
	u.AllowUnsigned = true
	sign := signWith(t)
	up := signedUpload(t, sign, "1.2.0")
	up.Sig = sign([]byte("another list"))
	_, err := u.checkSigned(up)
	wantRefused(t, err, "signature doesn't match")
}

func TestChangedListOrSignatureIsRefused(t *testing.T) {
	u := installedUpdater(t)
	other, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	otherSign := func(data []byte) []byte {
		digest := sha256.Sum256(data)
		sig, _ := ecdsa.SignASN1(rand.Reader, other, digest[:])
		return sig
	}
	sign := signWith(t)
	cases := map[string]func(up *Upload){
		"one byte of the list":       func(up *Upload) { up.Sums[0] ^= 1 },
		"line endings made CRLF":     func(up *Upload) { up.Sums = bytes.ReplaceAll(up.Sums, []byte("\n"), []byte("\r\n")) },
		"signature cut":              func(up *Upload) { up.Sig = up.Sig[:len(up.Sig)-3] },
		"signature of another key":   func(up *Upload) { up.Sig = otherSign(up.Sums) },
		"a line added to the list":   func(up *Upload) { up.Sums = append(up.Sums, []byte(hexSum(up.Bin)+"  extra\n")...) },
		"signature of an older list": func(up *Upload) { up.Sig = sign(sumsFor("1.1.0", up.Bin, up.Web)) },
	}
	for name, change := range cases {
		up := signedUpload(t, sign, "1.2.0")
		change(&up)
		_, err := u.checkSigned(up)
		var r Refused
		if !errors.As(err, &r) {
			t.Errorf("%s: got %v, want a refusal", name, err)
		}
	}
}

func TestProgramOrPageNotInTheListIsRefused(t *testing.T) {
	u := installedUpdater(t)
	sign := signWith(t)

	up := signedUpload(t, sign, "1.2.0")
	up.Bin = newBinary("another program")
	_, err := u.checkSigned(up)
	wantRefused(t, err, "isn't the one the signed release lists")

	up = signedUpload(t, sign, "1.2.0")
	up.Web = []byte("another page")
	_, err = u.checkSigned(up)
	wantRefused(t, err, "page files")

	// the right hash under another machine's name is not this robot's program
	bin := newBinary("build")
	sums := []byte(hexSum(bin) + "  H_BetterBotRobot-1.2.0-linux-mips\n" + hexSum(bin) + "  othertool-linux-" + runtime.GOARCH + "\n")
	_, err = u.checkSigned(Upload{Bin: bin, Sums: sums, Sig: sign(sums)})
	wantRefused(t, err, "isn't the one the signed release lists")

	// one program listed under two versions
	sums = []byte(hexSum(bin) + "  H_BetterBotRobot-1.2.0-linux-" + runtime.GOARCH + "\n" +
		hexSum(bin) + "  H_BetterBotRobot-1.3.0-linux-" + runtime.GOARCH + "\n")
	_, err = u.checkSigned(Upload{Bin: bin, Sums: sums, Sig: sign(sums)})
	wantRefused(t, err, "two versions")
}

func TestVersionRules(t *testing.T) {
	sign := signWith(t)
	cases := []struct {
		running, signed string
		allow           bool
		refusedWith     string // "" = let in
	}{
		{"1.3.0", "1.2.0", false, "doesn't go back"},
		{"v1.3.0", "1.3.0", false, ""}, // the same version again repairs a robot
		{"1.3.0", "1.10.0", false, ""},
		{"dev", "1.0.0", false, ""}, // a self-built robot takes any release
		{"1.3.0", "1.2.0", true, ""},
		{"1.0.0", "next", false, "no version number"},
		{"1.0.0", "next", true, "no version number"},
	}
	for _, c := range cases {
		u := installedUpdater(t)
		u.shown.CurrentVersion = c.running
		u.AllowUnsigned = c.allow
		_, err := u.checkSigned(signedUpload(t, sign, c.signed))
		if c.refusedWith == "" {
			if err != nil {
				t.Errorf("%s -> %s (setting %v): %v", c.running, c.signed, c.allow, err)
			}
			continue
		}
		var r Refused
		if !errors.As(err, &r) || !strings.Contains(string(r), c.refusedWith) {
			t.Errorf("%s -> %s (setting %v): got %v, want %q", c.running, c.signed, c.allow, err, c.refusedWith)
		}
	}
}

func TestBuildThatReportsAnotherVersionIsNotSwitchedTo(t *testing.T) {
	u := installedUpdater(t)
	u.selfTest = func(string) (string, error) { return "1.9.9", nil }
	err := u.installAs(newBinary("build 1.2.0"), nil, "1.2.0")
	wantRefused(t, err, "says it is 1.9.9")
	if got := labelAt(t, u.binLink); got != "v1" {
		t.Fatalf("binLink resolves to %q, want the running v1", got)
	}
	if u.Pending() {
		t.Fatal("a marker was left for a build that wasn't switched to")
	}

	u.selfTest = func(string) (string, error) { return "v1.2.0", nil }
	if err := u.installAs(newBinary("build 1.2.0"), nil, "1.2.0"); err != nil {
		t.Fatal(err)
	}
}

func TestApplyUploadRefusesBeforeWritingAnything(t *testing.T) {
	u := installedUpdater(t)
	signWith(t)
	dir := filepath.Dir(u.binLink)
	before, _ := os.ReadDir(dir)
	err := u.ApplyUpload(Upload{Bin: newBinary("unsigned")})
	wantRefused(t, err, "isn't signed")
	after, _ := os.ReadDir(dir)
	if len(after) != len(before) {
		t.Fatalf("files before %d, after %d", len(before), len(after))
	}
	if st := u.Report(); st.State != "error" || !strings.Contains(st.Error, "isn't signed") {
		t.Fatalf("status %+v: the System page should say why", st)
	}
}

// The list in testdata was signed with the project's real key by Tools/H_SignRelease.py (openssl): this proves the key
// built into the robot and the format the tool writes go together.
func TestRealReleaseKeyVerifiesTheToolsSignature(t *testing.T) {
	sums, err := os.ReadFile(filepath.Join("testdata", "signed-release", "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	sig, err := os.ReadFile(filepath.Join("testdata", "signed-release", "SHA256SUMS.sig"))
	if err != nil {
		t.Fatal(err)
	}
	key, err := releaseKey()
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(sums)
	if !ecdsa.VerifyASN1(key, digest[:], sig) {
		t.Fatal("the built-in key doesn't verify the signed sample")
	}
	changed := append([]byte{}, sums...)
	changed[0] ^= 1
	digest = sha256.Sum256(changed)
	if ecdsa.VerifyASN1(key, digest[:], sig) {
		t.Fatal("a changed list still verifies")
	}
}
