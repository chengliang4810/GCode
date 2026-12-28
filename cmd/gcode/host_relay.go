package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"gcode/internal/appinfo"
	"gcode/internal/applog"
	"gcode/internal/hostauth"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostrelay"
	"gcode/internal/pairinvite"
	"gcode/internal/relay"
	"gcode/internal/remote"
	"gcode/internal/rtc"
)

type desktopHostRelayOptions struct {
	terminalDevices                                          string
	url, certificate, privateKey, pairCodeFile, passwordFile string
	screenDevices                                            string
	selfSigned, autoLAN                                      bool
	directAddress, password                                  string
}

func (options *desktopHostRelayOptions) addFlags() {
	flag.StringVar(&options.url, "relay", "", "Share this desktop's local GCode core through an outbound relay such as wss://relay.example:27656")
	flag.StringVar(&options.passwordFile, "relay-password-file", "", "File containing the optional relay access password")
	flag.StringVar(&options.certificate, "tls-cert", "", "Certificate PEM presented by this desktop inside the relay tunnel")
	flag.StringVar(&options.privateKey, "tls-key", "", "Private key PEM for the desktop host certificate")
	flag.BoolVar(&options.selfSigned, "tls-self-signed", false, "Use a desktop host certificate verified by an explicit SPKI pin")
	flag.StringVar(&options.pairCodeFile, "relay-pair-code-file", "", "Write a fresh one-time device pairing code to a new private file")
}

func (options desktopHostRelayOptions) validate() error {
	configured := options.certificate != "" || options.privateKey != "" ||
		options.selfSigned || options.pairCodeFile != "" || options.passwordFile != ""
	if options.url == "" {
		if configured {
			return errors.New("desktop host TLS, token and pairing options require --relay")
		}
		return nil
	}
	target, err := contracts.ParseTarget(options.url + "#desktop")
	if err != nil || !target.Relay || strings.Contains(options.url, "#") {
		return errors.New("--relay must be a ws:// or wss:// relay URL without a host fragment")
	}
	if options.selfSigned {
		if options.certificate != "" || options.privateKey != "" {
			return errors.New("choose either --tls-cert and --tls-key or --tls-self-signed")
		}
	} else if (options.certificate == "") != (options.privateKey == "") {
		return errors.New("provide both --tls-cert and --tls-key")
	}
	return nil
}

func startDesktopSharing(ctx context.Context, directory string, core contracts.Service, options desktopHostRelayOptions) (func(), func() (pairinvite.Invitation, error), error) {
	identity, err := hostauth.EnsureIdentity(directory)
	if err != nil {
		return nil, nil, err
	}
	devices, err := remote.OpenDevices(directory)
	if err != nil {
		return nil, nil, err
	}
	var listener net.Listener
	var address net.Addr = &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)}
	if options.autoLAN {
		listener, err = net.Listen("tcp", ":27655")
		if err != nil && options.url == "" {
			return nil, nil, err
		}
		if listener != nil {
			address = listener.Addr()
			listener = privateListener{listener}
		}
	} else if options.directAddress != "" {
		parsed, err := url.Parse(options.directAddress)
		if err != nil {
			return nil, nil, err
		}
		port := parsed.Port()
		if port == "" {
			port = "443"
		}
		bind := ""
		if options.url != "" {
			bind = parsed.Hostname()
		}
		listener, err = net.Listen("tcp", net.JoinHostPort(bind, port))
		if err != nil {
			return nil, nil, fmt.Errorf("listen for HTTPS direct connections: %w", err)
		}
		address = listener.Addr()
	}
	started := false
	defer func() {
		if !started && listener != nil {
			_ = listener.Close()
		}
	}()
	tlsConfig, material, err := hostrelay.TLSConfig(options.certificate, options.privateKey, options.selfSigned || options.certificate == "", directory, address)
	if err != nil {
		return nil, nil, err
	}
	version, commit := appinfo.MetaFromBuildInfo()
	now := time.Now()
	var bridge *hostrelay.Bridge
	host := remote.Server{
		Core: core, Devices: devices, TerminalDevices: deviceAllowlist(options.terminalDevices),
		Meta:                 remote.HostMeta{ID: identity.ID, Name: identity.Name, Version: version, Commit: commit, StartedAt: now, TLS: true},
		BootID:               fmt.Sprintf("%x", now.UnixNano()),
		LoopbackPreviewPorts: os.Getenv("GCODE_LOOPBACK_PREVIEW_PORTS"),
		OnDevicesChanged: func() {
			if bridge != nil {
				bridge.SyncDevices()
			}
		},
	}
	if options.screenDevices != "" {
		allowed := deviceAllowlist(options.screenDevices)
		host.Screen = newSharedScreen(allowed)
		host.BrowserAllowed = func(id string) bool { return allowed[id] }
	}
	var peers *rtc.Listener
	if strings.HasPrefix(options.url, "wss://") {
		peers = rtc.NewListener(rtc.STUN)
		host.Peers = peers
	}
	handler, err := host.Handler()
	if err != nil {
		return nil, nil, err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 64 << 10}
	relayURL := strings.TrimRight(options.url, "/")
	password := options.password
	if options.passwordFile != "" {
		password, err = relay.ReadPassword(options.passwordFile)
		if err != nil {
			return nil, nil, err
		}
	}
	if relayURL != "" {
		bridge = hostrelay.NewBridge(server, tlsConfig, handler, relayURL, identity, devices, password)
	}
	if listener != nil {
		server.TLSConfig = tlsConfig
	}
	if options.pairCodeFile != "" {
		if err := writeRelaySecret(options.pairCodeFile, func() (string, error) {
			if devices.Empty() {
				code, _, err := devices.BootstrapCode()
				return code, err
			}
			code, _, err := devices.IssueCode()
			return code, err
		}); err != nil {
			return nil, nil, err
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	if peers != nil {
		go peers.Serve(ctx, server, tlsConfig)
	}
	var workers sync.WaitGroup
	if bridge != nil {
		workers.Go(func() { _ = bridge.Run(ctx) })
	}
	if listener != nil {
		workers.Go(func() {
			if err := server.ServeTLS(listener, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
				applog.Printf(applog.Connection, "", "desktop direct listener stopped: %v", err)
			}
		})
	}
	issue := func() (pairinvite.Invitation, error) {
		direct := options.directAddress
		if options.autoLAN && listener != nil {
			direct, _ = pairinvite.DefaultLANAddress()
		}
		addressLabel := direct
		if material != nil && direct != "" {
			addressLabel += "#sha256=" + material.Fingerprint
		}
		if bridge == nil && direct == "" {
			return pairinvite.Invitation{}, errors.New("No private network address available")
		}
		if bridge != nil {
			ticker := time.NewTicker(50 * time.Millisecond)
			defer ticker.Stop()
			timeout := time.NewTimer(3 * time.Second)
			defer timeout.Stop()
			for {
				online, reason := bridge.Status()
				if online {
					addressLabel = relayURL + "#" + identity.ID
					if material != nil {
						addressLabel += "@sha256=" + material.Fingerprint
						if direct != "" {
							addressLabel += "@lan=" + strings.TrimPrefix(direct, "https://")
						}
					}
					break
				}
				if reason != nil {
					if options.autoLAN && direct != "" {
						break
					}
					return pairinvite.Invitation{}, fmt.Errorf("relay connection unavailable: %w", reason)
				}
				select {
				case <-ctx.Done():
					return pairinvite.Invitation{}, ctx.Err()
				case <-timeout.C:
					if options.autoLAN && direct != "" {
						return pairinvite.Issue(devices, identity.Name, addressLabel)
					}
					return pairinvite.Invitation{}, errors.New("relay is connecting; try again shortly")
				case <-ticker.C:
				}
			}
		}
		return pairinvite.Issue(devices, identity.Name, addressLabel)
	}
	started = true
	return func() {
		cancel()
		if listener != nil {
			_ = listener.Close()
		}
		_ = server.Close()
		workers.Wait()
	}, issue, nil
}

func writeRelaySecret(path string, create func() (string, error)) (result error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() {
		result = errors.Join(result, file.Close())
		if result != nil {
			_ = os.Remove(path)
		}
	}()
	secret, err := create()
	if err != nil {
		return err
	}
	_, err = file.WriteString(secret + "\n")
	return err
}

type privateListener struct{ net.Listener }

func (l privateListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		ip := c.RemoteAddr().(*net.TCPAddr).IP
		if ip.IsPrivate() || ip.IsLoopback() {
			return c, nil
		}
		_ = c.Close()
	}
}
