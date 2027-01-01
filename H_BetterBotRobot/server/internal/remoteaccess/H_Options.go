package remoteaccess

import (
	"encoding/json"
	"errors"
	"os"
	"sync"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/safefile"
)

// Options say what a caller from outside the home may use. Both start off: the
// camera and the wheels should never be reachable from outside by surprise.
type Options struct {
	Camera bool `json:"camera"`
	Drive  bool `json:"drive"`
}

// OptionsStore keeps Options in a small JSON file. A missing or unreadable
// file means both off.
type OptionsStore struct {
	Path string

	mu     sync.Mutex
	cur    Options
	loaded bool
}

func (s *OptionsStore) Get() Options {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded {
		s.loaded = true
		if data, err := os.ReadFile(s.Path); err == nil {
			_ = json.Unmarshal(data, &s.cur)
		}
	}
	return s.cur
}

func (s *OptionsStore) Set(o Options) error {
	if s.Path == "" {
		return errors.New("no options file configured")
	}
	data, err := json.MarshalIndent(o, "", "  ")
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := safefile.Write(s.Path, append(data, '\n'), 0o600); err != nil {
		return err
	}
	s.cur, s.loaded = o, true
	return nil
}
