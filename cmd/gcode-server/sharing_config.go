package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"

	"gcode/internal/pairinvite"
	"gcode/internal/storage"
)

const defaultListen = "127.0.0.1:" + pairinvite.DefaultPort

func relayConfiguration(relay, direct, listen string) (string, error) {
	url, err := pairinvite.RelayAddress(relay, direct)
	if err != nil {
		return "", err
	}
	host, _, err := net.SplitHostPort(listen)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return "", errors.New("--relay only accepts a loopback IP for the local --listen health probe")
	}
	return url, nil
}

type sharingConfig struct {
	Relay         string `json:"relay,omitempty"`
	RelayPassword string `json:"relayPassword,omitempty"`
	Listen        string `json:"listen"`
	DirectAddress string `json:"directAddress,omitempty"`
}

func loadSharingConfig(directory string) (sharingConfig, error) {
	var config sharingConfig
	data, err := os.ReadFile(filepath.Join(directory, "remote-access.json"))
	if errors.Is(err, os.ErrNotExist) {
		return config, nil
	}
	if err != nil {
		return config, err
	}
	err = json.Unmarshal(data, &config)
	return config, err
}

func configureSharing(args []string) error {
	flags := flag.NewFlagSet("configure", flag.ContinueOnError)
	directory := flags.String("data-dir", "", "Configuration directory (default "+storage.DefaultDirectory+")")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("run gcode-server configure in an interactive terminal")
	}
	var config sharingConfig
	in := bufio.NewReader(os.Stdin)
	prompt := func(label string) (string, error) {
		fmt.Fprint(os.Stderr, label)
		line, err := in.ReadString('\n')
		return strings.TrimSpace(line), err
	}
	address, err := prompt("Relay address (wss://…, leave empty for HTTPS direct): ")
	if err != nil {
		return err
	}
	if address != "" {
		relay, err := pairinvite.RelayAddress(address, "")
		if err != nil || !strings.HasPrefix(relay, "wss://") {
			return errors.New("enter a WSS relay address without a device ID")
		}
		password, err := readRelayPassword()
		if err != nil {
			return err
		}
		config = sharingConfig{Relay: relay, RelayPassword: string(password), Listen: defaultListen}
	} else {
		candidates := pairinvite.LANAddresses(pairinvite.DefaultPort)
		for _, candidate := range candidates {
			fmt.Fprintln(os.Stderr, candidate)
		}
		hint := "Reachable HTTPS address (LAN, VPN or domain): "
		if len(candidates) == 1 {
			hint = fmt.Sprintf("Reachable HTTPS address [%s]: ", candidates[0])
		}
		address, err = prompt(hint)
		if err != nil {
			return err
		}
		if address == "" && len(candidates) == 1 {
			address = candidates[0]
		}
		address, err = pairinvite.DirectAddress(address)
		if err != nil {
			return err
		}
		config = sharingConfig{Listen: listenForDirectAddress(address), DirectAddress: address}
	}
	if err := saveSharingConfig(*directory, config); err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, "Saved remote access settings. Start GCode Server, then run gcode-server pair.")
	return nil
}

func readRelayPassword() (_ []byte, result error) {
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return nil, err
	}
	defer func() {
		result = errors.Join(result, term.Restore(fd, state))
		fmt.Fprintln(os.Stderr)
	}()
	if _, err := fmt.Fprint(os.Stderr, "Relay password (optional, hidden): "); err != nil {
		return nil, err
	}
	return term.ReadPassword(fd)
}

func saveSharingConfig(directory string, config sharingConfig) (result error) {
	store, err := storage.Open(storage.Options{Directory: directory})
	if err != nil {
		return fmt.Errorf("open GCode profile for configuration (stop GCode Server first if running): %w", err)
	}
	defer func() { result = errors.Join(result, store.Close()) }()
	return storage.WriteJSON(filepath.Join(store.ConfigDirectory(), "remote-access.json"), config)
}

func listenForDirectAddress(address string) string {
	parsed, err := url.Parse(address)
	port := "443"
	if err == nil && parsed.Port() != "" {
		port = parsed.Port()
	}
	return net.JoinHostPort("", port)
}

func emitInvitation(w io.Writer, invite pairinvite.Invitation, linkOnly bool) error {
	if linkOnly {
		_, err := fmt.Fprintln(w, invite.Link)
		return err
	}
	matrix, err := pairinvite.QR(invite.Link)
	if err != nil {
		return err
	}
	// Foreground and background are explicit so the scan works in both light
	// and dark terminals. A half-block combines two modules in one cell.
	var output strings.Builder
	for row := 0; row < len(matrix); row += 2 {
		for col, top := range matrix[row] {
			bottom := row+1 < len(matrix) && matrix[row+1][col]
			switch {
			case top && bottom:
				output.WriteString("\x1b[40m ")
			case top:
				output.WriteString("\x1b[30;107m▀")
			case bottom:
				output.WriteString("\x1b[97;40m▀")
			default:
				output.WriteString("\x1b[107m ")
			}
		}
		output.WriteString("\x1b[0m\n")
	}
	fmt.Fprintf(&output, "%s\n%s\nExpires %s\n", invite.Name, invite.Link, invite.ExpiresAt.Local().Format("15:04:05 MST"))
	_, err = io.WriteString(w, output.String())
	return err
}
