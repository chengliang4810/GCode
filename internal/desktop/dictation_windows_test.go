//go:build windows && (amd64 || arm64)

package desktop

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

func TestDictationRejectsShortAudio(t *testing.T) {
	if _, err := transcribeLocal(t.Context(), make([]float32, 3199)); err == nil {
		t.Fatal("accepted too little audio")
	}
}

func TestDictationSenseVoiceChinese(t *testing.T) {
	path := os.Getenv("GCODE_TEST_SENSEVOICE_ZH_WAV")
	if path == "" {
		t.Skip("set GCODE_TEST_SENSEVOICE_ZH_WAV to SenseVoice test_wavs/zh.wav")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, _, err := audio.NewDecoder(f)
	if err != nil {
		t.Fatal(err)
	}
	if d.SampleRate() != 16000 || d.Channels() != 1 {
		t.Fatal("expected mono 16kHz")
	}
	data := make([]float32, 16000*30)
	n := 0
	for n < len(data) {
		count, err := d.Read(data[n:])
		n += count
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	text, err := transcribeLocal(t.Context(), data[:n])
	if err != nil || !strings.Contains(text, "早上") || !strings.Contains(text, "下午") {
		t.Fatalf("transcription: %q %v", text, err)
	}
}

func TestDictationButtonFitsComposer(t *testing.T) {
	for _, width := range []float32{680, 900, 1320} {
		a := testApp(t)
		a.selectSession(a.state.Sessions[0].ID)
		tt := ui.NewTester(a.View, width, 700)
		defer tt.Close()
		mic, ok := tt.Find("本地语音输入")
		if !ok || mic.W <= 0 || mic.X < 0 || mic.X+mic.W > width {
			t.Fatalf("microphone at %v: %v %v", width, mic, ok)
		}
		send, ok := tt.Find("Send message")
		gap := send.X - mic.X - mic.W
		if !ok || gap < 0 || gap > 16 || mic.Center().Y != send.Center().Y {
			t.Fatalf("expected mic directly left of send at %v: %v %v", width, mic, send)
		}
	}
}
