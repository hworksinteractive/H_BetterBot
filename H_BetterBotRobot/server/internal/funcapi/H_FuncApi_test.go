package funcapi

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTerm answers the two local_conn commands; prints are handed out in order, the last one repeats.
type fakeTerm struct {
	prints []string
	calls  []string
	fail   error
}

func (f *fakeTerm) Ask(cmd string) (string, error) {
	f.calls = append(f.calls, cmd)
	if f.fail != nil {
		return "", f.fail
	}
	if cmd != "/cc/iot/local_conn/print" {
		return "ok", nil
	}
	out := f.prints[0]
	if len(f.prints) > 1 {
		f.prints = f.prints[1:]
	}
	return out, nil
}

func printFor(srv *httptest.Server, token string, auth bool) string {
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	return fmt.Sprintf("local_conn:\r\n{\"is_enable_auth\": %t, \"port\": %s, \"token\": %q}\r\n# ", auth, port, token)
}

type seen struct {
	body, auth string
}

// record keeps every request the test server got; the server writes it from its own goroutine.
type record struct {
	mu  sync.Mutex
	got []seen
}

func (r *record) all() []seen {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]seen(nil), r.got...)
}

// server answers the n-th request (from 1) with reply(n, request).
func server(t *testing.T, reply func(n int, r *http.Request) (int, string)) (*httptest.Server, *record) {
	t.Helper()
	rec := &record{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/thing_model/func_request" || r.Method != http.MethodPost {
			t.Errorf("request to %s %s", r.Method, r.URL.Path)
		}
		rec.mu.Lock()
		rec.got = append(rec.got, seen{string(b), r.Header.Get("Auth")})
		n := len(rec.got)
		rec.mu.Unlock()
		code, text := reply(n, r)
		w.WriteHeader(code)
		io.WriteString(w, text)
	}))
	t.Cleanup(srv.Close)
	return srv, rec
}

func signed(body, token string) string {
	sum := md5.Sum([]byte(body + token))
	return hex.EncodeToString(sum[:])
}

const okReply = `{"code":1,"deviceID":"0","payload":{"functionID":1001,"params":{"0":0},"requestID":"1","timestamp":1798746915827},"sign":"","version":"1.0"}`

func TestWireFormatAndSignature(t *testing.T) {
	srv, rec := server(t, func(int, *http.Request) (int, string) { return 200, okReply })
	l, err := Acquire(&fakeTerm{prints: []string{printFor(srv, "tok", true)}}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Call(1001, map[string]any{"b": "x", "a": 1}); err != nil {
		t.Fatal(err)
	}
	if err := l.Call(1022, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`{"code":3,"payload":{"functionID":1001,"requestID":"1","params":{"a":1,"b":"x"}}}`,
		`{"code":3,"payload":{"functionID":1022,"requestID":"2","params":{}}}`,
	}
	got := rec.all()
	for i, w := range want {
		if got[i] != (seen{w, signed(w, "tok")}) {
			t.Errorf("request %d = %+v, want body %s signed with the token", i+1, got[i], w)
		}
	}
	if url, auth := l.Endpoint(); url != srv.URL || !auth {
		t.Errorf("endpoint %s %v, want %s true", url, auth, srv.URL)
	}
}

func TestUnsignedWhenTheServiceSaysSo(t *testing.T) {
	srv, rec := server(t, func(int, *http.Request) (int, string) { return 200, okReply })
	l, _ := Acquire(&fakeTerm{prints: []string{printFor(srv, "tok", false)}}, "127.0.0.1")
	if err := l.Call(1019, nil); err != nil {
		t.Fatal(err)
	}
	if got := rec.all(); got[0].auth != "" {
		t.Errorf("Auth header %q without auth", got[0].auth)
	}
}

// After a controller restart the old port is closed: the request never left, so it goes again to the new port.
func TestClosedPortIsReadAgainAndResent(t *testing.T) {
	srv, rec := server(t, func(int, *http.Request) (int, string) { return 200, okReply })
	gone := httptest.NewServer(http.NotFoundHandler())
	stale := printFor(gone, "old", true)
	gone.Close()
	term := &fakeTerm{prints: []string{stale, printFor(srv, "new", true)}}
	l, _ := Acquire(term, "127.0.0.1")
	if err := l.Call(1022, nil); err != nil {
		t.Fatalf("not recovered: %v", err)
	}
	if got := rec.all(); len(got) != 1 || len(term.calls) != 4 {
		t.Errorf("%d requests and %d terminal commands, want 1 and 4", len(got), len(term.calls))
	}
}

// A token the controller has replaced is refused: nothing ran, so it is read again and the request resent.
func TestRefusedTokenIsReadAgainAndResent(t *testing.T) {
	first := `{"code":3,"payload":{"functionID":1022,"requestID":"1","params":{}}}`
	srv, rec := server(t, func(_ int, r *http.Request) (int, string) {
		if r.Header.Get("Auth") == signed(first, "old") {
			return 401, "bad sign"
		}
		return 200, okReply
	})
	term := &fakeTerm{prints: []string{printFor(srv, "old", true), printFor(srv, "new", true)}}
	l, _ := Acquire(term, "127.0.0.1")
	if err := l.Call(1022, nil); err != nil {
		t.Fatalf("not recovered: %v", err)
	}
	got := rec.all()
	if len(got) != 2 || got[0].body != first || got[1] != (seen{first, signed(first, "new")}) {
		t.Errorf("want the same request again with the new token, got %+v", got)
	}
}

// Whatever may have reached the robot is sent once only.
func TestNoResendWhenTheRobotMayHaveActed(t *testing.T) {
	for _, c := range []struct {
		name  string
		reply func(int, *http.Request) (int, string)
		err   string
	}{
		{"timeout", func(int, *http.Request) (int, string) { time.Sleep(400 * time.Millisecond); return 200, okReply }, "Timeout"},
		{"server error", func(int, *http.Request) (int, string) { return 500, "busy" }, "http 500: busy"},
		{"broken reply", func(int, *http.Request) (int, string) { return 200, "not json" }, "is not JSON"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv, rec := server(t, c.reply)
			term := &fakeTerm{prints: []string{printFor(srv, "tok", true)}}
			l, _ := Acquire(term, "127.0.0.1")
			l.http = &http.Client{Timeout: 150 * time.Millisecond, Transport: &http.Transport{DisableKeepAlives: true}}
			err := l.Call(1001, nil)
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("error %v, want one containing %q", err, c.err)
			}
			time.Sleep(500 * time.Millisecond) // a resend would arrive in this time
			if got := rec.all(); len(got) != 1 || len(term.calls) != 4 {
				t.Errorf("%d requests and %d terminal commands, want 1 and 4 (read again, not resent)", len(got), len(term.calls))
			}
		})
	}
}

// An answer that says no is an error, sent once; the endpoint was right, so it isn't read again.
func TestARefusalIsAnError(t *testing.T) {
	srv, rec := server(t, func(int, *http.Request) (int, string) { return 200, strings.Replace(okReply, `"0":0`, `"0":1`, 1) })
	term := &fakeTerm{prints: []string{printFor(srv, "tok", true)}}
	l, _ := Acquire(term, "127.0.0.1")
	var refused Refused
	if err := l.Call(1006, nil); !errors.As(err, &refused) || refused != (Refused{1006, 1}) {
		t.Errorf("error %v, want function 1006 refused with result 1", err)
	}
	if got := rec.all(); len(got) != 1 || len(term.calls) != 2 {
		t.Errorf("%d requests and %d terminal commands, want 1 and 2", len(got), len(term.calls))
	}
}

// However the controller answers a token it has replaced, the next request goes out with the new one.
func TestAFailureReadsTheEndpointAgainForTheNextRequest(t *testing.T) {
	srv, rec := server(t, func(_ int, r *http.Request) (int, string) {
		if r.Header.Get("Auth") == signed(`{"code":3,"payload":{"functionID":1022,"requestID":"1","params":{}}}`, "old") {
			return 500, "who are you"
		}
		return 200, okReply
	})
	l, _ := Acquire(&fakeTerm{prints: []string{printFor(srv, "old", true), printFor(srv, "new", true)}}, "127.0.0.1")
	if err := l.Call(1022, nil); err == nil {
		t.Fatal("a 500 counted as done")
	}
	if err := l.Call(1022, nil); err != nil {
		t.Fatalf("the next request failed too: %v", err)
	}
	second := `{"code":3,"payload":{"functionID":1022,"requestID":"2","params":{}}}`
	if got := rec.all(); len(got) != 2 || got[1] != (seen{second, signed(second, "new")}) {
		t.Errorf("requests %+v, want the failed one once, then the next one with the new token", got)
	}
}

func TestAcquireRefusesWhatItCannotUse(t *testing.T) {
	for _, c := range []struct {
		name string
		term *fakeTerm
		err  string
	}{
		{"terminal down", &fakeTerm{fail: errors.New("dial refused")}, "service_enable: dial refused"},
		{"no json", &fakeTerm{prints: []string{"command not found"}}, "parse local_conn print"},
		{"port 0", &fakeTerm{prints: []string{`{"is_enable_auth":true,"port":0,"token":"x"}`}}, "port 0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := Acquire(c.term, "127.0.0.1"); err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("error %v, want one containing %q", err, c.err)
			}
		})
	}
}

// controller marks itself ready with a bare Service; using one must fail cleanly, not panic.
func TestZeroServiceFailsCleanly(t *testing.T) {
	if err := new(Service).Call(1022, nil); err == nil {
		t.Error("a Service with no endpoint sent a request")
	}
}
