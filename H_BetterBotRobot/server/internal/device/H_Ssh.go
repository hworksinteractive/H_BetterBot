package device

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/safefile"
)

// sshFiles is a var so the tests can point it at a copy.
var sshFiles = struct{ Dir, Keys, Config string }{
	Dir:    "/home/wlab/.ssh",
	Keys:   "/home/wlab/.ssh/authorized_keys",
	Config: "/etc/ssh/sshd_config",
}

// Our lines at the top of sshd_config.
const (
	sshBlockStart = "# H Better Bot: managed by the robot's page, keep at the top"
	sshBlockEnd   = "# H Better Bot: end"
	sshUntilLine  = "# H Better Bot: open until "
)

// sshOpenFor is how long SSH stays open once it is switched on. Nothing in H Better Bot needs it, updates neither.
const sshOpenFor = 24 * time.Hour

type AuthKey struct {
	Type    string `json:"type"`
	Key     string `json:"key"`
	Comment string `json:"comment"`
}

type SSHState struct {
	Enabled bool      // sshd listens on the network, not only on the robot itself
	Until   time.Time // when an open one closes by itself (zero = not known yet)
	Keys    []AuthKey
}

func (s *System) SSH() SSHState {
	cfg, _ := os.ReadFile(sshFiles.Config)
	state := SSHState{Enabled: sshdOnNetwork(string(cfg)), Keys: readKeys()}
	if state.Enabled {
		state.Until = sshUntil(string(cfg))
	}
	return state
}

// keyTypes are the plain public keys sshd takes; certificates and DSA are not offered.
var keyTypes = map[string]bool{
	ssh.KeyAlgoED25519: true, ssh.KeyAlgoRSA: true,
	ssh.KeyAlgoECDSA256: true, ssh.KeyAlgoECDSA384: true, ssh.KeyAlgoECDSA521: true,
	ssh.KeyAlgoSKED25519: true, ssh.KeyAlgoSKECDSA256: true,
}

// parseKey takes one public key as pasted from a .pub file. Only a plain key goes in: no sshd options (command=,
// from=) and nothing after it, so a paste can never add a second line to authorized_keys.
func parseKey(pasted string) (AuthKey, error) {
	if strings.Contains(pasted, "PRIVATE KEY") {
		return AuthKey{}, errors.New("that is a private key: paste the public one (the .pub file)")
	}
	pub, comment, options, rest, err := ssh.ParseAuthorizedKey([]byte(pasted)) // also refuses a body under another type's name
	switch {
	case err != nil:
		return AuthKey{}, errors.New("not a public key")
	case len(options) > 0:
		return AuthKey{}, errors.New("paste the key alone, without options in front of it")
	case len(bytes.TrimSpace(rest)) > 0:
		return AuthKey{}, errors.New("paste one key at a time")
	case !keyTypes[pub.Type()]:
		return AuthKey{}, fmt.Errorf("key type %q is not supported", pub.Type())
	}
	return AuthKey{Type: pub.Type(), Key: base64.StdEncoding.EncodeToString(pub.Marshal()), Comment: comment}, nil
}

func (k AuthKey) line() string { return strings.TrimSpace(k.Type + " " + k.Key + " " + k.Comment) }

// readKeys lists the keys in authorized_keys this page understands; other lines are kept but not listed.
func readKeys() []AuthKey {
	lines, _ := keyLines()
	var keys []AuthKey
	for _, ln := range lines {
		if k, err := parseKey(ln); err == nil {
			keys = append(keys, k)
		}
	}
	return keys
}

// keyLines are the lines of authorized_keys, none while there is no file. A file that can't be read is an error: a
// change written without its lines would lock out everyone in it.
func keyLines() ([]string, error) {
	data, err := os.ReadFile(sshFiles.Keys)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var lines []string
	for _, ln := range strings.Split(string(data), "\n") {
		if ln = strings.TrimSpace(ln); ln != "" {
			lines = append(lines, ln)
		}
	}
	return lines, nil
}

func (s *System) AddKey(pasted string) error {
	k, err := parseKey(pasted)
	if err != nil {
		return err
	}
	s.sshMu.Lock()
	defer s.sshMu.Unlock()
	lines, err := keyLines()
	if err != nil {
		return err
	}
	for _, ln := range lines {
		if have, err := parseKey(ln); err == nil && have.Key == k.Key {
			return nil
		}
	}
	return writeKeys(append(lines, k.line()))
}

// RemoveKey takes out every line with this key body.
func (s *System) RemoveKey(body string) error {
	s.sshMu.Lock()
	defer s.sshMu.Unlock()
	lines, err := keyLines()
	if err != nil {
		return err
	}
	var others []string
	for _, ln := range lines {
		if f := strings.Fields(ln); len(f) < 2 || f[1] != body {
			others = append(others, ln)
		}
	}
	return writeKeys(others)
}

// writeKeys replaces authorized_keys in one step. sshd's StrictModes refuses it unless .ssh is 0700 and the file
// 0600, so both are set every time.
func writeKeys(lines []string) error {
	if err := os.MkdirAll(sshFiles.Dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(sshFiles.Dir, 0o700); err != nil {
		return err
	}
	data := ""
	if len(lines) > 0 {
		data = strings.Join(lines, "\n") + "\n"
	}
	return safefile.Write(sshFiles.Keys, []byte(data), 0o600)
}

// SetSSHEnabled opens sshd to the network (keys only) for sshOpenFor or closes it to the robot itself. sshd checks the new file
// first, and SSH is never opened on one it refused; closing still goes through, without the hardening lines if this
// sshd refuses those.
func (s *System) SetSSHEnabled(on bool) error {
	s.sshMu.Lock()
	defer s.sshMu.Unlock()
	return s.setSSHLocked(on)
}

func (s *System) setSSHLocked(on bool) error {
	cur, err := os.ReadFile(sshFiles.Config)
	if err != nil {
		return err
	}
	until := time.Now().Add(sshOpenFor)
	next := sshdConfigWith(string(cur), on, true, until)
	err = checkSshd(next)
	if err != nil && !on {
		// an older sshd may not know a hardening line; closing goes ahead without them
		next = sshdConfigWith(string(cur), false, false, until)
		err = checkSshd(next)
	}
	if err != nil {
		return fmt.Errorf("SSH was not changed: sshd did not accept the new settings: %w", err)
	}
	if err := writeAsRoot(sshFiles.Config, []byte(next)); err != nil {
		return err
	}
	s.sshSeen = time.Now()
	return runCmd("sudo", "systemctl", "restart", "sshd")
}

// WatchSSH closes an open SSH when its time is up, until stop.
func (s *System) WatchSSH(stop <-chan struct{}) {
	next := time.NewTimer(0)
	defer next.Stop()
	for {
		select {
		case <-stop:
			return
		case <-next.C:
		}
		wait := time.Minute
		if err := s.closeSSHInTime(time.Now()); err != nil {
			s.lg.Warn("SSH could not be closed by itself", "err", err)
			wait = time.Hour
		}
		next.Reset(wait)
	}
}

// closeSSHInTime closes SSH at the end that stands in the file, which a restart of the robot keeps. One without an end
// (opened by an older version) gets it now. After a start the robot's clock may still be behind, so sshOpenFor of this
// program's own time ends it too.
func (s *System) closeSSHInTime(now time.Time) error {
	s.sshMu.Lock()
	defer s.sshMu.Unlock()
	cfg, err := os.ReadFile(sshFiles.Config)
	if err != nil || !sshdOnNetwork(string(cfg)) {
		s.sshSeen = time.Time{}
		return nil // nothing open (a PC in development has no such file)
	}
	if s.sshSeen.IsZero() {
		s.sshSeen = now
	}
	until := sshUntil(string(cfg))
	switch {
	case until.IsZero():
		s.lg.Info("SSH is open, it closes by itself", "in", sshOpenFor.String())
		return s.setSSHLocked(true)
	case !now.Before(until) || now.Sub(s.sshSeen) >= sshOpenFor:
		s.lg.Info("SSH closed by itself", "after", sshOpenFor.String())
		return s.setSSHLocked(false)
	}
	return nil
}

// checkSshd runs sshd -t on a config before it is put in place.
func checkSshd(config string) error {
	f, err := os.CreateTemp("", "sshd-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(config)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return runCmd("sudo", "sshd", "-t", "-f", f.Name())
}

func sshdOnNetwork(config string) bool {
	for _, ln := range strings.Split(config, "\n") {
		if ln = strings.TrimSpace(ln); strings.HasPrefix(ln, "ListenAddress") && strings.Contains(ln, "0.0.0.0") {
			return true
		}
	}
	return false
}

// sshUntil is the end our block names, zero without one.
func sshUntil(config string) time.Time {
	for _, ln := range strings.Split(config, "\n") {
		if at, ok := strings.CutPrefix(strings.TrimSpace(ln), sshUntilLine); ok {
			until, _ := time.Parse(time.RFC3339, at)
			return until
		}
	}
	return time.Time{}
}

// sshdConfigWith puts our block first: the listen address, until when an open one stays open and, with harden, no
// passwords and no root logins (keys for wlab only). sshd takes the first value of a keyword, so the block wins over an Include or a later "yes" and is
// never inside a Match. Every other ListenAddress line goes, since that keyword adds addresses.
func sshdConfigWith(config string, on, harden bool, until time.Time) string {
	block := []string{sshBlockStart, "ListenAddress 127.0.0.1"}
	if on {
		block = []string{sshBlockStart, sshUntilLine + until.UTC().Format(time.RFC3339), "ListenAddress 0.0.0.0"}
	}
	if harden {
		block = append(block, "PasswordAuthentication no", "ChallengeResponseAuthentication no", "PermitRootLogin no")
	}
	block = append(block, sshBlockEnd)

	var rest []string
	inBlock := false
	for _, ln := range strings.Split(strings.ReplaceAll(config, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(ln)
		switch {
		case t == sshBlockStart:
			inBlock = true
		case t == sshBlockEnd:
			inBlock = false
		case inBlock:
		case len(strings.Fields(t)) > 0 && strings.EqualFold(strings.Fields(t)[0], "ListenAddress"):
		default:
			rest = append(rest, ln)
		}
	}
	for len(rest) > 0 && rest[len(rest)-1] == "" {
		rest = rest[:len(rest)-1]
	}
	return strings.Join(append(block, rest...), "\n") + "\n"
}
