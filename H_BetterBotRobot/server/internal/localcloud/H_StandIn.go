// Package localcloud answers for the SwitchBot cloud on the robot itself, while the cloud is turned off.
//
// The robot's control_center won't clean without a cloud session: BackupMapBag, the first step of every clean, waits
// for one and fails the task after 10 s. With the cloud off, the device package points the robot's cloud address at
// 127.0.0.1 and puts this package's CA in the robot's trust store; this server then takes the session, drops
// everything the robot publishes and sends it the device settings the SwitchBot app would send.
package localcloud

import (
	"bufio"
	"cmp"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"
)

// Config says where the stand-in listens and keeps its files.
type Config struct {
	Port   int    // on 127.0.0.1 only: the robot reaches it through its hosts file; 0 picks a free port
	Dir    string // the CA, the robot's stand-in credential and the stored settings, kept across restarts
	Logger *slog.Logger
}

// StandIn is the cloud's stand-in on the robot. It also keeps the device settings for robotsettings (Int, Bool, Put).
type StandIn struct {
	cfg      Config
	certs    *certs
	settings *store
	ln       net.Listener

	// putMu is held from sending settings to storing them, so the file ends with what the robot was sent last.
	// Taken before mu.
	putMu sync.Mutex

	mu      sync.Mutex
	session net.Conn // the connection subscribed to propertySet; the newest one wins
	topic   string
	seq     int
}

// New loads the CA and the stored settings, or makes them the first time.
func New(cfg Config) (*StandIn, error) {
	cfg.Logger = cmp.Or(cfg.Logger, slog.Default())
	keys, err := loadCerts(cfg.Dir)
	if err != nil {
		return nil, err
	}
	return &StandIn{cfg: cfg, certs: keys, settings: openStore(cfg.Dir, cfg.Logger)}, nil
}

// CACertPath is the CA the robot must trust; ClientCertPath and ClientKeyPath are the credential it shows us.
func (s *StandIn) CACertPath() string     { return s.certs.path(caCertFile) }
func (s *StandIn) ClientCertPath() string { return s.certs.path(clientCertFile) }
func (s *StandIn) ClientKeyPath() string  { return s.certs.path(clientKeyFile) }

// Start listens for the robot's MQTT connection.
func (s *StandIn) Start() error {
	ln, err := tls.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", s.cfg.Port), &tls.Config{
		GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) { return s.certs.forHost(h.ServerName) },
		ClientAuth:     tls.RequestClientCert,
		// the robot's TLS library is old: TLS 1.0 and plain RSA key exchange have to stay allowed
		MinVersion: tls.VersionTLS10,
		CipherSuites: []uint16{
			tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256, tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
			tls.TLS_ECDHE_RSA_WITH_AES_128_CBC_SHA, tls.TLS_ECDHE_RSA_WITH_AES_256_CBC_SHA,
			tls.TLS_RSA_WITH_AES_128_GCM_SHA256, tls.TLS_RSA_WITH_AES_256_GCM_SHA384,
			tls.TLS_RSA_WITH_AES_128_CBC_SHA, tls.TLS_RSA_WITH_AES_256_CBC_SHA,
		},
	})
	if err != nil {
		return fmt.Errorf("local cloud: %w", err)
	}
	s.ln = ln
	go func() {
		for {
			robot, err := ln.Accept()
			if err != nil {
				return // closed
			}
			go s.serve(robot)
		}
	}()
	s.cfg.Logger.Info("local cloud listening", "addr", ln.Addr().String())
	return nil
}

// Addr is where Start listens.
func (s *StandIn) Addr() string { return s.ln.Addr().String() }

// Close stops listening and ends the robot's session.
func (s *StandIn) Close() error {
	if s.ln != nil {
		s.ln.Close()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session != nil {
		s.session.Close()
	}
	return nil
}

// serve speaks as much MQTT 3.1.1 as the robot needs to believe it is online: every packet that wants an answer
// gets the one a broker gives, and every publish is dropped, since nothing may leave the robot.
func (s *StandIn) serve(c net.Conn) {
	defer c.Close()
	defer s.endSession(c)
	r := bufio.NewReader(c)
	for {
		p, err := readPacket(r)
		if err != nil {
			if !errors.Is(err, io.EOF) {
				s.cfg.Logger.Debug("local cloud read", "err", err)
			}
			return
		}
		switch p.kind {
		case mqttConnect:
			s.cfg.Logger.Info("local cloud session opened")
			s.send(c, frame(mqttConnack, []byte{0, 0}))
		case mqttPublish:
			if p.qos == 1 {
				s.send(c, frame(mqttPuback, idBytes(p.id)))
			}
		case mqttSubscribe:
			s.send(c, frame(mqttSuback, append(idBytes(p.id), make([]byte, len(p.filters))...))) // QoS 0 for each
			s.takeSession(c, p.filters)
		case mqttUnsubscribe:
			s.send(c, frame(mqttUnsuback, idBytes(p.id)))
		case mqttPingreq:
			s.send(c, frame(mqttPingresp, nil))
		case mqttDisconnect:
			s.cfg.Logger.Info("local cloud session closed")
			return
		}
	}
}

// send writes one whole frame. A net.Conn takes writes from several goroutines, so an answer and a setting never
// mix; the deadline keeps a stuck connection from holding up a settings change for ever.
func (s *StandIn) send(c net.Conn, f []byte) error {
	c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := c.Write(f)
	return err
}

// takeSession makes c the robot's session when it subscribes to its propertySet topic, and sends it the stored
// settings: nothing else keeps them across a control_center restart.
func (s *StandIn) takeSession(c net.Conn, filters []string) {
	for _, f := range filters {
		if strings.HasSuffix(f, "/propertySet") {
			s.putMu.Lock() // first, so a change made now goes out after the stored settings
			defer s.putMu.Unlock()
			s.mu.Lock()
			s.session, s.topic = c, f
			s.mu.Unlock()
			if stored := s.settings.all(); len(stored) > 0 {
				if err := s.publish(stored); err != nil {
					s.cfg.Logger.Error("local cloud: stored settings not sent", "err", err)
				} else {
					s.cfg.Logger.Info("local cloud: stored settings sent", "count", len(stored))
				}
			}
			s.cfg.Logger.Info("local cloud session ready", "topic", f)
			return
		}
	}
}

func (s *StandIn) endSession(c net.Conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session == c {
		s.session, s.topic = nil, ""
	}
}
