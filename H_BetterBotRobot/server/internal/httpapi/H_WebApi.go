// Package httpapi is the robot's HTTP side: the JSON API the web page and the apps use (described as OpenAPI) and
// the web page itself.
package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-fuego/fuego"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/access"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/controller"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/device"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/funcapi"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/lastrun"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/passes"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/robotsettings"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/roomorder"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/software"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/startup"
)

// Product is how this build names itself to the apps (GET /api/robot).
const Product = "H Better Bot"

// Bridge is the Home Assistant bridge as the API sees it. It also owns the clean mode, so the page, the
// apps and Home Assistant all read and change the same one.
type Bridge interface {
	CurrentMQTT() startup.MQTT
	BrokerUp() bool
	Reconfigure(startup.MQTT)
	RoomsEdited()
	CleanMode() bot.CleanMode
	SetCleanMode(bot.CleanMode) error
	// Passes is what a clean runs, 1 to bot.PassesMax; the robot itself keeps at most 2.
	Passes() int
	SetCleanModePasses(bot.CleanMode, int) error
}

// Parts is everything the API works with. A nil part turns its routes off, except with SpecOnly.
type Parts struct {
	// the robot
	Commands     *controller.API
	Robot        *bot.Robot
	TerminalAddr string // the robot's control port, which driving talks to directly
	Rooms        func() []bot.Room
	MQTT         Bridge
	Passes       *passes.Runner // repeats a clean of 3 passes and more; nil = cleans go straight to the robot
	Runs         *lastrun.Recorder
	Lights       Lights  // the headlight while driving (nil = none)
	Wheels       Wheels  // Bypass sensors while driving (nil = the apps don't offer it)
	Speaker      Speaker // Talk while driving (the same)

	// the map and the robot's files
	MapFolder     string
	TrailFile     string
	SavedMQTTFile string
	PumpTablePath string
	RoomOrder     *roomorder.Store
	// Pump writes a changed pump table and Docked says the robot rests on its dock with nothing running. Both nil =
	// the water settings are read only.
	Pump   PumpInstaller
	Docked func() bool
	// Settings is the robot's own settings (child lock, drying, volume and the like).
	Settings *robotsettings.Robot

	// the system page
	System        *device.System
	Update        *software.Installer
	Remote        RemoteAccess // the relay tunnel, for its status (nil = not running)
	RemoteOptions RemoteOptionsStore
	TunnelPath    string // the relay login the setup text writes
	AllowCloudOff bool

	// who may call
	Auth               *access.Admin
	Tokens             fuego.Security
	AllowPublicClients bool // callers from public addresses too (off: home network and VPN only)

	RobotName string
	RobotID   string // the robot's own random id ("" = none)
	Version   string
	Addr      string
	PageDir   string
	Logger    *slog.Logger
	// SpecOnly registers every route whatever is nil, for the OpenAPI file; nothing is served.
	SpecOnly bool
}

// answerWithin is how long a route may take. A water change waits for the robot's motor service to load it, and once
// more to go back when it doesn't, 30 s each.
const answerWithin = 2 * time.Minute

// routes is the API's handlers; each route is one method.
type routes struct{ d Parts }

// New builds the API on d.Addr, the web page included.
func New(d Parts) *fuego.Server {
	// no line per request: the apps ask every few seconds, and the log sits on the robot's small flash
	server := fuego.NewServer(fuego.WithAddr(d.Addr), fuego.WithSerializer(fuego.SendJSON),
		fuego.WithLoggingMiddleware(fuego.LoggingConfig{DisableRequest: true, DisableResponse: true}),
		fuego.WithGlobalMiddlewares(answerAfterBody),
		fuego.WithEngineOptions(fuego.WithErrorHandler(answerError)))
	server.WriteTimeout = answerWithin
	spec := &server.OpenAPI.Config
	spec.Disabled = !d.SpecOnly // the spec is a file for the page's build, the robot doesn't serve it
	spec.JSONFilePath = "openapi.json"
	spec.DisableLocalSave = !d.SpecOnly
	spec.SpecURL = "/api/openapi.json"
	spec.DisableSwaggerUI = true
	spec.DisableDefaultServer = true
	spec.PrettyFormatJSON = true

	api := fuego.Group(server, "/api")
	if !d.SpecOnly {
		fuego.Use(api, guard(d.RemoteOptions, d.AllowPublicClients))
		fuego.Use(api, signedInOnly(d))
	}
	rt := routes{d}
	rt.auth(api)
	rt.drive(api)
	rt.inUse(api)
	rt.robot(api)
	rt.cleaning(api)
	if d.SpecOnly || (d.Commands != nil && d.MapFolder != "") {
		rt.mapEditor(api)
	}
	if d.SpecOnly || d.System != nil {
		rt.system(api)
	}
	if d.SpecOnly || d.Update != nil {
		rt.updates(api)
	}
	if d.SpecOnly || d.MQTT != nil {
		rt.mqtt(api)
	}
	// fuego names an operation after its handler (here mostly a closure: "func12") and describes it by Go paths;
	// both would reach the spec and the page's generated client. Each route is known by its operation id instead.
	for _, item := range server.OpenAPI.Description().Paths.Map() {
		for _, op := range item.Operations() {
			op.Summary = ""
			if _, own, ok := strings.Cut(op.Description, "---\n\n"); ok {
				op.Description = own
			}
		}
	}
	servePage(server, d.PageDir, d.Logger)
	return server
}

// answerError gives every failure a JSON body with its sentence: fuego would send a plain error as "{}".
func answerError(ctx context.Context, err error) error {
	var status fuego.ErrorWithStatus
	switch {
	case errors.Is(err, controller.ErrNotReady):
		const starting = "The robot is still starting. Try again in a moment."
		err = fuego.HTTPError{Err: err, Title: starting, Detail: starting, Status: http.StatusServiceUnavailable}
	case errors.As(err, new(funcapi.Refused)):
		const refused = "The robot refused that, so nothing was changed."
		err = fuego.HTTPError{Err: err, Title: refused, Detail: refused, Status: http.StatusConflict}
	case errors.As(err, &status):
	default:
		err = fuego.HTTPError{Err: err, Detail: err.Error()}
	}
	return fuego.HandleHTTPError(ctx, err)
}

// withBody hands a route its decoded request body.
func withBody[B, R any](handle func(B) (R, error)) func(fuego.ContextWithBody[B]) (R, error) {
	return func(c fuego.ContextWithBody[B]) (R, error) {
		in, err := c.Body()
		if err != nil {
			var none R
			return none, err
		}
		return handle(in)
	}
}

// noBody is a route that needs nothing from the request.
func noBody[R any](handle func() (R, error)) func(fuego.ContextNoBody) (R, error) {
	return func(fuego.ContextNoBody) (R, error) { return handle() }
}

// smallBody is the most answerAfterBody waits for: more than any route's JSON, less than an uploaded build.
const smallBody = 64 << 10

// answerAfterBody reads what is left of a small body before the answer goes out: a route that needs none, a refusal, a
// wrong address. To a client that asked for "Connection: close" the connection would otherwise close over the unread
// body, and Windows then throws the answer away with it.
func answerAfterBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		if r.ContentLength > 0 && r.ContentLength <= smallBody && r.Header.Get("Expect") == "" {
			io.Copy(io.Discard, r.Body)
		}
	})
}

// done is the answer of a route that only does something.
func done(err error) (OK, error) { return OK{OK: err == nil}, err }

// OK is the answer of a route that only does something.
type OK struct {
	OK bool `json:"ok"`
}

// servePage serves the web page from root: a file when it exists, else index.html, so the page's own links work
// when opened directly. Nothing under /api.
func servePage(server *fuego.Server, root string, log *slog.Logger) {
	if root == "" {
		return
	}
	files := http.FileServer(http.Dir(root))
	start := filepath.Join(root, "index.html")
	fuego.Handle(server, "/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api"):
			http.NotFound(w, r)
		case isFile(filepath.Join(root, filepath.Clean(r.URL.Path))):
			files.ServeHTTP(w, r)
		default:
			http.ServeFile(w, r, start)
		}
	}))
	log.Info("serving the web page", "path", root)
}

// isFile says whether path is a file, not a folder.
func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
