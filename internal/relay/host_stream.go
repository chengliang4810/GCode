package relay

// 宿主侧的字节流视图。
//
// 中继把每条客户端连接当成一个 stream：客户端连上时中继先给客户端分配
// stream id，再给宿主推一条 stream{op:open}。宿主这一侧因此没有"自己那条
// 流"，它需要的是"接受对端开的流"，这正是 AcceptStream 的语义。
//
// 返回的 net.Conn 让隧道内的 TLS 可以原样跑起来：
//
//	TLS client → wss → relay → wss → host
//	                                    └─ AcceptStream → tls.Server → http.Server
//
// 一个 socket 只能有一个读者，所以第一次 AcceptStream 会启动这条连接唯一
// 的读循环；此后再用消息帧 API（Receive/ReceiveControl）会得到
// ErrMessageMode，而不是和读循环抢字节。

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"time"
)

const (
	// hostStreamChunkBytes 是一帧携带的净荷上限。中继的一条 peer 队列只
	// 允许 1 MiB（MaxQueuedBytes），远小于单帧上限 4 MiB；用大帧会让一次
	// 大体积写入直接撑爆队列、把整条连接按 1013 踢掉。32 KiB 让一个 TLS
	// 记录分几帧送出，既留足余量，也不至于让帧头占比过高。
	hostStreamChunkBytes = 32 << 10

	// hostStreamQueueBytes 是一条流最多积压的净荷字节数。消费者落后到这个
	// 程度就断开这条流（而不是整条连接），避免中继内存无界增长。它与中继
	// 自己的单 peer 队列上限（1 MiB）同量级：一条流再慢，也不会比中继替它
	// 保留的更多。
	hostStreamQueueBytes = 1 << 20
)

// 流错误都是可比较的值：调用方要能区分"对端正常收尾"和"中继把我们踢了"。
var (
	// ErrStreamOverflow 表示某条流的消费者停止读取，而中继侧仍在投递。
	ErrStreamOverflow = errors.New("relay: stream consumer fell behind")
	// ErrStreamUnaccepted 表示中继开了流，但当时没有 AcceptStream 在等。
	ErrStreamUnaccepted = errors.New("relay: no acceptor was waiting for the stream")
	// ErrMessageMode 表示连接已切到字节流，消息帧 API 不再可用。
	ErrMessageMode = errors.New("relay: the connection is in byte-stream mode")
	// ErrHostHasNoStream 说明宿主连接没有"自己那条流"，要用 AcceptStream。
	ErrHostHasNoStream = errors.New("relay: a host connection has no single stream; call AcceptStream")
	// ErrStreamDuplicate 表示这条连接已经有一条打开的流了。
	ErrStreamDuplicate = errors.New("relay: this connection already has an open stream")
)

// OpenStream 返回这条客户端连接自己的字节流。中继在握手时已经为每条客户端
// 连接分配了唯一的 stream id，所以这里不重新分配，也不额外发 open 帧：中继
// 在客户端连接建立时就已把 stream{op:open} 推给宿主了。
//
// 一条连接只有一条流，重复调用返回 ErrStreamDuplicate。宿主连接不拥有单条
// 流（它一堆流复用一个 socket），返回 ErrHostHasNoStream。
func (c *Conn) OpenStream() (net.Conn, error) {
	if c.stream == "" {
		return nil, ErrHostHasNoStream
	}
	stream := c.startAccept()
	if stream == nil {
		return nil, ErrStreamDuplicate
	}
	return stream, nil
}

// StreamError 是中继在转发路径上回报的错误码。它保留稳定的 code，调用方
// 可以据此判断"宿主离线""流不存在"等，而不是解析英文句子。
type StreamError struct {
	Code    string
	Message string
}

func (e *StreamError) Error() string {
	if e.Message == "" {
		return "relay: stream failed: " + e.Code
	}
	return "relay: stream failed: " + e.Code + ": " + e.Message
}

// Stream is one accepted peer stream on the host side. It satisfies net.Conn so
// tls.Server can wrap it unchanged, and carries the two facts the host needs
// about where it came from:
//
//   - Pair marks the unauthenticated pairing stream. The host serves only
//     POST /v1/pair on it, because that is the sole request a device without a
//     token may make.
//   - Origin is the client address the relay saw. The relay is the only party
//     that can see it (the tunnel is TLS), and the host counts pairing attempts
//     against it so one phone cannot exhaust another's window.
type Stream interface {
	net.Conn
	Pair() bool
	Origin() string
}

// AcceptStream 等待中继推来的下一对端流，并把它变成已剥掉前缀的 net.Conn。
// 只有宿主连接会产生新流；连接结束时返回原因。
func (c *Conn) AcceptStream() (Stream, error) {
	if c.stream != "" {
		return nil, errors.New("relay: only host connections can accept streams")
	}
	c.startAccept()
	select {
	case stream := <-c.accepts:
		return stream, nil
	case <-c.loopDone:
		return nil, c.loopFailure()
	}
}

// 客户端必须在读循环启动前登记唯一的流，否则首帧或关流通知可能提前到达。
// 只有首次调用者拿到该流，读循环退出后也不能重新打开。
func (c *Conn) startAccept() *acceptedStream {
	var client *acceptedStream
	c.streamOnce.Do(func() {
		c.streamMu.Lock()
		c.streams = make(map[string]*acceptedStream)
		if c.stream == "" {
			c.accepts = make(chan *acceptedStream, maxPairedDevices*MaxStreamsPerDevice+MaxPairStreamsPerHost)
		} else {
			client = newAcceptedStream(c, c.stream)
			client.closeConn = true
			c.streams[c.stream] = client
		}
		c.loopDone = make(chan struct{})
		c.streamMu.Unlock()
		go c.acceptLoop()
	})
	return client
}

// streamOnceStarted 报告读侧是否已由字节流循环接管。
func (c *Conn) streamOnceStarted() bool {
	c.streamMu.Lock()
	defer c.streamMu.Unlock()
	return c.loopDone != nil
}

// loopFailure 是读循环结束后 AcceptStream 得到的错误。
func (c *Conn) loopFailure() error {
	c.streamMu.Lock()
	defer c.streamMu.Unlock()
	if c.loopErr == nil {
		return net.ErrClosed
	}
	return c.loopErr
}

// acceptLoop 收尾：记录原因，让所有还在的流明确失败。
func (c *Conn) acceptLoop() {
	err := c.dispatchStreams()
	c.streamMu.Lock()
	c.loopErr = err
	streams := c.streams
	c.streams = nil
	c.streamMu.Unlock()
	close(c.loopDone)
	for _, stream := range streams {
		stream.fail(streamEnd(err))
	}
}

// streamEnd 把"对端发了 close 帧"翻译成 io.EOF。对还在读这条流的 TLS 层来
// 说，这是一次正常收尾；套接字被硬断开则保留真实原因。AcceptStream 本身仍然
// 拿到原始错误，重连日志才不会把"被替换"写成"正常退出"。
func streamEnd(err error) error {
	if errors.Is(err, errClosed) || errors.Is(err, io.EOF) {
		return io.EOF
	}
	return err
}

// dispatchStreams 是读循环本体：二进制帧按 16 字节前缀分发给对应流，文本
// 帧解释成开流/关流/中继错误。
func (c *Conn) dispatchStreams() error {
	for {
		opcode, data, err := c.ws.ReadMessage(MaxFrameBytes)
		if err != nil {
			return err
		}
		if opcode == opBinary {
			if len(data) < StreamIDBytes {
				return errors.New("relay: forwarded frame has no stream prefix")
			}
			if stream := c.streamByID(string(data[:StreamIDBytes])); stream != nil {
				stream.deliver(data[StreamIDBytes:])
			}
			continue
		}
		if opcode != opText {
			continue
		}
		var frame controlFrame
		if err := json.Unmarshal(data, &frame); err != nil {
			continue
		}
		switch frame.Type {
		case controlStream:
			switch frame.Op {
			case controlStreamOpen:
				c.acceptStreamFrame(frame)
			case controlStreamShut:
				if stream := c.takeStream(frame.Stream); stream != nil {
					// 对端正常收尾：已到达的数据仍可读，之后 Read 得 io.EOF。
					stream.fail(io.EOF)
				}
			}
		case controlError:
			if frame.Stream == "" {
				// 连接级别的拒绝（替换、超限）：没有具体流可关。
				continue
			}
			if stream := c.takeStream(frame.Stream); stream != nil {
				stream.fail(&StreamError{Code: frame.Code, Message: frame.Message})
			}
		}
	}
}

// acceptStreamFrame 登记中继刚开的一条流并交给 AcceptStream。没人接的流
// 立刻拒掉，免得中继和宿主各自持有一条没人读的管道。
func (c *Conn) acceptStreamFrame(frame controlFrame) {
	if len(frame.Stream) != StreamIDBytes {
		return
	}
	stream := newAcceptedStream(c, frame.Stream)
	stream.pair = frame.Pair
	stream.origin = frame.Origin
	c.streamMu.Lock()
	if c.streams == nil {
		c.streamMu.Unlock()
		return
	}
	if _, taken := c.streams[frame.Stream]; taken {
		c.streamMu.Unlock()
		return
	}
	c.streams[frame.Stream] = stream
	c.streamMu.Unlock()
	select {
	case c.accepts <- stream:
	default:
		c.removeStream(frame.Stream)
		stream.abort(ErrStreamUnaccepted)
	}
}

func (c *Conn) streamByID(id string) *acceptedStream {
	c.streamMu.Lock()
	defer c.streamMu.Unlock()
	return c.streams[id]
}

// takeStream 把流从登记表摘掉并返回，只有第一个调用者拿到对象。
func (c *Conn) takeStream(id string) *acceptedStream {
	c.streamMu.Lock()
	defer c.streamMu.Unlock()
	stream := c.streams[id]
	if stream != nil {
		delete(c.streams, id)
	}
	return stream
}

func (c *Conn) removeStream(id string) { _ = c.takeStream(id) }

// acceptedStream 是宿主侧的一条对端流。它满足 net.Conn，所以 tls.Server
// 可以原样套在上面。
type acceptedStream struct {
	conn *Conn
	id   string
	// pair marks the unauthenticated pairing stream; origin is the client
	// address the relay saw, meaningful only on that stream.
	pair   bool
	origin string

	mu   sync.Mutex
	cond *sync.Cond
	// queue 按序保存已到达但还没被读走的净荷；queuedBytes 是它的字节总量。
	queue       [][]byte
	queuedBytes int
	// err 是终止原因：nil 表示流还开着，io.EOF 表示对端正常收尾。
	err error

	readDeadline  time.Time
	writeDeadline time.Time
	timer         *time.Timer
	closeOnce     sync.Once
	// closeConn 标记"流就是整条连接"：客户端侧一条中继连接只承载一条流，
	// 关流必须连连接一起关，中继才会回收这条客户端记录。
	closeConn bool
}

func newAcceptedStream(conn *Conn, id string) *acceptedStream {
	stream := &acceptedStream{conn: conn, id: id}
	stream.cond = sync.NewCond(&stream.mu)
	return stream
}

// ID 是这条流在中继里的标识。诊断日志可以用它，它不是凭据。
func (s *acceptedStream) ID() string { return s.id }

// Pair reports whether this is the unauthenticated pairing stream.
func (s *acceptedStream) Pair() bool { return s.pair }

// Origin is the client address the relay saw, or empty for a stream that
// presented a device token.
func (s *acceptedStream) Origin() string { return s.origin }

// Read 按序返回净荷。对端正常关闭后先排空已到达的数据，再返回 io.EOF。
func (s *acceptedStream) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		if len(s.queue) == 0 && s.err != nil {
			return 0, s.err
		}
		if !s.readDeadline.IsZero() && !time.Now().Before(s.readDeadline) {
			return 0, os.ErrDeadlineExceeded
		}
		if len(s.queue) != 0 {
			break
		}
		s.cond.Wait()
	}
	n := copy(p, s.queue[0])
	s.queuedBytes -= n
	if n < len(s.queue[0]) {
		s.queue[0] = s.queue[0][n:]
		s.cond.Signal()
	} else {
		s.queue[0] = nil
		s.queue = s.queue[1:]
	}
	return n, nil
}

// Write 把 p 切成不超过单帧上限的分片逐块送出。写入是阻塞的：慢对端让
// 这里等待，而不是让宿主进程无限缓冲。
func (s *acceptedStream) Write(p []byte) (int, error) {
	s.mu.Lock()
	err := s.err
	deadline := s.writeDeadline
	s.mu.Unlock()
	if err != nil {
		return 0, err
	}
	if !deadline.IsZero() && !time.Now().Before(deadline) {
		return 0, os.ErrDeadlineExceeded
	}
	written := 0
	for len(p) > 0 {
		chunk := len(p)
		if chunk > hostStreamChunkBytes {
			chunk = hostStreamChunkBytes
		}
		if err := s.conn.SendTo(s.id, p[:chunk]); err != nil {
			s.fail(err)
			return written, err
		}
		written += chunk
		p = p[chunk:]
	}
	return written, nil
}

// Close 结束这条流。客户端侧一条连接只有一条流，所以关流等于关连接；宿主
// 侧一条连接上还有别的流，只请中继关掉承载这条流的那条客户端连接。
func (s *acceptedStream) Close() error {
	var err error
	s.closeOnce.Do(func() {
		s.fail(net.ErrClosed)
		err = s.conn.SendControl(controlFrame{Type: controlStream, Op: controlStreamShut, Stream: s.id})
		s.conn.removeStream(s.id)
		if s.closeConn {
			_ = s.conn.Close()
		}
	})
	return err
}

// LocalAddr/RemoteAddr 报告承载这条流的中继套接字地址：它就是 TLS 握手
// 日志里会出现的地址，不是编出来的占位值。
func (s *acceptedStream) LocalAddr() net.Addr  { return s.conn.ws.conn.LocalAddr() }
func (s *acceptedStream) RemoteAddr() net.Addr { return s.conn.ws.conn.RemoteAddr() }

// SetDeadline 同时设置读、写两个上限。
func (s *acceptedStream) SetDeadline(deadline time.Time) error {
	if err := s.SetReadDeadline(deadline); err != nil {
		return err
	}
	return s.SetWriteDeadline(deadline)
}

// SetReadDeadline 让阻塞中的 Read 到点返回 os.ErrDeadlineExceeded。
// 读循环是共享的，所以这里不能把 deadline 压到 socket 上：那会连带
// 影响同一连接上的其它流。
func (s *acceptedStream) SetReadDeadline(deadline time.Time) error {
	s.mu.Lock()
	s.readDeadline = deadline
	s.stopReadTimerLocked()
	if s.err == nil && !deadline.IsZero() {
		if wait := time.Until(deadline); wait > 0 {
			s.timer = time.AfterFunc(wait, func() {
				// 与 Read 的时间检查和进入 Wait 互斥，避免错过唯一一次唤醒。
				s.mu.Lock()
				s.cond.Broadcast()
				s.mu.Unlock()
			})
		}
	}
	s.mu.Unlock()
	// 立刻唤醒一次：deadline 已经过去时不用等任何数据到达。
	s.cond.Broadcast()
	return nil
}

func (s *acceptedStream) stopReadTimerLocked() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

// SetWriteDeadline 只记录上限，下一次 Write 开始前检查。
func (s *acceptedStream) SetWriteDeadline(deadline time.Time) error {
	s.mu.Lock()
	s.writeDeadline = deadline
	s.mu.Unlock()
	return nil
}

// deliver 在读循环里投递一块净荷。队列满说明消费者失速：断开这条流，
// 保留整条连接，其它流不受牵连。
func (s *acceptedStream) deliver(payload []byte) {
	if len(payload) == 0 {
		return
	}
	s.mu.Lock()
	if s.err != nil {
		s.mu.Unlock()
		return
	}
	// Slice headers and allocations also consume memory for small frames.
	if len(s.queue) >= MaxQueuedFrames || s.queuedBytes+len(payload) > hostStreamQueueBytes {
		s.mu.Unlock()
		s.abort(ErrStreamOverflow)
		return
	}
	s.queuedBytes += len(payload)
	s.queue = append(s.queue, payload)
	s.mu.Unlock()
	s.cond.Signal()
}

// abort 关闭流并把原因告诉中继。
func (s *acceptedStream) abort(err error) {
	s.closeOnce.Do(func() {
		s.fail(err)
		s.conn.removeStream(s.id)
		if s.closeConn {
			_ = s.conn.Close()
			return
		}
		_ = s.conn.SendControl(controlFrame{Type: controlStream, Op: controlStreamShut, Stream: s.id})
	})
}

// fail 记录终止原因并叫醒所有等待者，第一个原因胜出。
func (s *acceptedStream) fail(err error) {
	if err == nil {
		err = net.ErrClosed
	}
	s.mu.Lock()
	if s.err == nil {
		s.err = err
		s.stopReadTimerLocked()
	}
	s.mu.Unlock()
	s.cond.Broadcast()
}
