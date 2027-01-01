package remoteaccess

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	chshare "github.com/jpillora/chisel/share"
	"github.com/jpillora/chisel/share/ccrypto"
	"github.com/jpillora/chisel/share/cio"
	"github.com/jpillora/chisel/share/cnet"
	"github.com/jpillora/chisel/share/settings"
	"github.com/jpillora/chisel/share/tunnel"
	"golang.org/x/crypto/ssh"
)

const (
	minWait  = 2 * time.Second
	maxWait  = time.Minute
	noFileRe = time.Minute // how often a missing login file is looked for again
	// A connection that lasted this long was a real one: the next failure starts
	// the backoff from the bottom again.
	stableConn = 30 * time.Second
	keepAlive  = 25 * time.Second
	handshake  = 30 * time.Second
)

// Tunnel is the relay connection as the System page shows it.
type Tunnel struct {
	// off = no login file, connecting, connected, waiting = failed, retrying at Retry
	State string    `json:"state"`
	Since time.Time `json:"since"`
	// Server is the tunnel host once a login file is found.
	Server string    `json:"server,omitempty"`
	Error  string    `json:"error,omitempty"`
	Retry  time.Time `json:"retry,omitempty,omitzero"`
	// The run upload: when the VPS last confirmed it has every run, and how many went up since start.
	RunsSynced time.Time `json:"runsSynced,omitempty,omitzero"`
	RunsSent   int       `json:"runsSent"`
	RunsError  string    `json:"runsError,omitempty"`
	// RunsOff: the relay keeps no run history (it answered 404), nothing is sent.
	RunsOff bool `json:"runsOff,omitempty"`
}

// Agent keeps the tunnel up and uploads finished runs. Zero value plus Path,
// Logger (and Runs for the upload) is ready; call Run once.
type Agent struct {
	Path   string // the login file
	Runs   RunSource
	Logger *slog.Logger
	// Ready gates the tunnel and the run upload: while it reports false (no robot
	// password set yet, so the robot would be open) remote access stays off.
	Ready func() bool

	mu      sync.Mutex
	shown   Tunnel
	lastErr string // the last failure logged, so a long outage logs once
	kick    chan struct{}
	// runs the VPS refused, by id -> the ended it was refused at (sync goroutine only)
	rejected map[string]int64
	once     sync.Once
	// wake ends a pause early; drop ends the running connection; rewire says
	// the connection ended because Wake asked for it (see Wake).
	wake   chan struct{}
	drop   context.CancelFunc
	rewire atomic.Bool
	// runsOffLogged: the relay keeps no run history, said once (sync goroutine only)
	runsOffLogged bool
}

func (a *Agent) init() {
	a.once.Do(func() {
		a.kick = make(chan struct{}, 1)
		a.wake = make(chan struct{}, 1)
		a.rejected = map[string]int64{}
		a.shown = Tunnel{State: "connecting", Since: time.Now()}
	})
}

// Status is a copy of the tunnel's current state.
func (a *Agent) Status() Tunnel {
	a.init()
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.shown
}

// Kick asks for a run upload soon. It never blocks (the run recorder calls it
// with its lock held).
func (a *Agent) Kick() {
	a.init()
	select {
	case a.kick <- struct{}{}:
	default:
	}
}

// Wake makes the agent read the login file again now, after a new relay was
// set up or remote access was turned off. A running connection is dropped.
func (a *Agent) Wake() {
	a.init()
	a.rewire.Store(true)
	a.mu.Lock()
	drop := a.drop
	a.mu.Unlock()
	if drop != nil {
		drop()
	}
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

// pause waits d, or less when stop closes or Wake is called.
func (a *Agent) pause(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	case <-a.wake:
	}
}

// Run keeps the tunnel up until stop closes.
func (a *Agent) Run(stop <-chan struct{}) {
	a.init()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-stop
		cancel()
	}()
	if a.Runs != nil {
		go a.syncLoop(ctx)
	}
	wait := minWait
	for ctx.Err() == nil {
		a.rewire.Store(false)
		f, remote, err := Load(a.Path)
		if errors.Is(err, ErrNoFile) {
			a.set(func(s *Tunnel) { *s = Tunnel{State: "off", Since: time.Now(), Error: err.Error()} })
			a.logOnce("remote access off", err)
			a.pause(ctx, noFileRe)
			continue
		}
		if a.Ready != nil && !a.Ready() {
			a.set(func(s *Tunnel) { *s = Tunnel{State: "off", Since: time.Now(), Error: "set the robot's password first"} })
			a.logOnce("remote access waits", errors.New("no robot password set"))
			a.pause(ctx, noFileRe)
			continue
		}
		var host string
		if err == nil {
			if u, perr := url.Parse(f.TunnelURL); perr == nil {
				host = u.Host
			}
			a.set(func(s *Tunnel) {
				if s.State != "connecting" {
					s.State, s.Since = "connecting", time.Now()
				}
				s.Server, s.Retry = host, time.Time{}
			})
			began := time.Now()
			connCtx, drop := context.WithCancel(ctx)
			a.mu.Lock()
			a.drop = drop
			a.mu.Unlock()
			if a.rewire.Load() {
				drop() // Wake came between reading the file and here: read it again
			}
			err = a.connectOnce(connCtx, f, remote, remote.Remote(), func() {
				a.set(func(s *Tunnel) { s.State, s.Since, s.Error = "connected", time.Now(), "" })
				a.lastErr = ""
				a.Logger.Info("remote access connected", "server", host)
				a.Kick()
			})
			drop()
			if ctx.Err() != nil {
				return
			}
			if a.rewire.Swap(false) {
				a.Logger.Info("remote access: login file changed, reconnecting")
				wait = minWait
				continue
			}
			if a.Status().State == "connected" {
				a.Logger.Info("remote access disconnected", "after", time.Since(began).Round(time.Second), "err", err)
			}
			if time.Since(began) >= stableConn {
				wait = minWait
			}
		}
		if err == nil {
			err = errors.New("closed by the server")
		}
		retry := time.Now().Add(wait)
		a.set(func(s *Tunnel) {
			s.State, s.Since, s.Error, s.Retry, s.Server = "waiting", time.Now(), err.Error(), retry, host
		})
		a.logOnce("remote access failed", err)
		a.pause(ctx, wait)
		wait = min(wait*2, maxWait)
	}
}

// connectOnce dials the tunnel, logs in, asks for the one reverse forward and
// serves it until the link drops. target is the only address the tunnel may
// dial (the remote's own). connected runs once the server accepted the forward.
func (a *Agent) connectOnce(ctx context.Context, f File, remote *settings.Remote, target string, connected func()) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	u, err := url.Parse(f.TunnelURL)
	if err != nil {
		return err
	}
	u.Scheme = strings.Replace(u.Scheme, "http", "ws", 1)
	if u.Port() == "" {
		if u.Scheme == "wss" {
			u.Host += ":443"
		} else {
			u.Host += ":80"
		}
	}
	d := websocket.Dialer{
		HandshakeTimeout: handshake,
		Subprotocols:     []string{chshare.ProtocolVersion},
		TLSClientConfig:  &tls.Config{MinVersion: tls.VersionTLS12},
	}
	ws, resp, err := d.DialContext(ctx, u.String(), nil)
	if err != nil {
		if resp != nil {
			return fmt.Errorf("tunnel: %s", resp.Status)
		}
		return err
	}
	conn := cnet.NewWebSocketConn(ws)
	defer conn.Close()
	// The SSH handshake has no timeout of its own on an existing connection.
	_ = conn.SetDeadline(time.Now().Add(handshake))
	stopClose := context.AfterFunc(ctx, func() { conn.Close() })
	defer stopClose()
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, "", &ssh.ClientConfig{
		User:            f.User,
		Auth:            []ssh.AuthMethod{ssh.Password(f.Password)},
		ClientVersion:   "SSH-" + chshare.ProtocolVersion + "-client",
		HostKeyCallback: pinned(f.Fingerprint),
	})
	if err != nil {
		if strings.Contains(err.Error(), "unable to authenticate") {
			return errors.New("the VPS refused the robot's login")
		}
		return err
	}
	defer sshConn.Close()
	ok, reply, err := sshConn.SendRequest("config", true,
		settings.EncodeConfig(settings.Config{Version: chshare.BuildVersion, Remotes: settings.Remotes{remote}}))
	if err != nil {
		return err
	}
	if !ok || len(reply) > 0 {
		return fmt.Errorf("the VPS refused the tunnel: %s", strings.TrimSpace(string(reply)))
	}
	_ = conn.SetDeadline(time.Time{})
	t := tunnel.New(tunnel.Config{
		Logger:    cio.NewLogger("remote"), // chisel's own lines stay off
		Outbound:  true,
		KeepAlive: keepAlive,
		ACL:       allowOnly(target, a.Logger),
	})
	connected()
	return t.BindSSH(ctx, sshConn, reqs, chans)
}

// allowOnly is the tunnel's dial filter. The VPS names the address for every
// connection it sends down the tunnel; stock chisel dials whatever it asks for,
// so a compromised VPS could reach the robot's unauthenticated control port or
// the home network. Only the web API port is ever dialled.
func allowOnly(target string, log *slog.Logger) func(string) bool {
	var refused atomic.Int32
	return func(addr string) bool {
		if addr == target {
			return true
		}
		if refused.Add(1) <= 3 {
			log.Warn("remote access: refused a connection the VPS asked for", "addr", addr)
		}
		return false
	}
}

func pinned(want string) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		if got := ccrypto.FingerprintKey(key); got != want {
			return fmt.Errorf("the VPS key fingerprint changed (%s)", got)
		}
		return nil
	}
}

func (a *Agent) set(fn func(*Tunnel)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	fn(&a.shown)
}

// logOnce logs a failure unless it is the same as the last one logged.
func (a *Agent) logOnce(msg string, err error) {
	if err.Error() == a.lastErr {
		return
	}
	a.lastErr = err.Error()
	a.Logger.Warn(msg, "err", err)
}
