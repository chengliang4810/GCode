// Command relay-acceptance drives the deployed relay topology end to end with
// real processes: a `gcode-relay` binary, a `gcode-server` binary that dials out
// to it, and a client that reaches the host through the tunnel.
//
// 它验的是**部署形态**，不是包内单测：两个二进制各自是独立进程，配对走真实
// HTTP，隧道里跑真实 TLS，宿主在重启中继之后自己接回来。任何一步失败都以
// 非零退出码结束，并把两个进程的日志留在 -workdir 里。
//
// 用法：
//
//	go run ./scripts/relay-acceptance
//	go run ./scripts/relay-acceptance -keep        # 保留工作目录与进程日志
//	go run ./scripts/relay-acceptance -relay-bin <path> -host-bin <path>
//
//	go run ./scripts/relay-acceptance -client wss://relay.example:27656 \
//	  -host-id <hostID> -token-file <已配对设备的令牌文件> [-server-name <证书名>]
//
// 前三种在回环上起三个进程；-client 只做客户端那一半，用来验收一台已经部署好的
// 公网中继（证书按系统信任库校验）。
//
// 它只证明回环上的链路：不证明公网可达、不证明证书签发、也不替代真机验收。
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/relay"
	"gcode/internal/relaydial"
	"gcode/internal/remote"
)

// The whole run is bounded: a hung process must not hold a terminal forever.
const overallTimeout = 3 * time.Minute

// relayTokenFile is where the host's registration token lives. The host reads it
// from a file on purpose (a command line is visible in the process list), so the
// acceptance run must exercise that path rather than an environment variable.
const relayTokenFile = "relay-token"

func main() {
	relayBinary := flag.String("relay-bin", "", "path to gcode-relay (built here when empty)")
	hostBinary := flag.String("host-bin", "", "path to gcode-server (built here when empty)")
	workDirectory := flag.String("workdir", "", "run directory (default: a temp dir, removed on success)")
	keep := flag.Bool("keep", false, "keep the run directory and the process logs")
	clientRelay := flag.String("client", "", "verify an already deployed relay instead of starting one, e.g. wss://gcode.example:27656")
	clientHostID := flag.String("host-id", "", "host id served by that relay (required with -client)")
	clientTokenFile := flag.String("token-file", "", "file holding a paired device token (required with -client)")
	clientServerName := flag.String("server-name", "", "TLS name the host's certificate must carry (default: the relay's host name)")
	clientPairCode := flag.String("pair-code", "", "also redeem this pairing code over the deployed relay, as a brand-new device would")
	flag.Parse()

	if *clientRelay != "" {
		if err := verifyDeployed(*clientRelay, *clientHostID, *clientTokenFile, *clientServerName, *clientPairCode); err != nil {
			fmt.Fprintf(os.Stderr, "relay-acceptance: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if err := run(*relayBinary, *hostBinary, *workDirectory, *keep); err != nil {
		fmt.Fprintf(os.Stderr, "relay-acceptance: %v\n", err)
		os.Exit(1)
	}
}

// verifyDeployed checks a relay that is already running somewhere else. It is
// the acceptance leg that cannot be done on loopback: the certificate must be
// one the local trust store accepts, and the host id and device token must be
// the deployed ones.
func verifyDeployed(relayURL, hostID, tokenFile, serverName, pairCode string) error {
	if hostID == "" {
		return errors.New("-client needs -host-id")
	}
	if tokenFile == "" {
		return errors.New("-client needs -token-file")
	}
	token, err := os.ReadFile(tokenFile)
	if err != nil {
		return fmt.Errorf("read token file: %w", err)
	}
	if serverName == "" {
		parsed, err := url.Parse(relayURL)
		if err != nil {
			return err
		}
		serverName = parsed.Hostname()
	}
	ctx, cancel := context.WithTimeout(context.Background(), overallTimeout)
	defer cancel()

	client := tunnelClient(relayURL, hostID, strings.TrimSpace(string(token)), nil, serverName)
	body, err := tunnelGet(ctx, client, "https://"+serverName+"/v1/handshake", "")
	if err != nil {
		return err
	}
	var handshake struct {
		HostID string `json:"hostId"`
	}
	if err := json.Unmarshal(body, &handshake); err != nil {
		return fmt.Errorf("handshake body: %w", err)
	}
	if handshake.HostID != hostID {
		return fmt.Errorf("the tunnel answered as host %q, want %q", handshake.HostID, hostID)
	}
	step("tunnel reached host %s over %s and its certificate verified against the system store", hostID, relayURL)
	status, err := tunnelStatus(ctx, client, "https://"+serverName+"/v1/snapshot", strings.TrimSpace(string(token)))
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("authenticated snapshot through the deployed tunnel = %d, want 200", status)
	}
	step("authenticated request through the deployed tunnel returned 200")

	if pairCode == "" {
		fmt.Println("deployed relay acceptance: PASS")
		return nil
	}
	// The deployed pairing route: a device that holds no credential redeems a
	// code the host issued, then uses the token it received on the same relay.
	// The code itself is never printed.
	target, err := contracts.ParseTarget(relayURL + "#" + hostID)
	if err != nil {
		return fmt.Errorf("parse the deployed relay address: %w", err)
	}
	pairing, err := remote.NewPairingClientVia(target.Origin, relaydial.PairTunnel(target))
	if err != nil {
		return fmt.Errorf("build a pairing client on the deployed tunnel: %w", err)
	}
	defer pairing.Close()
	paired, err := pairing.Pair(ctx, pairCode, "relay-acceptance-public-device")
	if err != nil {
		return fmt.Errorf("pair through the deployed relay: %w", err)
	}
	if paired.ID == "" {
		return errors.New("the deployed host returned no device for the pairing exchange")
	}
	step("a new device paired through the deployed relay and the host issued it device %s", paired.ID)
	newToken := pairing.DeviceToken()
	pairedClient := tunnelClient(relayURL, hostID, newToken, nil, serverName)
	status, err = tunnelStatus(ctx, pairedClient, "https://"+serverName+"/v1/snapshot", newToken)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("the deployed relay refused the freshly paired device with %d", status)
	}
	step("the freshly paired device used its new token on the deployed relay")

	fmt.Println("deployed relay acceptance: PASS")
	return nil
}

func run(relayBinary, hostBinary, workDirectory string, keep bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), overallTimeout)
	defer cancel()

	base := workDirectory
	if base == "" {
		created, err := os.MkdirTemp("", "gcode-relay-acceptance-")
		if err != nil {
			return err
		}
		base = created
		if !keep {
			defer os.RemoveAll(base)
		}
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return err
	}
	hostDirectory := filepath.Join(base, "host")
	relayDirectory := filepath.Join(base, "relay")
	for _, directory := range []string{hostDirectory, relayDirectory} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return err
		}
	}
	fmt.Printf("run directory: %s\n", base)

	if relayBinary == "" {
		built, err := buildBinary(base, "gcode-relay", "./cmd/gcode-relay")
		if err != nil {
			return err
		}
		relayBinary = built
	}
	if hostBinary == "" {
		built, err := buildBinary(base, "gcode-server", "./cmd/gcode-server")
		if err != nil {
			return err
		}
		hostBinary = built
	}

	// 1. 宿主第一次启动：只为配对。回环 + 无证书是被允许的默认形态。
	hostPort, err := freePort()
	if err != nil {
		return err
	}
	hostOrigin := "http://127.0.0.1:" + hostPort
	host, err := start(base, "host-pairing", hostBinary,
		"--data-dir", hostDirectory, "--listen", "127.0.0.1:"+hostPort)
	if err != nil {
		return err
	}
	defer host.stop()
	hostID, err := waitForHandshake(ctx, hostOrigin)
	if err != nil {
		return fmt.Errorf("the host never answered on its loopback listener: %w", err)
	}
	step("host started on %s as %s", hostOrigin, hostID)

	// 2. 配对两台设备：第一台是 admin（中继要它才能登记宿主），第二台是客户端。
	adminToken, err := pairFirstDevice(hostDirectory, hostOrigin)
	if err != nil {
		return err
	}
	clientToken, err := pairExtraDevice(hostOrigin, adminToken)
	if err != nil {
		return err
	}
	step("paired one admin device and one client device")

	// 3. 中继拿的是宿主设备表的副本（docs/relay.md §2）。
	host.stop()
	if err := os.WriteFile(filepath.Join(base, relayTokenFile), []byte(adminToken+"\n"), 0o600); err != nil {
		return err
	}
	for _, name := range []string{"host.json", "devices.json"} {
		if err := copyFile(filepath.Join(hostDirectory, name), filepath.Join(relayDirectory, name)); err != nil {
			return err
		}
	}
	step("copied host.json and devices.json into the relay's own directory")

	relayPort, err := freePort()
	if err != nil {
		return err
	}
	relayOrigin := "ws://127.0.0.1:" + relayPort
	relayHTTP := "http://127.0.0.1:" + relayPort
	relayProcess, err := start(base, "relay", relayBinary,
		"--data-dir", relayDirectory, "--listen", "127.0.0.1:"+relayPort)
	if err != nil {
		return err
	}
	defer func() { relayProcess.stop() }()
	if err := waitForStatus(ctx, relayHTTP+"/healthz", http.StatusOK); err != nil {
		return fmt.Errorf("the relay never became healthy: %w", err)
	}
	step("relay listening on %s", relayHTTP)

	// 4. 宿主第二次启动：这次带着 --relay，隧道里用自签证书。
	host, err = start(base, "host-relay", hostBinary,
		"--data-dir", hostDirectory,
		"--listen", "127.0.0.1:"+hostPort,
		"--tls-self-signed",
		"--relay", relayOrigin,
		"--relay-host-id", hostID,
		"--relay-token-file", filepath.Join(base, relayTokenFile))
	if err != nil {
		return err
	}
	defer host.stop()
	if err := waitForHostRegistration(ctx, relayHTTP, hostID); err != nil {
		return fmt.Errorf("the host never registered with the relay: %w", err)
	}
	step("host registered with the relay; the public entry is the tunnel, not a local port")

	// 5. 客户端那一侧：拨中继、开流、在流里完成到宿主的 TLS 握手，再发真实请求。
	roots, err := hostRoots(hostDirectory)
	if err != nil {
		return err
	}
	client := tunnelClient(relayOrigin, hostID, clientToken, roots, "127.0.0.1")
	handshake, err := tunnelGet(ctx, client, "https://127.0.0.1/v1/handshake", "")
	if err != nil {
		return err
	}
	var body struct {
		HostID string `json:"hostId"`
	}
	if err := json.Unmarshal(handshake, &body); err != nil {
		return fmt.Errorf("handshake body: %w", err)
	}
	if body.HostID != hostID {
		return fmt.Errorf("the tunnel answered as host %q, want %q", body.HostID, hostID)
	}
	step("client completed TLS with the host inside a relay stream and read /v1/handshake")

	// 6. 带令牌的请求走同一条路径：证明鉴权与协议版本也在隧道里成立。
	status, err := tunnelStatus(ctx, client, "https://127.0.0.1/v1/snapshot", clientToken)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("authenticated snapshot through the tunnel = %d, want 200", status)
	}
	step("authenticated request through the tunnel returned 200")

	// 7. 新设备经中继配对：中继唯一的无令牌入口。宿主只在这条流上服务
	// POST /v1/pair，令牌仍然只有宿主签发。
	newToken, err := pairNewDeviceThroughTheRelay(ctx, relayOrigin, hostID, roots, "127.0.0.1", client, adminToken)
	if err != nil {
		return err
	}
	newClient := tunnelClient(relayOrigin, hostID, newToken, roots, "127.0.0.1")
	status, err = tunnelStatus(ctx, newClient, "https://127.0.0.1/v1/snapshot", newToken)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("the newly paired device got %d on /v1/snapshot, want 200", status)
	}
	step("a device with no token paired through the relay and used its new token")

	// 配对路由不是通用入口：同一条通道上其它请求一律 403。
	status, err = pairingRouteStatus(ctx, relayOrigin, hostID, roots, "127.0.0.1")
	if err != nil {
		return err
	}
	if status != http.StatusForbidden {
		return fmt.Errorf("a non-pairing request on the pairing route = %d, want 403", status)
	}
	step("the pairing route refused a non-pairing request with 403")

	// 8. 客户端断开不影响宿主：新连接照常工作。
	client.CloseIdleConnections()
	if _, err := tunnelGet(ctx, client, "https://127.0.0.1/v1/handshake", ""); err != nil {
		return fmt.Errorf("the host stopped serving after the previous client left: %w", err)
	}
	step("a fresh stream still reaches the host after the previous client left")

	// 中继自己的计数是"真的转发了"的唯一机器可读证据：此前公网部署全程
	// hosts=0/frames=0，只能证明端口与 TLS，不能证明转发。
	counters, err := relayCounters(ctx, relayHTTP)
	if err != nil {
		return err
	}
	if counters.Frames == 0 {
		return errors.New("the relay forwarded no frames: the tunnel reported success without moving bytes")
	}
	step("relay counters: hosts=%d streams=%d frames=%d", counters.Hosts, counters.Streams, counters.Frames)

	// 8. 中继重启后宿主自己接回来，隧道重新可用。
	relayProcess.stop()
	time.Sleep(500 * time.Millisecond)
	relayProcess, err = start(base, "relay-restarted", relayBinary,
		"--data-dir", relayDirectory, "--listen", "127.0.0.1:"+relayPort)
	if err != nil {
		return err
	}
	if err := waitForHostRegistration(ctx, relayHTTP, hostID); err != nil {
		return fmt.Errorf("the host did not reconnect after the relay restart: %w", err)
	}
	client = tunnelClient(relayOrigin, hostID, clientToken, roots, "127.0.0.1")
	if _, err := tunnelGet(ctx, client, "https://127.0.0.1/v1/handshake", ""); err != nil {
		return fmt.Errorf("the tunnel did not come back after the relay restart: %w", err)
	}
	step("host reconnected after a relay restart and the tunnel serves again")

	fmt.Println("relay acceptance: PASS")
	return nil
}

// buildBinary compiles one entry point into the run directory so the acceptance
// run always exercises the working tree it was started from.
func buildBinary(directory, name, packagePath string) (string, error) {
	path := filepath.Join(directory, name)
	if os.PathSeparator == '\\' {
		path += ".exe"
	}
	command := exec.Command("go", "build", "-o", path, packagePath)
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("build %s: %w", packagePath, err)
	}
	return path, nil
}

// process is one real binary, with its output kept in a file next to the run so
// a failure can be read instead of reconstructed.
type process struct {
	name string
	cmd  *exec.Cmd
	log  *os.File
}

func start(directory, name, binary string, args ...string) (*process, error) {
	path := filepath.Join(directory, name+".log")
	logFile, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	command := exec.Command(binary, args...)
	command.Dir = directory
	// HOME 指向运行目录：不带 --data-dir 的路径也不会写到用户的真实配置。
	command.Env = append(os.Environ(), "HOME="+directory)
	command.Stdout = logFile
	command.Stderr = logFile
	if err := command.Start(); err != nil {
		_ = logFile.Close()
		return nil, fmt.Errorf("start %s: %w", name, err)
	}
	return &process{name: name, cmd: command, log: logFile}, nil
}

func (p *process) stop() {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	_ = p.cmd.Process.Kill()
	_, _ = p.cmd.Process.Wait()
	_ = p.log.Close()
	p.cmd = nil
}

// freePort asks the kernel for an unused loopback port. The port is released
// again, so a concurrent allocation could steal it; the run fails loudly if that
// happens instead of silently testing another process.
func freePort() (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer listener.Close()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	return port, err
}

func waitForStatus(ctx context.Context, url string, want int) error {
	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		response, err := http.DefaultClient.Do(request)
		if err == nil {
			_ = response.Body.Close()
			if response.StatusCode == want {
				return nil
			}
		}
		if err := pause(ctx); err != nil {
			return fmt.Errorf("%s never answered %d: %w", url, want, err)
		}
	}
}

func waitForHandshake(ctx context.Context, origin string) (string, error) {
	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/v1/handshake", nil)
		if err != nil {
			return "", err
		}
		response, err := http.DefaultClient.Do(request)
		if err == nil {
			data, _ := io.ReadAll(io.LimitReader(response.Body, 4<<10))
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				var body struct {
					HostID string `json:"hostId"`
				}
				if err := json.Unmarshal(data, &body); err != nil {
					return "", err
				}
				if body.HostID == "" {
					return "", errors.New("the handshake carried no host id")
				}
				return body.HostID, nil
			}
		}
		if err := pause(ctx); err != nil {
			return "", err
		}
	}
}

// waitForHostRegistration reads the relay's own counters: hosts is the number of
// host connections the relay currently holds.
func waitForHostRegistration(ctx context.Context, relayOrigin, hostID string) error {
	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, relayOrigin+"/healthz", nil)
		if err != nil {
			return err
		}
		response, err := http.DefaultClient.Do(request)
		if err == nil {
			data, _ := io.ReadAll(io.LimitReader(response.Body, 4<<10))
			_ = response.Body.Close()
			var body struct {
				Hosts   int `json:"hosts"`
				Streams int `json:"streams"`
			}
			if response.StatusCode == http.StatusOK && json.Unmarshal(data, &body) == nil && body.Hosts > 0 {
				return nil
			}
		}
		if err := pause(ctx); err != nil {
			return fmt.Errorf("relay %s never reported a connected host (%s): %w", relayOrigin, hostID, err)
		}
	}
}

func pause(ctx context.Context) error {
	timer := time.NewTimer(100 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// relayCountersBody is the relay's own live counters: the only machine-readable
// proof that bytes actually crossed it.
type relayCountersBody struct {
	Hosts   int `json:"hosts"`
	Streams int `json:"streams"`
	Frames  int `json:"frames"`
}

func relayCounters(ctx context.Context, relayOrigin string) (relayCountersBody, error) {
	var counters relayCountersBody
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, relayOrigin+"/healthz", nil)
	if err != nil {
		return counters, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return counters, err
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(response.Body, 4<<10))
	if response.StatusCode != http.StatusOK {
		return counters, fmt.Errorf("relay /healthz = %d", response.StatusCode)
	}
	if err := json.Unmarshal(data, &counters); err != nil {
		return counters, fmt.Errorf("relay /healthz body: %w", err)
	}
	return counters, nil
}

// pairFirstDevice reads the code the host left for a console-less operator and
// exchanges it for the admin token. That token is the one both the relay and the
// second pairing step need.
func pairFirstDevice(hostDirectory, origin string) (string, error) {
	code, err := os.ReadFile(filepath.Join(hostDirectory, "pairing-code"))
	if err != nil {
		return "", fmt.Errorf("the host left no pairing code: %w", err)
	}
	return postPair(origin, strings.TrimSpace(string(code)), "relay-acceptance-host")
}

func pairExtraDevice(origin, adminToken string) (string, error) {
	body, err := postJSON(origin+"/v1/pair/code", adminToken, nil)
	if err != nil {
		return "", err
	}
	var issued struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &issued); err != nil {
		return "", err
	}
	if issued.Code == "" {
		return "", errors.New("the host issued an empty pairing code")
	}
	return postPair(origin, issued.Code, "relay-acceptance-client")
}

func postPair(origin, code, deviceName string) (string, error) {
	body, err := postJSON(origin+"/v1/pair", "", map[string]string{"code": code, "deviceName": deviceName})
	if err != nil {
		return "", err
	}
	var paired struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &paired); err != nil {
		return "", err
	}
	if paired.Token == "" {
		return "", fmt.Errorf("pairing %s returned no token: %s", deviceName, body)
	}
	return paired.Token, nil
}

func postJSON(url, token string, payload any) ([]byte, error) {
	var reader io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		reader = strings.NewReader(string(encoded))
	}
	request, err := http.NewRequest(http.MethodPost, url, reader)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-GCode-Protocol", "2")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s = %d: %s", url, response.StatusCode, body)
	}
	return body, nil
}

// hostRoots trusts the certificate the host generated for this run. The phone
// uses its system store; an acceptance run has to read the file the host wrote.
func hostRoots(hostDirectory string) (*x509.CertPool, error) {
	pem, err := os.ReadFile(filepath.Join(hostDirectory, "tls", "tls-cert.pem"))
	if err != nil {
		return nil, fmt.Errorf("the host wrote no certificate: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("the host's certificate is not parseable")
	}
	return pool, nil
}

// tunnelClient returns an HTTP client whose every connection is a fresh relay
// stream with the host's TLS on top. It dials through DialTLSContext: hanging a
// DialContext would make net/http wrap the stream in a second handshake, and a
// proxy from the environment would bypass the dialer entirely.
func tunnelClient(relayOrigin, hostID, token string, roots *x509.CertPool, serverName string) *http.Client {
	transport := &http.Transport{
		Proxy: nil,
		DialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			connection, err := relay.DialClient(ctx, relayOrigin, hostID, token, relay.DialOptions{Timeout: 15 * time.Second})
			if err != nil {
				return nil, err
			}
			stream, err := connection.OpenStream()
			if err != nil {
				_ = connection.Close()
				return nil, err
			}
			secure := tls.Client(stream, &tls.Config{
				ServerName: serverName,
				MinVersion: tls.VersionTLS12,
				RootCAs:    roots,
				NextProtos: []string{"http/1.1"},
			})
			if err := secure.HandshakeContext(ctx); err != nil {
				_ = stream.Close()
				return nil, err
			}
			return secure, nil
		},
		ForceAttemptHTTP2: false,
		TLSClientConfig:   &tls.Config{ServerName: serverName, MinVersion: tls.VersionTLS12, RootCAs: roots},
	}
	return &http.Client{Transport: transport, Timeout: 30 * time.Second}
}

func tunnelGet(ctx context.Context, client *http.Client, url, token string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("X-GCode-Protocol", "2")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s = %d over the tunnel: %s", url, response.StatusCode, body)
	}
	return body, nil
}

func tunnelStatus(ctx context.Context, client *http.Client, url, token string) (int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	request.Header.Set("X-GCode-Protocol", "2")
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := client.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
	return response.StatusCode, nil
}

func copyFile(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return fmt.Errorf("read %s: %w", from, err)
	}
	if err := os.WriteFile(to, data, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", to, err)
	}
	return nil
}

func step(format string, args ...any) {
	fmt.Printf("OK  "+format+"\n", args...)
}

// pairRouteClient opens every connection on the relay's unauthenticated pairing
// route, inside the host's own TLS. It is what a brand-new device has: no token,
// no identity, only the code the host issued.
func pairRouteClient(relayOrigin, hostID string, roots *x509.CertPool, serverName string) *http.Client {
	transport := &http.Transport{
		Proxy: nil,
		DialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			connection, err := relay.DialPair(ctx, relayOrigin, hostID, relay.DialOptions{Timeout: 15 * time.Second})
			if err != nil {
				return nil, err
			}
			stream, err := connection.OpenStream()
			if err != nil {
				_ = connection.Close()
				return nil, err
			}
			secure := tls.Client(stream, &tls.Config{
				ServerName: serverName,
				MinVersion: tls.VersionTLS12,
				RootCAs:    roots,
				NextProtos: []string{"http/1.1"},
			})
			if err := secure.HandshakeContext(ctx); err != nil {
				_ = stream.Close()
				return nil, err
			}
			return secure, nil
		},
		ForceAttemptHTTP2: false,
		TLSClientConfig:   &tls.Config{ServerName: serverName, MinVersion: tls.VersionTLS12, RootCAs: roots},
	}
	return &http.Client{Transport: transport, Timeout: 30 * time.Second}
}

// pairNewDeviceThroughTheRelay runs the whole first-pairing story over the public
// shape: an admin device issues a code through the tunnel, then a device that
// holds nothing pairs with it over the relay's unauthenticated route.
func pairNewDeviceThroughTheRelay(ctx context.Context, relayOrigin, hostID string, roots *x509.CertPool, serverName string, adminClient *http.Client, adminToken string) (string, error) {
	issued, err := tunnelPOST(ctx, adminClient, "https://"+serverName+"/v1/pair/code", adminToken, nil)
	if err != nil {
		return "", err
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(issued, &body); err != nil {
		return "", fmt.Errorf("decode the issued pairing code: %w", err)
	}
	if body.Code == "" {
		return "", errors.New("the host issued an empty pairing code")
	}

	client := pairRouteClient(relayOrigin, hostID, roots, serverName)
	defer client.CloseIdleConnections()
	paired, err := tunnelPOST(ctx, client, "https://"+serverName+"/v1/pair", "", map[string]string{
		"code": body.Code, "deviceName": "relay-acceptance-new-device",
	})
	if err != nil {
		return "", fmt.Errorf("pair through the relay: %w", err)
	}
	var answer struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(paired, &answer); err != nil {
		return "", fmt.Errorf("decode the pairing answer: %w", err)
	}
	if answer.Token == "" {
		return "", fmt.Errorf("pairing through the relay returned no token: %s", paired)
	}
	return answer.Token, nil
}

// pairingRouteStatus asks for a route the pairing stream does not carry. The
// relay cannot see this request (it is TLS inside the tunnel); the host's answer
// is the policy.
func pairingRouteStatus(ctx context.Context, relayOrigin, hostID string, roots *x509.CertPool, serverName string) (int, error) {
	client := pairRouteClient(relayOrigin, hostID, roots, serverName)
	defer client.CloseIdleConnections()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+serverName+"/v1/handshake", nil)
	if err != nil {
		return 0, err
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4<<10))
	return response.StatusCode, nil
}

// tunnelPOST is tunnelGet's write half: it states the protocol version and the
// token the request needs, and refuses anything but 200.
func tunnelPOST(ctx context.Context, client *http.Client, url, token string, payload any) ([]byte, error) {
	var reader io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		reader = strings.NewReader(string(encoded))
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, reader)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	// The pairing exchange is the one route a client reaches before it can state
	// a version; the protocol header is harmless there and required elsewhere.
	request.Header.Set("X-GCode-Protocol", "2")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s = %d over the tunnel: %s", url, response.StatusCode, body)
	}
	return body, nil
}
