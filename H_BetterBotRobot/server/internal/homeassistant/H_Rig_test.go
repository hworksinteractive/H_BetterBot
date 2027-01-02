package homeassistant

import (
	"bufio"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/controller"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/funcapi"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/robotsettings"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/startup"
)

// rig is a robot for the hub: control_center's terminal over TCP (state dumps, the clean mode, the local_conn
// print that leads funcapi to the controller) and the controller itself. Both keep what they were sent.
type rig struct {
	t     *testing.T
	cfg   startup.Settings
	robot *bot.Robot
	api   *controller.API
	props *fakeProps // the local cloud
	sets  *robotsettings.Robot

	mu      sync.Mutex
	answers map[string]string
	lines   []string // terminal commands
	bodies  []string // function API requests
	slow    time.Duration
}

const robotMode = `{"type":"sweep","fan_level":3,"water_level":1,"times":2}`

// No test leaves a burst of sends running into the next one; the burst has its own test.
func TestMain(m *testing.M) {
	burst = nil
	os.Exit(m.Run())
}

var testRooms = func() []bot.Room {
	return []bot.Room{{ID: "ROOM_001", Name: "Kitchen"}, {ID: "ROOM_002", Name: "Hall"}}
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, props: &fakeProps{values: map[int]any{}}}
	file := filepath.Join(t.TempDir(), "setting.json")
	if err := os.WriteFile(file, []byte(`{"is_enable_key":false,"smart_drying_mode":4,"volume":60}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r.sets = &robotsettings.Robot{File: file, Local: r.props, CloudOff: func() bool { return true }}
	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.bodies = append(r.bodies, string(body))
		slow := r.slow
		r.mu.Unlock()
		time.Sleep(slow)
		io.WriteString(w, `{"code":1,"payload":{"functionID":1,"requestID":"1","params":{"0":0}}}`)
	}))
	t.Cleanup(ctrl.Close)
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(ctrl.URL, "http://"))
	r.answers = map[string]string{
		"/cc/iot/local_conn/print": fmt.Sprintf("local_conn:\r\n{\"is_enable_auth\": false, \"port\": %s, \"token\": \"t\"}\r\n# ", port),
		"/cc/brain/print": `{"status":{"battery_percent":87,"fan_level":2,"curr_running_state":"Idle","is_charging":true,"is_on_base":true},` +
			`"faults":{"brush":["RollBrushStucked"]},"error_code_set":[12]}` + "\r\n# ",
		"/cc/iot/print":           `{"srv":{"state":0},"cloud_conn":{"is_connected":true}}` + "\r\n# ",
		"/cc/db/print_clean_mode": robotMode + "\r\n# ",
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				conn.Write([]byte("welcome\r\n"))
				lines := bufio.NewScanner(conn)
				for lines.Scan() {
					cmd := strings.TrimSpace(lines.Text())
					r.mu.Lock()
					r.lines = append(r.lines, cmd)
					answer, ok := r.answers[cmd]
					r.mu.Unlock()
					if !ok {
						answer = "ok\r\n# "
					}
					if answer != "" {
						conn.Write([]byte(answer))
					}
				}
			}()
		}
	}()
	term := bot.NewClient(ln.Addr().String(), time.Second, 20*time.Millisecond)
	t.Cleanup(func() { term.Close() })
	r.robot = bot.New(term)
	local, err := funcapi.Acquire(term, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	r.api = controller.New(local)
	r.cfg = startup.Settings{DeviceID: "switchbot_s20", RobotName: "S20", Model: "S20", PollEvery: 10 * time.Second}
	r.cfg.UseMQTT(startup.MQTT{Broker: "tcp://test:1883", BaseTopic: "hbetterbot", DiscoveryPrefix: "homeassistant", ClientID: "c"})
	r.take() // Acquire's own commands
	return r
}

// answer changes what the terminal prints for a command ("" = silence).
func (r *rig) answer(cmd, out string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answers[cmd] = out
}

// take returns what was sent since the last take: the terminal commands that change something (reads left out)
// and the function API bodies.
func (r *rig) take() (lines, bodies []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.lines {
		switch l {
		case "/cc/brain/print", "/cc/iot/print", "/cc/db/print_clean_mode", "/cc/db/print_map", "/cc/iot/local_conn/print", "/cc/iot/local_conn/service_enable":
		default:
			lines = append(lines, l)
		}
	}
	bodies = r.bodies
	r.lines, r.bodies = nil, nil
	return lines, bodies
}

// count is how often the terminal got cmd, reads included.
func (r *rig) count(cmd string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, l := range r.lines {
		if l == cmd {
			n++
		}
	}
	return n
}

func (r *rig) hub() *Hub {
	return New(r.cfg, r.robot, r.api, r.sets, testRooms, quiet())
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

type fakeProps struct {
	mu     sync.Mutex
	values map[int]any
}

func (p *fakeProps) Int(id, def int) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if v, ok := p.values[id].(int); ok {
		return v
	}
	return def
}

func (p *fakeProps) Bool(id int, def bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if v, ok := p.values[id].(bool); ok {
		return v
	}
	return def
}

func (p *fakeProps) Put(id int, v any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.values[id] = v
	return nil
}

// sent is one publish as the broker gets it.
type sent struct {
	qos      byte
	retained bool
	payload  string
}

// fakeClient stands in for paho: Connect runs the OnConnect handler at once, and messages are handed to the
// subscribed handler by deliver.
type fakeClient struct {
	mqtt.Client
	opts *mqtt.ClientOptions

	mu       sync.Mutex
	handlers map[string]mqtt.MessageHandler
	order    []string // topics in the order they were published
	last     map[string]sent
}

func newFakeClient() *fakeClient {
	return &fakeClient{handlers: map[string]mqtt.MessageHandler{}, last: map[string]sent{}}
}

func (c *fakeClient) Connect() mqtt.Token {
	if c.opts != nil && c.opts.OnConnect != nil {
		c.opts.OnConnect(c)
	}
	return &mqtt.DummyToken{}
}

func (c *fakeClient) IsConnected() bool       { return true }
func (c *fakeClient) Disconnect(quiesce uint) {}

func (c *fakeClient) Publish(topic string, qos byte, retained bool, payload any) mqtt.Token {
	c.mu.Lock()
	defer c.mu.Unlock()
	text, ok := payload.(string)
	if !ok {
		text = string(payload.([]byte))
	}
	c.order = append(c.order, topic)
	c.last[topic] = sent{qos, retained, text}
	return &mqtt.DummyToken{}
}

func (c *fakeClient) Subscribe(topic string, qos byte, h mqtt.MessageHandler) mqtt.Token {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.handlers[topic] = h
	return &mqtt.DummyToken{}
}

func (c *fakeClient) deliver(t *testing.T, topic, payload string) {
	t.Helper()
	c.mu.Lock()
	h := c.handlers[topic]
	c.mu.Unlock()
	if h == nil {
		t.Fatalf("nothing subscribed to %s", topic)
	}
	h(c, fakeMessage{topic: topic, payload: []byte(payload)})
}

// published returns the last publish per topic since the last call.
func (c *fakeClient) published() map[string]sent {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.last
	c.last, c.order = map[string]sent{}, nil
	return out
}

func (c *fakeClient) topics() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for t := range c.handlers {
		out = append(out, t)
	}
	return out
}

type fakeMessage struct {
	topic    string
	payload  []byte
	retained bool
}

func (m fakeMessage) Duplicate() bool   { return false }
func (m fakeMessage) Qos() byte         { return 1 }
func (m fakeMessage) Retained() bool    { return m.retained }
func (m fakeMessage) Topic() string     { return m.topic }
func (m fakeMessage) MessageID() uint16 { return 1 }
func (m fakeMessage) Payload() []byte   { return m.payload }
func (m fakeMessage) Ack()              {}

// connected makes the hub's link on a fake client and runs what its connection queued.
func connected(t *testing.T, b *Hub) *fakeClient {
	t.Helper()
	c := newFakeClient()
	saved := newClient
	newClient = func(o *mqtt.ClientOptions) mqtt.Client { c.opts = o; return c }
	t.Cleanup(func() { newClient = saved })
	b.connect(b.link.Load().settings)
	b.drain()
	return c
}

// drain runs what is queued, as Run would.
func (h *Hub) drain() {
	for {
		select {
		case job := <-h.jobs:
			job()
		default:
			return
		}
	}
}
