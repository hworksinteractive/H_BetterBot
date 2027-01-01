package localcloud

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	cloudHost  = "a1b2c3-ats.iot.eu-central-1.amazonaws.com"
	robotTopic = "v1_1/W3011020/ABCDEF123456/propertySet"
)

func startServer(t *testing.T, dir string) *StandIn {
	t.Helper()
	s, err := New(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// robot is a test client that talks to the server the way control_center does.
type robot struct {
	t *testing.T
	c *tls.Conn
	r *bufio.Reader
}

func dialRobot(t *testing.T, s *StandIn, cfg *tls.Config) *robot {
	t.Helper()
	return dialAt(t, s.Addr(), s.CACertPath(), cfg)
}

func dialAt(t *testing.T, addr, caPath string, cfg *tls.Config) *robot {
	t.Helper()
	pool := x509.NewCertPool()
	ca, _ := os.ReadFile(caPath)
	pool.AppendCertsFromPEM(ca)
	if cfg == nil {
		cfg = &tls.Config{}
	}
	cfg.RootCAs, cfg.ServerName = pool, cloudHost
	c, err := tls.Dial("tcp", addr, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return &robot{t: t, c: c, r: bufio.NewReader(c)}
}

func (r *robot) send(f []byte) {
	r.t.Helper()
	if _, err := r.c.Write(f); err != nil {
		r.t.Fatal(err)
	}
}

// expect reads the next frame and compares it byte for byte.
func (r *robot) expect(want []byte, what string) {
	r.t.Helper()
	if got := r.frame(); !bytes.Equal(got, want) {
		r.t.Fatalf("%s: got % x, want % x", what, got, want)
	}
}

func (r *robot) frame() []byte {
	r.t.Helper()
	r.c.SetReadDeadline(time.Now().Add(5 * time.Second))
	first, err := r.r.ReadByte()
	if err != nil {
		r.t.Fatal(err)
	}
	n, err := readLength(r.r)
	if err != nil {
		r.t.Fatal(err)
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r.r, body); err != nil {
		r.t.Fatal(err)
	}
	return append([]byte{first}, frame(0, body)[1:]...) // the frame as it came: type byte, length, body
}

func (r *robot) subscribe() {
	r.t.Helper()
	r.send(frame(mqttConnect, []byte("\x00\x04MQTT\x04\x02\x00\x3cclient")))
	r.expect([]byte{0x20, 2, 0, 0}, "CONNACK")
	r.send(frame(mqttSubscribe, append([]byte{0, 7}, filter(robotTopic, 1)...)))
	r.expect([]byte{0x90, 3, 0, 7, 0}, "SUBACK")
}

// publishQoS1 is a PUBLISH as the robot sends it when it wants an answer.
func publishQoS1(topic string, id uint16, payload string) []byte {
	body := append(binary.BigEndian.AppendUint16(nil, uint16(len(topic))), topic...)
	body = append(binary.BigEndian.AppendUint16(body, id), payload...)
	f := frame(mqttPublish, body)
	f[0] |= 1 << 1
	return f
}

func filter(name string, qos byte) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(name))), append([]byte(name), qos)...)
}

// propertySetBody splits a PUBLISH from the server into its topic and its JSON.
func propertySetBody(t *testing.T, f []byte) (string, []byte) {
	t.Helper()
	if f[0] != mqttPublish<<4 {
		t.Fatalf("not a QoS 0 PUBLISH: % x", f[:2])
	}
	r := bufio.NewReader(bytes.NewReader(f[1:]))
	n, _ := readLength(r)
	body := f[len(f)-n:]
	tl := int(binary.BigEndian.Uint16(body))
	return string(body[2 : 2+tl]), body[2+tl:]
}

// The whole exchange as control_center has it: every packet that wants an answer gets the broker's, a huge publish
// is skipped without breaking the stream, and a setting reaches the robot in the SwitchBot cloud's exact form.
func TestTheRobotGetsACloudSession(t *testing.T) {
	s := startServer(t, t.TempDir())
	if host, _, _ := net.SplitHostPort(s.Addr()); host != "127.0.0.1" {
		t.Fatalf("listens on %s: only the robot itself may reach it", s.Addr())
	}
	r := dialRobot(t, s, nil)
	r.send(frame(mqttConnect, []byte("\x00\x04MQTT\x04\x02\x00\x3cclient")))
	r.expect([]byte{0x20, 2, 0, 0}, "CONNACK")
	r.send(frame(mqttSubscribe, append([]byte{0, 7}, append(filter(robotTopic, 1), filter("v1_1/W3011020/ABCDEF123456/other", 1)...)...)))
	r.expect([]byte{0x90, 4, 0, 7, 0, 0}, "SUBACK, QoS 0 for both")

	r.send(publishQoS1("t/x", 9, "data"))
	r.expect([]byte{0x40, 2, 0, 9}, "PUBACK for QoS 1")
	big := make([]byte, 3<<20)
	r.send(publishFrame("t/big", big))
	r.send(frame(mqttPingreq, nil))
	r.expect([]byte{0xd0, 0}, "PINGRESP after a 3 MB publish")
	r.send(frame(mqttUnsubscribe, []byte{0, 11, 0, 1, 'a'}))
	r.expect([]byte{0xb0, 2, 0, 11}, "UNSUBACK")

	if err := s.Put(12, 3); err != nil {
		t.Fatal(err)
	}
	topic, body := propertySetBody(t, r.frame())
	prefix := `{"code":1,"deviceID":"ABCDEF123456","payload":{"property":{"12":3},"seq":1,"timestamp":`
	if topic != robotTopic || !bytes.HasPrefix(body, []byte(prefix)) || !bytes.HasSuffix(body, []byte(`},"sign":"","version":"1.0"}`)) {
		t.Fatalf("propertySet on %s:\n%s", topic, body)
	}
	var m propertySet
	if err := json.Unmarshal(body, &m); err != nil || time.Since(time.UnixMilli(m.Payload.Timestamp)) > time.Minute {
		t.Errorf("timestamp %d (%v)", m.Payload.Timestamp, err)
	}
	if err := s.Put(13, true); err != nil {
		t.Fatal(err)
	}
	if _, body := propertySetBody(t, r.frame()); !bytes.Contains(body, []byte(`"property":{"13":true},"seq":2,`)) {
		t.Errorf("second setting:\n%s", body)
	}
	if s.Int(12, 0) != 3 || !s.Bool(12, false) || s.Int(13, 0) != 1 || !s.Bool(13, false) || s.Int(99, 5) != 5 || s.Bool(99, true) != true {
		t.Error("settings don't read back as they were set")
	}
}

// Nothing else remembers the settings with the cloud off: a new session gets them all, and a restart keeps the CA.
func TestSettingsComeBackOnEveryNewSession(t *testing.T) {
	dir := t.TempDir()
	s := startServer(t, dir)
	r := dialRobot(t, s, nil)
	r.subscribe()
	s.Put(12, 3)
	s.Put(13, false)
	r.frame()
	r.frame()
	ca, _ := os.ReadFile(s.CACertPath())
	client, _ := os.ReadFile(s.ClientCertPath())
	s.Close()

	again := startServer(t, dir)
	r = dialRobot(t, again, nil)
	r.subscribe()
	_, body := propertySetBody(t, r.frame())
	if !bytes.Contains(body, []byte(`"property":{"12":3,"13":false},"seq":1,`)) {
		t.Errorf("sent at the new session:\n%s", body)
	}
	if again.Int(12, 0) != 3 || again.Bool(13, true) {
		t.Error("settings lost in the restart")
	}
	ca2, _ := os.ReadFile(again.CACertPath())
	client2, _ := os.ReadFile(again.ClientCertPath())
	if !bytes.Equal(ca, ca2) || !bytes.Equal(client, client2) {
		t.Error("a restart made a new CA or credential: the robot's trust store would no longer match")
	}
	if fi, _ := os.Stat(filepath.Join(dir, settingsFile)); fi.Mode().Perm() != 0o600 {
		t.Errorf("settings file mode %o", fi.Mode().Perm())
	}
}

// putSoon waits for the session, which starts right after the robot has its SUBACK.
func putSoon(t *testing.T, s *StandIn, id int, v any) {
	t.Helper()
	err := s.Put(id, v)
	for end := time.Now().Add(5 * time.Second); errors.Is(err, errNoSession) && time.Now().Before(end); err = s.Put(id, v) {
		time.Sleep(5 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestForgottenSettingsAreNotSentAgain(t *testing.T) {
	dir := t.TempDir()
	s := startServer(t, dir)
	r := dialRobot(t, s, nil)
	r.subscribe()
	putSoon(t, s, 12, 3)
	r.frame()
	for range 2 { // the second time there is nothing left to drop
		if err := s.ForgetSettings(); err != nil {
			t.Fatal(err)
		}
	}
	if s.Int(12, 7) != 7 {
		t.Error("the setting still reads as set here")
	}
	s.Close()

	again := startServer(t, dir)
	r = dialRobot(t, again, nil)
	r.subscribe()
	putSoon(t, again, 13, true)
	if _, body := propertySetBody(t, r.frame()); !bytes.Contains(body, []byte(`"property":{"13":true},"seq":1,`)) {
		t.Errorf("sent at the new session:\n%s", body)
	}
}

func TestASettingWithoutTheRobotIsRefusedAndNotStored(t *testing.T) {
	dir := t.TempDir()
	s := startServer(t, dir)
	if err := s.Put(12, 3); !errors.Is(err, errNoSession) {
		t.Errorf("no session: %v", err)
	}
	r := dialRobot(t, s, nil)
	r.subscribe()
	r.c.Close()
	time.Sleep(200 * time.Millisecond)
	if err := s.Put(12, 3); !errors.Is(err, errNoSession) {
		t.Errorf("after the robot left: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, settingsFile)); !os.IsNotExist(err) || s.Int(12, 0) != 0 {
		t.Error("a setting the robot never got was stored")
	}
}

// The robot's TLS library is old: TLS 1.0 with plain RSA key exchange must still be offered.
func TestTheRobotsOldTLSIsAccepted(t *testing.T) {
	s := startServer(t, t.TempDir())
	for _, c := range []struct {
		version uint16
		suite   uint16
	}{
		{tls.VersionTLS10, tls.TLS_RSA_WITH_AES_128_CBC_SHA},
		{tls.VersionTLS10, tls.TLS_ECDHE_RSA_WITH_AES_256_CBC_SHA},
		{tls.VersionTLS12, tls.TLS_RSA_WITH_AES_256_GCM_SHA384},
	} {
		r := dialRobot(t, s, &tls.Config{MinVersion: c.version, MaxVersion: c.version, CipherSuites: []uint16{c.suite}})
		if st := r.c.ConnectionState(); st.Version != c.version || st.CipherSuite != c.suite {
			t.Errorf("got %x / %x, want %x / %x", st.Version, st.CipherSuite, c.version, c.suite)
		}
		r.c.Close()
	}
}

// A settings file that can't be read must not keep the stand-in from starting: a robot with the cloud off would not
// clean at all. The file is kept beside it.
func TestABrokenSettingsFileIsSetAside(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"12": 3`), 0o600)
	s := startServer(t, dir)
	if s.Int(12, 7) != 7 {
		t.Error("a broken file gave a value")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, settingsFile+".broken")); string(b) != `{"12": 3` {
		t.Errorf("the broken file was not kept: %q", b)
	}
	r := dialRobot(t, s, nil)
	r.subscribe()
	if err := s.Put(12, 4); err != nil || s.Int(12, 0) != 4 {
		t.Errorf("set after a broken file: %v", err)
	}
}

// A CA past its end is replaced, with a new credential signed by it.
func TestAnExpiredCAIsReplaced(t *testing.T) {
	dir := t.TempDir()
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "old"}, IsCA: true, BasicConstraintsValid: true,
		NotBefore: time.Now().AddDate(-21, 0, 0), NotAfter: time.Now().AddDate(-1, 0, 0), KeyUsage: x509.KeyUsageCertSign}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	writePEM(filepath.Join(dir, caCertFile), "CERTIFICATE", der, 0o644)
	writePEM(filepath.Join(dir, caKeyFile), "RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key), 0o600)
	writePEM(filepath.Join(dir, clientCertFile), "CERTIFICATE", der, 0o644)
	writePEM(filepath.Join(dir, clientKeyFile), "RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key), 0o600)

	s := startServer(t, dir)
	pool := x509.NewCertPool()
	ca, _ := os.ReadFile(s.CACertPath())
	pool.AppendCertsFromPEM(ca)
	pair, err := tls.LoadX509KeyPair(s.ClientCertPath(), s.ClientKeyPath())
	if err != nil {
		t.Fatal(err)
	}
	client, _ := x509.ParseCertificate(pair.Certificate[0])
	if _, err := client.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Errorf("the credential isn't signed by the new CA: %v", err)
	}
	dialRobot(t, s, nil).subscribe()
}

func TestMQTTLengths(t *testing.T) {
	for _, n := range []int{0, 1, 127, 128, 16383, 16384, 2097151, 2097152, 268435455} {
		f := frame(mqttPublish, make([]byte, n))
		got, err := readLength(bufio.NewReader(bytes.NewReader(f[1:])))
		if err != nil || got != n || len(f)-1-lengthSize(n) != n {
			t.Errorf("length %d read as %d (%v)", n, got, err)
		}
	}
	if _, err := readLength(bufio.NewReader(bytes.NewReader([]byte{0xff, 0xff, 0xff, 0xff, 0x01}))); !errors.Is(err, errMalformed) {
		t.Errorf("five length bytes: %v", err)
	}
	// fields cut short are left blank, the packet still ends where its length says
	for _, body := range [][]byte{{}, {0}, {0, 9}, {0, 9, 0, 5, 'a'}, {0, 9, 0, 1, 'a'}} {
		in := append(frame(mqttSubscribe, body), frame(mqttPingreq, nil)...)
		r := bufio.NewReader(bytes.NewReader(in))
		if _, err := readPacket(r); err != nil {
			t.Fatalf("% x: %v", body, err)
		}
		if p, err := readPacket(r); err != nil || p.kind != mqttPingreq {
			t.Errorf("% x: the next packet is lost (%v)", body, err)
		}
	}
	if p, _ := readPacket(bufio.NewReader(bytes.NewReader(frame(mqttSubscribe, append([]byte{0, 9}, append(filter("a/b", 1), filter("c", 0)...)...))))); strings.Join(p.filters, ",") != "a/b,c" || p.id != 9 {
		t.Errorf("filters %q id %d", p.filters, p.id)
	}
}

func lengthSize(n int) int {
	size := 1
	for ; n > 127; n >>= 7 {
		size++
	}
	return size
}

// What is stored must be what the robot was sent last, or its next session would get a value it doesn't have. The
// test holds the store, so a change stops right between its sending and its storing.
func TestSettingsAreSentAndStoredOneAfterTheOther(t *testing.T) {
	s := startServer(t, t.TempDir())
	r := dialRobot(t, s, nil)
	r.subscribe()
	value := func() float64 {
		var m propertySet
		if _, body := propertySetBody(t, r.frame()); json.Unmarshal(body, &m) != nil {
			t.Fatalf("not a propertySet: %s", body)
		}
		return m.Payload.Property["12"].(float64)
	}
	quiet := func(when string) {
		r.c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		if _, err := r.r.Peek(1); err == nil {
			t.Errorf("a new value went out %s", when)
		}
	}
	var changes sync.WaitGroup
	put := func(v int) {
		changes.Add(1)
		go func() {
			defer changes.Done()
			if err := s.Put(12, v); err != nil {
				t.Error(err)
			}
		}()
	}

	putSoon(t, s, 12, 0)
	value()
	s.settings.mu.Lock()
	put(1)
	if got := value(); got != 1 {
		t.Errorf("sent %v, want 1", got)
	}
	put(2)
	quiet("before the last one was stored")
	s.settings.mu.Unlock()
	if got := value(); got != 2 {
		t.Errorf("sent %v, want 2", got)
	}
	changes.Wait()

	s.settings.mu.Lock()
	r = dialRobot(t, s, nil)
	r.subscribe()
	time.Sleep(200 * time.Millisecond) // the new session waits for the stored settings now
	put(3)
	quiet("before the new session had the stored ones")
	s.settings.mu.Unlock()
	if first, then := value(), value(); first != 2 || then != 3 {
		t.Errorf("the new session got %v, then %v, want 2, then 3", first, then)
	}
	changes.Wait()
	if got := s.Int(12, -1); got != 3 {
		t.Errorf("%d is stored, want 3", got)
	}
}
