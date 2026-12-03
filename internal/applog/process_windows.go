package applog

import (
	"errors"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	processKernel  = windows.NewLazySystemDLL("kernel32.dll")
	processMemory  = processKernel.NewProc("K32GetProcessMemoryInfo")
	processHandles = processKernel.NewProc("GetProcessHandleCount")
	processIO      = processKernel.NewProc("GetProcessIoCounters")
)

type memoryCounters struct {
	Size, PageFaults                         uint32
	PeakWorkingSet, WorkingSet               uintptr
	PeakPaged, Paged, PeakNonPaged, NonPaged uintptr
	Pagefile, PeakPagefile, Private          uintptr
}

type ioCounters struct{ ReadOperations, WriteOperations, OtherOperations, ReadBytes, WriteBytes, OtherBytes uint64 }

func readProcessUsage() (ProcessUsage, error) {
	p := windows.CurrentProcess()
	u := ProcessUsage{Supported: true}
	var errs []error
	m := memoryCounters{}
	m.Size = uint32(unsafe.Sizeof(m))
	if ok, _, err := processMemory.Call(uintptr(p), uintptr(unsafe.Pointer(&m)), uintptr(m.Size)); ok == 0 {
		errs = append(errs, err)
	} else {
		u.WorkingSetBytes, u.PrivateBytes, u.PeakWorkingSetBytes = uint64(m.WorkingSet), uint64(m.Private), uint64(m.PeakWorkingSet)
	}
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(p, &created, &exited, &kernel, &user); err != nil {
		errs = append(errs, err)
	} else {
		u.CPUSeconds = float64(uint64(kernel.HighDateTime)<<32|uint64(kernel.LowDateTime))/1e7 + float64(uint64(user.HighDateTime)<<32|uint64(user.LowDateTime))/1e7
	}
	if ok, _, err := processHandles.Call(uintptr(p), uintptr(unsafe.Pointer(&u.Handles))); ok == 0 {
		errs = append(errs, err)
	}
	var io ioCounters
	if ok, _, err := processIO.Call(uintptr(p), uintptr(unsafe.Pointer(&io))); ok == 0 {
		errs = append(errs, err)
	} else {
		u.ReadBytes, u.WriteBytes = io.ReadBytes, io.WriteBytes
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		errs = append(errs, err)
	} else {
		defer windows.CloseHandle(snapshot)
		entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
		for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
			if entry.ProcessID == uint32(os.Getpid()) {
				u.Threads = entry.Threads
				break
			}
		}
		if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			errs = append(errs, err)
		}
	}
	return u, errors.Join(errs...)
}
