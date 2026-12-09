package frameprovenance

import (
	"strings"
	"testing"
)

// phoneProps is a real phone's getprop subset, as a driver reads it.
const phoneProps = `[ro.product.manufacturer]: [Google]
[ro.product.model]: [Pixel 8]
[ro.product.name]: [shiba]
[ro.hardware]: [shiba]
[ro.build.version.release]: [14]
[ro.build.version.sdk]: [34]
[ro.build.characteristics]: [nosdcard]
[ro.kernel.qemu]: []
`

// emulatorProps is an AVD: the properties a phone never sets.
const emulatorProps = `[ro.product.manufacturer]: [Google]
[ro.product.model]: [sdk_gphone64_x86_64]
[ro.product.name]: [sdk_gphone64_x86_64]
[ro.hardware]: [ranchu]
[ro.build.version.release]: [14]
[ro.build.version.sdk]: [34]
[ro.build.characteristics]: [emulator]
[ro.kernel.qemu]: [1]
`

func TestParsePropsReadsTheDevice(t *testing.T) {
	device := ParseProps(phoneProps, "ABC123")
	if device.Emulator != "" {
		t.Fatalf("a phone was read as an emulator: %s", device.Emulator)
	}
	if device.Serial != "ABC123" || device.Model != "Pixel 8" || device.Hardware != "shiba" ||
		device.Android != "14" || device.SDK != 34 || device.Manufacturer != "Google" {
		t.Fatalf("device = %+v, want the phone's properties", device)
	}
}

// One emulator signal is enough: an image that fakes its model name still
// reports qemu, and the rule must hold on the property that cannot be faked
// without editing the emulator itself.
func TestEmulatorIsRefusedOnAnySignal(t *testing.T) {
	for name, props := range map[string]string{
		"avd":              emulatorProps,
		"kernel qemu only": "[ro.kernel.qemu]: [1]\n[ro.product.model]: [Pixel 8]\n",
		"ranchu only":      "[ro.hardware]: [ranchu]\n[ro.product.model]: [Pixel 8]\n",
		"cuttlefish":       "[ro.hardware]: [cuttlefish]\n",
		"sdk product only": "[ro.product.name]: [sdk_phone64_arm64]\n[ro.product.model]: [Pixel 8]\n",
		"sdk built for":    "[ro.product.model]: [sdk built for x86_64]\n",
		"genymotion":       "[ro.product.manufacturer]: [Genymotion]\n",
	} {
		if device := ParseProps(props, "ABC123"); device.Emulator == "" {
			t.Errorf("%s: the emulator was not identified", name)
		}
	}
}

func TestIsEmulatorSerial(t *testing.T) {
	for serial, want := range map[string]bool{
		"emulator-5554":    true,
		"EMULATOR-5556":    true,
		"localhost:5555":   true,
		"127.0.0.1:5555":   true,
		"MZUSYDUOMF5TDIU8": false,
		"":                 false,
	} {
		if got := IsEmulatorSerial(serial); got != want {
			t.Errorf("IsEmulatorSerial(%q) = %v, want %v", serial, got, want)
		}
	}
}

func TestParseRefreshRate(t *testing.T) {
	for name, tc := range map[string]struct {
		dump      string
		want      float64
		wantError bool
	}{
		"active mode":                {dump: `DisplayDeviceInfo{"builtin:0": ... mRefreshRate=120.0 ...}`, want: 120},
		"active SurfaceFlinger mode": {dump: "supported refreshRate=120.0\nmActiveSfDisplayMode=DisplayMode{id=0, refreshRate=60.0}", want: 60},
		"mode list":                  {dump: "mDisplayMode ... refreshRate=60.0 ... refreshRate=90.0", want: 90},
		"surfaceflinger":             {dump: "refresh-rate: 144.00 fps", want: 144},
		"nothing":                    {dump: `DisplayDeviceInfo{"builtin:0": ...}`, wantError: true},
	} {
		got, source, err := ParseRefreshRate(tc.dump)
		if tc.wantError {
			if err == nil {
				t.Errorf("%s: a dump without a rate was accepted as %v", name, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%s: got %v (%v, %v), want %v", name, got, source, err, tc.want)
			continue
		}
		if !strings.Contains(source, "mRefreshRate") && !strings.Contains(source, "refreshRate") && !strings.Contains(source, "fps") {
			t.Errorf("%s: source %q does not name the dump it came from", name, source)
		}
	}
}

func TestRefusalsAllowAPhone(t *testing.T) {
	device := ParseProps(phoneProps, "ABC123")
	device.RefreshHz = 120
	device.RefreshSource = "dumpsys display mRefreshRate"
	if reasons := Refusals(device, device.RefreshHz, device.RefreshSource); len(reasons) != 0 {
		t.Fatalf("a 120 Hz phone was refused: %v", reasons)
	}
}

func TestRefusalsRefuseWhatIsNotAPhone(t *testing.T) {
	phone := ParseProps(phoneProps, "ABC123")
	for name, tc := range map[string]struct {
		device Device
		hz     float64
		source string
	}{
		"emulator properties": {device: ParseProps(emulatorProps, "ABC123"), hz: 120, source: "dumpsys"},
		"emulator serial":     {device: ParseProps(phoneProps, "emulator-5554"), hz: 120, source: "dumpsys"},
		"unknown rate":        {device: phone, hz: 0, source: ""},
		"slow display":        {device: phone, hz: 30, source: "dumpsys"},
		"unknown provenance":  {device: phone, hz: 120, source: ""},
	} {
		reasons := Refusals(tc.device, tc.hz, tc.source)
		if len(reasons) == 0 {
			t.Errorf("%s: the run was admitted as evidence", name)
		}
		for _, reason := range reasons {
			if strings.TrimSpace(reason) == "" {
				t.Errorf("%s: a refusal has no reason", name)
			}
		}
	}
}

const adbDevices = `List of devices attached
ABC123	device usb:1-1 product:shiba model:Pixel_8 device:shiba transport_id:1
emulator-5554	device product:sdk_gphone64_x86_64 model:sdk_gphone64_x86_64 transport_id:2
XYZ999	unauthorized usb:1-2 transport_id:3
`

func TestParseDevices(t *testing.T) {
	attached := ParseDevices(adbDevices)
	if len(attached) != 3 {
		t.Fatalf("parsed %d devices, want 3: %+v", len(attached), attached)
	}
	if attached[0].Serial != "ABC123" || attached[0].State != "device" || attached[0].Model != "Pixel_8" {
		t.Fatalf("first entry = %+v", attached[0])
	}
}

func TestPickDeviceRefusesToGuess(t *testing.T) {
	attached := ParseDevices(adbDevices)
	if _, err := PickDevice(attached, ""); err == nil {
		t.Fatal("two ready devices were picked without a serial")
	}
	chosen, err := PickDevice(attached, "ABC123")
	if err != nil || chosen.Serial != "ABC123" {
		t.Fatalf("chosen=%+v err=%v, want ABC123", chosen, err)
	}
	if _, err := PickDevice(attached, "XYZ999"); err == nil {
		t.Fatal("an unauthorized device was accepted")
	}
	if _, err := PickDevice(attached, "missing"); err == nil {
		t.Fatal("an unknown serial was accepted")
	}
	if _, err := PickDevice(nil, ""); err == nil {
		t.Fatal("a run with no device attached was accepted")
	}
}

func TestPickDeviceTakesTheOnlyReadyOne(t *testing.T) {
	one := ParseDevices("List of devices attached\nABC123\tdevice\nXYZ999\toffline\n")
	if chosen, err := PickDevice(one, ""); err != nil || chosen.Serial != "ABC123" {
		t.Fatalf("chosen=%+v err=%v, want the ready device", chosen, err)
	}
}
