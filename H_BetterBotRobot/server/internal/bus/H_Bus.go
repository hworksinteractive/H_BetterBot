// Package bus sends control words on the robot's internal ZeroMQ bus, the way the
// vendor's own programs do: publishers dial the wlabs master on 5558 and send two
// frames, "#/<topic>" and a MessagePack payload.
package bus

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/go-zeromq/zmq4"
)

const DefaultAddr = "tcp://127.0.0.1:5558"

// The camera fill light is MCU light 2; sweepbot reads the word as
// [light][brightness][color][mode]. 100 is the brightness the vendor's
// perception uses, color 0 is white, mode 1 = on, 0 = off.
const (
	headlightOn  uint32 = 0x02640001
	headlightOff uint32 = 0x02640000
)

// A fresh PUB connection drops what it sends before the proxy has subscribed.
const settle = 700 * time.Millisecond

var (
	ErrNotConnected = errors.New("bus not connected yet")
	ErrSettling     = errors.New("bus connection still settling")
)

// Publisher never makes its caller wait: an RC session sends from its drive loop,
// where a stall would delay a stop. Connecting happens in Warm (in the background);
// a word sent before the connection is ready is refused, not delayed.
type Publisher struct {
	Addr string

	mu      sync.Mutex
	pub     zmq4.Socket
	since   time.Time
	warming bool
}

// Headlight switches the camera fill light. It only lights up while the robot is
// in work mode (a task or an RC session); on the station the camera is idle.
func (p *Publisher) Headlight(on bool) error {
	w := headlightOff
	if on {
		w = headlightOn
	}
	return p.send("/light_brightness", U32(w))
}

// Drive tells the motors a speed: x in m/s forward, turn in rad/s to the left. It lasts until the next message.
func (p *Publisher) Drive(x, turn float32) error { return p.send("/cmd_vel", twist(x, turn)) }

// Warm connects (the dial may retry for a few seconds). Call it in the background.
func (p *Publisher) Warm() error {
	p.mu.Lock()
	if p.pub != nil || p.warming {
		p.mu.Unlock()
		return nil
	}
	p.warming = true
	p.mu.Unlock()

	pub := zmq4.NewPub(context.Background())
	err := pub.Dial(p.Addr)

	p.mu.Lock()
	defer p.mu.Unlock()
	p.warming = false
	if err != nil {
		pub.Close()
		return err
	}
	p.pub, p.since = pub, time.Now()
	return nil
}

func (p *Publisher) send(topic string, payload []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pub == nil {
		go p.Warm()
		return ErrNotConnected
	}
	if time.Since(p.since) < settle {
		return ErrSettling
	}
	if err := p.pub.Send(zmq4.NewMsgFrom([]byte("#"+topic), payload)); err != nil {
		p.pub.Close()
		p.pub = nil
		go p.Warm()
		return err
	}
	return nil
}

// twist is a speed as the robot's own programs send it: two byte strings of three numbers, the way ahead and the turn.
// The 2 in the third place is in every one of the robot's; without it the motors ignore the message.
func twist(x, turn float32) []byte {
	ahead := append(number(x), 0xd0, 0, 0xd0, 2)
	around := append([]byte{0xd0, 0, 0xd0, 0}, number(turn)...)
	b := append([]byte{0xc4, byte(len(ahead))}, ahead...)
	return append(append(b, 0xc4, byte(len(around))), around...)
}

// number is a MessagePack int8 for a whole number, a float32 for any other, as the robot writes them.
func number(v float32) []byte {
	if n := int8(v); float32(n) == v {
		return []byte{0xd0, byte(n)}
	}
	return binary.BigEndian.AppendUint32([]byte{0xca}, math.Float32bits(v))
}

// U32 is a MessagePack uint32 (0xce + 4 bytes big-endian), the robot's control word format.
func U32(v uint32) []byte {
	return []byte{0xce, byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
}
