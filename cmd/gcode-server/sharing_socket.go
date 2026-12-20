package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/term"

	"gcode/internal/pairinvite"
	"gcode/internal/storage"
)

type invitationReply struct {
	Invitation pairinvite.Invitation
	Error      string
}

const invitationTimeout = 3 * time.Second

func pairingSocket(directory string) string {
	return filepath.Join(directory, "local-control", "pair.sock")
}

func startPairingSocket(directory string, issue func() (pairinvite.Invitation, error)) (func(), error) {
	path := pairingSocket(directory)
	parent := filepath.Dir(path)
	if err := os.Mkdir(parent, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	info, err := os.Lstat(parent)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("the local-control directory must be private (0700)")
	}
	// The caller already owns the profile lock, so any existing socket in
	// this directory belongs to a stopped instance.
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, errors.New("local pairing endpoint is not a socket")
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		_ = listener.Close()
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(invitationTimeout))
			invite, err := issue()
			reply := invitationReply{Invitation: invite}
			if err != nil {
				reply.Error = err.Error()
			}
			_ = json.NewEncoder(conn).Encode(reply)
			_ = conn.Close()
		}
	}()
	return func() {
		_ = listener.Close()
		<-done
	}, nil
}

func requestInvitation(args []string) error {
	flags := flag.NewFlagSet("pair", flag.ContinueOnError)
	directory := flags.String("data-dir", "", "Configuration directory (default "+storage.DefaultDirectory+")")
	linkOnly := flags.Bool("link-only", false, "Print only the sensitive one-time invitation link")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected arguments to gcode-server pair")
	}
	if !*linkOnly && !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("use an interactive terminal for the QR code, or explicitly pass --link-only")
	}
	path, err := storage.ConfigDirectoryFor(storage.Options{Directory: *directory})
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("unix", pairingSocket(path), invitationTimeout)
	if err != nil {
		return fmt.Errorf("connect to the running GCode Server pairing endpoint: %w", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(invitationTimeout))
	var reply invitationReply
	if err := json.NewDecoder(io.LimitReader(conn, 32<<10)).Decode(&reply); err != nil {
		return err
	}
	if reply.Error != "" {
		return errors.New(reply.Error)
	}
	return emitInvitation(os.Stdout, reply.Invitation, *linkOnly)
}
