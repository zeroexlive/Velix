package web

// Minimal RFC 6455 WebSocket server implementation on the standard
// library only (Phase 6; no new dependency). Supports text messages
// (with fragmentation), ping/pong, close handshake, masked client
// frames (required), bounded message size. Binary frames are refused.
// This is a server for Velix's own topics, not a general WS library.

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	wsOpContinuation = 0x0
	wsOpText         = 0x1
	wsOpBinary       = 0x2
	wsOpClose        = 0x8
	wsOpPing         = 0x9
	wsOpPong         = 0xA

	wsMaxMessage = 64 * 1024
	wsGUID       = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
)

var errWSClosed = errors.New("websocket closed")

type wsConn struct {
	conn net.Conn
	br   *bufio.Reader
	wmu  sync.Mutex
	once sync.Once
}

func wsAcceptKey(key string) string {
	h := sha1.Sum([]byte(key + wsGUID))
	return base64.StdEncoding.EncodeToString(h[:])
}

// wsUpgrade validates and performs the opening handshake, hijacking the
// connection. Origin policy is enforced by the caller before upgrade.
func wsUpgrade(w http.ResponseWriter, r *http.Request) (*wsConn, error) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") ||
		!strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade") {
		return nil, fmt.Errorf("not a websocket upgrade")
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	if key == "" || r.Header.Get("Sec-WebSocket-Version") != "13" {
		return nil, fmt.Errorf("missing websocket key/version")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, fmt.Errorf("hijacking unsupported")
	}
	conn, brw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	// Clear HTTP server read/write deadlines; WS manages its own.
	_ = conn.SetDeadline(time.Time{})
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + wsAcceptKey(key) + "\r\n\r\n"
	if _, err := brw.WriteString(resp); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := brw.Flush(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &wsConn{conn: conn, br: brw.Reader}, nil
}

func (c *wsConn) Close() {
	c.once.Do(func() { _ = c.conn.Close() })
}

func (c *wsConn) SetReadDeadline(t time.Time) { _ = c.conn.SetReadDeadline(t) }

// writeFrame sends one unfragmented, unmasked server frame.
func (c *wsConn) writeFrame(op byte, payload []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	var hdr [10]byte
	hdr[0] = 0x80 | op
	n := len(payload)
	var hlen int
	switch {
	case n < 126:
		hdr[1] = byte(n)
		hlen = 2
	case n <= 0xFFFF:
		hdr[1] = 126
		binary.BigEndian.PutUint16(hdr[2:4], uint16(n))
		hlen = 4
	default:
		hdr[1] = 127
		binary.BigEndian.PutUint64(hdr[2:10], uint64(n))
		hlen = 10
	}
	if _, err := c.conn.Write(hdr[:hlen]); err != nil {
		return err
	}
	if n > 0 {
		if _, err := c.conn.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

func (c *wsConn) WriteText(payload []byte) error { return c.writeFrame(wsOpText, payload) }
func (c *wsConn) Ping() error                    { return c.writeFrame(wsOpPing, nil) }

func (c *wsConn) CloseWith(code int, reason string) {
	payload := make([]byte, 2+len(reason))
	binary.BigEndian.PutUint16(payload[:2], uint16(code))
	copy(payload[2:], reason)
	_ = c.writeFrame(wsOpClose, payload)
	c.Close()
}

// readFrame reads one client frame. Client frames must be masked.
func (c *wsConn) readFrame() (fin bool, op byte, payload []byte, err error) {
	var hdr [2]byte
	if _, err = io.ReadFull(c.br, hdr[:]); err != nil {
		return false, 0, nil, err
	}
	fin = hdr[0]&0x80 != 0
	op = hdr[0] & 0x0F
	masked := hdr[1]&0x80 != 0
	length := uint64(hdr[1] & 0x7F)
	switch length {
	case 126:
		var b [2]byte
		if _, err = io.ReadFull(c.br, b[:]); err != nil {
			return fin, op, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err = io.ReadFull(c.br, b[:]); err != nil {
			return fin, op, nil, err
		}
		length = binary.BigEndian.Uint64(b[:])
	}
	if length > wsMaxMessage {
		return fin, op, nil, fmt.Errorf("websocket message too large")
	}
	if !masked {
		return fin, op, nil, fmt.Errorf("unmasked client frame")
	}
	var mask [4]byte
	if _, err = io.ReadFull(c.br, mask[:]); err != nil {
		return fin, op, nil, err
	}
	payload = make([]byte, length)
	if _, err = io.ReadFull(c.br, payload); err != nil {
		return fin, op, nil, err
	}
	for i := range payload {
		payload[i] ^= mask[i%4]
	}
	return fin, op, payload, nil
}

// ReadMessage returns the next complete text message, answering pings
// and handling close. onPong (may be nil) fires for pong frames.
func (c *wsConn) ReadMessage(onPong func()) ([]byte, error) {
	var assembled []byte
	fragmented := false
	for {
		fin, op, payload, err := c.readFrame()
		if err != nil {
			return nil, err
		}
		switch op {
		case wsOpPing:
			if err := c.writeFrame(wsOpPong, payload); err != nil {
				return nil, err
			}
		case wsOpPong:
			if onPong != nil {
				onPong()
			}
		case wsOpClose:
			_ = c.writeFrame(wsOpClose, payload)
			c.Close()
			return nil, errWSClosed
		case wsOpBinary:
			c.CloseWith(1003, "binary not supported")
			return nil, errWSClosed
		case wsOpText:
			if fragmented {
				c.CloseWith(1002, "protocol error")
				return nil, errWSClosed
			}
			if fin {
				return payload, nil
			}
			fragmented = true
			assembled = append(assembled[:0], payload...)
		case wsOpContinuation:
			if !fragmented {
				c.CloseWith(1002, "protocol error")
				return nil, errWSClosed
			}
			assembled = append(assembled, payload...)
			if len(assembled) > wsMaxMessage {
				c.CloseWith(1009, "message too large")
				return nil, errWSClosed
			}
			if fin {
				return assembled, nil
			}
		default:
			c.CloseWith(1002, "protocol error")
			return nil, errWSClosed
		}
	}
}
