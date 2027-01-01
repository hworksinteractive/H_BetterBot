package homeassistant

import (
	"strings"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/startup"
)

func stopped(t *testing.T, stop chan struct{}, done chan error) {
	t.Helper()
	close(stop)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not stop")
	}
}

// A stop from Home Assistant goes out beside the poll: a read of the robot can hang for a long time, and the stop
// must not wait behind it. Every state publish is held here, so Run's own poll never ends until the test lets go.
func TestAStopDoesntWaitForAPoll(t *testing.T) {
	r := newRig(t)
	b := r.hub()
	c := newFakeClient()
	saved := newClient
	newClient = func(o *mqtt.ClientOptions) mqtt.Client { c.opts = o; return c }
	t.Cleanup(func() { newClient = saved })
	command := b.link.Load().t.at("command")

	b.pubMu.Lock()
	stop, done := make(chan struct{}), make(chan error, 1)
	go func() { done <- b.Run(stop) }()
	waitFor(t, "the command subscription", func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.handlers[command] != nil
	})
	r.take()
	c.deliver(t, command, "stop")
	waitFor(t, "the stop to reach the robot while the poll hangs", func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return len(r.bodies) > 0
	})
	b.pubMu.Unlock()
	stopped(t, stop, done)
}

// Without a broker the hub still reads the robot's mode (the web page shows it) and still sets one.
func TestNoBrokerStillReadsAndSetsTheMode(t *testing.T) {
	r := newRig(t)
	cfg := r.cfg
	cfg.UseMQTT(startup.MQTT{Broker: "", BaseTopic: "hbetterbot", DiscoveryPrefix: "homeassistant", ClientID: "c"})
	b := New(cfg, r.robot, r.api, r.sets, testRooms, quiet())
	stop, done := make(chan struct{}), make(chan error, 1)
	go func() { done <- b.Run(stop) }()
	want := bot.CleanMode{Type: "sweep", FanLevel: 3, WaterLevel: 1, Times: 2}
	waitFor(t, "the robot's mode", func() bool { return b.CleanMode() == want })
	if b.BrokerUp() {
		t.Error("connected without a broker")
	}
	r.take()
	next := bot.CleanMode{Type: "sweep_mop", FanLevel: 2, WaterLevel: 2, Times: 1}
	if err := b.SetCleanMode(next); err != nil {
		t.Fatalf("set without a broker: %v", err)
	}
	if lines, bodies := r.take(); len(lines)+len(bodies) == 0 {
		t.Error("the new mode never reached the robot")
	}
	if got := b.CleanMode(); got != next {
		t.Errorf("mode after the set: %+v", got)
	}
	stopped(t, stop, done)
}

// paho calls OnConnect again after a dropped connection, and the broker may have lost everything: the discovery,
// online, the subscriptions and the state all go out again, and a command after it still reaches the robot.
func TestAReconnectionAnnouncesAndListensAgain(t *testing.T) {
	r := newRig(t)
	b := r.hub()
	c := connected(t, b)
	l := b.link.Load()
	configs := func(sent map[string]sent) (n int) {
		for topic := range sent {
			if strings.HasSuffix(topic, "/config") {
				n++
			}
		}
		return n
	}
	first := configs(c.published())
	c.mu.Lock()
	c.handlers = map[string]mqtt.MessageHandler{}
	c.mu.Unlock()
	r.take()

	b.onConnect(l)
	b.drain()
	again := c.published()
	if n := configs(again); n != first || n == 0 {
		t.Errorf("%d configs after the reconnection, %d at the first connection", n, first)
	}
	if again[l.t.at("availability")].payload != "online" {
		t.Errorf("availability after the reconnection: %+v", again[l.t.at("availability")])
	}
	if _, ok := again[l.t.at("state")]; !ok {
		t.Error("no state after the reconnection")
	}
	r.take()
	c.deliver(t, l.t.at("command"), "pause")
	b.drain()
	if _, bodies := r.take(); len(bodies) == 0 {
		t.Error("a pause after the reconnection didn't reach the robot")
	}
}

// A room renamed in the map editor shows in Home Assistant at once, not at the next poll.
func TestARoomRenameShowsAtOnce(t *testing.T) {
	r := newRig(t)
	b := r.hub()
	c := connected(t, b)
	c.published()
	b.rooms = func() []bot.Room { return []bot.Room{{ID: "ROOM_001", Name: "Pantry"}} }
	b.RoomsEdited()
	state := c.published()[b.link.Load().t.at("state")].payload
	if !strings.Contains(state, `"segments":{"ROOM_001":"Pantry"}`) {
		t.Errorf("state after the rename: %s", state)
	}
}
