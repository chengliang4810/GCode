package testenv

import (
	"os"
	"testing"
)

func LiveModel(t *testing.T) (baseURL, key, modelID string) {
	t.Helper()
	baseURL = os.Getenv("GCODE_LIVE_BASE_URL")
	if baseURL == "" {
		t.Skip("set GCODE_LIVE_BASE_URL, GCODE_LIVE_API_KEY and GCODE_LIVE_MODEL to run")
	}
	key, modelID = os.Getenv("GCODE_LIVE_API_KEY"), os.Getenv("GCODE_LIVE_MODEL")
	if modelID == "" {
		t.Fatal("set GCODE_LIVE_MODEL to a model available at the supplied endpoint")
	}
	return baseURL, key, modelID
}
