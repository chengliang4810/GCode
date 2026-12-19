package engine

import (
	"bytes"
	"encoding/json"
	"testing"

	"gcode/internal/model"
)

func TestSessionImageNoncanonicalPayloadRoundTripsExactly(t *testing.T) {
	d := sessionDisk{History: []model.Message{{Images: []model.Image{{MIME: "image/png", Data: "YW\r\nJj"}, {MIME: "custom", Data: "opaque!!"}, {MIME: "custom", Data: "Zh=="}}}}}
	before, err := json.Marshal(d.History)
	if err != nil {
		t.Fatal(err)
	}
	core := &Engine{}
	hashes, err := core.storeSessionImages(&d, nil)
	after, encodeErr := json.Marshal(d.History)
	if err != nil || encodeErr != nil || len(hashes) != 0 || !bytes.Equal(before, after) {
		t.Fatal("noncanonical payloads changed", err, encodeErr)
	}
}
