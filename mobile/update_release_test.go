package main

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

type releaseTestTransport func(*http.Request) (*http.Response, error)

func (fn releaseTestTransport) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestCheckPhoneRelease(t *testing.T) {
	const tag = "v0.0.11-beta"
	const notes = phoneReleases + "/tag/" + tag
	const apk = phoneReleases + "/download/" + tag + "/gcode-0.0.11-beta"
	const cdn = "https://release-assets.githubusercontent.com/package"
	for _, tc := range []struct {
		name, current, platform, arch string
		latest, asset, assetRedirect  string
		wantProbes                    []string
		want                          phoneUpdateRelease
		wantErr                       bool
	}{
		{name: "same", current: "0.0.11-beta+local"},
		{name: "installed newer", current: "0.0.11"},
		{name: "android matching architecture", platform: "android", arch: "arm64", asset: apk + "-arm64.apk", assetRedirect: cdn,
			wantProbes: []string{apk + "-arm64.apk"}, want: phoneUpdateRelease{"0.0.11-beta", notes, apk + "-arm64.apk"}},
		{name: "android universal", platform: "android", arch: "amd64", asset: apk + ".apk", assetRedirect: cdn,
			wantProbes: []string{apk + "-amd64.apk", apk + ".apk"}, want: phoneUpdateRelease{"0.0.11-beta", notes, apk + ".apk"}},
		{name: "desktop-only release on android", platform: "android", arch: "arm64",
			wantProbes: []string{apk + "-arm64.apk", apk + ".apk"}, want: phoneUpdateRelease{"0.0.11-beta", notes, ""}},
		{name: "ios never receives android apk", platform: "ios", arch: "arm64", asset: apk + ".apk", assetRedirect: cdn,
			want: phoneUpdateRelease{"0.0.11-beta", notes, ""}},
		{name: "unknown architecture", platform: "android", arch: "other", want: phoneUpdateRelease{"0.0.11-beta", notes, ""}},
		{name: "malformed tag", latest: phoneReleases + "/tag/not-a-version", wantErr: true},
		{name: "other repository", latest: "https://github.com/other/repo/releases/tag/" + tag, wantErr: true},
		{name: "latest not published", latest: "404", wantErr: true},
		{name: "asset transient failure", platform: "android", arch: "arm64", asset: apk + "-arm64.apk",
			wantProbes: []string{apk + "-arm64.apk"}, wantErr: true},
		{name: "untrusted asset redirect", platform: "android", arch: "arm64", asset: apk + "-arm64.apk", assetRedirect: "https://example.test/package.apk",
			wantProbes: []string{apk + "-arm64.apk"}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var probes []string
			client := &http.Client{
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
				Transport: releaseTestTransport(func(req *http.Request) (*http.Response, error) {
					if req.Method != http.MethodHead {
						t.Fatalf("method = %q, want HEAD", req.Method)
					}
					status, location := http.StatusNotFound, ""
					address := req.URL.String()
					if address == phoneReleases+"/latest" {
						if tc.latest != "404" {
							status, location = http.StatusFound, notes
							if tc.latest != "" {
								location = tc.latest
							}
						}
					} else {
						probes = append(probes, address)
						if address == tc.asset {
							if tc.assetRedirect == "" {
								status = http.StatusServiceUnavailable
							} else {
								status, location = http.StatusFound, tc.assetRedirect
							}
						}
					}
					return &http.Response{StatusCode: status, Request: req, Header: http.Header{"Location": {location}}, Body: http.NoBody}, nil
				}),
			}
			current := tc.current
			if current == "" {
				current = "0.0.10"
			}
			got, err := checkPhoneRelease(t.Context(), client, current, tc.platform, tc.arch)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("checkPhoneRelease = %+v, %v; want %+v, error=%v", got, err, tc.want, tc.wantErr)
			}
			if !reflect.DeepEqual(probes, tc.wantProbes) {
				t.Errorf("APK probes: %s; want %s", strings.Join(probes, ", "), strings.Join(tc.wantProbes, ", "))
			}
		})
	}
}
