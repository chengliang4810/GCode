package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"

	"github.com/egoist/mygo"

	"gcode/internal/appinfo"
)

const phoneReleases = "https://github.com/" + appinfo.ReleaseRepository + "/releases"
const phoneLatestRelease = "https://api.github.com/repos/" + appinfo.ReleaseRepository + "/releases/latest"

var phoneReleaseVersion = regexp.MustCompile(`^v([0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?)$`)

type phoneUpdateRelease struct {
	version     string
	notesURL    string
	downloadURL string
}

func checkPhoneRelease(ctx context.Context, fetch func(context.Context, string, func(*http.Response) error) error, current, platform, arch string) (phoneUpdateRelease, error) {
	var release phoneUpdateRelease
	err := fetch(ctx, phoneLatestRelease, func(resp *http.Response) error {
		const maxMetadata = 4 << 20
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadata+1))
		if err != nil {
			return err
		}
		if len(data) > maxMetadata {
			return fmt.Errorf("GitHub release metadata exceeds its size limit")
		}
		release, err = parsePhoneRelease(data, current, platform, arch)
		return err
	})
	return release, err
}

func parsePhoneRelease(data []byte, current, platform, arch string) (phoneUpdateRelease, error) {
	var result struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name string `json:"name"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return phoneUpdateRelease{}, err
	}
	match := phoneReleaseVersion.FindStringSubmatch(result.Tag)
	if match == nil {
		return phoneUpdateRelease{}, fmt.Errorf("latest release has an invalid version tag")
	}
	version := match[1]
	if mygo.CompareUpdateVersions(version, current) <= 0 {
		return phoneUpdateRelease{}, nil
	}
	release := phoneUpdateRelease{version: version, notesURL: phoneReleases + "/tag/" + result.Tag}
	if platform != "android" {
		return release, nil
	}
	switch arch {
	case "arm64", "amd64", "arm":
	default:
		return release, nil
	}
	base := "gcode-" + version
	for _, name := range []string{base + "-" + arch + ".apk", base + ".apk"} {
		for _, asset := range result.Assets {
			if asset.Name == name {
				release.downloadURL = phoneReleases + "/download/" + result.Tag + "/" + name
				return release, nil
			}
		}
	}
	return release, nil
}
