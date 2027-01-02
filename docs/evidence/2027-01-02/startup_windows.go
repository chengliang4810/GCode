//go:build ignore

// Compare two isolated GCode E2E builds on Windows. See report.md.
package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

type counters struct {
	Size, Faults                                                                          uint32
	PeakWS, WS, PeakPaged, Paged, PeakNonPaged, NonPaged, Pagefile, PeakPagefile, Private uintptr
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func ready(socket string) (bool, error) {
	conn, err := net.DialTimeout("unix", socket, 300*time.Millisecond)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	must(conn.SetDeadline(time.Now().Add(2 * time.Second)))
	_, err = fmt.Fprintln(conn, `{"method":"tree","params":null,"id":1}`)
	if err != nil {
		return false, err
	}
	var resp struct {
		Result struct {
			Nodes []struct {
				Key any
			}
		}
	}
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return false, err
	}
	for _, n := range resp.Result.Nodes {
		if n.Key == "composer-project-picker" {
			return true, nil
		}
	}
	return false, fmt.Errorf("no composer in %d nodes", len(resp.Result.Nodes))
}

func sample(root string, i int) {
	folder, err := os.MkdirTemp(root, "run-")
	must(err)
	socket := filepath.Join(folder, "t.sock")
	cmd := exec.Command(filepath.Join(root, "GCode.exe"), "--data-dir", filepath.Join(folder, "profile"), "--route", "chat", "--width", "1320", "--height", "880")
	cmd.Env = append(os.Environ(), "MYGO_AUTOMATION="+socket, "GOMAXPROCS=6", "GCODE_ALLOW_MULTIPLE_INSTANCE=1")
	log, err := os.Create(filepath.Join(folder, "app.log"))
	must(err)
	defer log.Close()
	cmd.Stdout = log
	cmd.Stderr = log
	start := time.Now()
	must(cmd.Start())
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	for {
		ok, err := ready(socket)
		if ok {
			break
		}
		if time.Since(start) > 12*time.Second {
			panic(fmt.Sprintf("%s: %v", folder, err))
		}
		time.Sleep(2 * time.Millisecond)
	}
	elapsed := time.Since(start)
	time.Sleep(time.Second)
	h, err := syscall.OpenProcess(0x410, false, uint32(cmd.Process.Pid))
	must(err)
	defer syscall.CloseHandle(h)
	var m counters
	m.Size = uint32(unsafe.Sizeof(m))
	ok, _, err := syscall.NewLazyDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo").Call(uintptr(h), uintptr(unsafe.Pointer(&m)), uintptr(m.Size))
	if ok == 0 {
		panic(err)
	}
	fmt.Printf("%s,%d,%.3f,%d,%d,%d\n", filepath.Base(root), i, float64(elapsed)/1e6, m.Private, m.WS, m.PeakWS)
}

func main() {
	fmt.Println("stage,index,ready_ms,private_bytes,working_set,peak_working_set")
	for i := 0; i <= 10; i++ {
		for j := 1; j < len(os.Args); j++ {
			k := j
			if i%2 != 0 {
				k = len(os.Args) - j
			}
			root, err := filepath.Abs(os.Args[k])
			must(err)
			sample(root, i)
		}
	}
}
