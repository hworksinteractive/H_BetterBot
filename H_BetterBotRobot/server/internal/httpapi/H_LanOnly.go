package httpapi

import (
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/remoteaccess"
)

// RemoteOptionsStore holds the two switches for callers from outside the home.
type RemoteOptionsStore interface {
	Get() remoteaccess.Options
	Set(remoteaccess.Options) error
}

// guard runs in front of every /api request and the camera stream:
//   - a direct caller from a public address is refused (a router port forward
//     to the robot then fails closed; use a VPN or the relay instead);
//   - a remote caller (the tunnel, anything behind a proxy, a public address
//     that is let in) never reaches the home-only routes, and reaches the
//     camera and the wheels only when those switches are on.
func guard(opts RemoteOptionsStore, allowPublic bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !allowPublic && !homeAddress(callerIP(r)) {
				refuse(w, "this robot only answers on the home network or through your VPN", http.StatusForbidden)
				return
			}
			if remoteCaller(r) {
				p := cleanPath(r.URL.Path)
				o := remoteaccess.Options{}
				if opts != nil {
					o = opts.Get()
				}
				switch {
				case lanOnlyRoute(p):
					refuse(w, "only on the home network", http.StatusForbidden)
					return
				case !o.Camera && (p == "/api/camera" || strings.HasPrefix(p, "/api/camera/")):
					refuse(w, "the camera is off for access from outside the home (System page, at home)", http.StatusForbidden)
					return
				case !o.Drive && (p == "/api/drive" || strings.HasPrefix(p, "/api/drive/")):
					refuse(w, "driving is off for access from outside the home (System page, at home)", http.StatusForbidden)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// remoteCaller: a loopback caller is the tunnel (on the robot itself only our
// own update check asks, for the open status and the page), a forwarding header
// means a proxy (Caddy, cloudflared on a home server) passed the request on. A
// public address and one we can't read count as remote too.
func remoteCaller(r *http.Request) bool {
	for _, h := range []string{"X-Forwarded-For", "Forwarded", "X-Real-Ip", "Cf-Connecting-Ip"} {
		if r.Header.Get(h) != "" {
			return true
		}
	}
	ip := callerIP(r)
	return ip.IsLoopback() || !homeAddress(ip)
}

func callerIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return nil
	}
	return net.ParseIP(host)
}

// cgnat is 100.64.0.0/10, where VPNs like Tailscale put their members; Go's
// IsPrivate leaves it out.
var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// homeAddress reports whether a direct caller is on the home network: private
// and link-local ranges, VPN addresses, and the robot's own subnets (a router
// may hand out global IPv6 addresses on the LAN).
func homeAddress(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || cgnat.Contains(ip) {
		return true
	}
	for _, n := range ownNetworks() {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

var own struct {
	sync.Mutex
	nets []*net.IPNet
	at   time.Time
}

// ownNetworks are the robot's interface subnets, read at most once a minute.
func ownNetworks() []*net.IPNet {
	own.Lock()
	defer own.Unlock()
	if time.Since(own.at) > time.Minute {
		own.nets, own.at = nil, time.Now()
		if addrs, err := net.InterfaceAddrs(); err == nil {
			for _, a := range addrs {
				if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() {
					own.nets = append(own.nets, n)
				}
			}
		}
	}
	return own.nets
}

func cleanPath(p string) string {
	return strings.ToLower(path.Clean("/" + p))
}

// lanOnlyRoute: everything under /api/home works from the home network only (the password, SSH, the MQTT link, the cloud
// switch, remote access, installing software). The relay refuses the same prefix.
func lanOnlyRoute(p string) bool {
	p = cleanPath(p)
	return p == "/api/home" || strings.HasPrefix(p, "/api/home/")
}
