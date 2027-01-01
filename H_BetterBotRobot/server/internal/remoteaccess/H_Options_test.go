package remoteaccess

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOptionsStartOffAndPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "remote_options.json")
	s := &OptionsStore{Path: path}
	if got := s.Get(); got.Camera || got.Drive {
		t.Fatalf("no file must mean both off, got %+v", got)
	}
	if err := s.Set(Options{Camera: true}); err != nil {
		t.Fatal(err)
	}
	if got := (&OptionsStore{Path: path}).Get(); !got.Camera || got.Drive {
		t.Fatalf("after a restart: %+v", got)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := (&OptionsStore{Path: path}).Get(); got.Camera || got.Drive {
		t.Fatalf("a broken file must mean both off, got %+v", got)
	}
}
