package workbench

import "slices"

// OpenTrajectory binds the diagnostic tab to the requested conversation,
// independently of the conversation currently displayed in the main pane.
func (s *State) OpenTrajectory(sessionID, title string) {
	if sessionID == "" || s.RenderTrajectory == nil {
		return
	}
	s.choose("trajectory", sessionID, title)
}

// CloseTrajectories removes diagnostic tabs from the current and parked workspaces.
func (s *State) CloseTrajectories() {
	for id, scope := range s.scopes {
		for i := len(scope.tabs) - 1; i >= 0; i-- {
			if scope.tabs[i].kind != "trajectory" {
				continue
			}
			scope.tabs = slices.Delete(scope.tabs, i, i+1)
			if i < scope.active {
				scope.active--
			}
			scope.active = min(scope.active, max(0, len(scope.tabs)-1))
		}
		s.scopes[id] = scope
	}
	for i := len(s.tabs) - 1; i >= 0; i-- {
		if s.tabs[i].kind == "trajectory" {
			s.closeTab(i)
		}
	}
}
