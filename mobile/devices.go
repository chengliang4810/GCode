package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gcode/internal/remote"
	"gcode/internal/storage"
)

// A binding keeps the latest authenticated route and token for one device.
type credentials struct {
	Host  string `json:"host"`
	Token string `json:"token"`
	Name  string `json:"name,omitempty"`
	ID    string `json:"id,omitempty"`
}

type bindings struct {
	RelayPasswords map[string]string `json:"relayPasswords,omitempty"`
	Selected       string            `json:"selected,omitempty"`
	Hosts          []credentials     `json:"hosts"`
}

func (b bindings) get(address string) (credentials, bool) {
	for _, host := range b.Hosts {
		if host.Host == address {
			return host, true
		}
	}
	return credentials{}, false
}

// All writes hold this lock across read-modify-replace. Atomic replacement
// keeps both the selected host and every token intact if a write fails.
var bindingsMu sync.Mutex

func readBindings() (bindings, error) {
	bindingsMu.Lock()
	defer bindingsMu.Unlock()
	path, err := bindingsPath()
	if err != nil {
		return bindings{}, err
	}
	return readBindingsFile(path)
}

func bindingsPath() (string, error) {
	dir, err := appPath(userDataPath)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "hosts.json"), nil
}

func readBindingsFile(path string) (bindings, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return bindings{}, nil
	}
	if err != nil {
		return bindings{}, err
	}
	var saved bindings
	if err := json.Unmarshal(data, &saved); err != nil {
		return bindings{}, err
	}
	return saved, nil
}

func changeBindings(edit func(*bindings)) (bindings, error) {
	bindingsMu.Lock()
	defer bindingsMu.Unlock()
	path, err := bindingsPath()
	if err != nil {
		return bindings{}, err
	}
	saved, err := readBindingsFile(path)
	if err != nil {
		return bindings{}, err
	}
	edit(&saved)
	if err := storage.WriteJSON(path, saved); err != nil {
		return bindings{}, err
	}
	return saved, nil
}

func saveCredentials(host credentials) error {
	return saveBinding(host, "", "")
}

func saveBinding(host credentials, relayURL, password string) error {
	_, err := changeBindings(func(saved *bindings) {
		if relayURL != "" && password != "" {
			saved.setRelayPassword(relayURL, password)
		}
		saved.put(host)
	})
	return err
}

func (b *bindings) put(host credentials) {
	first := -1
	matches := func(previous credentials) bool {
		return previous.Host == host.Host || host.ID != "" && previous.ID == host.ID
	}
	for i, previous := range b.Hosts {
		if !matches(previous) {
			continue
		}
		if first < 0 {
			first = i
		}
		if previous.ID == host.ID && previous.Name != "" {
			host.Name = previous.Name
		}
		if b.Selected == previous.Host {
			b.Selected = host.Host
		}
	}
	if first < 0 {
		b.Hosts = append(b.Hosts, host)
		return
	}
	b.Hosts[first] = host
	b.Hosts = append(b.Hosts[:first+1], slices.DeleteFunc(b.Hosts[first+1:], matches)...)
}

func saveRelayPassword(relayURL, password string) error {
	if relayURL == "" {
		return nil
	}
	_, err := changeBindings(func(saved *bindings) {
		saved.setRelayPassword(relayURL, password)
	})
	return err
}

func (b *bindings) setRelayPassword(relayURL, password string) {
	if b.RelayPasswords == nil {
		b.RelayPasswords = make(map[string]string)
	}
	b.RelayPasswords[relayURL] = password
}

func selectBinding(address string) (bindings, error) {
	return changeBindings(func(saved *bindings) { saved.Selected = address })
}

func renameBinding(address, name string) (bindings, error) {
	return changeBindings(func(saved *bindings) {
		for i := range saved.Hosts {
			if saved.Hosts[i].Host == address {
				saved.Hosts[i].Name = name
				return
			}
		}
	})
}

func removeBinding(address string) (bindings, error) {
	return changeBindings(func(saved *bindings) {
		saved.Hosts = slices.DeleteFunc(saved.Hosts, func(host credentials) bool {
			return host.Host == address
		})
		if saved.Selected == address {
			saved.Selected = ""
			if len(saved.Hosts) > 0 {
				saved.Selected = saved.Hosts[0].Host
			}
		}
	})
}

type pairedDevice struct {
	ID        string
	Name      string
	Qualifier string
	Phase     linkPhase
	Selected  bool
}

const (
	presenceLifetime = 30 * time.Second
	presenceTimeout  = 4 * time.Second
	presenceWorkers  = 4
)

type deviceStatusSample struct {
	token   string
	phase   linkPhase
	checked time.Time
}

// devicePresence is a window-owned cache of recent checks for inactive
// bindings. The active host is reported directly by its subscription.
type devicePresence struct {
	samples map[string]deviceStatusSample
	running bool
	pending bool
}

func (a *app) devices() []pairedDevice {
	now := time.Now()
	devices := make([]pairedDevice, 0, len(a.bindings.Hosts))
	names := make(map[string]int, len(a.bindings.Hosts))
	for _, host := range a.bindings.Hosts {
		name := bindingLabel(host)
		phase := phaseIdle
		selected := host.Host == a.bindings.Selected
		if selected {
			phase = a.link.displayPhase()
		} else if sample := a.presence.samples[host.Host]; sample.freshFor(host, now) {
			phase = sample.phase
		}
		devices = append(devices, pairedDevice{
			ID: host.Host, Name: name, Phase: phase, Selected: selected,
		})
		names[deviceNameKey(name)]++
	}
	type endpointKey struct{ name, endpoint string }
	occurrences := make(map[endpointKey]int)
	for i, device := range devices {
		name := deviceNameKey(device.Name)
		if names[name] < 2 {
			continue
		}
		endpoint := deviceEndpointLabel(device.ID)
		if endpoint == "" {
			continue
		}
		key := endpointKey{name, endpoint}
		occurrences[key]++
		devices[i].Qualifier = endpoint
		if n := occurrences[key]; n > 1 {
			devices[i].Qualifier = fmt.Sprintf("%s (%d)", endpoint, n)
		}
	}
	return devices
}

func deviceNameKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// deviceEndpointLabel projects the authority and relay host ID only. In
// particular, the pin-qualified binding ID must never be a visible qualifier.
func deviceEndpointLabel(address string) string {
	target, err := parseTarget(address)
	if err != nil {
		return ""
	}
	origin := target.address
	if target.relay {
		origin = target.relayURL
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return ""
	}
	fragment := url.URL{Fragment: target.hostID}
	return parsed.Host + fragment.String()
}

func (a *app) deviceLabel() string {
	if host, ok := a.bindings.get(a.bindings.Selected); ok {
		return bindingLabel(host)
	}
	return a.link.hostLabel()
}

func bindingLabel(host credentials) string {
	if host.Name != "" {
		return host.Name
	}
	if target, err := parseTarget(host.Host); err == nil && target.relay {
		return target.hostID
	}
	return addressLabel(host.Host)
}

func (sample deviceStatusSample) freshFor(host credentials, now time.Time) bool {
	return !sample.checked.IsZero() && sample.token == host.Token && now.Sub(sample.checked) < presenceLifetime
}

// refreshDevicePresence is called when the picker or settings is opened. It
// never polls in the background and the selected host keeps its own stream.
func (a *app) refreshDevicePresence() {
	if a.presence.running {
		a.presence.pending = true
		return
	}
	now := time.Now()
	var hosts []credentials
	for _, host := range a.bindings.Hosts {
		if host.Host != a.bindings.Selected && !a.presence.samples[host.Host].freshFor(host, now) {
			hosts = append(hosts, host)
		}
	}
	if len(hosts) == 0 {
		return
	}
	a.presence.running = true
	passwords := a.bindings.RelayPasswords
	a.deviceWork(func() {
		status := measureDevicePresence(hosts, passwords)
		a.update(func() {
			if a.presence.samples == nil {
				a.presence.samples = make(map[string]deviceStatusSample)
			}
			for i, sample := range status {
				host := hosts[i]
				current, stillBound := a.bindings.get(host.Host)
				if stillBound && current.Token == host.Token && host.Host != a.bindings.Selected {
					a.presence.samples[host.Host] = sample
				}
			}
			a.presence.running = false
			if a.presence.pending {
				a.presence.pending = false
				a.refreshDevicePresence()
			}
		})
	})
}

func measureDevicePresence(hosts []credentials, passwords map[string]string) []deviceStatusSample {
	jobs := make(chan int, len(hosts))
	for i := range hosts {
		jobs <- i
	}
	close(jobs)
	results := make([]deviceStatusSample, len(hosts))
	var workers sync.WaitGroup
	for range min(len(hosts), presenceWorkers) {
		workers.Go(func() {
			for i := range jobs {
				host := hosts[i]
				ctx, cancel := context.WithTimeout(context.Background(), presenceTimeout)
				phase := phaseLost
				if probeDevice(ctx, host, passwords) == nil {
					phase = phaseLive
				}
				cancel()
				results[i] = deviceStatusSample{token: host.Token, phase: phase, checked: time.Now()}
			}
		})
	}
	workers.Wait()
	return results
}

func probeDevice(ctx context.Context, host credentials, passwords map[string]string) error {
	target, err := parseTarget(host.Host)
	if err != nil {
		return err
	}
	target.relayPassword = passwords[target.relayURL]
	client, err := remote.NewClientVia(target.address, host.Token, dialerFor(target, host.Token))
	if err != nil {
		return err
	}
	defer client.Close()
	return client.CheckHealth(ctx)
}

// startDevices restores the selected endpoint without blocking window creation.
// Incoming deep links win over the saved selection.
func (a *app) startDevices() {
	a.busy = true
	a.deviceWork(func() {
		saved, err := readBindings()
		a.update(func() {
			a.busy = false
			if err != nil {
				a.notice = a.describe(err)
			} else {
				a.bindings = saved
			}
			a.syncNotificationLinks()
			a.syncKeepalive()
			if a.pendingConnect != nil {
				a.applyPendingConnect()
				a.openPendingNotification()
				return
			}
			a.openPendingNotification()
			if a.busy || a.link.connected() {
				return
			}
			if _, ok := saved.get(saved.Selected); ok && a.screen != screenGate {
				a.busy = true
				a.startSelectedDevice()
			} else if a.screen == screenSettings {
				a.refreshDevicePresence()
			}
			a.openPendingNotification()
		})
	})
}

func (a *app) connect() {
	if a.busy {
		return
	}
	defer a.refreshPairing()
	a.phone.pairingNotice = ""
	address := strings.TrimSpace(a.host)
	target, err := parseTarget(address)
	if err != nil {
		a.phone.pairingNotice = a.describe(err)
		a.repaint()
		return
	}
	address = target.raw
	code := strings.TrimSpace(a.code)
	password := a.relayPassword
	if !target.relay {
		password = ""
	}
	if code == "" {
		if _, ok := a.bindings.get(address); ok {
			if password == "" {
				a.selectDevice(address)
				return
			}
		} else {
			a.phone.pairingNotice = a.t("This phone is not paired with this host: enter the pairing code the host shows you.")
			a.repaint()
			return
		}
	}
	a.busy = true
	a.refreshPairing()
	a.repaint()
	l := newLink()
	a.deviceWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err := l.connect(ctx, address, code, deviceName(), password)
		var saved bindings
		if err == nil {
			saved, err = selectBinding(address)
		}
		// Pairing may already have issued a token when the first screen
		// fails to load. Keep the new entry available for a retry.
		if err != nil {
			l.stop()
			saved, _ = readBindings()
		}
		a.update(func() {
			defer a.finishDeviceAction()
			if err != nil {
				if _, ok := saved.get(address); ok {
					a.bindings = saved
					a.code = ""
				}
				a.phone.pairingNotice = a.describe(err)
				return
			}
			a.bindings = saved
			a.code, a.relayPassword = "", ""
			a.replaceLink(address, l)
			a.restoreDeviceView()
			if a.phone.panel.Get() == panelPair {
				a.closePairingPanel()
			}
		})
	})
}

func (a *app) selectDevice(address string) {
	if a.busy {
		return
	}
	if _, ok := a.bindings.get(address); !ok {
		return
	}
	if address == a.deviceAddress && a.link.connected() {
		return
	}
	a.busy, a.notice = true, ""
	a.repaint()
	a.deviceWork(func() {
		saved, err := selectBinding(address)
		a.update(func() {
			if err != nil {
				a.notice = a.describe(err)
				a.finishDeviceAction()
				return
			}
			a.bindings = saved
			a.startSelectedDevice()
		})
	})
}

func (a *app) startSelectedDevice() {
	address := a.bindings.Selected
	l := newLink()
	a.replaceLink(address, l)
	if address == "" {
		a.finishDeviceAction()
		return
	}
	a.deviceWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err := l.connect(ctx, address, "", deviceName(), "")
		a.update(func() {
			defer a.finishDeviceAction()
			if err != nil {
				a.notice = a.describe(err)
				return
			}
			if target := a.home.jump; target.device != "" && target.device == address {
				a.followHomeTarget(target)
			} else {
				a.restoreDeviceView()
			}
		})
	})
}

func (a *app) removeDevice(address string) {
	if a.busy {
		return
	}
	if _, ok := a.bindings.get(address); !ok {
		return
	}
	a.busy, a.notice = true, ""
	a.repaint()
	wasSelected := address == a.bindings.Selected
	a.deviceWork(func() {
		saved, err := removeBinding(address)
		a.update(func() {
			if err != nil {
				a.notice = a.describe(err)
			} else {
				a.bindings = saved
				delete(a.presence.samples, address)
				delete(a.home.devices, address)
				if a.home.filter == address {
					a.home.filter = ""
				}
				delete(a.navigation, address)
				if wasSelected {
					a.startSelectedDevice()
					return
				}
			}
			a.finishDeviceAction()
		})
	})
}

func (a *app) renameDevice(address, name string) {
	if a.busy {
		return
	}
	if _, ok := a.bindings.get(address); !ok {
		return
	}
	a.busy, a.notice = true, ""
	a.repaint()
	name = strings.TrimSpace(name)
	a.deviceWork(func() {
		saved, err := renameBinding(address, name)
		a.update(func() {
			defer a.finishDeviceAction()
			if err != nil {
				a.notice = a.describe(err)
				return
			}
			a.bindings = saved
		})
	})
}

func (a *app) replaceLink(address string, l *link) {
	a.rememberHomeDevice()
	a.link.stop()
	a.link = l
	a.deviceAddress = address
	a.notifications.items = nil
	a.notifications.question = mobileQuestionForm{}
	a.bindNotificationLink(l)
	a.resetProjectNavigation()
	a.drafting = false
	a.openSession = ""
	if a.screen == screenTranscript {
		a.screen = screenSessions
	}
}

func (a *app) finishDeviceAction() {
	a.home.jump = homeTarget{}
	a.busy = false
	a.refreshPairing()
	a.syncNotificationLinks()
	a.syncKeepalive()
	a.applyPendingConnect()
	a.openPendingNotification()
	if a.screen == screenSettings || a.phone.panelOpen.Get() && (a.phone.panel.Get() == panelManage || a.phone.panel.Get() == panelPick) {
		a.refreshDevicePresence()
	}
	a.repaint()
}

func (a *app) deviceWork(fn func()) {
	if a.win == nil {
		fn()
		return
	}
	go fn()
}
