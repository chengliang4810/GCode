package pairinvite

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"

	"gcode/internal/contracts"
	"gcode/internal/remote"
)

const DefaultPort = "27655"

var ErrDisabled = errors.New("remote access disabled")

type Invitation struct {
	Address   string
	Name      string
	Link      string
	ExpiresAt time.Time
}

// Issue generates a local invitation scoped to the first or a subsequent
// device. TLS trust information belongs to the address given to the client.
func Issue(devices *remote.Devices, name, address string) (Invitation, error) {
	target, err := contracts.ParseTarget(address)
	if err != nil {
		return Invitation{}, err
	}
	if !target.Relay {
		if _, err := DirectAddress(target.Origin); err != nil {
			return Invitation{}, err
		}
	}
	code, expiry, err := devices.RefreshLocalPairingCode()
	if err != nil {
		return Invitation{}, err
	}
	link := "gcode://connect?" + (url.Values{"host": {target.Raw}, "code": {code}, "name": {name}}).Encode()
	return Invitation{Address: target.Raw, Name: name, Link: link, ExpiresAt: expiry}, nil
}

// RelayAddress validates a host's single outbound route before starting any listener.
func RelayAddress(address, direct string) (string, error) {
	if direct != "" {
		return "", contracts.TargetError("Choose either a relay or a direct HTTPS address.")
	}
	target, err := contracts.ParseTarget(address + "#host")
	if err != nil || !target.Relay || strings.Contains(address, "#") {
		return "", contracts.TargetError("Enter a relay URL without a device ID.")
	}
	return target.RelayURL, nil
}

func DirectAddress(address string) (string, error) {
	origin, err := contracts.ValidateRemoteURL(address)
	if err != nil {
		return "", err
	}
	u, _ := url.Parse(origin)
	if u.Scheme != "https" || u.Path != "" || !reachableHost(u.Hostname()) {
		return "", errors.New("enter a reachable HTTPS device address with no path, such as https://192.168.1.10:27655")
	}
	return origin, nil
}

func reachableHost(host string) bool {
	if host == "" || strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap().IsGlobalUnicast()
	}
	return true
}

// LANAddresses returns usable interface addresses for a wildcard listener.
// The caller can offer an explicit VPN address or domain alongside these.
func LANAddresses(port string) []string {
	addrs, _ := net.InterfaceAddrs()
	var values []string
	for _, addr := range addrs {
		ip, _, err := net.ParseCIDR(addr.String())
		if err == nil && ip.IsGlobalUnicast() {
			values = append(values, "https://"+net.JoinHostPort(ip.String(), port))
		}
	}
	return values
}

// DefaultLANAddress only publishes a private address on first enable.
func DefaultLANAddress(listener net.Addr) (string, error) {
	_, port, err := net.SplitHostPort(listener.String())
	if err != nil {
		return "", err
	}
	return chooseLANAddress(LANAddresses(port))
}

func chooseLANAddress(addresses []string) (string, error) {
	var ipv6 string
	for _, raw := range addresses {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		ip, err := netip.ParseAddr(u.Hostname())
		if err != nil || !ip.IsPrivate() {
			continue
		}
		if ip.Is4() {
			return raw, nil
		}
		if ipv6 == "" {
			ipv6 = raw
		}
	}
	if ipv6 != "" {
		return ipv6, nil
	}
	return "", errors.New("No private network address found. Set an address or relay in Advanced settings.")
}

func QR(link string) ([][]bool, error) {
	code, err := qrcode.New(link, qrcode.Medium)
	if err != nil {
		return nil, fmt.Errorf("encode pairing QR: %w", err)
	}
	return code.Bitmap(), nil
}
