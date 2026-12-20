package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"runtime"

	"github.com/egoist/mygo"

	"gcode/internal/appinfo"
	"gcode/internal/githubaccess"
)

const phoneReleases = "https://github.com/" + appinfo.ReleaseRepository + "/releases"
const phoneLatestRelease = "https://api.github.com/repos/" + appinfo.ReleaseRepository + "/releases/latest"

var phoneReleaseVersion = regexp.MustCompile(`^v([0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?)$`)

type phoneUpdateRelease struct {
	version     string
	notesURL    string
	downloadURL string
}

func checkPhoneRelease(ctx context.Context, current string) (phoneUpdateRelease, error) {
	var release phoneUpdateRelease
	err := githubaccess.Download(ctx, phoneLatestRelease, func(resp *http.Response) error {
		var err error
		release, err = readPhoneRelease(resp.Body, current, runtime.GOOS, runtime.GOARCH)
		return err
	})
	return release, err
}

func readPhoneRelease(body io.Reader, current, platform, arch string) (phoneUpdateRelease, error) {
	const maxMetadata = 4 << 20
	data, err := io.ReadAll(io.LimitReader(body, maxMetadata+1))
	if err != nil {
		return phoneUpdateRelease{}, err
	}
	if len(data) > maxMetadata {
		return phoneUpdateRelease{}, fmt.Errorf("GitHub release metadata exceeds its size limit")
	}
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
	if platform == "android" && arch == "arm64" {
		name := "gcode-" + version + ".apk"
		for _, asset := range result.Assets {
			if asset.Name == name {
				release.downloadURL = phoneReleases + "/download/" + result.Tag + "/" + name
				break
			}
		}
	}
	return release, nil
}
