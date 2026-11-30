// gcode-relay forwards frames between a GCode host behind NAT and the clients
// that need it. It owns no sessions and stores no bodies: it authenticates
// connections against the host's device table and copies frames.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"gcode/internal/relay"
	"gcode/internal/remote"
)

// exitUnhealthy is the only failure code: the relay has no "busy" state to
// distinguish, because it never takes the host's configuration lock.
const exitUnhealthy = 1

func main() {
	log.SetFlags(log.LstdFlags)
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(exitUnhealthy)
	}
}

func run() error {
	dataDirectory := flag.String("data-dir", "", "Read-only copy of the host's configuration entry (host.json and devices.json); defaults to ~/.gcode")
	listen := flag.String("listen", "127.0.0.1:27656", "Relay listen address; a public relay needs TLS")
	certificate := flag.String("tls-cert", "", "TLS certificate PEM")
	privateKey := flag.String("tls-key", "", "TLS private key PEM")
	selfSigned := flag.Bool("tls-self-signed", false, "Serve a self-signed certificate generated on first start; clients pin its SPKI fingerprint")
	allowInsecure := flag.Bool("allow-insecure-listen", false, "Allow a non-loopback listener without TLS when a reverse proxy terminates TLS")
	showVersion := flag.Bool("version", false, "Print build and commit and exit")
	flag.Parse()

	if *showVersion {
		version, commit := remote.MetaFromBuildInfo()
		if version == "" {
			version = "(devel)"
		}
		fmt.Printf("gcode-relay %s commit=%s\n", version, commit)
		return nil
	}
	if *selfSigned && (*certificate != "" || *privateKey != "") {
		return errors.New("choose either --tls-self-signed or --tls-cert/--tls-key")
	}
	if (*certificate == "") != (*privateKey == "") {
		return errors.New("provide both --tls-cert and --tls-key")
	}
	directory := *dataDirectory
	if directory == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		directory = filepath.Join(home, ".gcode")
	}
	server, err := relay.NewServer(relay.Options{Directory: directory})
	if err != nil {
		return fmt.Errorf("open relay configuration in %s: %w", directory, err)
	}
	handler, err := server.Handler()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	defer listener.Close()
	tlsEnabled := *selfSigned || *certificate != ""
	if err := checkListenerSecurity(listener.Addr(), tlsEnabled, *allowInsecure); err != nil {
		return err
	}
	httpServer := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		// Closing the hub first ends every hijacked connection, which
		// http.Server.Shutdown does not track; then the listener is drained.
		server.Hub().Close()
		_ = httpServer.Shutdown(shutdown)
	}()
	log.Printf("GCode relay listening on %s; host=%s devices=%s", listener.Addr(), server.HostID(), directory)
	var serveErr error
	switch {
	case *selfSigned:
		material, err := remote.EnsureSelfSigned(filepath.Join(directory, "relay-tls"), remote.ListenerSelfSignedHosts(listener.Addr()))
		if err != nil {
			return err
		}
		// The fingerprint is how a client pins the relay; print it once so the
		// operator can record it, and never log a token.
		log.Printf("self-signed certificate: fingerprint sha256=%s short=%s notAfter=%s cert=%s",
			material.Fingerprint, remote.ShortFingerprint(material.Fingerprint),
			material.NotAfter.UTC().Format(time.RFC3339), material.CertificatePath)
		fmt.Printf("sha256=%s\n", material.Fingerprint)
		serveErr = httpServer.ServeTLS(listener, material.CertificatePath, material.PrivateKeyPath)
	case *certificate != "":
		serveErr = httpServer.ServeTLS(listener, *certificate, *privateKey)
	default:
		serveErr = httpServer.Serve(listener)
	}
	if errors.Is(serveErr, http.ErrServerClosed) {
		return nil
	}
	return serveErr
}

// checkListenerSecurity keeps plaintext credentials off any non-loopback
// listener unless the operator states that TLS terminates elsewhere. It mirrors
// the host's rule; the two are kept in step by the deployment document until a
// shared helper lands.
func checkListenerSecurity(address net.Addr, tlsEnabled, allowInsecure bool) error {
	if tlsEnabled {
		return nil
	}
	if tcp, ok := address.(*net.TCPAddr); ok && tcp.IP.IsLoopback() {
		return nil
	}
	if !allowInsecure {
		return fmt.Errorf("refusing to listen on %s without TLS: pass --tls-cert and --tls-key, or --allow-insecure-listen when a reverse proxy terminates TLS", address)
	}
	log.Printf("WARNING: GCode relay listening on %s without TLS; device tokens and session frames are transmitted in plaintext; protect this listener with TLS or a reverse proxy", address)
	return nil
}
