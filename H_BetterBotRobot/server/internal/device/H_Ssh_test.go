package device

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

// edKey is the body of a new ed25519 public key, as the second field of a .pub line.
func edKey(t *testing.T) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(pubLine(t, pub, ""))[1]
}

// pubLine is a public key as its .pub file holds it.
func pubLine(t *testing.T, key any, comment string) string {
	t.Helper()
	pub, err := ssh.NewPublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))) + " " + comment)
}

func TestParseKey(t *testing.T) {
	edPub, edPriv, _ := ed25519.GenerateKey(rand.Reader)
	rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	ecKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ed := pubLine(t, edPub, "me@host")
	body := strings.Fields(ed)[1]
	signer, _ := ssh.NewSignerFromKey(edPriv)
	sshPub, _ := ssh.NewPublicKey(edPub)
	cert := &ssh.Certificate{Key: sshPub, CertType: ssh.UserCert, ValidPrincipals: []string{"wlab"}, ValidBefore: ssh.CertTimeInfinity}
	if err := cert.SignCert(rand.Reader, signer); err != nil {
		t.Fatal(err)
	}

	for paste, want := range map[string]string{
		ed:                                      ed,
		pubLine(t, &rsaKey.PublicKey, "laptop"): pubLine(t, &rsaKey.PublicKey, "laptop"),
		pubLine(t, &ecKey.PublicKey, ""):        pubLine(t, &ecKey.PublicKey, ""),
		"ssh-ed25519 " + body + " my laptop":    "ssh-ed25519 " + body + " my laptop",
		"  " + ed + "\r\n":                      ed,
	} {
		k, err := parseKey(paste)
		if err != nil || k.line() != want {
			t.Errorf("%q: got %q, %v; want %q", paste, k.line(), err, want)
		}
	}

	for paste, refusal := range map[string]string{
		"-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaA==\n": "private key",
		"ssh-ed25519":                                             "not a public key",
		"ssh-ed25519 not!base64!":                                 "not a public key",
		`command="/bin/sh" ` + ed:                                 "without options",
		ed + "\n" + pubLine(t, &rsaKey.PublicKey, ""):             "one key at a time",
		ed + "\ncommand=\"/bin/sh\" ssh-rsa AAAA":                 "one key at a time",
		strings.TrimSpace(string(ssh.MarshalAuthorizedKey(cert))): "not supported",
		"ssh-rsa " + body:                                         "not a public key",
	} {
		if _, err := parseKey(paste); err == nil || !strings.Contains(err.Error(), refusal) {
			t.Errorf("%q: got %v, want a refusal with %q", paste, err, refusal)
		}
	}
}

// A Debian-like sshd_config: an Include first, our old in-place ListenAddress,
// a password "yes" further down and a Match block at the end.
const stockSshd = `Include /etc/ssh/sshd_config.d/*.conf
#Port 22
ListenAddress 0.0.0.0
#ListenAddress ::
PasswordAuthentication yes
Subsystem sftp /usr/lib/openssh/sftp-server
Match User backup
	ForceCommand internal-sftp
`

func TestSshdConfigBlock(t *testing.T) {
	on := sshdConfigWith(stockSshd, true, true)
	want := sshBlockStart + "\nListenAddress 0.0.0.0\nPasswordAuthentication no\nChallengeResponseAuthentication no\nPermitRootLogin no\n" + sshBlockEnd + "\nInclude"
	if !strings.HasPrefix(on, want) {
		t.Fatalf("the block is not the first lines:\n%s", on)
	}
	if strings.Count(on, "ListenAddress ") != 2 || !strings.Contains(on, "#ListenAddress ::") {
		t.Errorf("other ListenAddress lines must go, comments stay:\n%s", on)
	}
	if !strings.HasSuffix(on, "\tForceCommand internal-sftp\n") || !strings.Contains(on, "PasswordAuthentication yes") {
		t.Errorf("the rest of the file must stay as it was:\n%s", on)
	}
	if again := sshdConfigWith(on, true, true); again != on {
		t.Errorf("not the same when applied twice:\n%s", again)
	}
	off := sshdConfigWith(on, false, true)
	if sshdOnNetwork(off) || !strings.Contains(off, "ListenAddress 127.0.0.1") || strings.Count(off, sshBlockStart) != 1 {
		t.Errorf("off:\n%s", off)
	}
	if !sshdOnNetwork(on) {
		t.Error("on is not read back as on")
	}
	plain := sshdConfigWith(on, false, false)
	if strings.Contains(plain, "PermitRootLogin no") || !strings.HasPrefix(plain, sshBlockStart+"\nListenAddress 127.0.0.1\n"+sshBlockEnd+"\n") {
		t.Errorf("without hardening:\n%s", plain)
	}
	if got := sshdConfigWith("ListenAddress 0.0.0.0\r\nPort 22\r\n", false, true); strings.Contains(got, "\r") || strings.Contains(got, "0.0.0.0") {
		t.Errorf("CRLF file:\n%q", got)
	}
}

// The switch end to end with fake sudo / sshd / systemctl (Linux only): sshd
// refusing the new file keeps SSH as it was when opening, closing still closes
// without the hardening, and a file sshd refuses either way is never written.
func TestSetSSHEnabledChecksFirst(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("needs a shell (the golang container)")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	os.Mkdir(bin, 0o755)
	for name, body := range map[string]string{
		"sudo":      "#!/bin/sh\nexec \"$@\"\n",
		"systemctl": "#!/bin/sh\nexit 0\n",
		"sshd":      "#!/bin/sh\n[ -n \"$HBB_SSHD_REJECT\" ] && grep -q \"$HBB_SSHD_REJECT\" \"$3\" && { echo \"Bad configuration option\"; exit 255; }\nexit 0\n",
	} {
		os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	old := sshFiles
	sshFiles.Config = filepath.Join(dir, "sshd_config")
	t.Cleanup(func() { sshFiles = old })
	os.WriteFile(sshFiles.Config, []byte(stockSshd), 0o644)
	s := New(nil, nil)

	if err := s.SetSSHEnabled(true); err != nil || !s.SSH().Enabled {
		t.Fatalf("on: %v, enabled %v", err, s.SSH().Enabled)
	}
	got, _ := os.ReadFile(sshFiles.Config)
	if !strings.Contains(string(got), "PasswordAuthentication no") {
		t.Fatalf("on without the hardening:\n%s", got)
	}

	// This sshd refuses a line: opening is refused and the file stays; closing still closes.
	t.Setenv("HBB_SSHD_REJECT", "ChallengeResponseAuthentication")
	os.WriteFile(sshFiles.Config, []byte(sshdConfigWith(stockSshd, false, false)), 0o644)
	before, _ := os.ReadFile(sshFiles.Config)
	if err := s.SetSSHEnabled(true); err == nil || !strings.Contains(err.Error(), "SSH was not changed") {
		t.Errorf("on with a refused config: %v", err)
	}
	if after, _ := os.ReadFile(sshFiles.Config); string(after) != string(before) || s.SSH().Enabled {
		t.Errorf("a refused config was written:\n%s", after)
	}
	os.WriteFile(sshFiles.Config, []byte(sshdConfigWith(stockSshd, true, false)), 0o644)
	if err := s.SetSSHEnabled(false); err != nil || s.SSH().Enabled {
		t.Errorf("off while sshd refuses the hardening: %v, enabled %v", err, s.SSH().Enabled)
	}

	t.Setenv("HBB_SSHD_REJECT", "ListenAddress")
	os.WriteFile(sshFiles.Config, []byte(sshdConfigWith(stockSshd, true, true)), 0o644)
	before, _ = os.ReadFile(sshFiles.Config)
	if err := s.SetSSHEnabled(false); err == nil || !strings.Contains(err.Error(), "SSH was not changed") {
		t.Errorf("off with every config refused: %v", err)
	}
	if after, _ := os.ReadFile(sshFiles.Config); string(after) != string(before) {
		t.Errorf("a config sshd refused was written:\n%s", after)
	}
}

// Keys go in once, other lines in the file stay, and the folder and file keep the modes sshd insists on.
func TestAddAndRemoveKeys(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".ssh")
	old := sshFiles
	sshFiles.Dir, sshFiles.Keys = dir, filepath.Join(dir, "authorized_keys")
	t.Cleanup(func() { sshFiles = old })
	os.MkdirAll(dir, 0o755)
	os.WriteFile(sshFiles.Keys, []byte("# mine\nfrom=\"10.0.0.1\" ssh-ed25519 AAAA other\n"), 0o644)
	s := New(nil, nil)

	a, b := edKey(t), edKey(t)
	for _, k := range []string{"ssh-ed25519 " + a + " phone", "ssh-ed25519 " + a + " again", "  ssh-ed25519 " + b + "  "} {
		if err := s.AddKey(k); err != nil {
			t.Fatal(err)
		}
	}
	keys := s.SSH().Keys
	if len(keys) != 2 || keys[0].Key != a || keys[0].Comment != "phone" || keys[1].Key != b || keys[1].Comment != "" {
		t.Fatalf("keys %+v", keys)
	}
	if err := s.AddKey("ssh-rsa " + a); err == nil {
		t.Error("a body under the wrong type was taken")
	}
	if err := s.RemoveKey(a); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(sshFiles.Keys)
	if want := "# mine\nfrom=\"10.0.0.1\" ssh-ed25519 AAAA other\nssh-ed25519 " + b + "\n"; string(got) != want {
		t.Errorf("file:\n%s\nwant:\n%s", got, want)
	}
	if runtime.GOOS == "linux" {
		fi, _ := os.Stat(sshFiles.Keys)
		di, _ := os.Stat(dir)
		if fi.Mode().Perm() != 0o600 || di.Mode().Perm() != 0o700 {
			t.Errorf("modes %o %o", fi.Mode().Perm(), di.Mode().Perm())
		}
	}
}

// A key file that can't be read is left alone: written again without its lines, everyone in it would be locked out.
func TestKeysThatCantBeReadAreNotReplaced(t *testing.T) {
	old := sshFiles
	sshFiles.Dir = t.TempDir()
	sshFiles.Keys = filepath.Join(sshFiles.Dir, "authorized_keys")
	t.Cleanup(func() { sshFiles = old })
	// a link to a folder: reading it fails, for root too, but a new file could take its place
	if err := os.Symlink(sshFiles.Dir, sshFiles.Keys); err != nil {
		t.Skip("no symlinks here")
	}
	s := New(nil, nil)
	if err := s.AddKey("ssh-ed25519 " + edKey(t)); err == nil {
		t.Error("a key was added to a file nobody could read")
	}
	if err := s.RemoveKey("AAAA"); err == nil {
		t.Error("a key was removed from a file nobody could read")
	}
	if fi, err := os.Lstat(sshFiles.Keys); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the file was replaced")
	}
}

// The new content is on the disk before it takes the old file's place, and the change itself after it.
func TestARootFileIsSyncedAroundItsRename(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("needs a shell (the golang container)")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	for name, body := range map[string]string{
		"sudo": "#!/bin/sh\necho \"$1\" >> '" + log + "'\nexec \"$@\"\n",
		"sync": "#!/bin/sh\necho sync >> '" + log + "'\n",
	} {
		os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	path := filepath.Join(dir, "hosts")
	os.WriteFile(path, []byte("old"), 0o640)
	if err := writeAsRoot(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	fi, _ := os.Stat(path)
	if steps, _ := os.ReadFile(log); string(steps) != "tee\nchmod\nsync\nmv\nsync\n" || string(got) != "new" || fi.Mode().Perm() != 0o640 {
		t.Errorf("steps %q, content %q, mode %o", steps, got, fi.Mode().Perm())
	}
}
