//go:build windows && (amd64 || arm64)

package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

func voiceHome() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "GCode", "SenseVoice-2.0.1")
}

func transcribeLocal(ctx context.Context, samples []float32) (string, error) {
	if len(samples) < 3200 {
		return "", errors.New("录音太短")
	}
	file, err := os.CreateTemp("", "gcode-voice-*.wav")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	err = audio.NewSound(16000, 1, samples).WriteWAV(file)
	if err = errors.Join(err, file.Close()); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, filepath.Join(voiceHome(), "sherpa-onnx-offline.exe"), "--sense-voice-model=model.int8.onnx", "--tokens=tokens.txt", "--sense-voice-use-itn=1", file.Name())
	cmd.Dir = voiceHome()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return "", errors.New("本地语音识别失败，请检查 SenseVoice 模型")
	}
	var result struct{ Text string }
	if json.Unmarshal(out, &result) != nil || strings.TrimSpace(result.Text) == "" {
		return "", errors.New("未识别到语音")
	}
	return strings.TrimSpace(result.Text), nil
}

func (a *App) dictationButton(p composerSurfaceProps, prompt *promptEditor) {
	state := ui.NewSignal("idle")
	var stop chan struct{}
	var cancel context.CancelFunc
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	toggle := func() {
		if state.Peek() == "recording" {
			close(stop)
			state.Set("busy")
			return
		}
		if state.Peek() != "idle" || a.win == nil {
			return
		}
		if !voiceInstalled() {
			ctx, end := context.WithTimeout(context.Background(), 15*time.Minute)
			cancel = end
			state.Set("installing")
			a.notification(toastInfo, "正在下载本地语音模型和引擎（约 258 MB）")
			a.backgroundTask(func() func() {
				defer end()
				err := installVoice(ctx)
				stopped := ctx.Err() == context.Canceled
				return func() {
					if stopped {
						return
					}
					state.Set("idle")
					if err != nil {
						a.notification(toastError, "语音模型下载失败，请重试")
						return
					}
					a.notification(toastSuccess, "本地语音已就绪，点击麦克风开始录音")
				}
			})
			return
		}
		ctx, end := context.WithTimeout(context.Background(), 50*time.Second)
		cancel = end
		finish := make(chan struct{})
		stop = finish
		doc, scope, window := prompt.doc, prompt.scope, a.win
		version := doc.Version()
		state.Set("starting")
		a.backgroundTask(func() func() {
			defer end()
			const limit = 16000 * 30
			data := make([]float32, 0, limit)
			full := make(chan struct{})
			input, err := audio.OpenInput(audio.InputOptions{SampleRate: 16000}, func(buf []float32) {
				if len(data) == limit {
					return
				}
				data = append(data, buf[:min(len(buf), limit-len(data))]...)
				if len(data) == limit {
					close(full)
				}
			})
			var text string
			if err == nil {
				window.Update(func() {
					if ctx.Err() == nil {
						state.Set("recording")
					}
				})
				timer := time.NewTimer(30 * time.Second)
				select {
				case <-ctx.Done():
				case <-finish:
				case <-timer.C:
				case <-full:
				}
				timer.Stop()
				input.Close()
				if ctx.Err() == nil {
					window.Update(func() {
						if ctx.Err() == nil {
							state.Set("busy")
						}
					})
					text, err = transcribeLocal(ctx, data)
				}
			}
			cancelled := ctx.Err()
			return func() {
				if cancelled == context.Canceled {
					return
				}
				state.Set("idle")
				if cancelled != nil {
					a.notification(toastError, "语音识别超时")
					return
				}
				if err != nil {
					a.notification(toastError, err.Error())
					return
				}
				if prompt.doc != doc || prompt.scope != scope || scope != p.controls.sessionID || doc.Version() != version {
					return
				}
				doc.Insert(a.promptText(text))
				a.promptInput(true, p, prompt)
			}
		})
	}
	ui.DynamicOn(state.Get, func(status string) {
		glyph, label := "microphone", "本地语音输入"
		switch status {
		case "installing":
			glyph, label = "clock-circle", "正在下载本地语音模型"
		case "recording":
			glyph, label = "stop", "停止录音并转写"
		case "busy":
			glyph, label = "clock-circle", "正在本地识别"
		case "starting":
			glyph, label = "clock-circle", "正在打开麦克风"
		}
		iconButton(glyph, label).Key(p.keyPrefix + "dictation").Disabled(func() bool { return status == "installing" || status == "starting" || status == "busy" }).OnClick(toggle)
	})
}
