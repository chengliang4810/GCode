package main

import (
	"encoding/json"
	"net/http"
)

// writeCommandAccepted mirrors the command plane's successful first-submission
// response. Clients must be tested against the real receipt shape: a bare 202
// is not a valid command response because ExecuteWithID decodes commandReply.
func writeCommandAccepted(w http.ResponseWriter, commandID string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(struct {
		CommandID string `json:"commandId"`
		OK        bool   `json:"ok"`
	}{CommandID: commandID, OK: true})
}
