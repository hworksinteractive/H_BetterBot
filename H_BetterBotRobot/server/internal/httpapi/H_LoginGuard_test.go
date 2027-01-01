package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLoginGuardLocksAfterTheFreeTries(t *testing.T) {
	now := time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC)
	g := newLoginGuard()
	g.now = func() time.Time { return now }
	for i := 0; i < freeTries-1; i++ {
		g.failed("remote")
		if w := g.wait("remote"); w != 0 {
			t.Fatalf("try %d already locked for %v", i+1, w)
		}
	}
	g.failed("remote")
	if w := g.wait("remote"); w != firstLock {
		t.Fatalf("after %d wrong passwords: wait %v, want %v", freeTries, w, firstLock)
	}
	if w := g.wait("192.168.1.20"); w != 0 {
		t.Fatalf("another caller must not wait, got %v", w)
	}
	for i := 0; i < 10; i++ {
		now = now.Add(maxLock)
		g.failed("remote")
	}
	if w := g.wait("remote"); w != maxLock {
		t.Fatalf("the wait must stop growing at %v, got %v", maxLock, w)
	}
	g.succeeded("remote")
	if w := g.wait("remote"); w != 0 {
		t.Fatalf("a correct password must clear the count, wait %v", w)
	}
	g.failed("lan")
	now = now.Add(forgetFail + time.Second)
	for i := 0; i < freeTries-1; i++ {
		g.failed("lan")
	}
	if w := g.wait("lan"); w != 0 {
		t.Fatalf("an old failure must be forgotten, wait %v", w)
	}
}

// Guesses sent all at once count like guesses one after the other.
func TestParallelGuessesCountOneByOne(t *testing.T) {
	srv, d := newRig(t)
	if err := d.Auth.SetFirst("correct-horse"); err != nil {
		t.Fatal(err)
	}
	var codes sync.Map
	var tries sync.WaitGroup
	for i := range 20 {
		tries.Go(func() {
			codes.Store(i, postAs(t, srv, "/api/session/start", `{"password":"wrong-horse"}`, "").Code)
		})
	}
	tries.Wait()
	got := map[any]int{}
	codes.Range(func(_, code any) bool { got[code]++; return true })
	if got[http.StatusUnauthorized] != freeTries || got[http.StatusTooManyRequests] != 20-freeTries {
		t.Fatalf("answers %v, want %d x 401 and the rest 429", got, freeTries)
	}
}

// A password change is a guess too: a borrowed token can't try passwords without limit. A right password with a new
// one that is too short is no guess.
func TestPasswordChangesAreThrottled(t *testing.T) {
	srv, _ := newRig(t)
	token := tokenIn(t, postAs(t, srv, "/api/home/password/first", `{"password":"correct-horse"}`, ""))
	change := func(current, next string) *httptest.ResponseRecorder {
		return postAs(t, srv, "/api/home/password", `{"currentPassword":"`+current+`","newPassword":"`+next+`"}`, token)
	}
	for range freeTries + 1 {
		if rec := change("correct-horse", "short"); rec.Code != http.StatusBadRequest {
			t.Fatalf("a short new password: %d", rec.Code)
		}
	}
	for range freeTries {
		if rec := change("wrong-horse", "battery-staple"); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "current password is incorrect") {
			t.Fatalf("a wrong password: %d %s", rec.Code, rec.Body)
		}
	}
	if rec := change("correct-horse", "battery-staple"); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("after %d wrong ones: %d", freeTries, rec.Code)
	}
	if rec := postAs(t, srv, "/api/session/start", `{"password":"correct-horse"}`, ""); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("signing in shares the count: %d", rec.Code)
	}
}

// The list of callers stays short whatever addresses come: with nobody to forget, the oldest goes.
func TestLoginGuardForgetsTheOldest(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	g := newLoginGuard()
	g.now = func() time.Time { return now }
	for i := range maxCallers + 5 {
		now = now.Add(time.Millisecond)
		g.failed(strconv.Itoa(i))
	}
	if len(g.callers) != maxCallers || g.callers["4"] != nil || g.callers["5"] == nil {
		t.Fatalf("%d callers kept, the fifth there: %v", len(g.callers), g.callers["4"] != nil)
	}
	now = now.Add(forgetFail)
	g.failed("new")
	if len(g.callers) != 1 {
		t.Fatalf("%d callers after an hour, want the new one", len(g.callers))
	}
}

// Through the tunnel, the sixth try is refused even with the right password;
// a phone at home is not affected.
func TestLoginRouteIsThrottled(t *testing.T) {
	srv, d := newRig(t)
	if err := d.Auth.SetFirst("correct-horse"); err != nil {
		t.Fatal(err)
	}
	try := func(addr, pw string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/session/start", strings.NewReader(`{"password":"`+pw+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = addr
		rec := serve(srv, req)
		return rec
	}
	for i := 0; i < freeTries; i++ {
		if rec := try("127.0.0.1:5000", "wrong"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong password %d: got %d, want 401", i+1, rec.Code)
		}
	}
	rec := try("127.0.0.1:5000", "correct-horse")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("locked caller: got %d (Retry-After %q), want 429", rec.Code, rec.Header().Get("Retry-After"))
	}
	if rec := try(lanCaller, "correct-horse"); rec.Code != http.StatusOK {
		t.Fatalf("home caller: got %d, want 200", rec.Code)
	}
}
