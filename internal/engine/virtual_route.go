package engine

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

// routeTarget is always a concrete provider/model pair. A virtual route is
// resolved before a request is sent and never reaches a model adapter.
type routeTarget struct {
	provider       model.Provider
	model          model.Model
	effort         string
	fallback       bool
	fallbackReason string
}

func (t routeTarget) key() string { return t.provider.ID + "/" + t.model.ID }

type modelRoute struct {
	definition      contracts.VirtualRoute
	requestedModel  string
	requestedEffort string
	targets         []routeTarget
	parent          *routeTarget
	current         routeTarget
	chosen          bool
	// reason is a user-facing explanation for an effort adjustment or parent
	// fallback. It is consumed by the subagent model-decision recorder.
	reason string
}

const (
	routeReasonEffortAdjusted = "The route used a shared reasoning level because its members do not all support the requested level."
	routeReasonEmpty          = "The requested route is empty. Using the parent model and reasoning level."
	routeReasonUnavailable    = "The requested route has no available models. Using the parent model and reasoning level."
	routeReasonEffortFallback = "The route has no compatible shared reasoning level. Using the parent model and reasoning level."
	routeReasonMembersFailed  = "Every model in the route failed. Using the parent model and reasoning level."
	routeReasonMissing        = "The requested route does not exist. Using the parent model and reasoning level."
)

func concreteTarget(providers []model.Provider, key, reasoning string) (routeTarget, error) {
	p, selected, err := resolveConfiguredModel(providers, key)
	if err != nil {
		return routeTarget{}, err
	}
	effort, err := selected.ResolveEffort(reasoning)
	return routeTarget{provider: p, model: selected, effort: effort}, err
}

func reasoningIntersection(levelSets [][]string) []string {
	if len(levelSets) == 0 {
		return []string{}
	}
	counts := make(map[string]int)
	for _, levels := range levelSets {
		seen := make(map[string]bool, len(levels))
		for _, level := range levels {
			level = model.EffortID(level)
			if level == "" || seen[level] {
				continue
			}
			seen[level] = true
			counts[level]++
		}
	}
	ordered := []string{"minimal", "low", "medium", "high", "xhigh", "max", "none"}
	result := make([]string, 0, len(ordered))
	for _, level := range ordered {
		if counts[level] == len(levelSets) {
			result = append(result, level)
		}
	}
	return result
}

// commonRouteEfforts is consumed by the subagent tool schema and by route
// resolution. It only includes capabilities shared by currently usable
// members, in canonical order; it never invents a provider default.
func commonRouteEfforts(route contracts.VirtualRoute, providers []model.Provider) []string {
	levelSets := make([][]string, 0, len(route.Members))
	for _, member := range route.Members {
		_, selected, err := resolveConfiguredModel(providers, member.ModelID)
		if err != nil {
			continue
		}
		levelSets = append(levelSets, selected.ReasoningLevels)
	}
	return reasoningIntersection(levelSets)
}

func routeReasonForTarget(plan *modelRoute, target routeTarget) string {
	if target.fallbackReason != "" {
		return target.fallbackReason
	}
	return plan.reason
}

// resolveRoute freezes the ordered route and the common effort at task
// admission. A route alias is resolved to the same stable internal ID as its
// canonical name. Members that are currently disabled or unavailable are
// omitted; the child can still use the parent fallback.
func resolveRoute(routes []contracts.VirtualRoute, providers []model.Provider, key, effort string, parent *routeTarget) (*modelRoute, error) {
	definition, found := contracts.FindVirtualRoute(routes, key, true)
	if !found {
		if parent != nil {
			plan := &modelRoute{
				requestedModel:  key,
				requestedEffort: model.EffortID(effort),
				parent:          parent,
				current:         *parent,
				reason:          routeReasonMissing,
			}
			return plan, nil
		}
		return nil, fmt.Errorf("virtual route %q no longer exists", key)
	}
	plan := &modelRoute{
		definition:      definition,
		requestedModel:  key,
		requestedEffort: model.EffortID(effort),
		parent:          parent,
	}
	available := make([]routeTarget, 0, len(definition.Members))
	levelSets := make([][]string, 0, len(definition.Members))
	for _, member := range definition.Members {
		provider, selected, err := resolveConfiguredModel(providers, member.ModelID)
		if err != nil {
			continue
		}
		available = append(available, routeTarget{provider: provider, model: selected})
		levelSets = append(levelSets, selected.ReasoningLevels)
	}
	if len(available) == 0 {
		if parent == nil {
			if len(definition.Members) == 0 {
				return nil, fmt.Errorf("virtual route %q is empty", definition.Name)
			}
			return nil, fmt.Errorf("virtual route %q has no available member", definition.Name)
		}
		plan.current = *parent
		if len(definition.Members) == 0 {
			plan.reason = routeReasonEmpty
		} else {
			plan.reason = routeReasonUnavailable
		}
		return plan, nil
	}

	common := reasoningIntersection(levelSets)
	requested := model.EffortID(effort)
	selectedEffort, matched := contracts.MatchReasoningLevel(common, requested)
	explicitEffort := strings.TrimSpace(requested) != ""
	if explicitEffort && !matched {
		if parent == nil {
			return nil, fmt.Errorf("virtual route %q cannot satisfy reasoning effort %q", definition.Name, requested)
		}
		plan.current = *parent
		plan.reason = routeReasonEffortFallback
		return plan, nil
	}
	if explicitEffort && selectedEffort != requested {
		plan.reason = routeReasonEffortAdjusted
	}
	if !explicitEffort && !matched {
		// No positive common effort exists. This is still a valid route: omit
		// the effort field for every member instead of choosing none or each
		// member's private default.
		selectedEffort = ""
	}
	for i := range available {
		available[i].effort = selectedEffort
	}
	plan.targets = available
	plan.current = available[0]
	return plan, nil
}

func (e *Engine) parentTargetLocked(parentID string) *routeTarget {
	if parentID == "" {
		return nil
	}
	if run := e.runs[parentID]; run != nil {
		if run.route != nil {
			target := run.route.current
			return &target
		}
		target, err := concreteTarget(run.providers, run.selection.ModelID, run.selection.Reasoning)
		if err == nil {
			return &target
		}
	}
	index := e.sessionIndex(parentID)
	if index < 0 {
		return nil
	}
	parent := e.state.Sessions[index]
	accepted, acceptedOK := e.taskModels[parentID]
	if acceptedOK && accepted.route != nil && accepted.route.chosen {
		target := accepted.route.current
		return &target
	}
	if target := e.recordedParentTargetLocked(parent, accepted, acceptedOK); target != nil {
		return target
	}
	if route, ok := contracts.FindVirtualRoute(e.state.VirtualRoutes, parent.ModelID, true); !ok {
		target, err := concreteTarget(e.providers, parent.ModelID, parent.ReasoningLevel)
		if err == nil {
			return &target
		}
		return nil
	} else {
		plan, err := resolveRoute(e.state.VirtualRoutes, e.providers, route.ModelKey(), parent.ReasoningLevel, nil)
		if err == nil {
			target := plan.current
			return &target
		}
	}
	return nil
}

// recordedParentTargetLocked recovers the concrete model that actually served
// the parent conversation. The route definition may have been edited or
// deleted after a team task was accepted, so selecting the route again here
// would silently choose a different member. An accepted route carries the
// actual effort; for older durable messages the session effort is the only
// available effort source.
func (e *Engine) recordedParentTargetLocked(parent contracts.Session, accepted taskModel, acceptedOK bool) *routeTarget {
	providers := e.providers
	if acceptedOK && len(accepted.providers) > 0 {
		providers = accepted.providers
	}
	for _, message := range slices.Backward(e.state.Messages[parent.ID]) {
		if message.Role != "assistant" || strings.TrimSpace(message.ModelID) == "" || contracts.IsVirtualModel(message.ModelID) {
			continue
		}
		effort := model.EffortID(parent.ReasoningLevel)
		effortKnown := false
		if acceptedOK && accepted.route != nil {
			if accepted.route.current.key() == message.ModelID {
				effort, effortKnown = accepted.route.current.effort, true
			} else {
				for _, candidate := range accepted.route.targets {
					if candidate.key() == message.ModelID {
						effort, effortKnown = candidate.effort, true
						break
					}
				}
			}
		}
		target, err := concreteTarget(providers, message.ModelID, effort)
		if err == nil {
			return &target
		}
		// A durable transcript does not always carry the effective effort. If
		// the saved session effort is stale after a settings edit, retain the
		// recorded concrete model and use its configured default instead of
		// letting route resolution pick a new model.
		if !effortKnown && effort != "" {
			target, err = concreteTarget(providers, message.ModelID, "")
			if err == nil {
				return &target
			}
		}
	}
	return nil
}

// routeAttemptsLocked preserves the member order for every request. A
// successful member stays first for the remainder of the accepted task, while
// later members remain ordered failover candidates. The parent fallback is
// appended only after all route members.
func (e *Engine) routeAttemptsLocked(plan *modelRoute, _ model.Request) []routeTarget {
	if plan.chosen && plan.parent != nil && plan.current.key() == plan.parent.key() &&
		plan.current.effort == plan.parent.effort {
		parent := *plan.parent
		parent.fallback = true
		parent.fallbackReason = routeReasonForTarget(plan, plan.current)
		return []routeTarget{parent}
	}
	choices := slices.Clone(plan.targets)
	if plan.chosen && len(choices) > 1 {
		if index := slices.IndexFunc(choices, func(target routeTarget) bool {
			return target.key() == plan.current.key() && target.effort == plan.current.effort
		}); index > 0 {
			current := choices[index]
			copy(choices[1:index+1], choices[:index])
			choices[0] = current
		}
	}
	if plan.parent == nil {
		return choices
	}
	parent := *plan.parent
	if len(choices) == 0 {
		parent.fallback = true
		if plan.reason == "" {
			plan.reason = routeReasonUnavailable
		}
		parent.fallbackReason = plan.reason
		return []routeTarget{parent}
	}
	if slices.ContainsFunc(choices, func(target routeTarget) bool {
		return target.key() == parent.key() && target.effort == parent.effort
	}) {
		return choices
	}
	parent.fallback = true
	parent.fallbackReason = routeReasonMembersFailed
	choices = append(choices, parent)
	return choices
}

func (e *Engine) selectRunModelLocked(s contracts.Session, providers []model.Provider, routes []contracts.VirtualRoute) (*modelRoute, routeTarget, error) {
	definition, isRoute := contracts.FindVirtualRoute(routes, s.ModelID, true)
	if !isRoute && !contracts.IsVirtualModel(s.ModelID) {
		target, err := concreteTarget(providers, s.ModelID, s.ReasoningLevel)
		return nil, target, err
	}
	var parent *routeTarget
	if s.SubagentType != "" {
		parent = e.parentTargetLocked(s.ParentSessionID)
	}
	lookup := s.ModelID
	if isRoute {
		lookup = definition.ModelKey()
	}
	plan, err := resolveRoute(routes, providers, lookup, s.ReasoningLevel, parent)
	if err != nil {
		return nil, routeTarget{}, err
	}
	plan.requestedModel = s.ModelID
	return plan, plan.current, nil
}

var errRouteContext = errors.New("virtual route has no usable model")
