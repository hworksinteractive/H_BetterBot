// Package safefile writes small state files so that a power cut leaves either
// the old file or the new one, never a half-written one.
package safefile

import (
	"os"
	"path/filepath"
	"sync"
)

// writing lets one file change at a time: two writers of one path would share its temp file.
var writing sync.Mutex

// Write writes a file whole or not at all: a temp file beside it, synced,
// renamed over, and the folder synced so the rename itself survives a power cut.
func Write(path string, data []byte, perm os.FileMode) error {
	writing.Lock()
	defer writing.Unlock()
	part := path + ".tmp"
	out, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, err = out.Write(data)
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	// the mode again: OpenFile's is cut by the umask, and an old part file keeps its own
	if err == nil {
		err = os.Chmod(part, perm)
	}
	if err == nil {
		err = os.Rename(part, path)
	}
	if err != nil {
		os.Remove(part)
		return err
	}
	SyncDir(filepath.Dir(path))
	return nil
}

// Remove deletes a file and syncs its folder, so the removal survives a power cut.
func Remove(path string) error {
	writing.Lock()
	defer writing.Unlock()
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	SyncDir(filepath.Dir(path))
	return nil
}

// SyncDir puts a folder's entries (renames, new and removed files) on disk.
func SyncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
}
