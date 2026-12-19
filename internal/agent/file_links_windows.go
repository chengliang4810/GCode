package agent

import (
	"errors"
	"os"
	"syscall"
)

func checkMutationLinks(f *os.File, _ os.FileInfo) error {
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &info); err != nil {
		return err
	}
	if info.NumberOfLinks > 1 {
		return errors.New("cannot atomically replace a file with multiple hard links")
	}
	return nil
}
