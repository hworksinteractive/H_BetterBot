package bus

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/go-zeromq/zmq4"
)

// The words sweepbot logged on a real robot:
// "light_brightness:02640001, 灯光编号:摄像头补光灯 亮度:100 灯色:白色 模式:常开" and 02640000 = 常灭.
func TestHeadlightWords(t *testing.T) {
	if got := U32(headlightOn); !bytes.Equal(got, []byte{0xce, 0x02, 0x64, 0x00, 0x01}) {
		t.Errorf("on = % x", got)
	}
	if got := U32(headlightOff); !bytes.Equal(got, []byte{0xce, 0x02, 0x64, 0x00, 0x00}) {
		t.Errorf("off = % x", got)
	}
}

// The bytes that drove a real robot over an edge on 01.01.2027.
func TestDriveWords(t *testing.T) {
	for _, c := range []struct {
		x, turn float32
		want    string
	}{
		{0.28, 0, "c409ca3e8f5c29d000d002c406d000d000d000"},
		{0, 0.8, "c406d000d000d002c409d000d000ca3f4ccccd"},
		{0, -0.8, "c406d000d000d002c409d000d000cabf4ccccd"},
		{0, 0, "c406d000d000d002c406d000d000d000"},
	} {
		if got := hex.EncodeToString(twist(c.x, c.turn)); got != c.want {
			t.Errorf("%v m/s, %v rad/s = %s, want %s", c.x, c.turn, got, c.want)
		}
	}
}

// A word before the connection is ready is refused at once, never waited for:
// the RC drive loop calls this.
func TestNeverWaits(t *testing.T) {
	p := &Publisher{Addr: "tcp://127.0.0.1:1"} // nothing listens there
	start := time.Now()
	err := p.Headlight(true)
	if !errors.Is(err, ErrNotConnected) {
		t.Fatalf("err = %v, want ErrNotConnected", err)
	}
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Errorf("Headlight took %v without a connection", d)
	}
}

// Against a real ZeroMQ subscriber standing in for the robot's bus: the word
// arrives as the robot's two frames once the connection has settled.
func TestWordReachesTheBus(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sub := zmq4.NewSub(ctx)
	defer sub.Close()
	if err := sub.Listen("tcp://127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	if err := sub.SetOption(zmq4.OptionSubscribe, ""); err != nil {
		t.Fatal(err)
	}
	p := &Publisher{Addr: "tcp://" + sub.Addr().String()}
	if err := p.Warm(); err != nil {
		t.Fatal(err)
	}
	if err := p.Headlight(true); !errors.Is(err, ErrSettling) {
		t.Fatalf("right after connecting: err = %v, want ErrSettling", err)
	}
	time.Sleep(settle + 50*time.Millisecond)
	if err := p.Headlight(true); err != nil {
		t.Fatal(err)
	}
	msg, err := sub.Recv()
	if err != nil {
		t.Fatal(err)
	}
	if len(msg.Frames) != 2 || string(msg.Frames[0]) != "#/light_brightness" || !bytes.Equal(msg.Frames[1], U32(headlightOn)) {
		t.Fatalf("got %q % x", msg.Frames[0], msg.Frames[1:])
	}
}
