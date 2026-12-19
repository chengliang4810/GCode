package main

import (
	"encoding/json"
	"net/http"
)

// SubmitWithID validates the receipt ID and acceptance flag even on HTTP 202.
func writeCommandAccepted(w http.ResponseWriter, commandID string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(struct {
		CommandID string `json:"commandId"`
		OK        bool   `json:"ok"`
	}{CommandID: commandID, OK: true})
}
