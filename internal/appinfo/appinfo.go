// Package appinfo owns the application identity that GCode announces to the
// services it calls.
package appinfo

const (
	// Name is the display name of the application.
	Name = "GCode"
	// Version mirrors "version" in mygo.json; TestVersionMatchesDistribution
	// fails when the two drift apart.
	Version = "0.0.14-beta"
	// ReleaseRepository mirrors the official desktop update source in mygo.json.
	ReleaseRepository = "chengliang4810/GCode"
	// UserAgent is sent by every outbound HTTP request. Without it Go's
	// transport falls back to "Go-http-client/1.1", which hides which client
	// a provider, registry or MCP server is serving.
	UserAgent = Name + "/" + Version
)
