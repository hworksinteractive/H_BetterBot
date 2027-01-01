package remoteaccess

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupText(t *testing.T, v int, f File) string {
	t.Helper()
	data, err := json.Marshal(struct {
		V int `json:"v"`
		File
	}{v, f})
	if err != nil {
		t.Fatal(err)
	}
	return SetupPrefix + base64.RawURLEncoding.EncodeToString(data)
}

func kitFile() File {
	return File{
		RelayURL:    "https://relay.example.com",
		RelayKey:    strings.Repeat("ab", 32),
		TunnelURL:   "https://relay.example.com/tunnel",
		User:        "robot",
		Password:    strings.Repeat("cd", 32),
		Remote:      "R:0.0.0.0:41000:127.0.0.1:8080",
		Fingerprint: base64.StdEncoding.EncodeToString(make([]byte, 32)),
	}
}

func TestSetupTextIsInstalledAndLoaded(t *testing.T) {
	text := setupText(t, 1, kitFile())
	// pasted with a line break in the middle, as a chat app may wrap it
	f, err := ParseSetup(text[:20] + "\n  " + text[20:] + "\n")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "tunnel.json")
	if err := Install(path, f); err != nil {
		t.Fatal(err)
	}
	got, r, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.RelayKey != f.RelayKey || got.Base != "https://relay.example.com" || r.RemoteHost != "127.0.0.1" {
		t.Fatalf("loaded %+v / %+v", got, r)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if os.PathSeparator == '/' && info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("login file mode %v: only the owner may read it", info.Mode())
	}
	if err := Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(path); err != ErrNoFile {
		t.Fatalf("after Remove: %v", err)
	}
	if err := Remove(path); err != nil {
		t.Fatalf("removing twice: %v", err)
	}
}

func TestBadSetupTextsAreRefused(t *testing.T) {
	noKey := kitFile()
	noKey.RelayKey = ""
	badRemote := kitFile()
	badRemote.Remote = "R:0.0.0.0:41000:192.168.1.1:22"
	for name, text := range map[string]string{
		"empty":        "",
		"no prefix":    "hello",
		"damaged":      SetupPrefix + "%%%",
		"version 2":    setupText(t, 2, kitFile()),
		"no relay key": setupText(t, 1, noKey),
		"plain http":   setupText(t, 1, File{RelayURL: "http://relay.example.com", RelayKey: strings.Repeat("ab", 32)}),
	} {
		if _, err := ParseSetup(text); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A text that parses but would point the tunnel at another address is refused at install.
	f, err := ParseSetup(setupText(t, 1, badRemote))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "tunnel.json")
	if err := Install(path, f); err == nil {
		t.Fatal("a remote to another address was installed")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("a refused login file was left in place")
	}
}
