package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-fuego/fuego"
	"github.com/golang-jwt/jwt/v5"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/access"
)

// sessionCookie carries the web page's token: HttpOnly so the page's scripts never see it, SameSite=Strict so no
// other site can make the browser send it. Not Secure: the robot serves plain HTTP at home, and a Secure cookie
// would never be stored there. The relays pass only this name through, and a new name signs every open page out once.
const sessionCookie = "hbb_session"

// RobotInfo is public: the apps recognize the robot on the network with it before they sign in.
type RobotInfo struct {
	SetupRequired bool   `json:"needsPassword"`
	Product       string `json:"product"`
	Version       string `json:"version"`
	// RobotReady is false until the robot's controller has answered (just after a start or an install).
	RobotReady bool `json:"ready"`
	// RobotID is the robot's own random id (absent when it couldn't be saved). The apps pin it at sign-in and send
	// a saved password or token only to the robot that shows the same id.
	RobotID string `json:"robotId,omitempty"`
}

type Password struct {
	Password string `json:"password"`
}

type PasswordChange struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

type Token struct {
	Token string `json:"token"`
}

type Session struct {
	Authenticated bool `json:"signedIn"`
}

// openRoutes answer without a token: the apps must see whether the robot still needs its password and get a
// token. Signing out works with an expired token too, or a stale session could never be cleared.
var openRoutes = map[string]bool{
	"/api/robot":               true,
	"/api/home/password/first": true,
	"/api/session/start":       true,
	"/api/session/end":         true,
}

// signedInOnly lets an /api request through only with a valid token, from the Authorization header or the session
// cookie.
func signedInOnly(d Parts) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if why := notSignedIn(d, r); why != "" {
				refuse(w, why, http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// refuse answers a request that never reaches its route with the reason in the "error" key.
func refuse(w http.ResponseWriter, why string, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": why})
}

// notSignedIn says why a request that needs a token may not pass, "" when it may. The apps know both texts.
func notSignedIn(d Parts, r *http.Request) string {
	if openRoutes[strings.TrimSuffix(r.URL.Path, "/")] {
		return ""
	}
	bearer := fuego.TokenFromHeader(r)
	if cookie, err := r.Cookie(sessionCookie); bearer == "" && err == nil {
		bearer = cookie.Value
	}
	if bearer == "" {
		return "authentication required"
	}
	token, err := d.Tokens.ValidateToken(bearer)
	if err != nil || token.Claims.(jwt.MapClaims)[passwordClaim] != d.Auth.Stamp() {
		return "invalid or expired token"
	}
	return ""
}

// passwordClaim is the token's stamp of the password it was made with: a new password ends every other sign-in.
const passwordClaim = "pw"

// newToken signs a token for the password in use.
func (d Parts) newToken() (string, error) {
	return d.Tokens.GenerateToken(jwt.MapClaims{"sub": "admin", passwordClaim: d.Auth.Stamp()})
}

// passwordChanged says whether the password has changed since this call: a camera stream or a drive runs long after
// its token was checked.
func (rt routes) passwordChanged() func() bool {
	now := rt.d.Auth.Stamp()
	return func() bool { return rt.d.Auth.Stamp() != now }
}

func (rt routes) auth(api *fuego.Server) {
	guesses := newLoginGuard()

	fuego.Get(api, "/robot", noBody(func() (RobotInfo, error) {
		return RobotInfo{
			SetupRequired: !rt.d.Auth.HasPassword(),
			Product:       Product,
			Version:       rt.d.Version,
			RobotReady:    rt.d.Commands.Ready(),
			RobotID:       rt.d.RobotID,
		}, nil
	}), fuego.OptionOperationID("getRobot"))

	fuego.Post(api, "/home/password/first", func(c fuego.ContextWithBody[Password]) (Token, error) {
		in, err := c.Body()
		if err != nil {
			return Token{}, err
		}
		if err := rt.d.Auth.SetFirst(in.Password); err != nil {
			return Token{}, fuego.BadRequestError{Title: err.Error()}
		}
		rt.d.Logger.Info("admin password configured")
		return rt.signIn(c.Response())
	}, fuego.OptionOperationID("setFirstPassword"))

	// wrong passwords from one caller wait longer and longer (loginGuard), here and in a password change
	fuego.Post(api, "/session/start", func(c fuego.ContextWithBody[Password]) (Token, error) {
		in, err := c.Body()
		if err != nil {
			return Token{}, err
		}
		var token Token
		err = guesses.try(c.Response(), c.Request(), func() (err error) {
			if !rt.d.Auth.IsPassword(in.Password) {
				return access.ErrWrongPassword
			}
			token, err = rt.signIn(c.Response())
			return err
		})
		if errors.Is(err, access.ErrWrongPassword) {
			rt.d.Logger.Warn("failed login attempt", "caller", loginKey(c.Request()))
			return Token{}, fuego.UnauthorizedError{Title: "incorrect password"}
		}
		return token, err
	}, fuego.OptionOperationID("signIn"))

	// only the robot can clear an HttpOnly cookie
	fuego.Post(api, "/session/end", func(c fuego.ContextNoBody) (OK, error) {
		c.SetCookie(http.Cookie{Name: sessionCookie, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
		return done(nil)
	}, fuego.OptionOperationID("signOut"))

	// signedInOnly has checked the token already: getting here is the answer
	fuego.Get(api, "/session", noBody(func() (Session, error) {
		return Session{Authenticated: true}, nil
	}), fuego.OptionOperationID("getSession"))

	fuego.Post(api, "/home/password", func(c fuego.ContextWithBody[PasswordChange]) (Token, error) {
		in, err := c.Body()
		if err != nil {
			return Token{}, err
		}
		var token Token
		err = guesses.try(c.Response(), c.Request(), func() (err error) {
			if err := rt.d.Auth.Change(in.CurrentPassword, in.NewPassword); err != nil {
				return fuego.BadRequestError{Err: err, Title: err.Error()}
			}
			rt.d.Logger.Info("admin password changed")
			token, err = rt.signIn(c.Response())
			return err
		})
		if errors.Is(err, access.ErrWrongPassword) {
			rt.d.Logger.Warn("failed password change", "caller", loginKey(c.Request()))
		}
		return token, err
	}, fuego.OptionOperationID("changePassword"))
}

// signIn makes a token, sets it as the session cookie for the page and returns it for the apps' header.
func (rt routes) signIn(w http.ResponseWriter) (Token, error) {
	signed, err := rt.d.newToken()
	if err != nil {
		return Token{}, err
	}
	lasts := int(rt.d.Tokens.ExpiresInterval.Seconds())
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: signed, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: lasts})
	return Token{Token: signed}, nil
}
