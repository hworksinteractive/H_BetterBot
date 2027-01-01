package homeassistant

import "testing"

const explore = "/cc/iot/sim/explore" // a terminal command that drives the robot

// The terminal can do anything, and a broker often lets anyone publish: a raw line runs only when the config says so.
func TestRawTerminalLinesAreOffUnlessAllowed(t *testing.T) {
	for _, allowed := range []bool{false, true} {
		r := newRig(t)
		r.cfg.AllowTerminalCommands = allowed
		b := r.hub()
		for _, payload := range []string{explore, `{"command":"` + explore + `"}`} {
			b.sendCommand([]byte(payload))
			if lines, _ := r.take(); (len(lines) == 1) != allowed {
				t.Errorf("allowed %v, %s: the terminal got %q", allowed, payload, lines)
			}
		}
		b.sendCommand([]byte(`{"command":"clean_rooms","params":["ROOM_001"]}`))
		if _, bodies := r.take(); cleans(bodies) != 1 {
			t.Errorf("allowed %v: a room clean sent %q", allowed, bodies)
		}
	}
}

func TestAnAreaNeedsThreePoints(t *testing.T) {
	r := newRig(t)
	b := r.hub()
	for params, want := range map[string]int{
		`[[0,0],[1,1]]`:                   0,
		`{"polygon":[[0,0],[1,1]]}`:       0,
		`[[0,0],[1,0],[1,1]]`:             1,
		`{"polygon":[[0,0],[1,0],[1,1]]}`: 1,
	} {
		b.sendCommand([]byte(`{"command":"clean_area","params":` + params + `}`))
		if _, bodies := r.take(); cleans(bodies) != want {
			t.Errorf("%s: sent %q", params, bodies)
		}
	}
}

// A command sent retained comes again at every connection: the robot must not start cleaning each time.
func TestARetainedCommandIsIgnored(t *testing.T) {
	r := newRig(t)
	b := r.hub()
	c := connected(t, b)
	r.take()
	topic := b.link.Load().t.at("command")
	c.handlers[topic](c, fakeMessage{topic: topic, payload: []byte("start"), retained: true})
	b.drain()
	if _, bodies := r.take(); len(bodies) != 0 {
		t.Errorf("a retained start went to the robot: %q", bodies)
	}
	c.deliver(t, topic, "start")
	b.drain()
	if _, bodies := r.take(); cleans(bodies) != 1 {
		t.Errorf("a live start sent %q", bodies)
	}
}
