package appinfo

import (
	"encoding/json"
	"os"
	"testing"
)

// The shipped version lives in mygo.json, so the announced client identity has
// to follow it rather than drift into a stale hardcoded number.
func TestVersionMatchesDistribution(t *testing.T) {
	data, err := os.ReadFile("../../mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Updates struct {
			GitHub string `json:"github"`
		} `json:"updates"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if Name != config.Name {
		t.Fatalf("appinfo.Name is %q, want %q from mygo.json", Name, config.Name)
	}
	if Version != config.Version {
		t.Fatalf("appinfo.Version is %q, want %q from mygo.json", Version, config.Version)
	}
	if ReleaseRepository != config.Updates.GitHub {
		t.Fatalf("appinfo.ReleaseRepository is %q, want %q from mygo.json", ReleaseRepository, config.Updates.GitHub)
	}
	if UserAgent != config.Name+"/"+config.Version {
		t.Fatalf("appinfo.UserAgent is %q, want %q", UserAgent, config.Name+"/"+config.Version)
	}
}
