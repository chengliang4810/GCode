package relay

import (
	"bufio"
	"crypto/rand"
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
	"sync/atomic"
	"time"
)

// The relay speaks the server half of RFC 6455 and nothing else: no extensions,
// no subprotocols, no compression. A small hand-written frame layer is
// deliberate - it is the only way to enforce a payload ceiling before
// allocating, to pick an exact close code, and to keep the relay free of a
// dependency the host does not already carry.

const (
	opContinuation = 0x0
	opText         = 0x1
	opBinary       = 0x2
	opClose        = 0x8
	opPing         = 0x9
	opPong         = 0xa

	// websocketGUID is the constant RFC 6455 §4.2.2 mixes into the accept key.
	websocketGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

	// writeTimeout bounds one outbound frame write. A peer that cannot drain a
	// frame in this window is treated as gone.
	writeTimeout = 15 * time.Second
)

var (
	errUpgradeMethod   = errors.New("websocket upgrade requires GET")
	errUpgradeHeaders  = errors.New("websocket upgrade headers are missing or wrong")
	errUpgradeVersion  = errors.New("websocket version must be 13")
	errUpgradeKey      = errors.New("websocket key is not 16 base64-encoded bytes")
	errUpgradeHijack   = errors.New("connection does not support hijacking")
	errNotMasked       = errors.New("client frame is not masked")
	errReservedBits    = errors.New("frame uses reserved bits without an extension")
	errFragmentOrder   = errors.New("fragmented message out of order")
	errControlFragment = errors.New("control frame is fragmented or too long")
	errTooLarge        = errors.New("frame exceeds the relay ceiling")
	errClosed          = errors.New("peer closed the connection")
	errUnsupportedData = errors.New("unsupported websocket opcode")
)

// wsConn is one upgraded connection. Reading happens on exactly one goroutine
// (the handler that owns the peer); writing is serialised by wmu so the write
// loop and a control reply never interleave halves of a frame.
type wsConn struct {
	conn   net.Conn
	reader *bufio.Reader
	// maskWrites marks the client half of the protocol: only the client masks,
	// so the same frame code serves both directions without a second
	// implementation.
	maskWrites bool
	wmu        sync.Mutex
	closed     bool
	once       sync.Once
	// closeCode records the peer's close code so a caller can tell "host went
	// offline" (4503) from an ordinary disconnect.
	closeCode atomic.Int32
	// pongAt is when the peer last answered a ping, in Unix nanoseconds. A
	// half-open socket accepts writes forever, so this answer is the only
	// proof the far end is still there.
	pongAt atomic.Int64
}

// upgrade performs the opening handshake. On failure it has not touched the
// connection, so the caller can still answer with a normal HTTP status.
func upgrade(w http.ResponseWriter, r *http.Request) (*wsConn, error) {
	if r.Method != http.MethodGet {
		return nil, errUpgradeMethod
	}
	if !headerHasToken(r.Header, "Connection", "upgrade") || !headerHasToken(r.Header, "Upgrade", "websocket") {
		return nil, errUpgradeHeaders
	}
	if strings.TrimSpace(r.Header.Get("Sec-WebSocket-Version")) != "13" {
		return nil, errUpgradeVersion
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	decoded, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(decoded) != 16 {
		return nil, errUpgradeKey
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		return nil, errUpgradeHijack
	}
	raw, buffered, err := hijacker.Hijack()
	if err != nil {
		return nil, err
	}
	response := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + acceptKey(key) + "\r\n\r\n"
	_ = raw.SetWriteDeadline(time.Now().Add(writeTimeout))
	if _, err := buffered.WriteString(response); err != nil {
		_ = raw.Close()
		return nil, err
	}
	if err := buffered.Flush(); err != nil {
		_ = raw.Close()
		return nil, err
	}
	_ = raw.SetWriteDeadline(time.Time{})
	_ = raw.SetReadDeadline(time.Time{})
	return &wsConn{conn: raw, reader: buffered.Reader}, nil
}

// acceptKey derives the Sec-WebSocket-Accept value from the client key.
func acceptKey(key string) string {
	sum := sha1.Sum([]byte(key + websocketGUID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// headerHasToken reports whether a comma-separated header carries a token,
// ignoring case. Connection: keep-alive, Upgrade must match, so a substring
// search would accept "notupgrade".
func headerHasToken(header http.Header, name, token string) bool {
	for _, value := range header.Values(name) {
		for _, part := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

// ReadMessage returns the next complete data message. Control frames are handled
// here: ping is answered with pong, pong is dropped, and close ends the
// connection with errClosed. The limit caps the reassembled message, so a
// fragmented payload cannot grow past the ceiling either.
func (c *wsConn) ReadMessage(limit int) (opcode byte, payload []byte, err error) {
	var messageOp byte
	var message []byte
	for {
		fin, op, data, err := c.readFrame(limit)
		if err != nil {
			return 0, nil, err
		}
		switch op {
		case opContinuation:
			if messageOp == 0 {
				return 0, nil, errFragmentOrder
			}
			if len(message)+len(data) > limit {
				return 0, nil, errTooLarge
			}
			message = append(message, data...)
			if fin {
				return messageOp, message, nil
			}
		case opText, opBinary:
			if messageOp != 0 {
				return 0, nil, errFragmentOrder
			}
			messageOp = op
			message = data
			if fin {
				return messageOp, message, nil
			}
		case opPing:
			if err := c.writeFrame(opPong, data); err != nil {
				return 0, nil, err
			}
		case opPong:
			c.pongAt.Store(time.Now().UnixNano())
		case opClose:
			if len(data) >= 2 {
				c.closeCode.Store(int32(binary.BigEndian.Uint16(data[:2])))
			}
			return opClose, data, errClosed
		default:
			return 0, nil, errUnsupportedData
		}
	}
}

// readFrame reads one frame and unmasks its payload. Client-to-server frames
// must be masked (RFC 6455 §5.1); a length above the ceiling is rejected before
// the payload is allocated, which is what keeps a hostile peer from forcing an
// allocation it never sends.
func (c *wsConn) readFrame(limit int) (fin bool, opcode byte, payload []byte, err error) {
	var head [2]byte
	if _, err := io.ReadFull(c.reader, head[:]); err != nil {
		return false, 0, nil, err
	}
	fin = head[0]&0x80 != 0
	if head[0]&0x70 != 0 {
		return false, 0, nil, errReservedBits
	}
	opcode = head[0] & 0x0f
	masked := head[1]&0x80 != 0
	length := int64(head[1] & 0x7f)
	switch length {
	case 126:
		var extended [2]byte
		if _, err := io.ReadFull(c.reader, extended[:]); err != nil {
			return false, 0, nil, err
		}
		length = int64(binary.BigEndian.Uint16(extended[:]))
	case 127:
		var extended [8]byte
		if _, err := io.ReadFull(c.reader, extended[:]); err != nil {
			return false, 0, nil, err
		}
		wide := binary.BigEndian.Uint64(extended[:])
		if wide > uint64(limit) {
			c.drainOversized(wide, masked)
			return false, 0, nil, errTooLarge
		}
		length = int64(wide)
	}
	if opcode >= opClose {
		if !fin || length > 125 {
			return false, 0, nil, errControlFragment
		}
	} else if length > int64(limit) {
		c.drainOversized(uint64(length), masked)
		return false, 0, nil, errTooLarge
	}
	if !masked && !c.maskWrites {
		return false, 0, nil, errNotMasked
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(c.reader, mask[:]); err != nil {
			return false, 0, nil, err
		}
	}
	payload = make([]byte, length)
	if _, err := io.ReadFull(c.reader, payload); err != nil {
		return false, 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i&3]
		}
	}
	return fin, opcode, payload, nil
}

// WriteMessage sends one complete data message. Text frames carry control JSON,
// binary frames carry forwarded payloads; the peer tells them apart by opcode.
func (c *wsConn) WriteMessage(opcode byte, payload []byte) error {
	return c.writeFrame(opcode, payload)
}

// drainCeilingBytes bounds how much of a refused frame is read back. A peer that
// announces a multi-gigabyte payload does not deserve to keep the reader busy;
// anything at or below this ceiling is worth consuming.
const drainCeilingBytes = 1 << 20

// drainOversized consumes the payload of a frame that is already refused.
//
// 拒绝一个超限帧时，长度头后面的净荷还留在 socket 里。此时直接写 close 帧
// 再关连接，内核会认为"还有未读数据"而用 RST 收尾，对端就收不到那个带
// 1009 的 close 帧，只能看到"连接被重置"。把它读掉，拒绝原因才能送达。
func (c *wsConn) drainOversized(length uint64, masked bool) {
	if length > drainCeilingBytes {
		return
	}
	if masked {
		var mask [4]byte
		if _, err := io.ReadFull(c.reader, mask[:]); err != nil {
			return
		}
	}
	_, _ = io.CopyN(io.Discard, c.reader, int64(length))
}

func (c *wsConn) writeFrame(opcode byte, payload []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.closed {
		return net.ErrClosed
	}
	var header [14]byte
	header[0] = 0x80 | opcode
	var maskBit byte
	var maskKey [4]byte
	if c.maskWrites {
		maskBit = 0x80
		if _, err := rand.Read(maskKey[:]); err != nil {
			return err
		}
	}
	size := 2
	switch {
	case len(payload) < 126:
		header[1] = maskBit | byte(len(payload))
	case len(payload) <= 0xffff:
		header[1] = maskBit | 126
		binary.BigEndian.PutUint16(header[2:], uint16(len(payload)))
		size = 4
	default:
		header[1] = maskBit | 127
		binary.BigEndian.PutUint64(header[2:], uint64(len(payload)))
		size = 10
	}
	_ = c.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	if _, err := c.conn.Write(header[:size]); err != nil {
		return err
	}
	body := payload
	if c.maskWrites {
		if _, err := c.conn.Write(maskKey[:]); err != nil {
			return err
		}
		body = make([]byte, len(payload))
		for i := range payload {
			body[i] = payload[i] ^ maskKey[i&3]
		}
	}
	if _, err := c.conn.Write(body); err != nil {
		return err
	}
	return nil
}

// WriteClose sends a close frame with an application code and reason, then
// closes the socket. The reason is truncated to the 123 bytes a control frame
// can carry after the code.
func (c *wsConn) WriteClose(code int, reason string) error {
	if len(reason) > 123 {
		reason = reason[:123]
	}
	payload := make([]byte, 2+len(reason))
	binary.BigEndian.PutUint16(payload, uint16(code))
	copy(payload[2:], reason)
	err := c.writeFrame(opClose, payload)
	c.Close()
	return err
}

// PongAt is when the peer last answered a ping. A peer that has never answered
// returns the zero time.
func (c *wsConn) PongAt() time.Time {
	nanos := c.pongAt.Load()
	if nanos == 0 {
		return time.Time{}
	}
	return time.Unix(0, nanos)
}

// Close closes the socket once and makes later writes fail fast.
func (c *wsConn) Close() error {
	var err error
	c.once.Do(func() {
		c.wmu.Lock()
		c.closed = true
		c.wmu.Unlock()
		_ = c.conn.SetReadDeadline(time.Now())
		err = c.conn.Close()
	})
	return err
}

// String names the connection in logs without exposing anything about it.
func (c *wsConn) String() string {
	if c == nil || c.conn == nil {
		return "relay.conn(nil)"
	}
	return fmt.Sprintf("relay.conn(%s)", c.conn.RemoteAddr())
}
