package engine

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

type routeTarget struct {
	provider model.Provider
	model    model.Model
	effort   string
	weight   int
}

func (t routeTarget) key() string { return t.provider.ID + "/" + t.model.ID }

type modelRoute struct {
	definition contracts.VirtualRoute
	targets    []routeTarget
	parent     *routeTarget
	current    routeTarget
	chosen     bool
}

func concreteTarget(providers []model.Provider, key, reasoning string) (routeTarget, error) {
	p, m, err := resolveConfiguredModel(providers, key)
	if err != nil {
		return routeTarget{}, err
	}
	effort, err := m.ResolveEffort(reasoning)
	return routeTarget{provider: p, model: m, effort: effort}, err
}

// Resolve against the configuration accepted for this task. Parent fallback is
// an already resolved physical target and therefore cannot recurse into a route.
func resolveRoute(routes []contracts.VirtualRoute, providers []model.Provider, key, effort string, parent *routeTarget) (*modelRoute, error) {
	plan := &modelRoute{parent: parent}
	for _, r := range routes {
		if r.ModelKey() != key {
			continue
		}
		plan.definition = r
		if err := r.Validate(); err != nil {
			if parent == nil {
				return nil, fmt.Errorf("virtual route %q: %w", r.Name, err)
			}
			break
		}
		for _, member := range r.Members {
			if r.Strategy == contracts.RouteManual && member.ModelID != r.ManualModelID {
				continue
			}
			t, err := concreteTarget(providers, member.ModelID, effort)
			if err != nil || t.provider.Validate() != nil {
				continue
			}
			t.weight = max(1, member.Weight)
			plan.targets = append(plan.targets, t)
		}
		break
	}
	switch {
	case len(plan.targets) > 0:
		plan.current = plan.targets[0]
		// Budget the first fit request against the largest available member.
		if plan.definition.Strategy == contracts.RouteFit {
			for _, t := range plan.targets {
				if t.model.ContextWindow > plan.current.model.ContextWindow {
					plan.current = t
				}
			}
		}
	case parent != nil:
		plan.current = *parent
	case plan.definition.ID == "":
		return nil, fmt.Errorf("virtual route %q no longer exists", key)
	default:
		return nil, fmt.Errorf("virtual route %q has no available member", plan.definition.Name)
	}
	return plan, nil
}

func (e *Engine) parentTargetLocked(parentID string) *routeTarget {
	if parentID == "" {
		return nil
	}
	if run := e.runs[parentID]; run != nil {
		if run.route != nil {
			t := run.route.current
			return &t
		}
		t, err := concreteTarget(run.providers, run.selection.ModelID, run.selection.Reasoning)
		if err == nil {
			return &t
		}
	}
	i := e.sessionIndex(parentID)
	if i < 0 {
		return nil
	}
	parent := e.state.Sessions[i]
	if !contracts.IsVirtualModel(parent.ModelID) {
		t, err := concreteTarget(e.providers, parent.ModelID, parent.ReasoningLevel)
		if err == nil {
			return &t
		}
		return nil
	}
	if accepted, ok := e.taskModels[parentID]; ok && accepted.selection.ModelID == parent.ModelID && accepted.route != nil && accepted.route.chosen {
		member := accepted.route.current
		return &member
	}
	plan, _ := resolveRoute(e.state.VirtualRoutes, e.providers, parent.ModelID, parent.ReasoningLevel, nil)
	// An idle team leader may already have completed its turn.
	for _, msg := range slices.Backward(e.state.Messages[parentID]) {
		if msg.Role != "assistant" {
			continue
		}
		if plan == nil {
			t, err := concreteTarget(e.providers, msg.ModelID, parent.ReasoningLevel)
			if err == nil {
				return &t
			}
			break
		}
		for _, t := range plan.targets {
			if t.key() == msg.ModelID {
				return &t
			}
		}
		break
	}
	if plan == nil {
		return nil
	}
	return &plan.current
}

type routeRotation struct {
	next   uint64
	credit map[string]int
}

func (e *Engine) routeRotationLocked(id string) *routeRotation {
	if e.routeRotation == nil {
		e.routeRotation = make(map[string]*routeRotation)
	}
	state := e.routeRotation[id]
	if state == nil {
		state = &routeRotation{credit: make(map[string]int)}
		e.routeRotation[id] = state
	}
	return state
}

func (e *Engine) rotateRouteLocked(plan *modelRoute, choices []routeTarget) int {
	state := e.routeRotationLocked(plan.definition.ID)
	if plan.definition.Strategy == contracts.RouteRotate {
		index := int(state.next % uint64(len(choices)))
		state.next++
		return index
	}
	total, best := 0, 0
	for i, t := range choices {
		total += t.weight
		state.credit[t.key()] += t.weight
		if state.credit[t.key()] > state.credit[choices[best].key()] {
			best = i
		}
	}
	state.credit[choices[best].key()] -= total
	return best
}

func (e *Engine) routeAttemptsLocked(plan *modelRoute, request model.Request) []routeTarget {
	choices := slices.Clone(plan.targets)
	switch plan.definition.Strategy {
	case contracts.RouteRotate, contracts.RouteWeight:
		if !plan.chosen && len(choices) > 0 {
			first := e.rotateRouteLocked(plan, choices)
			choices = append(slices.Clone(choices[first:]), choices[:first]...)
		}
	case contracts.RouteFit:
		tokens := agent.EstimateContextTokens(request)
		choices = slices.DeleteFunc(choices, func(t routeTarget) bool {
			w := t.model.ContextWindow
			output := t.model.RequestOutputLimit(t.provider.Protocol, false)
			if request.AutomaticSummary {
				output = model.AutomaticSummaryOutputLimit(w, t.model.MaxOutput)
			}
			return w > 0 && tokens+output > w
		})
		slices.SortStableFunc(choices, func(a, b routeTarget) int {
			if a.model.ContextWindow == b.model.ContextWindow {
				return 0
			}
			if a.model.ContextWindow == 0 {
				return 1
			}
			if b.model.ContextWindow == 0 {
				return -1
			}
			return cmp.Compare(a.model.ContextWindow, b.model.ContextWindow)
		})
	case contracts.RouteFast:
		e.orderBySpeedLocked(plan, choices, time.Now())
	}
	if plan.chosen && plan.definition.Strategy != contracts.RouteFit && plan.definition.Strategy != contracts.RouteFast {
		for i, t := range choices {
			if t.key() == plan.current.key() {
				copy(choices[1:i+1], choices[:i])
				choices[0] = t
				break
			}
		}
	}
	if p := plan.parent; p != nil {
		i := slices.IndexFunc(choices, func(t routeTarget) bool { return t.key() == p.key() && t.effort == p.effort })
		if i < 0 {
			if plan.chosen && plan.current.key() == p.key() && plan.current.effort == p.effort {
				choices = append([]routeTarget{*p}, choices...)
			} else {
				choices = append(choices, *p)
			}
		}
	}
	return choices
}

type routeSpeedSample struct {
	score                time.Duration
	measured, retryAfter time.Time
}

// Rank recent observations by first-token latency plus projected decode time.
// Every fifth request can sample a stale or unmeasured member. A failed member
// remains a last resort until its cooldown elapses.
func (e *Engine) orderBySpeedLocked(plan *modelRoute, choices []routeTarget, now time.Time) {
	state := e.routeRotationLocked(plan.definition.ID)
	probe := state.next%5 == 4
	state.next++
	const freshFor = 15 * time.Minute
	rank := func(t routeTarget) (int, time.Duration) {
		s := e.routeSpeed[t.key()]
		if now.Before(s.retryAfter) {
			return 3, 0
		}
		if s.measured.IsZero() || now.Sub(s.measured) > freshFor {
			if probe {
				return 0, 0
			}
			return 2, 0
		}
		return 1, s.score
	}
	var fastest time.Duration
	for _, t := range choices {
		if r, score := rank(t); r == 1 && (fastest == 0 || score < fastest) {
			fastest = score
		}
	}
	slices.SortStableFunc(choices, func(a, b routeTarget) int {
		ar, as := rank(a)
		br, bs := rank(b)
		if ar != br {
			return cmp.Compare(ar, br)
		}
		if ar == 1 && max(as, bs) <= fastest+fastest/10 {
			return 0
		}
		return cmp.Compare(as, bs)
	})
}

func (e *Engine) rememberRouteFailureLocked(t routeTarget) {
	if e.routeSpeed == nil {
		e.routeSpeed = make(map[string]routeSpeedSample)
	}
	s := e.routeSpeed[t.key()]
	s.retryAfter = time.Now().Add(30 * time.Second)
	e.routeSpeed[t.key()] = s
}

func (e *Engine) recordRouteSpeedLocked(t routeTarget, result model.Result) {
	if !result.FirstTokenObserved {
		return
	}
	// Estimate latency for a short reply from observed time to first token and decode rate.
	score := result.FirstTokenLatency
	if result.Usage.Output > 0 {
		score += result.DecodeDuration / time.Duration(result.Usage.Output) * 64
	}
	if e.routeSpeed == nil {
		e.routeSpeed = make(map[string]routeSpeedSample)
	}
	if prior := e.routeSpeed[t.key()].score; prior > 0 {
		score = prior + (score-prior)/4
	}
	e.routeSpeed[t.key()] = routeSpeedSample{score: max(time.Nanosecond, score), measured: time.Now()}
}

func (e *Engine) selectRunModelLocked(s contracts.Session, providers []model.Provider, routes []contracts.VirtualRoute) (*modelRoute, routeTarget, error) {
	if !contracts.IsVirtualModel(s.ModelID) {
		t, err := concreteTarget(providers, s.ModelID, s.ReasoningLevel)
		return nil, t, err
	}
	var parent *routeTarget
	if s.SubagentType != "" {
		parent = e.parentTargetLocked(s.ParentSessionID)
	}
	plan, err := resolveRoute(routes, providers, s.ModelID, s.ReasoningLevel, parent)
	if err != nil {
		return nil, routeTarget{}, err
	}
	return plan, plan.current, nil
}

var errRouteContext = errors.New("no virtual route member has enough context for this request")
