package software

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"strings"
)

// A release is signed: SHA256SUMS lists every release file by name and SHA256SUMS.sig is the project's ECDSA P-256
// signature over those exact bytes (Tools/H_SignRelease.py). The robot installs a program only when the list verifies
// with the key built in here and names that very program, so a stolen password alone can't put another one on it.

//go:embed H_ReleaseSigning.pub.pem
var releaseKeyPEM []byte

// releaseKey is a variable so tests can sign with a key of their own.
var releaseKey = func() (*ecdsa.PublicKey, error) {
	block, _ := pem.Decode(releaseKeyPEM)
	if block == nil {
		return nil, errors.New("the release key is missing from this build")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("the release key in this build can't be read: %w", err)
	}
	ec, ok := key.(*ecdsa.PublicKey)
	if !ok {
		return nil, errors.New("the release key in this build is not an ECDSA key")
	}
	return ec, nil
}

// Upload is what an update brings: the program, its page (may be empty) and the signed list with its signature.
type Upload struct {
	Bin, Web  []byte
	Sums, Sig []byte
}

// Refused is an update the robot won't install. The text is one sentence for the owner (the apps show it as it is).
type Refused string

func (r Refused) Error() string { return string(r) }

// robotProgram matches the program's name in a release: H_BetterBotRobot-<version>-linux-<arch>.
var robotProgram = regexp.MustCompile(`^H_BetterBotRobot-(.+)-linux-` + regexp.QuoteMeta(runtime.GOARCH) + `$`)

func robotPage(version string) string { return "H_BetterBotRobot-" + version + "-web.tar.gz" }

// checkSigned returns the version the signed list gives the program, or "" for an unsigned build that the developer
// setting (allowUnsignedUpdates) lets in. The setting never lets in a list whose signature is wrong, and it also
// allows going back to an older version.
func (u *Installer) checkSigned(up Upload) (string, error) {
	if len(up.Sums) == 0 || len(up.Sig) == 0 {
		if u.AllowUnsigned {
			u.log.Warn("installing an unsigned build: allowUnsignedUpdates is on")
			return "", nil
		}
		return "", Refused("This build isn't signed by H Better Bot, so the robot doesn't install it. Use the files of a release.")
	}
	key, err := releaseKey()
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(up.Sums)
	if !ecdsa.VerifyASN1(key, digest[:], up.Sig) {
		return "", Refused("The signature doesn't match H Better Bot's key, so the robot doesn't install this build.")
	}

	sum := sha256.Sum256(up.Bin)
	have := hex.EncodeToString(sum[:])
	sums := readSums(string(up.Sums))
	version := ""
	for name, want := range sums {
		m := robotProgram.FindStringSubmatch(name)
		if m == nil || !strings.EqualFold(want, have) {
			continue
		}
		if version != "" && version != m[1] {
			return "", Refused("The signed release lists this program under two versions, so the robot doesn't install it.")
		}
		version = m[1]
	}
	if version == "" {
		return "", Refused("This program isn't the one the signed release lists, so the robot doesn't install it.")
	}
	if versionNumbers(version) == nil {
		return "", Refused(fmt.Sprintf("The signed release has no version number the robot can read (%q).", version))
	}
	if len(up.Web) > 0 {
		if err := checkSum(up.Web, sums[robotPage(version)]); err != nil {
			return "", Refused("The page files aren't the ones the signed release lists, so the robot doesn't install them.")
		}
	}
	if current := u.Report().CurrentVersion; Newer(current, version) && !u.AllowUnsigned {
		return "", Refused(fmt.Sprintf("This robot runs %s, which is newer than %s. It doesn't go back to an older version.",
			current, version))
	}
	return version, nil
}

// sameVersion compares the version a build reports with the one its release names ("v1.2.0" is "1.2.0").
func sameVersion(a, b string) bool {
	return strings.TrimPrefix(strings.TrimSpace(a), "v") == strings.TrimPrefix(strings.TrimSpace(b), "v")
}
