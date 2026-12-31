package contracts

import (
	"encoding/json"
	"testing"
)

func TestQueueEditRequiresAndFreezesOriginalText(t *testing.T) {
	for _, payload := range []string{
		`{"id":"q","text":"draft"}`,
		`{"id":"q","expectedText":null,"text":"draft"}`,
	} {
		var edit EditQueuedMessage
		if err := json.Unmarshal([]byte(payload), &edit); err != nil {
			t.Fatal(err)
		}
		if edit.Validate() == nil {
			t.Fatalf("accepted edit without original text: %s", payload)
		}
	}
	original := ""
	edit := EditQueuedMessage{ID: "q", ExpectedText: &original, Text: "draft"}
	if err := edit.Validate(); err != nil {
		t.Fatal(err)
	}
	frozen := edit.Freeze().(EditQueuedMessage)
	original = "a later projection"
	if frozen.ExpectedText == nil || *frozen.ExpectedText != "" {
		t.Fatal("the dispatched edit lost its empty original")
	}
}
