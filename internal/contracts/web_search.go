package contracts

import (
	"errors"
	"net/url"
	"strings"
)

const DefaultWebSearchEndpoint = "https://tavily.claude-code-best.win"

type WebSearchSettings struct {
	Enabled  bool   `json:"enabled"`
	Endpoint string `json:"endpoint,omitempty"`
	Token    string `json:"token,omitempty"`
	HasToken bool   `json:"hasToken,omitempty"`
}

func (s WebSearchSettings) Address() string {
	endpoint := strings.TrimSpace(s.Endpoint)
	if endpoint == "" {
		return DefaultWebSearchEndpoint
	}
	return strings.TrimRight(endpoint, "/")
}

func (s WebSearchSettings) Validate() error {
	u, err := url.Parse(s.Address())
	if err != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(s.Endpoint, "#") || u.Path != "" {
		return errors.New("HTTP or HTTPS origin required without credentials, path, query or fragment")
	}
	if strings.ContainsAny(s.Token, "\r\n") {
		return errors.New("API token must fit on one line")
	}
	return nil
}
