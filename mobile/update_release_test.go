package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCheckPhoneRelease(t *testing.T) {
	const tag = "v0.0.11-beta"
	const notes = phoneReleases + "/tag/" + tag
	const download = phoneReleases + "/download/" + tag + "/gcode-0.0.11-beta"
	for _, tc := range []struct {
		name, current, platform, arch string
		metadata                      string
		want                          phoneUpdateRelease
		wantErr                       bool
	}{
		{name: "same", current: "0.0.11-beta+local"},
		{name: "installed newer", current: "0.0.11"},
		{name: "android matching architecture", platform: "android", arch: "arm64",
			metadata: `{"tag_name":"v0.0.11-beta","assets":[{"name":"gcode-0.0.11-beta.apk"},{"name":"gcode-0.0.11-beta-arm64.apk","browser_download_url":"https://example.test/wrong.apk"}]}`,
			want:     phoneUpdateRelease{"0.0.11-beta", notes, download + "-arm64.apk"}},
		{name: "android universal", platform: "android", arch: "amd64",
			metadata: `{"tag_name":"v0.0.11-beta","assets":[{"name":"gcode-0.0.11-beta.apk"}]}`,
			want:     phoneUpdateRelease{"0.0.11-beta", notes, download + ".apk"}},
		{name: "android desktop-only", platform: "android", arch: "arm64", want: phoneUpdateRelease{"0.0.11-beta", notes, ""}},
		{name: "ios", platform: "ios", arch: "arm64",
			metadata: `{"tag_name":"v0.0.11-beta","assets":[{"name":"gcode-0.0.11-beta.apk"}]}`,
			want:     phoneUpdateRelease{"0.0.11-beta", notes, ""}},
		{name: "malformed tag", metadata: `{"tag_name":"not-a-version"}`, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current, metadata := tc.current, tc.metadata
			if current == "" {
				current = "0.0.10"
			}
			if metadata == "" {
				metadata = fmt.Sprintf(`{"tag_name":%q}`, tag)
			}
			got, err := checkPhoneRelease(t.Context(), func(_ context.Context, address string, consume func(*http.Response) error) error {
				if address != phoneLatestRelease {
					t.Fatalf("unexpected release URL %s", address)
				}
				return consume(&http.Response{Body: io.NopCloser(strings.NewReader(metadata))})
			}, current, tc.platform, tc.arch)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("checkPhoneRelease = %+v, %v; want %+v, error=%v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}
