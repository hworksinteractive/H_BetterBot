package homeassistant

import (
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/startup"
)

// brokerAway takes every connection and drops it at once, counting them: a broker paho can't get through to.
func brokerAway(t *testing.T) (addr string, tries *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	tries = &atomic.Int32{}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			tries.Add(1)
			c.Close()
		}
	}()
	return "tcp://" + ln.Addr().String(), tries
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("waited 3 s for %s", what)
}

// With real paho: a broker that can't be reached holds nothing up. The polls go on, new settings take over while
// paho is still trying, the replaced connection stops trying, and the robot isn't read for a broker that isn't there.
func TestABrokerThatCantBeReachedHoldsNothingUp(t *testing.T) {
	saved := retryEvery
	retryEvery = 50 * time.Millisecond
	t.Cleanup(func() { retryEvery = saved })
	first, firstTries := brokerAway(t)
	second, secondTries := brokerAway(t)

	r := newRig(t)
	cfg := r.cfg
	cfg.PollEvery = 100 * time.Millisecond
	cfg.UseMQTT(startup.MQTT{Broker: first, BaseTopic: "hbetterbot", DiscoveryPrefix: "homeassistant", ClientID: "c"})
	b := New(cfg, r.robot, r.api, r.sets, testRooms, quiet())
	stop, done := make(chan struct{}), make(chan error, 1)
	go func() { done <- b.Run(stop) }()

	waitFor(t, "paho to try the first broker", func() bool { return firstTries.Load() > 1 })
	waitFor(t, "the polls", func() bool { return r.count("/cc/db/print_clean_mode") >= 3 })
	b.Reconfigure(startup.MQTT{Broker: second, BaseTopic: "hbetterbot", DiscoveryPrefix: "homeassistant", ClientID: "c"})
	waitFor(t, "paho to try the new broker", func() bool { return secondTries.Load() > 0 })
	if got := b.CurrentMQTT().Broker; got != second {
		t.Errorf("settings in force: %s", got)
	}
	time.Sleep(100 * time.Millisecond)
	n := firstTries.Load()
	time.Sleep(400 * time.Millisecond)
	if firstTries.Load() != n {
		t.Errorf("the replaced connection is still trying (%d, then %d)", n, firstTries.Load())
	}
	if b.BrokerUp() || r.count("/cc/brain/print") != 0 {
		t.Errorf("connected %v, the robot's state read %d times for no broker", b.BrokerUp(), r.count("/cc/brain/print"))
	}

	close(stop)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not stop")
	}
}
