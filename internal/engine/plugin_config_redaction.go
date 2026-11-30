package engine

import "strings"

const pluginRedactionMarker = "[REDACTED]"

type configRedactionNode struct {
	next    map[byte]int
	failure int
	longest int
}

// newPluginConfigRedactor compiles an immutable byte Aho-Corasick matcher.
// Matching every overlapping credential before replacing prevents an earlier
// short match from exposing the rest of a later, longer credential. A longest
// suffix per state covers every shorter match ending at the same position.
func newPluginConfigRedactor(secrets []string) func(string) string {
	nodes := []configRedactionNode{{next: make(map[byte]int)}}
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		state := 0
		for i := range len(secret) {
			next := nodes[state].next[secret[i]]
			if next == 0 {
				next = len(nodes)
				nodes = append(nodes, configRedactionNode{next: make(map[byte]int)})
				nodes[state].next[secret[i]] = next
			}
			state = next
		}
		nodes[state].longest = max(nodes[state].longest, len(secret))
	}
	if len(nodes) == 1 {
		return func(text string) string { return text }
	}
	queue := make([]int, 0, len(nodes)-1)
	for _, child := range nodes[0].next {
		queue = append(queue, child)
	}
	for i := 0; i < len(queue); i++ {
		state := queue[i]
		for letter, child := range nodes[state].next {
			fallback := nodes[state].failure
			for fallback != 0 && nodes[fallback].next[letter] == 0 {
				fallback = nodes[fallback].failure
			}
			nodes[child].failure = nodes[fallback].next[letter]
			nodes[child].longest = max(nodes[child].longest, nodes[nodes[child].failure].longest)
			queue = append(queue, child)
		}
	}

	redactSegment := func(text string) string {
		type span struct{ start, end int }
		var covered []span
		state := 0
		for i := range len(text) {
			letter := text[i]
			for state != 0 && nodes[state].next[letter] == 0 {
				state = nodes[state].failure
			}
			state = nodes[state].next[letter]
			length := nodes[state].longest
			if length == 0 {
				continue
			}
			start, end := i+1-length, i+1
			// Ends arrive in order, but a later long match can reach behind
			// several earlier spans. Merge backwards before emitting any text.
			for len(covered) > 0 && covered[len(covered)-1].end >= start {
				start = min(start, covered[len(covered)-1].start)
				covered = covered[:len(covered)-1]
			}
			covered = append(covered, span{start, end})
		}
		if len(covered) == 0 {
			return text
		}
		size := len(text)
		for _, span := range covered {
			size += len(pluginRedactionMarker) - (span.end - span.start)
		}
		var result strings.Builder
		result.Grow(size)
		from := 0
		for _, span := range covered {
			result.WriteString(text[from:span.start])
			result.WriteString(pluginRedactionMarker)
			from = span.end
		}
		result.WriteString(text[from:])
		return result.String()
	}
	return func(text string) string {
		if !strings.Contains(text, pluginRedactionMarker) {
			return redactSegment(text)
		}
		parts := strings.Split(text, pluginRedactionMarker)
		changed := false
		for i, part := range parts {
			parts[i] = redactSegment(part)
			changed = changed || parts[i] != part
		}
		if !changed {
			return text
		}
		return strings.Join(parts, pluginRedactionMarker)
	}
}
