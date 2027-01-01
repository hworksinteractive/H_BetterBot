package bot

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

var (
	// ErrNoAnswer means the terminal took the command but printed nothing.
	ErrNoAnswer  = errors.New("the robot printed no answer")
	errLineBreak = errors.New("one command at a time: a line break in it would send two")
	errEndless   = errors.New("the answer doesn't end")

	// longestAnswer ends an answer that never goes quiet: every other command waits behind it. A var for the tests.
	longestAnswer = 10 * time.Second
)

// Client talks to control_center's text terminal on the robot (tcp_rpc,
// 127.0.0.1:50000): one command line in, its printed text out. The terminal
// shows no prompt, so an answer ends when the line has been quiet for readIdle.
type Client struct {
	addr     string
	timeout  time.Duration // for connecting and for each write
	readIdle time.Duration // this long without a byte ends an answer

	mu   sync.Mutex // one command at a time: answers carry no ids
	link net.Conn   // nil until the first command, and after a failure
}

// NewClient returns a Client; it connects on the first command.
func NewClient(addr string, timeout, readIdle time.Duration) *Client {
	return &Client{addr: addr, timeout: timeout, readIdle: readIdle}
}

// Ask sends one command and returns what the terminal printed. When the
// connection turns out to be dead before any answer (control_center restarted,
// say), the command most likely never ran, so it is sent once more on a fresh
// connection. A command that ran but printed nothing is never sent twice.
func (c *Client) Ask(cmd string) (string, error) {
	cmd = strings.TrimRight(cmd, "\r\n")
	if strings.ContainsAny(cmd, "\r\n") {
		return "", errLineBreak // the second line's answer would be read as the next command's
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out, resend, err := c.send(cmd)
	if err != nil && resend {
		c.hangUp()
		out, _, err = c.send(cmd)
	}
	if err != nil {
		c.hangUp()
	}
	return out, err
}

// Close ends the connection; the next Ask opens a new one.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hangUp()
}

// send writes cmd and reads its answer. resend reports that the connection
// failed before the robot could have acted on the command.
func (c *Client) send(cmd string) (out string, resend bool, err error) {
	if err := c.connect(); err != nil {
		return "", true, err
	}
	if err := c.link.SetWriteDeadline(time.Now().Add(c.timeout)); err != nil {
		return "", true, err
	}
	if _, err := io.WriteString(c.link, cmd+"\r\n"); err != nil {
		return "", true, fmt.Errorf("send %q: %w", cmd, err)
	}
	out, err = c.readUntilQuiet()
	switch {
	case err != nil:
		return "", out == "", fmt.Errorf("read the answer to %q: %w", cmd, err)
	case out == "":
		return "", false, ErrNoAnswer
	}
	return out, false, nil
}

// connect opens the connection if there is none and swallows the greeting
// the terminal prints first.
func (c *Client) connect() error {
	if c.link != nil {
		return nil
	}
	dialed, err := net.DialTimeout("tcp", c.addr, c.timeout)
	if err != nil {
		return fmt.Errorf("connect to %s: %w", c.addr, err)
	}
	c.link = dialed
	if _, err := c.readUntilQuiet(); err != nil {
		c.hangUp()
		return fmt.Errorf("connect to %s: %w", c.addr, err)
	}
	return nil
}

// readUntilQuiet collects everything that arrives until readIdle passes with
// nothing new. Any error other than that quiet gap means the connection is of no
// more use.
func (c *Client) readUntilQuiet() (string, error) {
	var out strings.Builder
	chunk := make([]byte, 4096)
	for started := time.Now(); time.Since(started) < longestAnswer; {
		if err := c.link.SetReadDeadline(time.Now().Add(c.readIdle)); err != nil {
			return out.String(), err
		}
		got, err := c.link.Read(chunk)
		out.Write(chunk[:got])
		var ne net.Error
		switch {
		case err == nil:
		case errors.As(err, &ne) && ne.Timeout():
			return out.String(), nil
		default:
			return out.String(), err
		}
	}
	return out.String(), errEndless
}

func (c *Client) hangUp() error {
	link := c.link
	c.link = nil
	if link != nil {
		return link.Close()
	}
	return nil
}
