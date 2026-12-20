package contracts

import "slices"

// ClientView carries only the presence of each write-only credential.
func (s Settings) ClientView() Settings {
	search := &s.General.WebSearch
	if search.Token != "" {
		search.HasToken, search.Token = true, ""
	}
	if slices.ContainsFunc(s.Hooks, func(h HookRule) bool { return len(h.Headers) > 0 }) {
		s.Hooks = slices.Clone(s.Hooks)
		for i := range s.Hooks {
			h := &s.Hooks[i]
			if len(h.Headers) > 0 {
				h.HasHeaders, h.Headers = true, nil
			}
		}
	}
	return s
}

func (s *Settings) restoreCredentials(current Settings) {
	search := &s.General.WebSearch
	if saved := current.General.WebSearch; search.HasToken && search.Token == "" && search.Endpoint == saved.Endpoint {
		search.Token = saved.Token
	}
	search.HasToken = false
	for i := range s.Hooks {
		h := &s.Hooks[i]
		if h.HasHeaders && h.Type == "http" && len(h.Headers) == 0 {
			for _, saved := range current.Hooks {
				if h.ID == saved.ID && saved.Type == "http" && h.URL == saved.URL {
					h.Headers = saved.Headers
					break
				}
			}
		}
		h.HasHeaders = false
	}
}
