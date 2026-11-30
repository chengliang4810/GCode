package frameprovenance

import (
	"errors"
	"fmt"
	"strings"
)

// Attached is one entry of `adb devices -l`.
type Attached struct {
	Serial string
	State  string
	Model  string
}

// ParseDevices reads `adb devices -l`. Entries that are not ready ("offline",
// "unauthorized") are kept, so a refusal can name them instead of silently
// measuring another phone.
func ParseDevices(text string) []Attached {
	var attached []Attached
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of devices") || strings.HasPrefix(line, "*") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		entry := Attached{Serial: fields[0], State: fields[1]}
		for _, field := range fields[2:] {
			if value, ok := strings.CutPrefix(field, "model:"); ok {
				entry.Model = value
			}
		}
		attached = append(attached, entry)
	}
	return attached
}

// PickDevice chooses the one phone a run measures. It refuses to guess: two
// attached devices without a serial is an error, not "take the first one", and
// so is a device that is not authorized.
func PickDevice(attached []Attached, serial string) (Attached, error) {
	if serial != "" {
		for _, entry := range attached {
			if entry.Serial != serial {
				continue
			}
			if entry.State != "device" {
				return Attached{}, fmt.Errorf("device %s is %s, not ready: authorize it with adb or plug it in again", entry.Serial, entry.State)
			}
			return entry, nil
		}
		return Attached{}, fmt.Errorf("no attached device has serial %q", serial)
	}
	var ready []Attached
	for _, entry := range attached {
		if entry.State == "device" {
			ready = append(ready, entry)
		}
	}
	switch len(ready) {
	case 0:
		if len(attached) > 0 {
			return Attached{}, fmt.Errorf("no ready device: %s; authorize it with adb or plug it in again", describeAttached(attached))
		}
		return Attached{}, errors.New("no device attached: connect the phone with USB debugging on")
	case 1:
		return ready[0], nil
	default:
		return Attached{}, fmt.Errorf("%d devices attached; name the one the gate measures: %s", len(ready), describeAttached(ready))
	}
}

// describeAttached lists serials and states for an error message.
func describeAttached(attached []Attached) string {
	parts := make([]string, 0, len(attached))
	for _, entry := range attached {
		parts = append(parts, entry.Serial+" ("+entry.State+")")
	}
	return strings.Join(parts, ", ")
}
