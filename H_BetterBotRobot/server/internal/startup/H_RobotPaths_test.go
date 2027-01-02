package startup

import (
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// robotPaths lists every absolute robot path the server code names, with where it lives. The promise in the docs and
// in both apps: H Better Bot adds only to the overlay layer a factory reset clears, and otherwise touches SwitchBot's
// own user data the way the SwitchBot app does (a factory reset clears that too). A new path fails the test below
// until it is added here with its reason. The install zip's entries are pinned by usb/H_VerifyRobotZip.py.
var robotPaths = map[string]string{
	"/opt/wlab/sweepbot/hbetterbot": "ours, in the overlay layer",
	"/opt/wlab/sweepbot/config/mcu": "our copy of this model's pump table, in the layer (shadows SwitchBot's file)",
	"/opt/wlab/sweepbot/VERSION":    "SwitchBot's firmware version, read",
	"/meta":                         "the model and the serial number from the factory, read",
	"/etc":                          "in the layer; the system under it is read-only",
	"/home/wlab/.ssh":               "in the layer",
	"/data/map_server/map":          "SwitchBot's maps (user data)",
	"/data/control_center":          "SwitchBot's room names, settings and current task (user data)",
	"/data/cache":                   "SwitchBot's logs and recorder cache: read, old recordings pruned",
	"/data/upgrade":                 "SwitchBot's update requests, drained only with the cloud off",
	"/data/bind/certs":              "SwitchBot's cloud certificates, read",
	"/usr/share/alsa/alsa.conf":     "SwitchBot's file, never written: a copy of ours in /tmp is mounted over it while somebody drives",
}

// A path anywhere in a string, also inside a shell command; never one that is part of a URL or a longer name.
var absPath = regexp.MustCompile(`(?:^|[^\w.\-/])(/(?:data|meta|opt|etc|usr|var|tmp|root|home|mnt|rom|overlay|sbin|bin|lib|run|userdata|app)(?:/[\w.@%+\-]+)*/?)(?:[^\w.@%+\-/]|$)`)

func TestEveryRobotPathIsKnown(t *testing.T) {
	root := filepath.Join("..", "..")
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		// only string literals: comments may name paths without the code touching them
		var s scanner.Scanner
		fset := token.NewFileSet()
		s.Init(fset.AddFile(p, -1, len(src)), src, nil, 0)
		var before []string // the tokens before this one, to tell a web route from a file path
		for {
			_, tok, lit := s.Scan()
			if tok == token.EOF {
				break
			}
			if tok != token.STRING {
				before = append(before, tokenText(tok, lit))
				continue
			}
			route := apiRoute(before)
			before = append(before, lit)
			if route {
				continue
			}
			for _, m := range absPath.FindAllStringSubmatch(lit, -1) {
				path := strings.TrimSuffix(m[1], "/")
				seen[path] = true
				if !knownRobotPath(path) {
					t.Errorf("%s names %s: add it to robotPaths with where it lives (the layer, or SwitchBot's user data)", p, path)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// the scan must find the paths it guards, or the pattern went blind (our own files are built from config's home)
	for _, want := range []string{"/opt/wlab/sweepbot/hbetterbot", "/data/map_server/map", "/etc/hosts", "/home/wlab/.ssh/authorized_keys", "/meta"} {
		if !seen[want] {
			found := make([]string, 0, len(seen))
			for p := range seen {
				found = append(found, p)
			}
			sort.Strings(found)
			t.Fatalf("the scan didn't find %s (found %v)", want, found)
		}
	}
}

// apiRoute: the string is the path of a web route, fuego.Get(api, "/home/ssh", ...), which lives under /api, not
// on the robot's disk.
func apiRoute(before []string) bool {
	n := len(before)
	if n < 6 || before[n-6] != "fuego" || before[n-5] != "." || before[n-3] != "(" || before[n-2] != "api" || before[n-1] != "," {
		return false
	}
	switch before[n-4] {
	case "Get", "Post", "Put", "Delete", "Patch", "Handle":
		return true
	}
	return false
}

func tokenText(tok token.Token, lit string) string {
	if lit != "" {
		return lit
	}
	return tok.String()
}

func knownRobotPath(p string) bool {
	for k := range robotPaths {
		if p == k || strings.HasPrefix(p, k+"/") {
			return true
		}
	}
	return false
}

func TestRobotPathPattern(t *testing.T) {
	cases := map[string]string{
		`"/data/cache/log/x.log"`:           "/data/cache/log/x.log",
		`"rm -f /data/develop_version; ok"`: "/data/develop_version",
		"`sh -c 'cat /etc/hosts'`":          "/etc/hosts",
		`"/runs/{id}"`:                      "",
		`"https://host/data/x"`:             "",
		`"/api/software"`:                   "",
	}
	for lit, want := range cases {
		got := ""
		if m := absPath.FindStringSubmatch(lit); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("%s: found %q, want %q", lit, got, want)
		}
	}
}
