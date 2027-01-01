package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/go-fuego/fuego"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/access"
)

// loginGuard slows password guessing down. Each caller gets a few free tries;
// after that every wrong password locks that caller out for a while, the wait
// doubling up to maxLock. Every caller from outside the home shares one count
// (the tunnel hands them all over from 127.0.0.1), so a guesser out there
// cannot spread tries over many addresses. A correct password clears the count.
type loginGuard struct {
	mu      sync.Mutex // held over a whole try
	callers map[string]*loginTries
	now     func() time.Time
}

type loginTries struct {
	fails int
	last  time.Time
	until time.Time
}

const (
	freeTries  = 5
	firstLock  = time.Minute
	maxLock    = 15 * time.Minute
	forgetFail = time.Hour // a caller quiet this long starts over
	maxCallers = 1000
)

func newLoginGuard() *loginGuard {
	return &loginGuard{callers: map[string]*loginTries{}, now: time.Now}
}

func loginKey(r *http.Request) string {
	if remoteCaller(r) {
		return "remote"
	}
	if ip := callerIP(r); ip != nil {
		return ip.String()
	}
	return "unknown"
}

// try runs one password check, or answers 429 while the caller has to wait. One check at a time for everyone:
// bcrypt is slow, and guesses sent all at once would otherwise all start before the first one counts.
func (g *loginGuard) try(w http.ResponseWriter, r *http.Request, check func() error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	caller := loginKey(r)
	if wait := g.wait(caller); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		return fuego.HTTPError{
			Status: http.StatusTooManyRequests,
			Title:  fmt.Sprintf("too many wrong passwords: try again in %d min", int(wait.Minutes())+1),
		}
	}
	err := check()
	if errors.Is(err, access.ErrWrongPassword) {
		g.failed(caller)
	} else {
		g.succeeded(caller)
	}
	return err
}

// wait is how long the caller must still wait before the next try (0 = now).
func (g *loginGuard) wait(key string) time.Duration {
	if t, ok := g.callers[key]; ok {
		if d := t.until.Sub(g.now()); d > 0 {
			return d
		}
	}
	return 0
}

func (g *loginGuard) failed(key string) {
	now := g.now()
	t, ok := g.callers[key]
	if !ok || now.Sub(t.last) > forgetFail {
		if len(g.callers) >= maxCallers {
			g.prune(now)
		}
		t = &loginTries{}
		g.callers[key] = t
	}
	t.fails++
	t.last = now
	if t.fails >= freeTries {
		lock := firstLock << min(t.fails-freeTries, 4)
		t.until = now.Add(min(lock, maxLock))
	}
}

func (g *loginGuard) succeeded(key string) { delete(g.callers, key) }

// prune drops callers that are neither locked nor recent, and the oldest one when there are none.
func (g *loginGuard) prune(now time.Time) {
	before, oldest := len(g.callers), ""
	for k, t := range g.callers {
		if now.After(t.until) && now.Sub(t.last) > forgetFail/4 {
			delete(g.callers, k)
		} else if o := g.callers[oldest]; o == nil || t.last.Before(o.last) {
			oldest = k
		}
	}
	if len(g.callers) == before {
		delete(g.callers, oldest)
	}
}
