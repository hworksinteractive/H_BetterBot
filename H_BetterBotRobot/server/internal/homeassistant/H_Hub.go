package homeassistant

import (
	"encoding/json"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/controller"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/guess"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/passes"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/robotsettings"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/startup"
)

// Hub shows the robot in Home Assistant over MQTT and runs what Home Assistant sends back. It also keeps the
// clean mode and the passes for the web page, so a change reaches the robot once and is announced once, wherever
// it was made.
type Hub struct {
	cfg   startup.Settings // its MQTT part is the link's, which Reconfigure replaces
	robot *bot.Robot
	api   *controller.API
	sets  *robotsettings.Robot
	rooms func() []bot.Room
	lg    *slog.Logger

	// Clean starts a clean with its passes; nil sends it to the robot as one clean.
	Clean func(t passes.Target, mode bot.CleanMode, n int) error

	link        atomic.Pointer[link]
	newSettings chan startup.MQTT
	jobs        chan func()

	// What a command just changed stands in until the robot reports it, for one poll at most.
	state    *guess.Status[string]
	drying   *guess.Status[bool]
	modeWant *guess.Status[bot.CleanMode]

	modeMu sync.Mutex // one mode change at a time, from the read to the robot's answer
	mu     sync.Mutex
	mode   bot.CleanMode
	known  bool // mode was read from the robot
	custom int  // passes above the robot's 2 (0: none); they count only while the robot's mode says 2

	pubMu        sync.Mutex // one state publish at a time, so states go out in the order they were read
	burstOn      atomic.Bool
	waterChecked atomic.Int64 // when lowerUntunedWater last looked at the pump table (unix ns)
}

// link is one broker connection and the settings it was made from.
type link struct {
	client   mqtt.Client // nil while no broker is set
	t        topics
	settings startup.MQTT
	up       atomic.Bool // the broker has answered
}

func newLink(s startup.MQTT, deviceID string) *link {
	return &link{settings: s, t: topics(s.BaseTopic + "/" + deviceID)}
}

// for the tests
var (
	newClient  = mqtt.NewClient
	retryEvery = 30 * time.Second // paho's own default
)

func New(cfg startup.Settings, r *bot.Robot, api *controller.API, sets *robotsettings.Robot, rooms func() []bot.Room, log *slog.Logger) *Hub {
	lg := slog.Default()
	if log != nil {
		lg = log
	}
	window := cfg.PollEvery + 5*time.Second // a poll and a slow answer
	h := &Hub{
		cfg: cfg, robot: r, api: api, sets: sets, rooms: rooms, lg: lg,
		newSettings: make(chan startup.MQTT, 1),
		jobs:        make(chan func(), 32),
		state:       guess.NewStatus[string](window),
		drying:      guess.NewStatus[bool](window),
		modeWant:    guess.NewStatus[bot.CleanMode](window),
		mode:        bot.DefaultMode(),
		custom:      savedPasses(cfg.PassesPath),
	}
	h.link.Store(newLink(cfg.MQTT(), cfg.DeviceID))
	return h
}

// Run keeps the hub going until stop: the broker link and a poll every PollEvery. Home Assistant's messages
// run beside it, one at a time in the order they came, so a stop never waits for a slow read of the robot.
func (h *Hub) Run(stop <-chan struct{}) error {
	worked := make(chan struct{})
	go func() {
		defer close(worked)
		for {
			select {
			case <-stop:
				return
			case job := <-h.jobs:
				job()
			}
		}
	}()
	h.connect(h.link.Load().settings)
	every := time.NewTicker(h.cfg.PollEvery)
	defer every.Stop()
	h.poll()
	for {
		select {
		case <-stop:
			<-worked
			h.disconnect()
			return nil
		case <-every.C:
			h.poll()
		case s := <-h.newSettings:
			h.lg.Info("mqtt settings changed, connecting again", "broker", s.Broker)
			h.disconnect()
			h.connect(s)
		}
	}
}

// poll reads the robot's mode (the web page shows it, MQTT or not) and sends the state.
func (h *Hub) poll() {
	h.syncMode()
	h.sendState()
}

// connect makes the link for s. paho keeps trying in the background, and nothing here waits for it: a broker that
// can't be reached never holds up the polls or the next settings. Without a broker there is no link until the page
// sets one.
func (h *Hub) connect(s startup.MQTT) {
	l := newLink(s, h.cfg.DeviceID)
	if s.Broker == "" {
		h.link.Store(l)
		h.lg.Info("no mqtt broker set yet: waiting for one from the web page")
		return
	}
	o := mqtt.NewClientOptions()
	o.AddBroker(s.Broker)
	o.SetClientID(s.ClientID)
	o.SetUsername(s.Username)
	o.SetPassword(s.Password)
	o.SetAutoReconnect(true)
	o.SetConnectRetry(true)
	o.SetConnectRetryInterval(retryEvery)
	o.SetWill(l.t.at("availability"), "offline", 1, true)
	o.SetOnConnectHandler(func(mqtt.Client) { h.onConnect(l) })
	o.SetConnectionLostHandler(func(_ mqtt.Client, err error) {
		l.up.Store(false)
		h.lg.Warn("mqtt link dropped", "err", err)
	})
	l.client = newClient(o)
	h.link.Store(l)
	l.client.Connect() // its token completes only once connected: onConnect takes it from there
}

// disconnect says offline (the will covers a crash) and closes the link; a connection still being tried stops too.
func (h *Hub) disconnect() {
	l := h.link.Load()
	if l.client == nil {
		return
	}
	h.publish(l.t.at("availability"), true, "offline")
	l.up.Store(false)
	l.client.Disconnect(500)
}

// onConnect runs at every connection, a reconnection too: discovery, online, the subscriptions, then a poll. A
// link that Reconfigure has replaced meanwhile is left alone.
func (h *Hub) onConnect(l *link) {
	if h.link.Load() != l {
		return
	}
	l.up.Store(true)
	h.lg.Info("mqtt link up", "broker", l.settings.Broker)
	h.announce()
	h.publish(l.t.at("availability"), true, "online")
	h.subscribe(l)
	h.poll() // paho runs this in its own goroutine
}

// queue hands a message's work to Run's worker. paho delivers the messages in order and must not be kept waiting
// (its docs), so a handler only queues. A full queue drops it: Home Assistant shows the state it gets back.
func (h *Hub) queue(job func()) bool {
	select {
	case h.jobs <- job:
		return true
	default:
		return false
	}
}

// on subscribes to one command topic of the link. The broker hands a retained message out again at every connection:
// left out, or the robot would drive off by itself after each one.
func (h *Hub) on(l *link, topic string, handle func(payload []byte)) {
	tok := l.client.Subscribe(topic, 1, func(_ mqtt.Client, m mqtt.Message) {
		if m.Retained() {
			h.lg.Warn("mqtt command ignored: it was sent retained", "topic", topic)
			return
		}
		payload := m.Payload()
		if !h.queue(func() { handle(payload) }) {
			h.lg.Error("mqtt message dropped: the queue is full", "topic", topic)
		}
	})
	if tok.Wait() && tok.Error() != nil {
		h.lg.Error("could not subscribe", "topic", topic, "err", tok.Error())
	}
}

// publish sends text, or anything else as JSON, at QoS 1. Nothing goes out before the broker has answered: paho
// would keep every poll while it can't reach it, and onConnect sends everything again anyway.
func (h *Hub) publish(topic string, retained bool, v any) {
	l := h.link.Load()
	if l.client == nil || !l.up.Load() {
		return
	}
	msg, isText := v.(string)
	if !isText {
		js, err := json.Marshal(v)
		if err != nil {
			h.lg.Error("could not encode the payload", "topic", topic, "err", err)
			return
		}
		msg = string(js)
	}
	l.client.Publish(topic, 1, retained, msg)
}

// BrokerUp says whether the broker has answered.
func (h *Hub) BrokerUp() bool { return h.link.Load().up.Load() }

// CurrentMQTT is the MQTT settings in force.
func (h *Hub) CurrentMQTT() startup.MQTT { return h.link.Load().settings }

// Reconfigure asks Run to connect with new settings. A request still waiting is replaced by the newest.
func (h *Hub) Reconfigure(s startup.MQTT) {
	select {
	case <-h.newSettings: // the older request, never acted on
	default:
	}
	h.newSettings <- s
}

// RoomsEdited sends the rooms now, so a rename shows in Home Assistant before the next poll.
func (h *Hub) RoomsEdited() { h.sendState() }
