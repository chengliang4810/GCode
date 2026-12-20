package contracts

import "slices"

// ClientView carries only the presence of saved HTTP Hook headers.
func (s Settings) ClientView() Settings {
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
