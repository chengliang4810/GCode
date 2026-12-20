// gcode-server runs the real Go engine without a display or MyGo dependency.
package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"gcode/internal/appinfo"
	"gcode/internal/applog"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/hostrelay"
	"gcode/internal/pairinvite"
	"gcode/internal/relay"
	"gcode/internal/remote"
	sessionstore "gcode/internal/session/store"
	"gcode/internal/storage"
)

// Exit codes keep probes machine-readable: 0 healthy, 1 unhealthy, 75 (EX_TEMPFAIL)
// means "another process owns this entry right now", which is not a defect.
const (
	exitOK        = 0
	exitUnhealthy = 1
	exitBusy      = 75
)

// pairingCodePath is the single delivery path for hosts without a console: the
// file internal/remote owns (it adopts it at startup and deletes it once the code
// is used or has expired). The code itself is never printed or logged here.
func pairingCodePath(configDirectory string) string {
	return remote.PairingCodePath(configDirectory)
}

func main() {
	if err := run(); err != nil {
		var coded codedError
		if errors.As(err, &coded) {
			// run's own defer already logged the diagnostic; report only the code.
			os.Exit(coded.code)
		}
		log.Print(err)
		os.Exit(exitUnhealthy)
	}
}

// codedError carries an exit code alongside a diagnostic.
type codedError struct {
	code int
	err  error
}

func (c codedError) Error() string { return c.err.Error() }
func (c codedError) Unwrap() error { return c.err }

func run() (result error) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "configure":
			return configureSharing(os.Args[2:])
		case "pair":
			return requestInvitation(os.Args[2:])
		}
	}
	var store *storage.Store
	var stopLogging func()
	errorReported := false
	defer func() {
		if result != nil && !errorReported {
			log.Print(result)
		}
		if stopLogging != nil {
			stopLogging()
		}
		if store != nil {
			if err := store.Close(); err != nil {
				log.Printf("close storage: %v", err)
			}
		}
	}()
	directory := flag.String("data-dir", "", "Fixed configuration/profile directory (default ~/.gcode/host); runtime data root is selected in settings")
	listen := flag.String("listen", "127.0.0.1:27655", "Authenticated HTTP/SSE listen address")
	pair := flag.Bool("pair", false, "Issue the one-time bootstrap pairing code for the first device and exit; the configuration entry must be free, so stop a running host first")
	certificate := flag.String("tls-cert", "", "TLS certificate PEM (optional behind a secure tunnel or reverse proxy)")
	privateKey := flag.String("tls-key", "", "TLS private key PEM")
	selfSigned := flag.Bool("tls-self-signed", false, "Serve a self-signed certificate generated on first start; clients pin its SPKI fingerprint")
	allowInsecure := flag.Bool("allow-insecure-listen", false, "Allow a non-loopback listener without TLS when a secure tunnel or reverse proxy terminates TLS")
	relayURL := flag.String("relay", "", "Relay base URL, for example wss://gcode.yixi.top:27656; the host dials out and serves inside the tunnel")
	directAddress := flag.String("advertise", "", "Reachable HTTPS address used in direct pairing links")
	relayPasswordFile := flag.String("relay-password-file", "", "File containing the optional relay access password")
	terminalDevices := flag.String("terminal-devices", "", "Comma-separated paired device IDs permitted to open interactive host terminals")
	showVersion := flag.Bool("version", false, "Print build, schema and protocol versions and exit")
	verify := flag.Bool("verify", false, "Check the configuration entry and active data root without changing anything, then exit")
	probe := flag.Bool("probe", false, "Probe the running server's handshake endpoint and exit")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "Usage: gcode-server [flags] | configure [--data-dir directory] | pair [--data-dir directory]")
		flag.PrintDefaults()
	}
	flag.Parse()

	if *showVersion {
		printVersion()
		return nil
	}
	if *verify {
		return verifyEntry(*directory)
	}
	configPath, err := storage.ConfigDirectoryFor(storage.Options{Directory: *directory})
	if err != nil {
		return err
	}
	config, err := loadSharingConfig(configPath)
	if err != nil {
		return err
	}
	explicit := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	if !explicit["relay"] {
		*relayURL = config.Relay
	}
	if !explicit["listen"] && config.Listen != "" {
		*listen = config.Listen
	}
	if !explicit["advertise"] {
		*directAddress = config.DirectAddress
	}
	if *directAddress != "" && *relayURL == "" {
		if _, err := pairinvite.DirectAddress(*directAddress); err != nil {
			return err
		}
		if !explicit["listen"] && (explicit["advertise"] || config.Listen == "") {
			*listen = listenForDirectAddress(*directAddress)
		}
		host, _, err := net.SplitHostPort(*listen)
		if err == nil && (strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()) {
			return errors.New("a direct pairing address requires a listener reachable from another device")
		}
	}
	autoTLS := *certificate == "" && (*relayURL != "" || *directAddress != "")
	if *probe {
		return probeServer(*listen, *certificate != "" || *selfSigned || autoTLS)
	}
	if *pair {
		return runPairing(*directory)
	}
	if *selfSigned && (*certificate != "" || *privateKey != "") {
		return errors.New("choose either --tls-self-signed or --tls-cert/--tls-key")
	}

	store, err = storage.Open(storage.Options{Directory: *directory})
	if err != nil {
		return err
	}
	stopLogging, err = applog.StartRuntime(store, os.Stderr)
	if err != nil {
		return err
	}
	configDirectory := store.ConfigDirectory()
	// 没有任何设备时，宿主在监听前就把第一台设备的引导码交给运维；
	// pairingOpen 之后固定下来，日志只说"配对是否还开着"，不带任何凭据。
	var devices *remote.Devices
	var pairingOpen bool
	if *relayURL != "" || *directAddress != "" {
		devices, err = remote.OpenDevices(configDirectory)
	} else {
		devices, pairingOpen, err = bootstrapPairingCode(configDirectory, os.Stdout, outputIsTerminal(os.Stdout))
	}
	if err != nil {
		return err
	}
	identity, err := hostauth.EnsureIdentity(configDirectory)
	if err != nil {
		return err
	}
	version, commit := appinfo.MetaFromBuildInfo()
	meta := remote.HostMeta{
		ID: identity.ID, Name: identity.Name, Version: version, Commit: commit,
		StartedAt: time.Now(), TLS: *selfSigned || *certificate != "" || autoTLS,
	}
	core, err := gcodehost.Open(gcodehost.Options{
		Storage:         store,
		CredentialPaths: []string{*privateKey, *relayPasswordFile},
	})
	if err != nil {
		return err
	}
	defer core.Close()
	stopPerformance := applog.StartPerformance()
	defer stopPerformance()
	// Engine.Close also closes the store. Persist the final error while its
	// registered root can still be resolved, then allow engine shutdown to run.
	defer func() {
		if result != nil {
			log.Print(result)
			errorReported = true
		}
	}()
	// The relay bridge is created further down, but the pairing handler has to
	// know about it now: a device that pairs through the relay must be
	// announced before its very next connection is authenticated by the relay.
	var bridge *hostrelay.Bridge
	terminalAllowlist := make(map[string]bool)
	for _, id := range strings.Split(*terminalDevices, ",") {
		if id = strings.TrimSpace(id); id != "" {
			terminalAllowlist[id] = true
		}
	}
	backend := remote.Server{Core: core, Devices: devices, Meta: meta, BootID: shortBootID(), TerminalDevices: terminalAllowlist,
		LoopbackPreviewPorts: os.Getenv("GCODE_LOOPBACK_PREVIEW_PORTS")}
	backend.OnDevicesChanged = func() {
		if bridge != nil {
			bridge.SyncDevices()
		}
	}
	handler, err := backend.Handler()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	defer listener.Close()
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 64 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	applog.Printf(applog.Connection, "", "GCode server listening on %s; data: %s devices=%d pairing=%s",
		listener.Addr(), store.Directory(), pairedDeviceCount(devices), pairingState(pairingOpen))
	if (*certificate == "") != (*privateKey == "") {
		return errors.New("provide both --tls-cert and --tls-key")
	}
	if err := checkListenerSecurity(listener.Addr(), *certificate != "" || *selfSigned || autoTLS, *allowInsecure); err != nil {
		return err
	}
	// 隧道内必须 TLS：中继只转字节，端到端加密由宿主在流内完成。证书与本地
	// 监听共用一份，客户端走哪条路径看到的都是同一张。
	tunnelTLS, selfSignedMaterial, err := hostrelay.TLSConfig(*certificate, *privateKey, *selfSigned || autoTLS, store.ConfigDirectory(), listener.Addr())
	if err != nil {
		return err
	}
	if *relayURL != "" && tunnelTLS == nil {
		return errors.New("--relay needs TLS inside the tunnel: pass --tls-cert and --tls-key, or --tls-self-signed")
	}
	if *relayURL != "" {
		password := config.RelayPassword
		if explicit["relay"] && *relayURL != config.Relay {
			password = ""
		}
		if explicit["relay-password-file"] {
			password, err = relay.ReadPassword(*relayPasswordFile)
			if err != nil {
				return err
			}
		}
		bridge = hostrelay.NewBridge(server, tunnelTLS, handler, *relayURL, identity, devices, password)
		applog.Printf(applog.Connection, "", "GCode host registers with the relay at %s as host %s; clients can reach this host through that tunnel",
			*relayURL, identity.ID)
		go func() {
			if err := bridge.Run(ctx); err != nil {
				applog.Printf(applog.Connection, "", "relay bridge stopped: %v", err)
			}
		}()
		if !hostrelay.LoopbackListener(listener.Addr()) {
			// 混合形态是迁移期的临时状态，不是推荐形态：运维要能从日志看出
			// 这台宿主仍然有一个公网入口，免得"已改走中继"被误读成"公网端口已关"。
			applog.Printf(applog.Connection, "", "the local listener %s is publicly reachable as well; close it once every client can reach this host through the relay",
				listener.Addr())
		}
	} else if hostrelay.LoopbackListener(listener.Addr()) {
		// 默认只监听回环时，运维必须从这句话看出"别人连不上"。
		applog.Printf(applog.Connection, "", "%s accepts this machine's connections only; use gcode-server configure to enable remote access",
			listener.Addr())
	}
	issue := func() (pairinvite.Invitation, error) {
		address := *directAddress
		if bridge != nil {
			if online, reason := bridge.Status(); !online {
				if reason != nil {
					return pairinvite.Invitation{}, fmt.Errorf("relay connection unavailable: %w", reason)
				}
				return pairinvite.Invitation{}, errors.New("relay is connecting; try again shortly")
			}
			address = strings.TrimRight(*relayURL, "/") + "#" + identity.ID
			if selfSignedMaterial != nil {
				address += "@sha256=" + selfSignedMaterial.Fingerprint
			}
		} else {
			if address == "" || tunnelTLS == nil {
				return pairinvite.Invitation{}, errors.New("configure a reachable HTTPS direct address with gcode-server configure or --advertise")
			}
			if selfSignedMaterial != nil {
				address += "#sha256=" + selfSignedMaterial.Fingerprint
			}
		}
		return pairinvite.Issue(devices, identity.Name, address)
	}
	if runtime.GOOS != "windows" && (*relayURL != "" || *directAddress != "") {
		closePairing, err := startPairingSocket(configDirectory, issue)
		if err != nil {
			return err
		}
		defer closePairing()
	}
	switch {
	case selfSignedMaterial != nil:
		// 指纹是客户端钉扎的唯一依据：必须打印出来，且不进任何自动化日志之外的地方。
		applog.Printf(applog.Connection, "", "self-signed certificate: fingerprint sha256=%s short=%s notAfter=%s cert=%s",
			selfSignedMaterial.Fingerprint, hostauth.ShortFingerprint(selfSignedMaterial.Fingerprint),
			selfSignedMaterial.NotAfter.UTC().Format(time.RFC3339), selfSignedMaterial.CertificatePath)
		fmt.Printf("sha256=%s\n", selfSignedMaterial.Fingerprint)
		err = server.ServeTLS(listener, selfSignedMaterial.CertificatePath, selfSignedMaterial.PrivateKeyPath)
	case *certificate != "":
		err = server.ServeTLS(listener, *certificate, *privateKey)
	default:
		err = server.Serve(listener)
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// bootstrapPairingCode prepares the first device's code and returns the device
// table the server must use. A code is only issued while no live device exists.
// On a console it is printed; anywhere else it is delivered through the 0600 seed
// file, which the device table adopts and deletes once the code is used or has
// expired. The log lines carry the path and the deadline only: a live code is a
// full credential.
func bootstrapPairingCode(configDirectory string, console io.Writer, terminal bool) (*remote.Devices, bool, error) {
	devices, err := remote.OpenDevices(configDirectory)
	if err != nil {
		return nil, false, err
	}
	if !devices.Empty() {
		return devices, false, nil
	}
	if !terminal && !seedPresent(configDirectory) {
		// 非 TTY 的码只能靠种子文件交付，而只有"开表前"写下的种子会被设备表接管
		// （使用后与过期后由宿主删除）。已有种子必须原样保留，否则运维手上那个
		// 码会在启动瞬间失效。
		if _, err := remote.SeedPairingCode(configDirectory); err != nil {
			return nil, false, err
		}
		if devices, err = remote.OpenDevices(configDirectory); err != nil {
			return nil, false, err
		}
	}
	code, expiresAt, err := devices.BootstrapCode()
	if err != nil {
		return nil, false, err
	}
	path, err := deliverPairingCode(console, terminal, configDirectory, code, expiresAt)
	if err != nil {
		return nil, false, err
	}
	if path != "" {
		applog.Printf(applog.Connection, "", "pairing code written to %s%s", path, expiryClause(expiresAt))
	} else {
		applog.Printf(applog.Connection, "", "pairing code printed to the console%s", expiryClause(expiresAt))
	}
	return devices, true, nil
}

// seedPresent reports whether a pending seed file survived the device table's own
// startup pass. An unreadable, malformed or expired seed is deleted there, so a
// remaining file is a live code the operator may already hold.
func seedPresent(configDirectory string) bool {
	_, err := os.Stat(pairingCodePath(configDirectory))
	return err == nil
}

// runPairing issues the bootstrap code that admits the first device, then exits:
// pairing is a console action, not a server mode. It needs the same exclusive lock
// as the server, so it is a stop-the-host action; while a host owns the entry the
// only honest answer is "issue the code from an admin device".
func runPairing(directory string) error {
	store, err := storage.Open(storage.Options{Directory: directory})
	if err != nil {
		if !entryBusy(err) {
			return err
		}
		// 宿主占着入口不是缺陷：EX_TEMPFAIL 让编排器/脚本区分“等一下”与“要修配置”。
		return codedError{code: exitBusy, err: fmt.Errorf(
			"%w; a host owns this configuration entry: issue a code from a paired admin device with POST /v1/pair/code, or stop the host and run --pair again", err)}
	}
	defer func() {
		if err := store.Close(); err != nil {
			log.Printf("close storage: %v", err)
		}
	}()
	code, err := remote.SeedPairingCode(store.ConfigDirectory())
	if err != nil {
		return err
	}
	// 种子文件与码同时存在，TTY 分支也不删：宿主下次启动会接管这个种子，
	// 否则刚打印出来的码会在启动瞬间失效。
	path, err := deliverPairingCode(os.Stdout, outputIsTerminal(os.Stdout), store.ConfigDirectory(), code, time.Time{})
	if err != nil {
		return err
	}
	if path != "" {
		applog.Printf(applog.Connection, "", "pairing code written to %s", path)
	} else {
		log.Print("pairing code printed to the console")
	}
	return nil
}

// entryBusy recognizes the exclusive-lock failure of the configuration entry
// without importing storage internals.
func entryBusy(err error) bool { return strings.Contains(err.Error(), "already in use") }

// outputIsTerminal decides how a one-time code reaches the operator. It is a
// variable so tests can pin either branch instead of depending on how the test
// runner wires stdout.
var outputIsTerminal = func(file *os.File) bool {
	return file != nil && term.IsTerminal(int(file.Fd()))
}

// deliverPairingCode hands a freshly issued code to the operator and returns the
// file it can be read from (empty when it was printed on a console). An
// interactive console prints the code; anything else — systemd, a pipe, a
// redirected journal — names the 0600 seed file and nothing more, so the code
// never reaches a log sink.
func deliverPairingCode(console io.Writer, terminal bool, configDirectory, code string, expiresAt time.Time) (string, error) {
	if code == "" {
		return "", errors.New("refusing to deliver an empty pairing code")
	}
	if terminal {
		fmt.Fprintf(console, "Pair the first device: open the pairing form in the client and enter this one-time code.\n")
		fmt.Fprintf(console, "PAIR %s%s\n", code, expiryClause(expiresAt))
		return "", nil
	}
	path := pairingCodePath(configDirectory)
	fmt.Fprintf(console, "pairing code written to %s%s; the host removes the file after the first successful pairing\n",
		path, expiryClause(expiresAt))
	return path, nil
}

// expiryClause states a deadline only when the host reported one.
func expiryClause(expiresAt time.Time) string {
	if expiresAt.IsZero() {
		return ""
	}
	return " (expires " + expiresAt.UTC().Format(time.RFC3339) + ")"
}

// pairedDeviceCount is what the startup log may say about the device store: how
// many clients were admitted, never their identities or tokens.
func pairedDeviceCount(devices *remote.Devices) int { return len(devices.List()) }

// pairingState reports whether a bootstrap code is still needed, in words that
// carry no credential and no device identity.
func pairingState(open bool) string {
	if open {
		return "open (no device paired; the bootstrap code admits the first one)"
	}
	return "closed (a paired admin client issues codes with POST /v1/pair/code)"
}

// printVersion reports build facts only. A `go run` build has no VCS stamp and
// prints (devel) instead of inventing a release number.
func printVersion() {
	version, commit := appinfo.MetaFromBuildInfo()
	if version == "" {
		version = "(devel)"
	}
	if commit == "" {
		commit = "(unknown)"
	}
	fmt.Printf("gcode-server %s commit=%s\n", version, commit)
	fmt.Printf("go=%s %s/%s schema=%d protocol=%d\n", runtime.Version(), runtime.GOOS, runtime.GOARCH,
		sessionstore.FormatVersion, remote.ProtocolVersion)
}

// shortBootID distinguishes restarts of the same host without becoming a
// credential. Clients use it to notice that a resume cursor belongs to a dead
// process.
func shortBootID() string { return strings.ToLower(rand.Text()[:12]) }

// verifyEntry runs the read-only probe. It never opens the store, so it cannot
// create, migrate or lock anything, and it fingerprints the entry before and
// after to prove that fact.
func verifyEntry(directory string) error {
	configDirectory, err := storage.ConfigDirectoryFor(storage.Options{Directory: directory})
	if err != nil {
		return err
	}
	before, files, fingerprintErr := storage.DirectoryFingerprint(configDirectory)
	if fingerprintErr != nil && !errors.Is(fingerprintErr, os.ErrNotExist) {
		return fingerprintErr
	}
	probe, err := storage.ProbeReadOnly(storage.Options{Directory: directory})
	if err != nil {
		return err
	}
	after, _, err := storage.DirectoryFingerprint(configDirectory)
	if err != nil && probe.ConfigExists {
		return err
	}
	if probe.ConfigExists && before != after {
		probe.Problems = append(probe.Problems, "校验过程改动了配置目录（前后指纹不一致）")
	}
	encoded, err := json.MarshalIndent(probe, "", "  ")
	if err != nil {
		return err
	}
	fmt.Printf("%s\n", encoded)
	fmt.Printf("files=%d\n", files)
	if !probe.Healthy() {
		return codedError{code: exitUnhealthy, err: errors.New("verification failed: " + probe.ProblemText())}
	}
	if probe.InUse {
		return codedError{code: exitBusy, err: errors.New("verification passed but the configuration entry is in use by a running host")}
	}
	return nil
}

// insecureProbeTLS verifies liveness only. A self-signed deployment is probed
// by fingerprint elsewhere; the local probe must not fail because of trust.
func insecureProbeTLS() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }

// probeServer asks the live server for its handshake. It is a liveness check,
// not an authenticity check: certificate verification is disabled on purpose so
// a self-signed deployment can still be probed locally.
func probeServer(listen string, tlsEnabled bool) error {
	scheme, client := "http", &http.Client{Timeout: 3 * time.Second}
	if tlsEnabled {
		scheme = "https"
		client.Transport = &http.Transport{TLSClientConfig: insecureProbeTLS()}
	}
	url := fmt.Sprintf("%s://%s/v1/handshake", scheme, listen)
	response, err := client.Get(url)
	if err != nil {
		return codedError{code: exitUnhealthy, err: fmt.Errorf("probe %s: %w", url, err)}
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 4096))
	if err != nil {
		return codedError{code: exitUnhealthy, err: err}
	}
	if response.StatusCode != http.StatusOK {
		return codedError{code: exitUnhealthy, err: fmt.Errorf("probe %s: status %d", url, response.StatusCode)}
	}
	var handshake struct {
		HostID   string `json:"hostId"`
		Protocol struct {
			Current int `json:"current"`
		} `json:"protocol"`
	}
	if err := json.Unmarshal(body, &handshake); err != nil {
		return codedError{code: exitUnhealthy, err: fmt.Errorf("probe %s: %w", url, err)}
	}
	if handshake.HostID == "" || handshake.Protocol.Current <= 0 {
		return codedError{code: exitUnhealthy, err: fmt.Errorf("probe %s: not a GCode handshake: %s", url, body)}
	}
	fmt.Printf("ok hostId=%s protocol=%d\n", handshake.HostID, handshake.Protocol.Current)
	return nil
}

// checkListenerSecurity keeps plaintext credentials off any non-loopback
// listener unless the operator states that TLS terminates elsewhere. A
// loopback listener stays open for local tunnels and reverse proxies.
func checkListenerSecurity(address net.Addr, tlsEnabled, allowInsecure bool) error {
	if tlsEnabled {
		return nil
	}
	if tcp, ok := address.(*net.TCPAddr); ok && tcp.IP.IsLoopback() {
		return nil
	}
	if !allowInsecure {
		return fmt.Errorf("refusing to listen on %s without TLS: pass --tls-cert and --tls-key, or --allow-insecure-listen when a secure tunnel or reverse proxy terminates TLS", address)
	}
	applog.Printf(applog.Connection, "", "WARNING: GCode server listening on %s without TLS; Bearer tokens, API keys and session data are transmitted in plaintext; protect this listener with TLS or a secure tunnel/reverse proxy", address)
	return nil
}
