package relay

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"testing"
	"time"
)

// acceptWithin 在后台等一条流，并从宿主连接里取出它。它把 AcceptStream 的
// 阻塞从测试主体里摘出去，超时由 t.Cleanup 上的连接关闭兜底。
type acceptedResult struct {
	conn Stream
	err  error
}

func acceptWithin(t *testing.T, host *Conn) <-chan acceptedResult {
	t.Helper()
	results := make(chan acceptedResult, 1)
	go func() {
		conn, err := host.AcceptStream()
		results <- acceptedResult{conn: conn, err: err}
	}()
	return results
}

func awaitAccepted(t *testing.T, results <-chan acceptedResult) Stream {
	t.Helper()
	select {
	case result := <-results:
		if result.err != nil {
			t.Fatalf("accept stream: %v", result.err)
		}
		return result.conn
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for an accepted stream")
		return nil
	}
}

// 1 MB 随机数据双向无损：这是"隧道里跑 TLS"的最低要求，TLS 记录本身就是几
// 万字节的大块。
func TestByteStreamCarriesPayloadBothWays(t *testing.T) {
	f := newFixture(t, Limits{})
	host := f.dialHost(t)
	client := f.dialClient(t)
	results := acceptWithin(t, host)

	clientStream, err := client.OpenStream()
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer clientStream.Close()
	hostStream := awaitAccepted(t, results)
	defer hostStream.Close()

	upstream := make([]byte, 1<<20)
	if _, err := rand.Read(upstream); err != nil {
		t.Fatal(err)
	}
	writeErr := make(chan error, 1)
	go func() {
		_, err := clientStream.Write(upstream)
		writeErr <- err
	}()
	received := make([]byte, len(upstream))
	if _, err := io.ReadFull(hostStream, received); err != nil {
		t.Fatalf("read upstream payload: %v", err)
	}
	if err := <-writeErr; err != nil {
		t.Fatalf("write upstream payload: %v", err)
	}
	if !bytes.Equal(received, upstream) {
		t.Fatal("upstream payload was altered in transit")
	}

	downstream := make([]byte, 1<<20)
	if _, err := rand.Read(downstream); err != nil {
		t.Fatal(err)
	}
	go func() {
		_, err := hostStream.Write(downstream)
		writeErr <- err
	}()
	received = make([]byte, len(downstream))
	if _, err := io.ReadFull(clientStream, received); err != nil {
		t.Fatalf("read downstream payload: %v", err)
	}
	if err := <-writeErr; err != nil {
		t.Fatalf("write downstream payload: %v", err)
	}
	if !bytes.Equal(received, downstream) {
		t.Fatal("downstream payload was altered in transit")
	}
}

func TestClientReceiveOverflowReleasesRelayStream(t *testing.T) {
	f := newFixture(t, Limits{MaxStreamsPerDevice: 1})
	host := f.dialHost(t)
	client := f.dialClient(t)
	accepted := acceptWithin(t, host)
	stream, err := client.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	hostStream := awaitAccepted(t, accepted)
	_ = hostStream.SetReadDeadline(time.Now().Add(time.Second))

	stream.(*acceptedStream).deliver(make([]byte, hostStreamQueueBytes+1))
	if _, err := stream.Read(make([]byte, 1)); !errors.Is(err, ErrStreamOverflow) {
		t.Fatalf("client read = %v, want receive overflow", err)
	}
	if _, err := hostStream.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("host read = %v, want EOF after the client releases its relay slot", err)
	}
}

func TestClientReceiveQueueLimitsFrameCount(t *testing.T) {
	f := newFixture(t, Limits{MaxStreamsPerDevice: 1})
	host := f.dialHost(t)
	client := f.dialClient(t)
	accepted := acceptWithin(t, host)
	stream, err := client.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	peer := awaitAccepted(t, accepted)
	_ = peer.SetReadDeadline(time.Now().Add(3 * time.Second))

	for range MaxQueuedFrames + 1 {
		stream.(*acceptedStream).deliver([]byte{'x'})
	}
	if _, err := peer.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("peer read = %v, want EOF after the frame budget is exceeded", err)
	}
	data, err := io.ReadAll(stream)
	if !errors.Is(err, ErrStreamOverflow) || len(data) != MaxQueuedFrames {
		t.Fatalf("drained %d bytes, err = %v; want %d bytes then overflow", len(data), err, MaxQueuedFrames)
	}
}

// 两条并发流互不串包：宿主必须按 16 字节前缀把帧分给正确的流。
func TestByteStreamsStaySeparate(t *testing.T) {
	f := newFixture(t, Limits{})
	host := f.dialHost(t)
	first := f.dialClient(t)
	second := f.dialClient(t)

	firstStream, err := first.OpenStream()
	if err != nil {
		t.Fatalf("open first stream: %v", err)
	}
	defer firstStream.Close()
	secondStream, err := second.OpenStream()
	if err != nil {
		t.Fatalf("open second stream: %v", err)
	}
	defer secondStream.Close()

	byID := make(map[string]net.Conn, 2)
	for range 2 {
		conn, err := host.AcceptStream()
		if err != nil {
			t.Fatalf("accept stream: %v", err)
		}
		defer conn.Close()
		stream, ok := conn.(*acceptedStream)
		if !ok {
			t.Fatalf("accepted value is %T, want *acceptedStream", conn)
		}
		byID[stream.ID()] = conn
	}
	firstHost := byID[first.Stream()]
	secondHost := byID[second.Stream()]
	if firstHost == nil || secondHost == nil {
		t.Fatalf("streams were not matched by id: got %v", byID)
	}

	firstPayload := bytes.Repeat([]byte("first"), 1024)
	secondPayload := bytes.Repeat([]byte("second"), 1024)
	go func() { _, _ = firstStream.Write(firstPayload) }()
	go func() { _, _ = secondStream.Write(secondPayload) }()

	receivedFirst := make([]byte, len(firstPayload))
	if _, err := io.ReadFull(firstHost, receivedFirst); err != nil {
		t.Fatalf("read first payload: %v", err)
	}
	receivedSecond := make([]byte, len(secondPayload))
	if _, err := io.ReadFull(secondHost, receivedSecond); err != nil {
		t.Fatalf("read second payload: %v", err)
	}
	if !bytes.Equal(receivedFirst, firstPayload) {
		t.Fatal("first stream received the wrong bytes")
	}
	if !bytes.Equal(receivedSecond, secondPayload) {
		t.Fatal("second stream received the wrong bytes")
	}
}

// 客户端关掉流之后，宿主侧的读必须收成 io.EOF：TLS 层靠这个正常收尾，
// 而不是挂在一个永远不会再来字节的 socket 上。
func TestHostStreamReadsEOFWhenClientLeaves(t *testing.T) {
	f := newFixture(t, Limits{})
	host := f.dialHost(t)
	client := f.dialClient(t)
	results := acceptWithin(t, host)

	clientStream, err := client.OpenStream()
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	hostStream := awaitAccepted(t, results)
	defer hostStream.Close()

	if err := clientStream.Close(); err != nil {
		t.Fatalf("close client stream: %v", err)
	}
	_ = hostStream.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := hostStream.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("read after client close = %v, want io.EOF", err)
	}
}

// 宿主关掉一条流之后，客户端那条连接也该收尾：一条客户端连接只有一条流，
// 留着它只会让中继一直记着一条没人读的管道。
func TestClientStreamReadsEOFWhenHostCloses(t *testing.T) {
	f := newFixture(t, Limits{})
	host := f.dialHost(t)
	client := f.dialClient(t)
	results := acceptWithin(t, host)

	clientStream, err := client.OpenStream()
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer clientStream.Close()
	hostStream := awaitAccepted(t, results)

	if err := hostStream.Close(); err != nil {
		t.Fatalf("close host stream: %v", err)
	}
	_ = clientStream.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := clientStream.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("read after host close = %v, want io.EOF", err)
	}
}

// 字节流接管读侧之后，消息帧 API 必须明确拒绝，而不是和读循环抢字节。
func TestMessageAPIIsRefusedOnceStreamsStart(t *testing.T) {
	f := newFixture(t, Limits{})
	host := f.dialHost(t)
	client := f.dialClient(t)
	clientStream, err := client.OpenStream()
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer clientStream.Close()
	hostStream, err := host.AcceptStream()
	if err != nil {
		t.Fatalf("accept stream: %v", err)
	}
	defer hostStream.Close()

	if _, _, _, err := host.Receive(); !errors.Is(err, ErrMessageMode) {
		t.Fatalf("Receive after a stream started = %v, want ErrMessageMode", err)
	}
	if _, err := host.ReceiveControl(); !errors.Is(err, ErrMessageMode) {
		t.Fatalf("ReceiveControl after a stream started = %v, want ErrMessageMode", err)
	}
}

// 宿主连接没有单条流，OpenStream 必须说清楚该走哪条路。
func TestHostConnectionCannotOpenStream(t *testing.T) {
	f := newFixture(t, Limits{})
	host := f.dialHost(t)
	if _, err := host.OpenStream(); !errors.Is(err, ErrHostHasNoStream) {
		t.Fatalf("OpenStream on a host connection = %v, want ErrHostHasNoStream", err)
	}
}

func TestClientCannotReopenStreamAfterReaderExits(t *testing.T) {
	f := newFixture(t, Limits{})
	host := f.dialHost(t)
	client := f.dialClient(t)
	stream, err := client.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if _, err := client.OpenStream(); !errors.Is(err, ErrStreamDuplicate) {
		t.Fatalf("duplicate open = %v, want ErrStreamDuplicate", err)
	}
	peer := awaitAccepted(t, acceptWithin(t, host))
	if err := peer.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-client.loopDone:
	case <-time.After(3 * time.Second):
		t.Fatal("client reader did not exit after peer closed")
	}
	if reopened, err := client.OpenStream(); reopened != nil || !errors.Is(err, ErrStreamDuplicate) {
		t.Fatalf("reopened stream without a reader: conn=%v err=%v", reopened, err)
	}
}

func TestStreamDeadlineDoesNotLeakAfterEOF(t *testing.T) {
	stream := newAcceptedStream(nil, "test")
	deadline := time.Now().Add(time.Hour)
	_ = stream.SetReadDeadline(deadline)
	stream.fail(io.EOF)
	if stream.timer != nil {
		stream.timer.Stop()
		t.Fatal("stream still holds its read timer after EOF")
	}
	_ = stream.SetReadDeadline(deadline)
	if stream.timer != nil {
		stream.timer.Stop()
		t.Fatal("setting a deadline rearmed the read timer after EOF")
	}
}

func TestStreamIgnoresEmptyFramesAndPreservesDataAcrossDeadline(t *testing.T) {
	stream := newAcceptedStream(nil, "test")
	stream.deliver(nil)
	if len(stream.queue) != 0 {
		t.Fatal("empty frames consume queue entries without counting against the byte limit")
	}
	stream.deliver([]byte("x"))
	_ = stream.SetReadDeadline(time.Now().Add(-time.Second))
	var buf [1]byte
	if n, err := stream.Read(buf[:]); n != 0 || !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("read after deadline = (%d, %v), want timeout without consuming buffered data", n, err)
	}
	_ = stream.SetReadDeadline(time.Time{})
	stream.fail(io.EOF)
	if n, err := stream.Read(buf[:]); n != 1 || err != nil || buf[0] != 'x' {
		t.Fatalf("read after reset = (%d, %v, %q), want queued data", n, err, buf)
	}
}
