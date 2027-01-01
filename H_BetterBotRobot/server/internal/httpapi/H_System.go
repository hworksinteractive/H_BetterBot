package httpapi

import (
	"errors"
	"net"
	"net/http"
	"net/url"

	"github.com/go-fuego/fuego"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/device"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/remoteaccess"
)

// RemoteAccess is the relay tunnel as the System page sees it.
type RemoteAccess interface {
	Status() remoteaccess.Tunnel
	Wake()
}

type AwaySetup struct {
	Text string `json:"text"`
}

// AwayLink is what the apps scan to connect: the robot's home address and, once a relay is set up, the
// relay's address and key. Never the password.
type AwayLink struct {
	Link   string `json:"link"`
	Name   string `json:"name"`
	Home   string `json:"home"`
	Remote string `json:"remote,omitempty"`
}

type Switch struct {
	Enabled bool `json:"enabled"`
}

type SshKeyText struct {
	Key string `json:"key"`
}

// system is the System page. Everything under /api/home answers the home network only (guard), so nobody outside
// can change how the robot is reached.
func (rt routes) system(api *fuego.Server) {
	fuego.Get(api, "/home/away", noBody(func() (Away, error) {
		return rt.remoteStatus(), nil
	}), fuego.OptionOperationID("getAway"))
	fuego.Post(api, "/home/away/setup", withBody(rt.setUpRemote), fuego.OptionOperationID("setUpAway"))
	fuego.Post(api, "/home/away/off", noBody(func() (Away, error) {
		if rt.d.Remote != nil && rt.d.TunnelPath != "" {
			if err := remoteaccess.Remove(rt.d.TunnelPath); err != nil {
				return Away{}, err
			}
			rt.d.Logger.Info("remote access turned off")
			rt.d.Remote.Wake()
		}
		return rt.remoteStatus(), nil
	}), fuego.OptionOperationID("turnOffAway"))
	fuego.Get(api, "/home/away/link", rt.connectLink, fuego.OptionOperationID("getAwayLink"))

	fuego.Get(api, "/home/away/options", noBody(func() (AwayOptions, error) {
		if rt.d.RemoteOptions == nil {
			return AwayOptions{}, nil
		}
		return AwayOptions(rt.d.RemoteOptions.Get()), nil
	}), fuego.OptionOperationID("getAwayOptions"))
	fuego.Put(api, "/home/away/options", withBody(func(in AwayOptions) (AwayOptions, error) {
		if rt.d.RemoteOptions == nil {
			return AwayOptions{}, errors.New("remote options are not available on this robot")
		}
		if err := rt.d.RemoteOptions.Set(remoteaccess.Options(in)); err != nil {
			return AwayOptions{}, err
		}
		rt.d.Logger.Info("remote options changed", "camera", in.Camera, "drive", in.Drive)
		return in, nil
	}), fuego.OptionOperationID("setAwayOptions"))

	fuego.Get(api, "/home/cloud", noBody(func() (Cloud, error) {
		return Cloud(rt.d.System.Cloud()), nil
	}), fuego.OptionOperationID("getCloud"))
	fuego.Put(api, "/home/cloud", withBody(rt.setCloud), fuego.OptionOperationID("setCloud"))

	fuego.Get(api, "/home/ssh", noBody(func() (Ssh, error) {
		return sshOut(rt.d.System.SSH()), nil
	}), fuego.OptionOperationID("getSsh"))
	fuego.Put(api, "/home/ssh", withBody(func(in Switch) (OK, error) {
		return done(rt.d.System.SetSSHEnabled(in.Enabled))
	}), fuego.OptionOperationID("setSsh"))
	fuego.Post(api, "/home/ssh/keys", withBody(func(in SshKeyText) (OK, error) {
		return done(rt.d.System.AddKey(in.Key))
	}), fuego.OptionOperationID("addSshKey"))
	fuego.Post(api, "/home/ssh/keys/remove", withBody(func(in SshKeyText) (OK, error) {
		return done(rt.d.System.RemoveKey(in.Key))
	}), fuego.OptionOperationID("removeSshKey"))
}

func (rt routes) remoteStatus() Away {
	if rt.d.Remote == nil {
		return Away{State: "off"}
	}
	return Away(rt.d.Remote.Status())
}

// setUpRemote takes the setup text a relay printed, checks it points at this robot's web port, saves it and
// connects.
func (rt routes) setUpRemote(in AwaySetup) (Away, error) {
	if rt.d.Remote == nil || rt.d.TunnelPath == "" {
		return Away{}, errors.New("remote access is not available on this robot")
	}
	login, err := remoteaccess.ParseSetup(in.Text)
	if err != nil {
		return Away{}, fuego.BadRequestError{Title: err.Error()}
	}
	port := "8080"
	if _, p, err := net.SplitHostPort(rt.d.Addr); err == nil && p != "" {
		port = p
	}
	if err := remoteaccess.CheckTarget(login, port); err != nil {
		return Away{}, fuego.BadRequestError{Title: err.Error()}
	}
	if err := remoteaccess.Install(rt.d.TunnelPath, login); err != nil {
		return Away{}, fuego.BadRequestError{Title: "the setup text does not work: " + err.Error()}
	}
	rt.d.Logger.Info("remote access set up", "relay", login.RelayURL)
	rt.d.Remote.Wake()
	return rt.remoteStatus(), nil
}

// connectLink is the link in the apps' QR code. Its home address is the one this page was opened with, so it is
// right for this network.
func (rt routes) connectLink(c fuego.ContextNoBody) (AwayLink, error) {
	home := "http://" + c.Request().Host
	out := AwayLink{Name: rt.d.RobotName, Home: home}
	q := url.Values{"v": {"1"}, "name": {rt.d.RobotName}, "home": {home}}
	if rt.d.TunnelPath != "" {
		if login, _, err := remoteaccess.Load(rt.d.TunnelPath); err == nil && login.RelayURL != "" && login.RelayKey != "" {
			out.Remote = login.RelayURL
			q.Set("remote", login.RelayURL)
			q.Set("key", login.RelayKey)
		}
	}
	out.Link = "hbetterbot://connect?" + q.Encode()
	return out, nil
}

// setCloud turns the SwitchBot cloud on or off. An off that changed nothing (no local cloud, a step that failed
// and was put back) is a 409 with the reason; one that got through with problems is a failure that says so.
func (rt routes) setCloud(in Switch) (OK, error) {
	if !in.Enabled && !rt.d.AllowCloudOff {
		return OK{}, fuego.ForbiddenError{Title: "This robot is set up to keep the cloud on."}
	}
	err := rt.d.System.SetCloudEnabled(in.Enabled)
	if refused := (device.Refused{}); errors.As(err, &refused) {
		return OK{}, fuego.HTTPError{Err: err, Title: err.Error(), Detail: err.Error(), Status: http.StatusConflict}
	}
	return done(err)
}
