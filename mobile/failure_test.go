package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"testing"

	"gcode/internal/i18n"
	"gcode/internal/remote"
)

// 手机把连接失败交给读者能读懂的句子，原始错误留在下面：界面语言是中文时，
// 一句话都不能是英文（docs/mobile-client.md §9.7）。
func TestFailuresArePhrasedInTheReadersLanguage(t *testing.T) {
	a := newApp()
	a.language = i18n.Chinese
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"sentence", fail("Not connected to a host."), "尚未连接宿主。"},
		{"sentence with the cause under it",
			wrap(errors.New("remote host returned HTTP 500: boom"), "The host reported a problem."),
			"宿主报告了一个问题。\nremote host returned HTTP 500: boom"},
		{"unreachable", &url.Error{Op: "Get", URL: "https://host.example", Err: errors.New("dial tcp: connect: connection refused")},
			"连不上宿主。\nGet \"https://host.example\": dial tcp: connect: connection refused"},
		{"timeout", &url.Error{Op: "Get", URL: "https://host.example", Err: context.DeadlineExceeded},
			"宿主长时间没有响应。\nGet \"https://host.example\": context deadline exceeded"},
		{"rejected credential", fmt.Errorf("device: %w", remote.ErrUnauthorized), "设备凭据已失效，请重新配对。"},
		{"scope", remote.ErrScope, "当前设备无权执行此操作。"},
		{"invalid code", remote.ErrPairingCode, "配对码无效或已过期，请在宿主上重新生成。"},
		{"unrelated status", errors.New("HTTP 401 log"), "出现了意外问题：HTTP 401 log"},
		{"unknown", errors.New("something nobody classified"), "出现了意外问题：something nobody classified"},
		{"nothing", nil, ""},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := a.describe(test.err); got != test.want {
				t.Fatalf("describe = %q, want %q", got, test.want)
			}
		})
	}
}

// 未翻译的语言（英文）显示的就是源句子，不会因为经过 describe 而变成中文。
func TestFailuresKeepTheirSourceSentenceInEnglish(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	got := a.describe(fail("Not connected to a host."))
	if got != "Not connected to a host." {
		t.Fatalf("describe = %q", got)
	}
}

// 连接被拒绝时界面显示的是同一句话的外层与内层：外层可翻译，内层不翻译。
func TestDescribeKeepsTheTransportWords(t *testing.T) {
	a := newApp()
	a.language = i18n.Chinese
	cause := &net.OpError{Op: "dial", Net: "tcp", Err: fmt.Errorf("connection refused")}
	got := a.describe(wrap(cause, "Could not reach the host."))
	if want := "连不上宿主。\ndial tcp: connection refused"; got != want {
		t.Fatalf("describe = %q, want %q", got, want)
	}
}
