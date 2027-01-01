package access

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func newAdmin(t *testing.T) (*Admin, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "auth.json")
	s, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	return s, file
}

func TestNoFileMeansNoPassword(t *testing.T) {
	s, _ := newAdmin(t)
	if s.HasPassword() {
		t.Fatal("a store without a file says it has a password")
	}
	if s.IsPassword("") || s.IsPassword("anything-at-all") {
		t.Fatal("a store without a password let a sign-in through")
	}
	if err := s.Change("", "new-password"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("changing a password that was never set: %v", err)
	}
}

func TestFirstPasswordOnlyOnce(t *testing.T) {
	s, _ := newAdmin(t)
	if err := s.SetFirst("first-password"); err != nil {
		t.Fatal(err)
	}
	if !s.HasPassword() || !s.IsPassword("first-password") || s.IsPassword("first-passwor") {
		t.Fatal("the first password doesn't work as set")
	}
	err := s.SetFirst("someone-else")
	if !errors.Is(err, ErrAlreadySet) || !strings.Contains(err.Error(), "already configured") {
		t.Fatalf("a second setup: %v", err)
	}
	if !s.IsPassword("first-password") || s.IsPassword("someone-else") {
		t.Fatal("a refused setup changed the password")
	}
}

func TestShortPasswordsAreRefused(t *testing.T) {
	s, _ := newAdmin(t)
	if err := s.SetFirst("seven77"); !errors.Is(err, ErrTooShort) {
		t.Fatalf("7 characters: %v", err)
	}
	if s.HasPassword() {
		t.Fatal("a refused password was kept")
	}
	if err := s.SetFirst("eight888"); err != nil {
		t.Fatalf("8 characters: %v", err)
	}
	if err := s.Change("eight888", "short"); !errors.Is(err, ErrTooShort) {
		t.Fatalf("changing to a short one: %v", err)
	}
	if !s.IsPassword("eight888") {
		t.Fatal("a refused change replaced the password")
	}
}

func TestChangeNeedsTheCurrentPassword(t *testing.T) {
	s, _ := newAdmin(t)
	if err := s.SetFirst("old-password"); err != nil {
		t.Fatal(err)
	}
	if err := s.Change("not-the-password", "new-password"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("a wrong current password: %v", err)
	}
	if err := s.Change("old-password", "new-password"); err != nil {
		t.Fatal(err)
	}
	if s.IsPassword("old-password") || !s.IsPassword("new-password") {
		t.Fatal("the change didn't take")
	}
}

func TestPasswordSurvivesARestart(t *testing.T) {
	s, file := newAdmin(t)
	if err := s.SetFirst("kept-password"); err != nil {
		t.Fatal(err)
	}
	again, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if !again.HasPassword() || !again.IsPassword("kept-password") {
		t.Fatal("the password was lost on reload")
	}
}

// A robot that got its password from an earlier version keeps signing in.
func TestReadsTheExistingFileLayout(t *testing.T) {
	file := filepath.Join(t.TempDir(), "auth.json")
	hash, err := bcrypt.GenerateFromPassword([]byte("from-before"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{"password_hash": "`+string(hash)+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if !s.IsPassword("from-before") {
		t.Fatal("the existing password file isn't understood")
	}
}

func TestBrokenFileIsAnError(t *testing.T) {
	file := filepath.Join(t.TempDir(), "auth.json")
	if err := os.WriteFile(file, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(file); err == nil {
		t.Fatal("a broken file loaded as if it were fine")
	}
}

func TestFileHoldsOnlyTheHashAndOnlyTheOwnerReadsIt(t *testing.T) {
	s, file := newAdmin(t)
	if err := s.SetFirst("plain-secret-words"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "plain-secret-words") {
		t.Fatal("the password itself was written to disk")
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("file mode %o, want 600", mode)
	}
	if _, err := os.Stat(file + ".tmp"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the temporary file was left behind")
	}
}

// Two changes at the same moment with the same current password: exactly one wins.
func TestConcurrentChangesDontBothWin(t *testing.T) {
	s, _ := newAdmin(t)
	if err := s.SetFirst("shared-password"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i, next := range []string{"password-one", "password-two"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = s.Change("shared-password", next)
		}()
	}
	wg.Wait()
	won := 0
	for _, err := range results {
		if err == nil {
			won++
		}
	}
	if won != 1 {
		t.Fatalf("%d changes won, want exactly 1 (%v)", won, results)
	}
}

// The stamp goes with the password: another one after a change, the same one after a restart.
func TestTheStampFollowsThePassword(t *testing.T) {
	s, file := newAdmin(t)
	if s.Stamp() != "" {
		t.Errorf("no password: stamp %q", s.Stamp())
	}
	if err := s.SetFirst("first-password"); err != nil {
		t.Fatal(err)
	}
	first := s.Stamp()
	again, err := Load(file)
	if err != nil || len(first) != 16 || again.Stamp() != first {
		t.Errorf("stamp %q, after a restart %q (%v)", first, again.Stamp(), err)
	}
	if err := s.Change("first-password", "first-password"); err != nil || s.Stamp() == first {
		t.Errorf("the same password set again keeps the stamp (%v)", err)
	}
}
