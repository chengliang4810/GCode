package contracts

import "time"

type Automation struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Prompt        string    `json:"prompt"`
	ProjectID     string    `json:"projectId,omitempty"`
	Cron          string    `json:"cron"`
	Timezone      string    `json:"timezone"`
	Once          bool      `json:"once"`
	Enabled       bool      `json:"enabled"`
	NextAt        time.Time `json:"nextAt"`
	LastSessionID string    `json:"lastSessionId,omitempty"`
	Error         string    `json:"error,omitempty"`
}
