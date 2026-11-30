// Package frameprovenance decides whether a measurement may count as phone
// frame evidence at all.
//
// The frame gate has two halves — the client's own frame work and the display's
// frame timings — and both are numbers. A number is only evidence if it came
// from a physical phone (docs/requirements-host-mobile.md §7): a desktop build,
// a simulator, an H5 page or an emulator says nothing about a phone's frames, no
// matter how good the number looks. This package is the rule that says so, in
// one place, so the gate's driver and its reviewer cannot disagree.
//
// It measures nothing. It reads the device's build properties and the display
// service, and it answers one question: may this device's numbers be graded?
package frameprovenance

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// MinRefreshHz is the slowest display the gate is defined on. A device below it
// cannot be judged against a 60 Hz budget, and a device that does not report a
// rate cannot be judged at all.
const MinRefreshHz = 60.0

// Device is what a phone reports about itself. RefreshHz is not a build
// property: it comes from the display service, and RefreshSource records which
// one answered.
type Device struct {
	Serial        string  `json:"serial"`
	Manufacturer  string  `json:"manufacturer,omitempty"`
	Model         string  `json:"model,omitempty"`
	Product       string  `json:"product,omitempty"`
	Hardware      string  `json:"hardware,omitempty"`
	Android       string  `json:"androidRelease,omitempty"`
	SDK           int     `json:"sdk,omitempty"`
	RefreshHz     float64 `json:"refreshHz,omitempty"`
	RefreshSource string  `json:"refreshSource,omitempty"`
	// Emulator is the property that identified an emulator, empty for a phone.
	Emulator string `json:"emulator,omitempty"`
}

// ParseProps reads a `getprop` dump into a Device. Serial comes from the driver,
// because the device cannot name the port it arrived on.
func ParseProps(dump, serial string) Device {
	props := map[string]string{}
	for _, line := range strings.Split(dump, "\n") {
		key, value, ok := parsePropertyLine(line)
		if ok {
			props[key] = value
		}
	}
	device := Device{
		Serial:       serial,
		Manufacturer: props["ro.product.manufacturer"],
		Model:        props["ro.product.model"],
		Product:      props["ro.product.name"],
		Hardware:     props["ro.hardware"],
		Android:      props["ro.build.version.release"],
	}
	if sdk, err := strconv.Atoi(strings.TrimSpace(props["ro.build.version.sdk"])); err == nil {
		device.SDK = sdk
	}
	device.Emulator = EmulatorReason(props)
	return device
}

// parsePropertyLine reads one `[key]: [value]` line of a getprop dump.
func parsePropertyLine(line string) (string, string, bool) {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "[") {
		return "", "", false
	}
	separator := strings.Index(line, "]: [")
	if separator < 0 {
		return "", "", false
	}
	return line[1:separator], strings.TrimSuffix(line[separator+4:], "]"), true
}

// emulatorSignals are build properties only an emulator sets.
var emulatorSignals = []struct{ key, value string }{
	{"ro.kernel.qemu", "1"},
	{"ro.boot.qemu", "1"},
	{"ro.build.characteristics", "emulator"},
}

// emulatorNames are the hardware and product names the emulator images use.
// They are matched by prefix because the images append their own suffix.
var emulatorNames = []struct {
	key    string
	values []string
}{
	{"ro.hardware", []string{"goldfish", "ranchu", "cuttlefish", "vbox86"}},
	{"ro.product.name", []string{"sdk", "emulator"}},
}

// EmulatorReason reports why the properties describe an emulator, and returns an
// empty string for a physical phone. One signal is enough: an emulator that
// hides its model name still reports qemu.
func EmulatorReason(props map[string]string) string {
	for _, signal := range emulatorSignals {
		if strings.EqualFold(strings.TrimSpace(props[signal.key]), signal.value) {
			return fmt.Sprintf("%s=%s", signal.key, props[signal.key])
		}
	}
	for _, signal := range emulatorNames {
		value := strings.ToLower(strings.TrimSpace(props[signal.key]))
		for _, name := range signal.values {
			if strings.HasPrefix(value, name) {
				return fmt.Sprintf("%s=%s", signal.key, props[signal.key])
			}
		}
	}
	if model := strings.ToLower(strings.TrimSpace(props["ro.product.model"])); strings.Contains(model, "sdk built for") ||
		strings.Contains(model, "emulator") {
		return "ro.product.model=" + props["ro.product.model"]
	}
	if vendor := strings.ToLower(strings.TrimSpace(props["ro.product.manufacturer"])); vendor == "genymotion" {
		return "ro.product.manufacturer=" + props["ro.product.manufacturer"]
	}
	return ""
}

// IsEmulatorSerial reports whether an adb serial names an emulator or a
// simulator. It is the only device fact a report carries when the run did not
// record its properties, so the gate can still refuse those numbers.
func IsEmulatorSerial(serial string) bool {
	lowered := strings.ToLower(strings.TrimSpace(serial))
	return strings.HasPrefix(lowered, "emulator-") || strings.HasPrefix(lowered, "localhost:") ||
		strings.HasPrefix(lowered, "127.0.0.1:")
}

// refreshPatterns read the display's rate out of a platform dump, most specific
// first. The source string says which one matched, so the evidence records how
// the number was obtained instead of implying it was measured.
var refreshPatterns = []struct {
	name    string
	pattern *regexp.Regexp
}{
	{name: "dumpsys display mRefreshRate", pattern: regexp.MustCompile(`mRefreshRate=([0-9]+(?:\.[0-9]+)?)`)},
	{name: "dumpsys display refreshRate", pattern: regexp.MustCompile(`refreshRate=([0-9]+(?:\.[0-9]+)?)`)},
	{name: "dumpsys SurfaceFlinger fps", pattern: regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*fps`)},
}

// ParseRefreshRate reads the highest rate a platform dump reports, and names
// the pattern that matched. A mode list reports every mode the panel supports,
// which is why the gate grades against a fixed 60 Hz budget and not against the
// rate read here: a 120 Hz phone must not get a looser gate than a 60 Hz one.
func ParseRefreshRate(dump string) (float64, string, error) {
	for _, candidate := range refreshPatterns {
		matches := candidate.pattern.FindAllStringSubmatch(dump, -1)
		best := 0.0
		for _, match := range matches {
			value, err := strconv.ParseFloat(match[1], 64)
			if err != nil || value <= 0 {
				continue
			}
			if value > best {
				best = value
			}
		}
		if best > 0 {
			return best, candidate.name, nil
		}
	}
	return 0, "", fmt.Errorf("no display refresh rate in the dump: pass the device's current rate explicitly")
}

// Refusals lists the reasons this device's numbers may not be graded. An empty
// list means the device is admissible. Every reason is written to be read by the
// person who has to fix it.
func Refusals(device Device, refreshHz float64, refreshSource string) []string {
	var reasons []string
	if reason := strings.TrimSpace(device.Emulator); reason != "" {
		reasons = append(reasons, "the device is an emulator ("+reason+"): an emulator's frames are not phone evidence")
	}
	if serial := strings.TrimSpace(device.Serial); serial != "" && IsEmulatorSerial(serial) {
		reasons = append(reasons, "the device serial "+serial+" names an emulator or simulator")
	}
	if refreshHz <= 0 {
		reasons = append(reasons, "the display refresh rate is unknown: it must be read from the device, not assumed")
	} else if refreshHz < MinRefreshHz {
		reasons = append(reasons, fmt.Sprintf("the display runs at %g Hz, below the %g Hz the gate is defined on", refreshHz, MinRefreshHz))
	} else if strings.TrimSpace(refreshSource) == "" {
		reasons = append(reasons, "the refresh rate did not record where it came from")
	}
	return reasons
}
