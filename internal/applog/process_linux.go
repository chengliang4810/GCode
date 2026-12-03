package applog

import (
	"os"
	"strconv"
	"strings"
	"syscall"
)

func readProcessUsage() (ProcessUsage, error) {
	var r syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
		return ProcessUsage{}, err
	}
	u := ProcessUsage{Supported: true, CPUSeconds: float64(r.Utime.Sec+r.Stime.Sec) + float64(r.Utime.Usec+r.Stime.Usec)/1e6, PeakWorkingSetBytes: uint64(r.Maxrss) * 1024}
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return u, err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		n, _ := strconv.ParseUint(f[1], 10, 64)
		switch f[0] {
		case "VmRSS:":
			u.WorkingSetBytes = n * 1024
		case "Threads:":
			u.Threads = uint32(n)
		}
	}
	data, err = os.ReadFile("/proc/self/io")
	if err != nil {
		return u, err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		n, _ := strconv.ParseUint(f[1], 10, 64)
		switch f[0] {
		case "read_bytes:":
			u.ReadBytes = n
		case "write_bytes:":
			u.WriteBytes = n
		}
	}
	return u, nil
}
