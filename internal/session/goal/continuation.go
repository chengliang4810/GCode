package goal

import (
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

type Scope struct {
	SessionID string
	ID        string
}

type Continuation struct {
	revision                uint64
	objective               string
	budgetSeen              bool
	automatic               bool
	activity                bool
	succeeded, unavailable  bool
	emptyTurns, failedTurns int
}

func (c *Continuation) Accept(g *contracts.SessionGoal) {
	*c = Continuation{revision: g.Revision, objective: g.Objective}
}

func (c *Continuation) Current(g *contracts.SessionGoal) bool {
	return c.revision == g.Revision || g.Status == contracts.GoalBudgetLimited && c.objective == g.Objective
}

func (c *Continuation) Admit(g *contracts.SessionGoal) string {
	updated := c.revision != 0 && c.objective != g.Objective
	if c.revision != g.Revision {
		c.Accept(g)
	}
	c.budgetSeen = g.Status == contracts.GoalBudgetLimited
	text := Instructions(g)
	if updated && g.Running() {
		return "The user updated the objective. Follow the revised goal and recheck its completion criteria.\n" + text
	}
	return text
}

func (c *Continuation) Record(message model.Message) {
	if message.UserInput || len(message.InputIDs) > 0 {
		c.automatic = false
		c.emptyTurns = 0
		c.failedTurns = 0
		c.activity = true
		return
	}
	if message.Role == "assistant" && (len(message.Calls) > 0 || len(message.Images) > 0 || strings.TrimSpace(message.Text) != "" || strings.TrimSpace(message.Reasoning) != "") {
		c.activity = true
	}
}

func (c *Continuation) Tool(success, unavailable bool) {
	c.activity = true
	c.succeeded = c.succeeded || success
	c.unavailable = c.unavailable || unavailable
}

func (c *Continuation) Next(g *contracts.SessionGoal, busy bool, now time.Time) []model.Message {
	if g.Status == contracts.GoalBudgetLimited && !c.budgetSeen {
		return []model.Message{{Role: "user", Text: "The active goal reached its budget. Summarize progress and remaining work."}}
	}
	if !g.Running() || busy {
		return nil
	}
	if c.automatic && !c.activity {
		c.emptyTurns++
	} else {
		c.emptyTurns = 0
	}
	if c.succeeded {
		c.failedTurns = 0
	} else if c.unavailable {
		c.failedTurns++
	}
	if c.revision == g.Revision {
		switch {
		case c.emptyTurns >= 3:
			SetStatus(g, contracts.GoalBlocked, "The model returned three empty replies while continuing this goal.", now)
			return nil
		case c.failedTurns >= 3:
			SetStatus(g, contracts.GoalBlocked, "The shell could not start for three consecutive turns.", now)
			return nil
		}
	}
	c.automatic = true
	c.activity, c.succeeded, c.unavailable = false, false, false
	return []model.Message{{Role: "user", Text: "Continue the active goal from the existing work. Verify the result and update the goal when complete."}}
}
