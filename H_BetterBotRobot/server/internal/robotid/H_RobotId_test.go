package robotid

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestMadeOnceAndKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "robot_id")
	first := Ensure(path, quiet)
	if !Valid(first) {
		t.Fatalf("first id %q is not valid", first)
	}
	if again := Ensure(path, quiet); again != first {
		t.Errorf("second start gave %q, want the saved %q", again, first)
	}
	other := Ensure(filepath.Join(t.TempDir(), "robot_id"), quiet)
	if other == first {
		t.Errorf("two robots got the same id %q", first)
	}
}

func TestBrokenFileIsReplaced(t *testing.T) {
	for _, junk := range []string{"", "\n", "hello", "ABCDEF0123456789ABCDEF0123456789", "0123456789abcdef0123456789abcde"} {
		path := filepath.Join(t.TempDir(), "robot_id")
		if err := os.WriteFile(path, []byte(junk), 0o600); err != nil {
			t.Fatal(err)
		}
		id := Ensure(path, quiet)
		if !Valid(id) {
			t.Fatalf("file %q: got %q, want a new valid id", junk, id)
		}
		if again := Ensure(path, quiet); again != id {
			t.Errorf("file %q: the new id %q was not saved (next start %q)", junk, id, again)
		}
	}
}

func TestSavedIdWithNewlineIsRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "robot_id")
	const id = "0123456789abcdef0123456789abcdef"
	if err := os.WriteFile(path, []byte(id+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Ensure(path, quiet); got != id {
		t.Errorf("got %q, want %q", got, id)
	}
}

func TestUnsavableIdIsNotServed(t *testing.T) {
	// The folder doesn't exist, so the id can't be saved: serving a fresh one each
	// start would look like a different robot every time.
	path := filepath.Join(t.TempDir(), "missing", "robot_id")
	if got := Ensure(path, quiet); got != "" {
		t.Errorf("got %q, want no id", got)
	}
}

func TestUnreadableFileIsLeftAlone(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs file permissions that bite")
	}
	path := filepath.Join(t.TempDir(), "robot_id")
	const id = "0123456789abcdef0123456789abcdef"
	if err := os.WriteFile(path, []byte(id), 0o000); err != nil {
		t.Fatal(err)
	}
	if got := Ensure(path, quiet); got != "" {
		t.Errorf("got %q, want no id", got)
	}
	os.Chmod(path, 0o600)
	data, _ := os.ReadFile(path)
	if string(data) != id {
		t.Errorf("the unreadable file was written over: %q", data)
	}
}
