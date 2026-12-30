package session

import "golang.org/x/sys/unix"

func readOSVersion() string {
	version, err := unix.Sysctl("kern.osproductversion")
	if err != nil || version == "" {
		return ""
	}
	return "macOS " + version
}
