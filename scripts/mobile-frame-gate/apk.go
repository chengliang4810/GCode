package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

func installedAPKDigest(serial, pkg, localAPK string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	output, err := runContext(ctx, adb(serial, "shell", "pm", "path", pkg)...)
	if err != nil {
		return "", err
	}
	installed := ""
	for line := range strings.SplitSeq(output, "\n") {
		if path, ok := strings.CutPrefix(strings.TrimSpace(line), "package:"); ok && strings.HasSuffix(path, "/base.apk") {
			installed = path
			break
		}
	}
	if installed == "" {
		return "", fmt.Errorf("package manager did not report the base APK for %s", pkg)
	}
	sum, err := runContext(ctx, adb(serial, "shell", "sha256sum "+quoteAndroidShell(installed))...)
	if err != nil {
		return "", err
	}
	fields := strings.Fields(sum)
	if len(fields) == 0 {
		return "", fmt.Errorf("device returned no base APK hash")
	}
	digest, err := hex.DecodeString(fields[0])
	if err != nil || len(digest) != sha256.Size {
		return "", fmt.Errorf("device returned an invalid SHA-256 base APK hash")
	}
	if localAPK != "" {
		file, err := os.Open(localAPK)
		if err != nil {
			return "", err
		}
		defer file.Close()
		h := sha256.New()
		if _, err := io.Copy(h, file); err != nil {
			return "", err
		}
		if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), fields[0]) {
			return "", fmt.Errorf("the installed base APK hash does not match %s", localAPK)
		}
	}
	return hex.EncodeToString(digest), nil
}
