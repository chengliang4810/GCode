package main

// 新手机第一次配对：手上没有任何令牌，经中继的配对流把宿主签发的码换成设备
// 令牌，令牌立刻写进 connect.json，并且记住的是中继地址与宿主标识。
//
// 这里跑的是生产代码的 link.open 与 pairTunnelDialer；中继与宿主都是回环上
// 的真实进程内实现，宿主是真实的 remote.Server，所以配对码的规则没有被伪造。

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"gcode/internal/mock"
	"gcode/internal/relay"
	"gcode/internal/remote"
)

func TestPairingThroughTheRelaySavesTheToken(t *testing.T) {
	fixture := newRelayFixture(t)
	certificate, roots := selfSigned(t, "127.0.0.1")
	previousRoots := testRoots
	testRoots = roots
	t.Cleanup(func() { testRoots = previousRoots })

	core, err := mock.New(mock.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	handler, err := remote.Server{
		Core:    core,
		Devices: fixture.devices,
		Meta:    remote.HostMeta{ID: fixture.hostID, Name: "Mobile pairing host"},
		BootID:  "pair-boot",
	}.Handler()
	if err != nil {
		t.Fatal(err)
	}

	// 宿主必须真的看到一条被标记成 pairing 的流：这是中继唯一的无令牌入口，
	// 宿主据此把请求限制在 POST /v1/pair。
	pairs := make(chan bool, 4)
	serveHostWatchingStreams(t, fixture, handler, certificate, func(stream relay.Stream) {
		pairs <- stream.Pair()
	})

	code, _, err := fixture.devices.IssueCode()
	if err != nil {
		t.Fatalf("issue a pairing code: %v", err)
	}

	directory := t.TempDir()
	previousPath := appPath
	appPath = func(mygo.PathName) (string, error) { return directory, nil }
	t.Cleanup(func() { appPath = previousPath })

	address := fixture.wsURL + "#" + fixture.hostID
	phone := newLink()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, token, err := phone.open(ctx, address, code, "Relay pairing phone")
	if err != nil {
		t.Fatalf("pair through the relay: %v", err)
	}
	defer client.Close()
	if token == "" {
		t.Fatal("pairing returned no token")
	}
	// 配对之后的第一个请求必须走普通客户端流：配对用的拨号器只服务
	// POST /v1/pair，拿它去读首屏会被宿主按 pairing-only 拒绝。
	if _, err := client.Shell(ctx); err != nil {
		t.Fatalf("the first screen after pairing failed: %v", err)
	}
	if _, err := fixture.devices.Authorize(token); err != nil {
		t.Fatalf("the host does not accept the token it issued: %v", err)
	}

	select {
	case pair := <-pairs:
		if !pair {
			t.Fatal("the host received the pairing request on a normal stream")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the host never saw the pairing stream")
	}

	saved, err := loadCredentials()
	if err != nil {
		t.Fatalf("load saved credentials: %v", err)
	}
	if saved.Token != token {
		t.Fatalf("saved token = %q, want the one pairing issued", saved.Token)
	}
	if saved.HostID != fixture.hostID || saved.Host != address {
		t.Fatalf("saved credential = %+v, want the relay address and host id", saved)
	}
}
