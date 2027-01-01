package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-fuego/fuego"
	"github.com/golang-jwt/jwt/v5"
)

// The guard's own answer: a route that refuses a wrong password itself answers 401 too, but not with this.
const guardRefusal = "authentication required"

// Nothing but the sign-in routes answers on a robot that has no password yet, or without a token, also not a
// form post (a browser sends that to another site without asking first).
func TestOnlySignInAnswersWithoutAToken(t *testing.T) {
	srv, d := newRig(t)
	if d.Auth.HasPassword() {
		t.Fatal("a fresh robot has a password")
	}
	routes := specRoutes(t)
	if len(routes) < 40 {
		t.Fatalf("%d routes: the spec looks cut short", len(routes))
	}
	public := map[string]bool{"/api/robot": true, "/api/home/password/first": true, "/api/session/start": true, "/api/session/end": true}
	routes["/api/drive"] = []string{"GET"}
	routes["/api/camera/live"] = []string{"GET"}
	for path, methods := range routes {
		for _, method := range methods {
			kinds := map[string]string{"json": "application/json"}
			if method == "POST" {
				kinds["form"] = "application/x-www-form-urlencoded"
			}
			for kind, contentType := range kinds {
				req := lanRequest(method, path, strings.NewReader("{}"))
				req.Header.Set("Content-Type", contentType)
				rec := serve(srv, req)
				refused := rec.Code == http.StatusUnauthorized && strings.Contains(rec.Body.String(), guardRefusal)
				if refused == public[path] {
					t.Errorf("%s %s (%s): %d %s, public %v", method, path, kind, rec.Code, rec.Body.String(), public[path])
				}
			}
		}
	}
}

// Only a token this start of the robot signed gets in, from the header or the page's cookie.
func TestWhichTokensGetIn(t *testing.T) {
	srv, d := newRig(t)
	ours := signedIn(t, d)
	other := d
	other.Tokens = fuego.NewSecurity() // the key lives in memory: every start signs with a new one
	lastStart := signedIn(t, other)
	noStamp, err := d.Tokens.GenerateToken(jwt.MapClaims{"sub": "admin"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		header string
		cookie string
		gets   bool
	}{
		{"nothing", "", "", false},
		{"an empty bearer", "Bearer ", "", false},
		{"garbage", "Bearer not.a.token", "", false},
		{"basic auth", "Basic abc", "", false},
		{"no scheme", "nonsense", "", false},
		{"a token of the last start", "Bearer " + lastStart, "", false},
		{"a token of no password", "Bearer " + noStamp, "", false},
		{"a garbage cookie", "", "not.a.token", false},
		{"our token", "Bearer " + ours, "", true},
		{"our cookie", "", ours, true},
	} {
		req := lanRequest("GET", "/api/session", nil)
		if c.header != "" {
			req.Header.Set("Authorization", c.header)
		}
		if c.cookie != "" {
			req.AddCookie(&http.Cookie{Name: "hbb_session", Value: c.cookie})
		}
		rec := serve(srv, req)
		if got := rec.Code == http.StatusOK; got != c.gets {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body.String())
		}
	}
}

// The first password is set once, by whoever comes first; after that only signing in works.
func TestTheFirstPasswordThenSigningIn(t *testing.T) {
	srv, _ := newRig(t)
	setupRequired := func() bool {
		var st RobotInfo
		if err := json.Unmarshal(ask(srv, "GET", "/api/robot", "", "").Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		return st.SetupRequired
	}
	if !setupRequired() {
		t.Fatal("a fresh robot doesn't ask for its password")
	}
	if rec := postAs(t, srv, "/api/home/password/first", `{"password":"short"}`, ""); rec.Code != http.StatusBadRequest {
		t.Errorf("a short password: %d", rec.Code)
	}
	token := tokenIn(t, postAs(t, srv, "/api/home/password/first", `{"password":"correct-horse"}`, ""))
	if rec := ask(srv, "GET", "/api/session", "", token); rec.Code != http.StatusOK {
		t.Errorf("the setup's token: %d", rec.Code)
	}
	if rec := postAs(t, srv, "/api/home/password/first", `{"password":"someone-else"}`, ""); rec.Code != http.StatusBadRequest {
		t.Errorf("a second setup: %d", rec.Code)
	}
	if setupRequired() {
		t.Error("still asks for a password after the setup")
	}
	if rec := postAs(t, srv, "/api/session/start", `{"password":"wrong-horse"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("a wrong password: %d", rec.Code)
	}
	tokenIn(t, postAs(t, srv, "/api/session/start", `{"password":"correct-horse"}`, ""))
}

// A new password signs every other session out, from the header and the cookie; the one that changed it goes on with
// the token it is sent.
func TestANewPasswordSignsTheOthersOut(t *testing.T) {
	srv, _ := newRig(t)
	mine := tokenIn(t, postAs(t, srv, "/api/home/password/first", `{"password":"correct-horse"}`, ""))
	lost := tokenIn(t, postAs(t, srv, "/api/session/start", `{"password":"correct-horse"}`, ""))
	if rec := postAs(t, srv, "/api/home/password", `{"currentPassword":"correct-horse","newPassword":"short"}`, mine); rec.Code != http.StatusBadRequest {
		t.Fatalf("a short new password: %d %s", rec.Code, rec.Body)
	}
	if rec := ask(srv, "GET", "/api/session", "", lost); rec.Code != http.StatusOK {
		t.Fatalf("a refused change signed out: %d", rec.Code)
	}
	fresh := tokenIn(t, postAs(t, srv, "/api/home/password", `{"currentPassword":"correct-horse","newPassword":"battery-staple"}`, mine))
	for name, c := range map[string]struct {
		token string
		code  int
	}{"the lost phone": {lost, 401}, "the token before the change": {mine, 401}, "the new token": {fresh, 200}} {
		rec := ask(srv, "GET", "/api/session", "", c.token)
		if rec.Code != c.code || c.code == 401 && !strings.Contains(rec.Body.String(), `{"error":"invalid or expired token"}`) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	req := lanRequest("GET", "/api/session", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: lost})
	if rec := serve(srv, req); rec.Code != http.StatusUnauthorized {
		t.Errorf("the lost cookie: %d", rec.Code)
	}
}

// The public status names the robot's own id, so the apps send a saved login only to the robot they signed in to;
// a robot without an id leaves it out.
func TestTheStatusNamesTheRobot(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	srv, _ := newRigWith(t, func(d *Parts) { d.RobotID = id; d.Version = "1.0.4" })
	var st RobotInfo
	if err := json.Unmarshal(ask(srv, "GET", "/api/robot", "", "").Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if want := (RobotInfo{SetupRequired: true, Product: Product, Version: "1.0.4", RobotID: id}); st != want {
		t.Errorf("status %+v, want %+v", st, want)
	}
	srv, _ = newRig(t)
	if body := ask(srv, "GET", "/api/robot", "", "").Body.String(); strings.Contains(body, "robotId") {
		t.Errorf("a robot without an id: %s", body)
	}
}

// The page's cookie: HttpOnly, SameSite=Strict, the whole site, as long as the token, and not Secure (the robot
// serves plain HTTP at home, where a Secure cookie is never stored). Signing out expires it, session or not.
func TestTheSessionCookie(t *testing.T) {
	srv, d := newRig(t)
	for _, path := range []string{"/api/home/password/first", "/api/session/start"} {
		rec := postAs(t, srv, path, `{"password":"owner-password"}`, "")
		c := cookieCalled(rec, "hbb_session") // pinned: the relays pass only this name
		if c == nil {
			t.Fatalf("%s: no cookie (%d)", path, rec.Code)
		}
		if c.Value != tokenIn(t, rec) || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Secure ||
			time.Duration(c.MaxAge)*time.Second != d.Tokens.ExpiresInterval {
			t.Errorf("%s: cookie %+v", path, c)
		}
	}
	rec := postAs(t, srv, "/api/session/end", "", "")
	if c := cookieCalled(rec, "hbb_session"); rec.Code != http.StatusOK || c == nil || c.MaxAge >= 0 {
		t.Errorf("signing out: %d %+v", rec.Code, c)
	}
}
