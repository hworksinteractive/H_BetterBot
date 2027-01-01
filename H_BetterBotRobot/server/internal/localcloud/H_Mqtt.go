package localcloud

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
)

// MQTT 3.1.1 packet types the robot's client sends or expects.
const (
	mqttConnect     = 1
	mqttConnack     = 2
	mqttPublish     = 3
	mqttPuback      = 4
	mqttSubscribe   = 8
	mqttSuback      = 9
	mqttUnsubscribe = 10
	mqttUnsuback    = 11
	mqttPingreq     = 12
	mqttPingresp    = 13
	mqttDisconnect  = 14
)

// maxPacket bounds what is read into memory. The robot's packets are a few hundred bytes; a PUBLISH body is
// never kept, only skipped, so it has no limit.
const maxPacket = 1 << 20

type packet struct {
	kind    byte
	id      uint16   // PUBLISH with QoS 1 or 2, SUBSCRIBE, UNSUBSCRIBE
	qos     byte     // PUBLISH
	topic   string   // PUBLISH
	filters []string // SUBSCRIBE, UNSUBSCRIBE
}

var errMalformed = errors.New("malformed MQTT packet")

// readPacket reads one packet. A field cut short leaves it blank, as a broker would ignore it: the next packet
// starts where the length says, so the session goes on.
func readPacket(r *bufio.Reader) (packet, error) {
	first, err := r.ReadByte()
	if err != nil {
		return packet{}, err
	}
	n, err := readLength(r)
	if err != nil {
		return packet{}, err
	}
	p := packet{kind: first >> 4}
	if p.kind == mqttPublish {
		p.qos = first >> 1 & 3
		return p, p.readPublish(r, n)
	}
	if n > maxPacket {
		_, err := io.CopyN(io.Discard, r, int64(n))
		return packet{}, err
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return packet{}, err
	}
	if p.kind == mqttSubscribe || p.kind == mqttUnsubscribe {
		p.readFilters(body)
	}
	return p, nil
}

// readPublish takes the topic and the packet id and skips the payload.
func (p *packet) readPublish(r *bufio.Reader, n int) error {
	head := make([]byte, min(n, 2+0xffff+2))
	if _, err := io.ReadFull(r, head); err != nil {
		return err
	}
	if len(head) >= 2 {
		end := 2 + int(binary.BigEndian.Uint16(head))
		if end <= len(head) {
			p.topic = string(head[2:end])
			if p.qos > 0 && end+2 <= len(head) {
				p.id = binary.BigEndian.Uint16(head[end:])
			}
		}
	}
	_, err := io.CopyN(io.Discard, r, int64(n-len(head)))
	return err
}

// readFilters takes the packet id and the topic filters; a SUBSCRIBE has a QoS byte after each filter.
func (p *packet) readFilters(body []byte) {
	if len(body) < 2 {
		return
	}
	p.id = binary.BigEndian.Uint16(body)
	rest := body[2:]
	for len(rest) >= 2 {
		end := 2 + int(binary.BigEndian.Uint16(rest))
		step := end
		if p.kind == mqttSubscribe {
			step++
		}
		if step > len(rest) {
			return
		}
		p.filters = append(p.filters, string(rest[2:end]))
		rest = rest[step:]
	}
}

// readLength reads MQTT's remaining length: 7 bits a byte, at most 4 bytes.
func readLength(r io.ByteReader) (int, error) {
	n := 0
	for shift := 0; shift < 28; shift += 7 {
		b, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		n |= int(b&0x7f) << shift
		if b&0x80 == 0 {
			return n, nil
		}
	}
	return 0, errMalformed
}

// frame builds a packet of the given type (flags 0) around body.
func frame(kind byte, body []byte) []byte {
	out := []byte{kind << 4}
	for n := len(body); ; {
		b := byte(n & 0x7f)
		n >>= 7
		if n > 0 {
			b |= 0x80
		}
		out = append(out, b)
		if n == 0 {
			break
		}
	}
	return append(out, body...)
}

// publishFrame is a QoS 0 PUBLISH of payload on topic.
func publishFrame(topic string, payload []byte) []byte {
	body := binary.BigEndian.AppendUint16(nil, uint16(len(topic)))
	return frame(mqttPublish, append(append(body, topic...), payload...))
}

func idBytes(id uint16) []byte { return binary.BigEndian.AppendUint16(nil, id) }
