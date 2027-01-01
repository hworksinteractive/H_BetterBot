// Package guess lets a status show the result of a command the robot was
// just sent, before the robot's own reading catches up. The guess ends as soon
// as the reading moves or a short window runs out, so it never hides the truth
// for long.
package guess

import (
	"sync"
	"time"
)

// Status is one status with a possible guess on top. The zero value of T is the
// reading assumed before the first Show.
type Status[T comparable] struct {
	lasts time.Duration

	mu      sync.Mutex
	reading T            // the robot's newest reading
	guess   *expected[T] // nil when no command is waiting
}

type expected[T comparable] struct {
	result T         // what the command should turn the status into
	from   T         // the reading when the command was sent
	until  time.Time // the guess ends here at the latest
}

// NewStatus returns a Status whose guesses end after lasts at the latest.
func NewStatus[T comparable](lasts time.Duration) *Status[T] {
	return &Status[T]{lasts: lasts}
}

// Sent notes that a command was sent which should turn the status into result.
func (s *Status[T]) Sent(result T) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.guess = &expected[T]{result: result, from: s.reading, until: time.Now().Add(s.lasts)}
}

// Show takes the robot's newest reading and returns what to show: the guess
// while the robot still reads what it read when the command went out, else the
// reading itself.
func (s *Status[T]) Show(reading T) T {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reading = reading
	if g := s.guess; g != nil {
		if reading == g.from && time.Now().Before(g.until) {
			return g.result
		}
		s.guess = nil
	}
	return reading
}
