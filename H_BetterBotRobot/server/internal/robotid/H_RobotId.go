// Package robotid gives the robot a random id of its own, made once and kept in a
// file beside the password. The apps remember it after a sign-in, so a different
// robot answering at the same home address is never sent the saved password or token.
// The id is public (the status call shows it): it stops mix-ups, not a deliberate copy.
package robotid

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"strings"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/safefile"
)

const idBytes = 16

// Ensure returns the saved id, or makes and saves a new one when there is no file
// or it holds something that isn't an id. An id that can't be read or saved is not
// served at all (""): one that changed on every start would look like another robot.
func Ensure(path string, log *slog.Logger) string {
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if id := strings.TrimSpace(string(data)); Valid(id) {
			return id
		}
		log.Warn("robot id file holds no id, making a new one", "path", path)
	case !errors.Is(err, fs.ErrNotExist):
		log.Error("robot id unreadable, serving none", "path", path, "err", err)
		return ""
	}
	b := make([]byte, idBytes)
	_, _ = rand.Read(b) // never fails
	id := hex.EncodeToString(b)
	if err := safefile.Write(path, []byte(id+"\n"), 0o600); err != nil {
		log.Error("robot id not saved, serving none", "path", path, "err", err)
		return ""
	}
	log.Info("robot id made", "path", path)
	return id
}

// Valid is true for an id this package makes: 32 lowercase hex characters.
func Valid(id string) bool {
	if len(id) != 2*idBytes {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
