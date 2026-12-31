package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"gcode/internal/storage"
)

func recoveredError(value any) error {
	if err, ok := value.(error); ok {
		return fmt.Errorf("panic: %w\n\n%s", err, debug.Stack())
	}
	return fmt.Errorf("panic: %v\n\n%s", value, debug.Stack())
}

func startupFailurePath(dataDir string) string {
	if strings.TrimSpace(dataDir) == "" {
		home, err := os.UserHomeDir()
		if err == nil {
			dataDir = filepath.Join(home, ".gcode")
		} else {
			dataDir = storage.DefaultDirectory
		}
	} else if dataDir == "~" || strings.HasPrefix(filepath.ToSlash(dataDir), "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			dataDir = filepath.Join(home, strings.TrimPrefix(filepath.ToSlash(dataDir), "~/"))
		}
	} else if !filepath.IsAbs(dataDir) {
		if absolute, err := filepath.Abs(dataDir); err == nil {
			dataDir = absolute
		}
	}
	return filepath.Join(dataDir, "logs", "startup-failure.log")
}

func writeStartupFailure(path string, failure error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = fmt.Fprintf(file, "[%s] %v\n", time.Now().Format(time.RFC3339), failure)
	return err
}

func reportStartupFailure(dataDir string, err error) {
	if err == nil {
		return
	}
	path := startupFailurePath(dataDir)
	writeErr := writeStartupFailure(path, err)
	message := fmt.Sprintf("%v\n\n启动失败日志：%s", err, path)
	if writeErr != nil {
		message += fmt.Sprintf("\n\n无法写入启动失败日志：%v", writeErr)
	}
	showStartupFailure(message)
}
