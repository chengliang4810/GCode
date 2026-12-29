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
