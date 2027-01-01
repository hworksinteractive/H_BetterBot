// Package funcapi talks to control_center's local function API: an HTTP service the robot's own controller opens
// when asked, on a port and with a token it makes up each time. Both are read back over the robot's terminal; nothing
// is built in. When the service wants signed requests, each one carries md5hex(body + token) in its Auth header.
package funcapi

import (
	"bytes"
	"crypto/md5"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
)

// Terminal runs a command on the robot's local terminal (bot.Client does).
type Terminal interface {
	Ask(cmd string) (string, error)
}

// No keep-alive: after a controller restart the old port is simply closed, so a stale endpoint always shows up as a
// refused connection (the request never left) and never as a reply cut off halfway.
var shared = &http.Client{
	Timeout:   15 * time.Second,
	Transport: &http.Transport{DisableKeepAlives: true},
}

// Service is the controller's function API as last read from the terminal.
type Service struct {
	term Terminal
	host string
	http *http.Client // nil = shared
	seq  atomic.Uint64

	mu    sync.Mutex
	url   string
	token string
	auth  bool
}

// message is a request (code 3) and, in the same shape, its answer (code 1).
type message struct {
	Code    int      `json:"code"`
	Payload funcBody `json:"payload"`
}

type funcBody struct {
	FunctionID int            `json:"functionID"`
	RequestID  string         `json:"requestID"`
	Params     map[string]any `json:"params"`
}

// Refused is an answer that says no: the controller got the request and did nothing (a map edit for another map, a
// setting it doesn't know).
type Refused struct{ FunctionID, Result int }

func (r Refused) Error() string {
	return fmt.Sprintf("the robot's controller refused function %d (result %d)", r.FunctionID, r.Result)
}

// notSent marks a request the controller cannot have acted on, so sending it again is safe.
type notSent struct{ error }

func (e notSent) Unwrap() error { return e.error }

// Acquire switches the controller's local service on and reads its port and token. host is where that service is
// reached from here: 127.0.0.1 on the robot itself.
func Acquire(term Terminal, host string) (*Service, error) {
	s := &Service{term: term, host: host}
	if err := s.reread(); err != nil {
		return nil, err
	}
	return s, nil
}

// Endpoint is where requests go and whether they are signed.
func (s *Service) Endpoint() (url string, auth bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.url, s.auth
}

// reread reads the port and token again; the controller makes new ones each time it restarts.
func (s *Service) reread() error {
	if s.term == nil {
		return errors.New("no terminal to ask the controller")
	}
	if _, err := s.term.Ask("/cc/iot/local_conn/service_enable"); err != nil {
		return fmt.Errorf("service_enable: %w", err)
	}
	out, err := s.term.Ask("/cc/iot/local_conn/print")
	if err != nil {
		return fmt.Errorf("local_conn print: %w", err)
	}
	var conn struct {
		Auth  bool   `json:"is_enable_auth"`
		Port  int    `json:"port"`
		Token string `json:"token"`
	}
	if !bot.FirstJSON(out, &conn) {
		return fmt.Errorf("parse local_conn print: %q", out)
	}
	if conn.Port == 0 {
		return errors.New("local service reported port 0 (not enabled)")
	}
	s.mu.Lock()
	s.url, s.token, s.auth = fmt.Sprintf("http://%s:%d", s.host, conn.Port), conn.Token, conn.Auth
	s.mu.Unlock()
	return nil
}

// Call sends one function request; Refused is the controller's own no. After any other failure the endpoint is read
// again (the controller may have restarted with a new port or token). The same request goes once more only if it cannot
// have reached the controller: no connection, or its token turned away. After a timeout, a server error or a reply that can't be read it is not sent again: the
// robot may already have done it, and the next request uses the fresh endpoint.
func (s *Service) Call(functionID int, params map[string]any) error {
	if len(params) == 0 {
		params = map[string]any{} // the controller wants {} rather than null
	}
	body, err := json.Marshal(message{3, funcBody{functionID, strconv.FormatUint(s.seq.Add(1), 10), params}})
	if err != nil {
		return err
	}
	err = s.post(functionID, body)
	if err == nil || errors.As(err, new(Refused)) {
		return err // it answered, so the endpoint is right
	}
	if s.reread() == nil && errors.As(err, new(notSent)) {
		return s.post(functionID, body)
	}
	return err
}

func (s *Service) post(functionID int, body []byte) error {
	s.mu.Lock()
	url, token, auth := s.url, s.token, s.auth
	s.mu.Unlock()
	req, err := http.NewRequest(http.MethodPost, url+"/thing_model/func_request", bytes.NewReader(body))
	if err != nil {
		return err
	}
	if auth {
		req.Header.Set("Auth", signature(body, token))
	}
	client := s.http
	if client == nil {
		client = shared
	}
	resp, err := client.Do(req)
	if err != nil {
		var op *net.OpError
		if errors.As(err, &op) && op.Op == "dial" {
			return notSent{err}
		}
		return err
	}
	defer resp.Body.Close()
	reply, _ := io.ReadAll(resp.Body)
	if code := resp.StatusCode; code != http.StatusOK {
		err := fmt.Errorf("funcRequest %d: http %d: %s", functionID, code, reply)
		if code >= 400 && code < 500 {
			return notSent{err} // turned away before it ran
		}
		return err
	}
	var answer message
	if err := json.Unmarshal(reply, &answer); err != nil {
		return fmt.Errorf("the controller's answer is not JSON: %w (%s)", err, reply)
	}
	// "0" is the result, 0 = done; code only marks the message as an answer
	result, _ := answer.Payload.Params["0"].(float64)
	slog.Info("controller answered", "function", functionID, "result", result)
	if result != 0 {
		return Refused{functionID, int(result)}
	}
	return nil
}

// signature is the Auth header: md5 of the body with the token after it, in hex.
func signature(body []byte, token string) string {
	return fmt.Sprintf("%x", md5.Sum([]byte(string(body)+token)))
}
