//go:build windows && (amd64 || arm64)

package desktop

import (
	"archive/tar"
	"compress/bzip2"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const senseRepo = "https://huggingface.co/csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17/resolve/main/"

var voiceFiles = []string{"onnxruntime.dll", "onnxruntime_providers_shared.dll", "sherpa-onnx-offline.exe", "tokens.txt", "model.int8.onnx"}

func voiceInstalled() bool {
	for _, name := range voiceFiles {
		if info, err := os.Stat(filepath.Join(voiceHome(), name)); err != nil || info.Size() == 0 {
			return false
		}
	}
	return true
}
func installVoice(ctx context.Context) error {
	dir := voiceHome()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, "install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, item := range []struct{ name, url, hash string }{
		{"runtime", "https://github.com/k2-fsa/sherpa-onnx/releases/download/v2.0.1/sherpa-onnx-v2.0.1-win-x64-shared-MD-MinSizeRel-no-tts.tar.bz2", "5520c214fae80ae40d37b3581bd67446d7c8ae8e3f25a6db916be1fc2860946a"},
		{"tokens.txt", senseRepo + "tokens.txt", "f449eb28dc567533d7fa59be34e2abca8784f771850c78a47fb731a31429a1dc"},
		{"model.int8.onnx", senseRepo + "model.int8.onnx", "c71f0ce00bec95b07744e116345e33d8cbbe08cef896382cf907bf4b51a2cd51"},
	} {
		req, err := http.NewRequestWithContext(ctx, "GET", item.url, nil)
		if err != nil {
			return err
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		f, err := os.Create(filepath.Join(stage, item.name))
		if err != nil {
			resp.Body.Close()
			return err
		}
		hash := sha256.New()
		_, err = io.Copy(io.MultiWriter(hash, f), io.LimitReader(resp.Body, 250<<20))
		resp.Body.Close()
		closeErr := f.Close()
		if err != nil || closeErr != nil || resp.StatusCode != 200 || fmt.Sprintf("%x", hash.Sum(nil)) != item.hash {
			return fmt.Errorf("invalid voice asset %s", item.name)
		}
	}
	archive, err := os.Open(filepath.Join(stage, "runtime"))
	if err != nil {
		return err
	}
	defer archive.Close()
	reader := tar.NewReader(bzip2.NewReader(archive))
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		for _, name := range voiceFiles[:3] {
			if !strings.HasSuffix(header.Name, "/bin/"+name) {
				continue
			}
			f, err := os.Create(filepath.Join(stage, name))
			if err != nil {
				return err
			}
			_, err = io.Copy(f, reader)
			if e := f.Close(); e != nil {
				return e
			}
			if err != nil {
				return err
			}
		}
	}
	for _, name := range voiceFiles {
		if err := os.Rename(filepath.Join(stage, name), filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}
