package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/egoist/mygo"

	"gcode/internal/appinfo"
)

const phoneReleases = "https://github.com/" + appinfo.ReleaseRepository + "/releases"

// The formal release workflow publishes v<version> tags, including beta
// versions, as GitHub's latest release with the prerelease flag off.
var phoneReleaseVersion = regexp.MustCompile(`^v([0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?)$`)

type phoneUpdateRelease struct {
	version     string
	notesURL    string
	downloadURL string
}

func checkPhoneRelease(ctx context.Context, client *http.Client, current, platform, arch string) (phoneUpdateRelease, error) {
	latest, err := releaseRedirect(ctx, client, phoneReleases+"/latest", false)
	if err != nil {
		return phoneUpdateRelease{}, err
	}
	tag, ok := strings.CutPrefix(latest.String(), phoneReleases+"/tag/")
	match := phoneReleaseVersion.FindStringSubmatch(tag)
	if !ok || match == nil {
		return phoneUpdateRelease{}, fmt.Errorf("latest release has an invalid version tag")
	}
	version := match[1]
	if mygo.CompareUpdateVersions(version, current) <= 0 {
		return phoneUpdateRelease{}, nil
	}

	release := phoneUpdateRelease{version: version, notesURL: latest.String()}
	// Android is the only mobile platform with a direct install artifact
	// convention. iOS needs an official App Store/TestFlight distribution URL.
	if platform != "android" {
		return release, nil
	}
	switch arch {
	case "arm64", "amd64", "arm":
	default:
		return release, nil
	}
	base := phoneReleases + "/download/" + tag + "/gcode-" + version
	for _, download := range []string{base + "-" + arch + ".apk", base + ".apk"} {
		// The unsuffixed release APK is the multi-ABI package. Keep the
		// stable GitHub URL rather than the signed, short-lived CDN URL.
		target, err := releaseRedirect(ctx, client, download, true)
		if err != nil {
			return phoneUpdateRelease{}, err
		}
		if target != nil {
			if target.Scheme != "https" || target.User != nil || target.Host != "release-assets.githubusercontent.com" {
				return phoneUpdateRelease{}, fmt.Errorf("APK redirected outside GitHub release assets")
			}
			release.downloadURL = download
			break
		}
	}
	return release, nil
}

// releaseRedirect checks GitHub's public download channel without consuming
// API quota or downloading an artifact. The client must leave redirects to
// the caller so a release tag or asset location can be checked explicitly.
func releaseRedirect(ctx context.Context, client *http.Client, address string, optional bool) (*url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, address, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return resp.Location()
	case http.StatusNotFound:
		if optional {
			return nil, nil
		}
	}
	return nil, fmt.Errorf("checking GitHub releases: HTTP %d", resp.StatusCode)
}
