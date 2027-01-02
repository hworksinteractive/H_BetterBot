// H Better Bot runs on the robot beside its own software: the web page and API, Home Assistant over MQTT, the
// local cloud, remote access and updates.
package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/go-fuego/fuego"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/access"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bus"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/controller"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/device"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/funcapi"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/homeassistant"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/httpapi"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/lastrun"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/localcloud"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/passes"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/remoteaccess"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/robotid"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/robotsettings"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/roomorder"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/software"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/speaker"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/startup"
)

// A release build sets both: -ldflags "-X main.version=<tag> -X main.updateRepo=<owner/repo>". Without a
// repository the robot takes signed uploads only.
var (
	version    = "dev"
	updateRepo = ""
)

func main() {
	configPath := flag.String("config", "", "path to JSON config file")
	writeSpec := flag.Bool("openapi", false, "write the web API OpenAPI spec (openapi.json) and exit")
	selftest := flag.Bool("selftest", false, "check that this build can run here (config, web page) and exit; the updater runs a new build this way before switching to it")
	flag.Parse()

	if *writeSpec {
		httpapi.New(httpapi.Parts{Logger: slog.New(slog.NewTextHandler(os.Stderr, nil)), SpecOnly: true}).OutputOpenAPISpec()
		return
	}
	cfg, err := startup.Read(*configPath)
	if err != nil {
		quit(slog.New(slog.NewTextHandler(os.Stderr, nil)), "config", err)
	}
	// before the log opens: a self-test must not rotate the running build's logs
	if *selftest {
		exe, err := os.Executable()
		if err == nil {
			exe, err = filepath.EvalSymlinks(exe)
		}
		if err != nil {
			fmt.Println("selftest failed:", err)
			os.Exit(1)
		}
		os.Exit(selfTest(cfg, exe))
	}
	log := openLog(cfg.LogDir)
	slog.SetDefault(log) // the web server's own lines too: the boot hook's file is never rotated
	updater := software.New(updateRepo, version, cfg.BinPath, cfg.WebStatic, log)
	run(cfg, *configPath, updater, log)
}

// selfTest is the updater's check of a new build before it switches: the config loads, the build sits in the
// folder the config names and the page is there. The folder check refuses a build that an older robot's updater
// staged in its old folder: that robot has to be moved to the new layout first. The updater reads the printed answer.
func selfTest(cfg startup.Settings, exe string) int {
	home := filepath.Dir(cfg.BinPath)
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	if filepath.Dir(exe) != home {
		fmt.Println("selftest failed: this build belongs in", home, "not in", filepath.Dir(exe))
		return 1
	}
	web := software.SlotWeb(cfg.WebStatic)
	if cfg.WebStatic != "" {
		if _, err := os.Stat(filepath.Join(web, "index.html")); err != nil {
			fmt.Println("selftest failed: no web page in", web)
			return 1
		}
	}
	fmt.Println(software.SelfTestAnswer(version, web))
	return 0
}

func quit(log *slog.Logger, what string, err error) {
	log.Error(what, "err", err)
	os.Exit(1)
}

// run starts every part and keeps going until SIGINT or SIGTERM. Nothing waits for the robot's controller: the
// page starts at once and robot commands answer "not ready" until it does.
func run(cfg startup.Settings, configPath string, updater *software.Installer, log *slog.Logger) {
	if cfg.Listen != "" {
		go confirmWhenServing(cfg.Listen, updater, log) // first, so an update that hangs anywhere below goes back too
	}
	terminal := bot.NewClient(cfg.TerminalAddr, cfg.DialTimeout, cfg.ReadIdle)
	defer terminal.Close()
	rb := bot.New(terminal)
	api := controller.New(nil)
	// every clean, whoever starts it, keeps to the water levels the pump table really has
	api.Allow = func(m bot.CleanMode) error { return bot.CheckModeWater(m, cfg.MCUParamPath) }
	go reachController(api, terminal, log)

	order := &roomorder.Store{Path: cfg.RoomOrderPath}
	rooms := roomList(cfg.MapFolder, rb, order)
	logins, err := access.Load(cfg.AuthPath)
	if err != nil {
		quit(log, "auth store", err)
	}
	if !logins.HasPassword() {
		log.Warn("the robot has no password yet: open its page to choose one")
	}

	sys := device.New(rb, log)
	rb.CloudOff = sys.CloudOff
	// a water settings change cut off by a crash or a power cut is undone before anything can clean with it
	sys.RecoverPumpTable(cfg.MCUParamPath)
	// the cloud switch outlives this program: with the cloud off, the stand-ins start again at every start
	sys.SyncStandIns()
	local, closeCloud := startLocalCloud(cfg, sys, log)
	defer closeCloud()
	settings := &robotsettings.Robot{File: robotsettings.OnTheRobot, Local: local, CloudOff: sys.CloudOff}

	bridge := homeassistant.New(cfg, rb, api, settings, rooms, log)
	static := software.WebFor(cfg.WebStatic, version) // this build's page: its slot's own folder after an update
	updater.ConfigPath = configPath
	updater.ServingWeb = static
	updater.AllowUnsigned = cfg.AllowUnsignedUpdates

	runs := &lastrun.Recorder{
		TrailFile: cfg.TrailFile, Dir: cfg.RunsDir, Keep: 100, MapFolder: cfg.MapFolder, Device: cfg.DeviceID,
		Mode: bridge.CleanMode, Logger: log,
		RunState: func() string {
			st, _ := rb.Read() // never fails: an unknown state is ""
			return st.RunState
		},
	}
	runs.Load()
	// 3 passes and more: the same rooms again once the robot is back, washed and charged. The runner sees every
	// command from anywhere and every start and end of a run; a plan is never saved.
	plans := &passes.Runner{API: api, Read: rb.Read, Log: log}
	api.Watch(plans.Observe)
	runs.OnStarted, runs.OnEnded = plans.RunStarted, plans.RunEnded
	bridge.Clean = plans.Start
	// the relay tunnel (nothing opened on the router) and the upload of finished runs: off until tunnel.json exists
	// and the robot has a password
	remote := &remoteaccess.Agent{Path: cfg.TunnelPath, Runs: runs, Logger: log, Ready: logins.HasPassword}
	runs.OnSaved = remote.Kick
	robotBus := &bus.Publisher{Addr: bus.DefaultAddr}
	go warmBus(robotBus, log)

	if cfg.Listen != "" {
		security := fuego.NewSecurity()
		security.ExpiresInterval = 30 * 24 * time.Hour
		parts := httpapi.Parts{
			Commands: api, Robot: rb, TerminalAddr: cfg.TerminalAddr, Rooms: rooms, MQTT: bridge, Passes: plans, Runs: runs, Lights: robotBus, Wheels: robotBus,
			MapFolder: cfg.MapFolder, TrailFile: cfg.TrailFile, SavedMQTTFile: cfg.SavedMQTTFile, PumpTablePath: cfg.MCUParamPath,
			RoomOrder: order, Pump: sys, Settings: settings,
			Docked: func() bool {
				st, err := rb.Read()
				return err == nil && st.Docked && st.HAState == "docked"
			},
			System: sys, Update: updater, Remote: remote,
			RemoteOptions: &remoteaccess.OptionsStore{Path: cfg.RemoteOptionsPath},
			TunnelPath:    cfg.TunnelPath, AllowCloudOff: cfg.AllowCloudOff,
			Auth: logins, Tokens: security, AllowPublicClients: cfg.AllowPublicClients,
			RobotName: cfg.RobotName, RobotID: robotid.Ensure(cfg.RobotIDPath, log), Version: version,
			Addr: cfg.Listen, PageDir: static, Logger: log,
		}
		if loud := speaker.Find(log); loud != nil {
			parts.Speaker = loud
		}
		web := httpapi.New(parts)
		go func() {
			log.Info("web server starting", "addr", cfg.Listen, "static", static)
			// without the page nobody can reach or update the robot: the boot loop starts us again, and goes back
			// to the previous build first if this one is an update that hasn't proved itself
			if err := web.Run(); err != nil {
				quit(log, "web server", err)
			}
		}()
	}

	stop := make(chan struct{})
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-signals
		log.Info("shutting down")
		httpapi.StopDriving()
		close(stop)
	}()
	go runs.Run(stop)
	go plans.Run(stop)
	go updater.RunChecks(stop) // 2 minutes after the start, then daily; only with a release repository
	go remote.Run(stop)
	go sys.WatchSSH(stop)

	log.Info("H Better Bot starting", "version", version, "robot", cfg.TerminalAddr, "broker", cfg.BrokerURL, "deviceId", cfg.DeviceID)
	firmware, _ := os.ReadFile("/opt/wlab/sweepbot/VERSION")
	log.Info("this robot", "model", cfg.Model, "firmware", strings.TrimSpace(string(firmware)),
		"waterFile", filepath.Base(cfg.MCUParamPath), "sha256", bot.FileSHA256(cfg.MCUParamPath))
	if err := bridge.Run(stop); err != nil {
		quit(log, "bridge", err)
	}
}

// reachController asks the robot's controller for its local API until it answers. After a fresh install that can
// take a long time; the wait grows to 30 s between tries.
func reachController(api *controller.API, terminal *bot.Client, log *slog.Logger) {
	for try := 1; ; try++ {
		local, err := funcapi.Acquire(terminal, "127.0.0.1")
		if err == nil {
			api.Set(local)
			url, signed := local.Endpoint()
			log.Info("funcapi ready", "url", url, "auth", signed, "attempt", try)
			return
		}
		if try <= 5 || try%20 == 0 {
			log.Warn("funcapi acquire failed, retrying", "attempt", try, "err", err)
		}
		time.Sleep(min(time.Duration(try)*3*time.Second, 30*time.Second))
	}
}

// startLocalCloud starts the robot's own MQTT cloud. It runs all the time but matters only with the SwitchBot
// cloud off. Without it the cloud can't be turned off and the device settings (sent over it) can't be changed:
// props stays nil.
func startLocalCloud(cfg startup.Settings, sys *device.System, log *slog.Logger) (props robotsettings.Props, stop func()) {
	sim, err := localcloud.New(localcloud.Config{Port: 8883, Dir: cfg.LocalCloudDir, Logger: log})
	if err == nil {
		err = sim.Start()
	}
	if err != nil {
		log.Error("local cloud", "err", err)
		return nil, func() {}
	}
	sys.UseLocalCloud(sim.CACertPath(), sim.ClientCertPath(), sim.ClientKeyPath(), sim.ForgetSettings)
	go func() {
		if err := sys.RenewCloudOff(); err != nil {
			log.Error("the robot doesn't trust the local cloud's new certificate", "err", err)
		}
	}()
	return sim, func() { sim.Close() }
}

// warmBus connects to the robot's bus now (headlight, Bypass sensors), so it is ready long before anyone drives.
func warmBus(robotBus *bus.Publisher, log *slog.Logger) {
	for try := 0; ; try++ {
		err := robotBus.Warm()
		if err == nil {
			return
		}
		if try == 0 {
			log.Warn("bus publisher not up yet, retrying", "err", err)
		}
		time.Sleep(5 * time.Second)
	}
}

// roomList is the rooms from the map's labels, the file the map editor changes, so a rename shows at once; else
// the robot's own list. Both in the order chosen in the apps, so every list agrees.
func roomList(mapDir string, rb *bot.Robot, order *roomorder.Store) func() []bot.Room {
	return func() []bot.Room {
		labels, err := controller.LoadLabels(mapDir)
		if err != nil || len(labels.Data) == 0 {
			rooms, _ := rb.Rooms()
			return order.Apply(rooms)
		}
		rooms := make([]bot.Room, len(labels.Data))
		for i, l := range labels.Data {
			rooms[i] = bot.Room{ID: l.ID, Name: l.Name}
		}
		return order.Apply(rooms)
	}
}
