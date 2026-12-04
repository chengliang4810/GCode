package engine

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

type subagentModelIntent struct {
	target, route, effort string
	lasting               bool
}

var (
	chineseModelRequest = regexp.MustCompile(`^(?:请\s*)?(?:(?:这个|当前)?团队\s*(以后|之后|后续)\s*(?:都\s*)?)?(?:让|叫|派)\s*(.+?)\s*(?:这次|本次|以后|之后|后续)?\s*(?:改用|使用|走|选|用)\s*(.+)$`)
	englishModelRequest = regexp.MustCompile(`(?i)^(?:please\s+)?(?:(for this team from now on)[, ]+)?(?:have|let|ask|tell)\s+(.+?)\s+(?:(?:for this task|this time|from now on)\s+)?(?:to\s+)?(?:switch to|use|run on)\s+(.+)$`)
	englishModelFor     = regexp.MustCompile(`(?i)^(?:please\s+)?use\s+(.+?)\s+for\s+(.+)$`)
	modelRequestParts   = regexp.MustCompile(`[。；;!！]+`)
	effortPrefix        = regexp.MustCompile(`(?i)^(?:思考强度|思考档位|推理强度|推理档位|effort)?\s*[:：]?\s*[\x60]?(none|minimal|low|medium|high|xhigh|max)[\x60]?(?:\s*(?:档位|档|effort))?(?:[\s,，:：]|$)`)
	effortSuffix        = regexp.MustCompile(`(?i)^(?:\s*(?:模型|路由|model|route))?[\s,，:：]*(?:(?:思考强度|思考档位|推理强度|推理档位|effort)\s*[:：]?\s*)?[\x60]?(none|minimal|low|medium|high|xhigh|max)[\x60]?(?:\s*(?:档位|档|effort))?(?:[\s,，:：]|$)`)
	modelWord           = regexp.MustCompile(`^[\p{L}\p{N}_-]+(?:\.[\p{L}\p{N}_-]+)*`)
	modelNoun           = regexp.MustCompile(`(?i)^\s*(?:模型|路由|model\b|route\b)`)
	modelChoice         = regexp.MustCompile(`(?i)^[\s,，:：]*(?:或者|或|还是|任选|or\b|either\b)`)
)

// Read only an accepted human turn. The tool's arguments, skill bodies, file
// references, and queued agent results cannot grant a model override.
func parseSubagentModelIntents(source string, routes []contracts.VirtualRoute) []subagentModelIntent {
	var names []string
	for _, route := range routes {
		names = append(names, route.Name)
		if route.Alias != "" {
			names = append(names, route.Alias)
		}
	}
	slices.SortStableFunc(names, func(a, b string) int { return len(b) - len(a) })
	var intents []subagentModelIntent
	var fence byte
	var fenceLength int
	for _, raw := range strings.Split(source, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, ">") {
			continue
		}
		if line != "" && (line[0] == '`' || line[0] == '~') {
			length := len(line) - len(strings.TrimLeft(line, string(line[0])))
			if fence == 0 && length >= 3 {
				fence, fenceLength = line[0], length
				continue
			}
			if line[0] == fence && length >= fenceLength && strings.TrimSpace(line[length:]) == "" {
				fence, fenceLength = 0, 0
				continue
			}
		}
		if fence != 0 || strings.HasPrefix(raw, "    ") || strings.HasPrefix(raw, "\t") {
			continue
		}
		for _, clause := range modelRequestParts.Split(line, -1) {
			clause = strings.TrimSpace(clause)
			intent, operand := parseModelRequestClause(clause)
			if operand == "" || intent.target == "" {
				continue
			}
			intent.route, intent.effort = parseModelRequestOperand(operand, names)
			if intent.route != "" || intent.effort != "" {
				intents = append(intents, intent)
			}
		}
	}
	return intents
}

func parseModelRequestClause(clause string) (subagentModelIntent, string) {
	lower := strings.ToLower(clause)
	if strings.ContainsAny(clause, "?？") || strings.HasSuffix(clause, "吗") {
		return subagentModelIntent{}, ""
	}
	for _, excluded := range []string{"不要", "别让", "别用", "不使用", "而不是", "而非", "如果", "假设", "示例", "例子", "do not", "don't", "instead of", " rather than ", " if ", "example"} {
		if strings.Contains(lower, excluded) {
			return subagentModelIntent{}, ""
		}
	}
	var lasting bool
	var target, operand string
	if match := chineseModelRequest.FindStringSubmatch(clause); match != nil {
		target, operand = strings.TrimSpace(match[2]), match[3]
		lasting = match[1] != "" || strings.HasSuffix(target, "以后") || strings.HasSuffix(target, "后续")
		for _, suffix := range []string{"这次", "本次", "以后", "之后", "后续"} {
			target = strings.TrimSpace(strings.TrimSuffix(target, suffix))
		}
		lasting = lasting || strings.Contains(clause[:len(clause)-len(operand)], "以后") ||
			strings.Contains(clause[:len(clause)-len(operand)], "后续")
	} else if match := englishModelRequest.FindStringSubmatch(clause); match != nil {
		target, operand = match[2], match[3]
		lasting = match[1] != "" || strings.Contains(lower, "from now on")
	} else if match := englishModelFor.FindStringSubmatch(clause); match != nil {
		target, operand = match[2], match[1]
	}
	target = strings.Trim(strings.TrimSpace(target), "`\"'“”‘’「」")
	return subagentModelIntent{target: target, lasting: lasting}, strings.TrimSpace(operand)
}

func parseModelRequestOperand(operand string, names []string) (route, effort string) {
	if operand == "" || strings.ContainsAny(operand, "[]<>") {
		return "", ""
	}
	if match := effortPrefix.FindStringSubmatch(operand); match != nil {
		remaining := operand[len(match[0]):]
		if modelChoice.MatchString(remaining) {
			return "", ""
		}
		if !modelNoun.MatchString(remaining) {
			return "", model.EffortID(match[1])
		}
	}
	var rest string
	quoted := strings.HasPrefix(operand, "`")
	if quoted {
		var found bool
		route, rest, found = strings.Cut(operand[1:], "`")
		if !found {
			return "", ""
		}
	} else {
		for _, name := range names {
			if len(operand) >= len(name) && strings.EqualFold(operand[:len(name)], name) && modelNameBoundary(operand[len(name):]) {
				route, rest = name, operand[len(name):]
				break
			}
		}
		if route == "" {
			word := modelWord.FindString(operand)
			if word == "" || (!strings.EqualFold(word, "inherit") && !modelNoun.MatchString(operand[len(word):])) {
				return "", ""
			}
			route, rest = word, operand[len(word):]
		}
	}
	if route == "" || strings.ContainsAny(route, `/\:`) || strings.HasPrefix(strings.TrimSpace(rest), "/") {
		return "", ""
	}
	known := strings.EqualFold(route, "inherit") || slices.ContainsFunc(names, func(name string) bool {
		return strings.EqualFold(route, name)
	})
	tail := modelNoun.ReplaceAllString(rest, "")
	if modelChoice.MatchString(tail) {
		return "", ""
	}
	if match := effortSuffix.FindStringSubmatch(rest); match != nil {
		effort = model.EffortID(match[1])
		if modelChoice.MatchString(rest[len(match[0]):]) {
			return "", ""
		}
	}
	if !known && tail == rest && (!quoted || strings.TrimSpace(rest) != "" && effort == "") {
		return "", ""
	}
	return route, effort
}

func modelNameBoundary(rest string) bool {
	if rest == "" || strings.HasPrefix(rest, "模型") || strings.HasPrefix(rest, "路由") {
		return true
	}
	for _, ch := range rest {
		return unicode.IsSpace(ch) || strings.ContainsRune(",，:：", ch)
	}
	return true
}

func requestedSubagentIntent(intents []subagentModelIntent, names ...string) (subagentModelIntent, error) {
	var found subagentModelIntent
	for _, intent := range intents {
		if !slices.ContainsFunc(names, func(name string) bool { return strings.EqualFold(intent.target, name) }) {
			continue
		}
		if found.target != "" && (found.route != intent.route || found.effort != intent.effort || found.lasting != intent.lasting) {
			return subagentModelIntent{}, fmt.Errorf("ambiguous model request for %q; ask the user which route and effort to use", intent.target)
		}
		found = intent
	}
	return found, nil
}

func (run *activeRun) authorizedModelIntent(route, effort string, names ...string) (subagentModelIntent, error) {
	var intents []subagentModelIntent
	if run != nil {
		intents = run.modelIntents
	}
	intent, err := requestedSubagentIntent(intents, names...)
	if err != nil {
		return subagentModelIntent{}, err
	}
	if run != nil && run.usedModelIntents[intent] {
		intent = subagentModelIntent{}
	}
	if route != "" && !strings.EqualFold(strings.TrimSpace(route), intent.route) {
		if intent.route == "" || !sameAuthorizedRoute(run.routes, route, intent.route) {
			return subagentModelIntent{}, fmt.Errorf("route %q was not explicitly requested for this agent by the user", route)
		}
	}
	if effort != "" && model.EffortID(effort) != intent.effort {
		return subagentModelIntent{}, fmt.Errorf("effort %q was not explicitly requested for this agent by the user", effort)
	}
	return intent, nil
}

func sameAuthorizedRoute(routes []contracts.VirtualRoute, left, right string) bool {
	a, aOK := contracts.FindVirtualRoute(routes, left, true)
	b, bOK := contracts.FindVirtualRoute(routes, right, true)
	return aOK && bOK && a.ID == b.ID
}

func (run *activeRun) consumeModelIntent(intent subagentModelIntent) {
	if run == nil || intent.target == "" {
		return
	}
	if run.usedModelIntents == nil {
		run.usedModelIntents = make(map[subagentModelIntent]bool)
	}
	run.usedModelIntents[intent] = true
}

func (intent subagentModelIntent) selection(routes []contracts.VirtualRoute) contracts.ModelSelection {
	selection := contracts.ModelSelection{Reasoning: intent.effort}
	switch {
	case intent.route == "":
	case strings.EqualFold(intent.route, "inherit"):
		selection.ModelID = "inherit"
	default:
		if route, ok := contracts.FindVirtualRoute(routes, intent.route, true); ok {
			selection.ModelID = route.ModelKey()
		} else {
			// A missing public name must not resolve to the private key of a route
			// that was previously renamed.
			selection.ModelID = intent.route
		}
	}
	return selection
}

func overlaySubagentModel(base, override contracts.ModelSelection) contracts.ModelSelection {
	if override.ModelID != "" {
		return override
	}
	if override.Reasoning != "" {
		base.Reasoning = override.Reasoning
	}
	return base
}
