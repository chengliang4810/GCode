package contracts

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestApplicationUsageReportJSONUsesTypedFields(t *testing.T) {
	data, err := json.Marshal(ApplicationUsage{Report: ApplicationUsageReport{
		Summary: ApplicationUsageSummary{Total: 7},
		Days:    map[string]ApplicationUsageDay{"2026-11-13": {Tokens: 7}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == "" || !bytes.Contains(data, []byte(`"report"`)) || !bytes.Contains(data, []byte(`"summary"`)) {
		t.Fatalf("typed report was not serialized: %s", data)
	}
}
