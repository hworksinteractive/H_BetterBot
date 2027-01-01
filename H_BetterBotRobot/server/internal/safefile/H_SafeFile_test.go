package safefile

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Whatever number of writers meet on one path, the file is always one of them whole and nothing stays beside it.
func TestWritersOfOnePathDontMix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	var writers sync.WaitGroup
	for i := range 8 {
		writers.Go(func() {
			for range 20 {
				if err := Write(path, bytes.Repeat([]byte{byte('a' + i)}, 1000*(i+1)), 0o600); err != nil {
					t.Error(err)
				}
				got, err := os.ReadFile(path)
				if err != nil || len(got) == 0 || len(got)%1000 != 0 || len(bytes.Trim(got, string(got[:1]))) > 0 {
					t.Errorf("a mixed file of %d bytes (%v)", len(got), err)
				}
			}
		})
	}
	writers.Wait()
	if left, _ := filepath.Glob(path + "*"); len(left) != 1 {
		t.Errorf("left beside it: %v", left)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v (%v)", info.Mode().Perm(), err)
	}
}

func TestRemove(t *testing.T) {
	path := filepath.Join(t.TempDir(), "marker")
	if err := Write(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, when := range []string{"a file", "no file"} {
		if err := Remove(path); err != nil {
			t.Errorf("%s: %v", when, err)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
}
