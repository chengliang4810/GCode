package engine

import (
	"crypto/sha256"
	"strings"

	"gcode/internal/agent"
)

const goalBlockLimit = 3

type goalBlockState struct {
	item        string
	blocker     agent.TodoBlocker
	consecutive int
	handoffs    int
	seen        map[[sha256.Size]byte]struct{}
}

func (s *goalBlockState) resetAttempts() {
	s.item, s.blocker = "", ""
	s.consecutive, s.handoffs = 0, 0
}

func (s *goalBlockState) observeTool(event agent.Event) {
	output := strings.TrimSpace(event.Output)
	if event.Error || output == "" {
		return
	}
	switch event.Call.Name {
	case "TodoWrite", "goal_read", "ContextStatus", "CompressContext", "SearchContext", "DecompressContext":
		return
	}
	// Compare successful evidence by tool and output so fresh call IDs and
	// repeated reads of the same state cannot extend the retry limit.
	key := sha256.Sum256([]byte(event.Call.Name + "\x00" + output))
	if _, ok := s.seen[key]; ok {
		return
	}
	if s.seen == nil {
		s.seen = make(map[[sha256.Size]byte]struct{})
	}
	s.seen[key] = struct{}{}
	s.resetAttempts()
}

// Called once at the worker's idle boundary, after the final tool results
// have settled. Multiple TodoWrite calls in one round give one observation.
func (s *goalBlockState) shouldPause(todos *agent.TodoUpdate, next string) bool {
	for _, item := range todos.Todos {
		if item.Status == agent.TodoCompleted && item.Text == s.item && item.Text != next {
			s.resetAttempts()
			break
		}
	}
	resolution := todos.Resolution
	if resolution == nil {
		s.item, s.blocker, s.consecutive = "", "", 0
		return false
	}
	if resolution.Kind != "blocked" || resolution.Blocker == agent.TodoBlockerUserInput ||
		resolution.Blocker == agent.TodoBlockerExternal {
		return true
	}
	if s.item != next || s.blocker != resolution.Blocker {
		s.item, s.blocker, s.consecutive = next, resolution.Blocker, 0
	}
	s.consecutive++
	if s.consecutive >= goalBlockLimit || s.handoffs >= agent.TodoClosureLimit {
		return true
	}
	s.handoffs++
	return false
}
