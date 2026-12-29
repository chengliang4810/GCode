package mathrender

import (
	"errors"
	"strings"
)

// In bussproofs a conclusion consumes the last N premises. Keep all content
// in TeX so embedded math, font selection, and sizing use the same layout.
var proofArity = map[string]int{
	"AxiomC": 0, "AXC": 0, "Axiom": 0,
	"UnaryInfC": 1, "UIC": 1, "UnaryInf": 1,
	"BinaryInfC": 2, "BIC": 2, "BinaryInf": 2,
	"TrinaryInfC": 3, "TIC": 3, "TrinaryInf": 3,
	"QuaternaryInfC": 4, "QuaternaryInf": 4,
	"QuinaryInfC": 5, "QuinaryInf": 5,
}

func proofTrees(src string) (string, error) {
	var out strings.Builder
	for {
		before, rest, start := strings.Cut(src, `\begin{prooftree}`)
		out.WriteString(before)
		if !start {
			return out.String(), nil
		}
		body, tail, ok := strings.Cut(rest, `\end{prooftree}`)
		if !ok {
			return "", errors.New("unclosed proof tree")
		}
		tree, err := proofTree(body)
		if err != nil {
			return "", err
		}
		out.WriteString(tree)
		src = tail
	}
}

func proofTree(body string) (string, error) {
	type style struct {
		rule string
		top  bool
	}
	defaults := style{rule: `\hline `}
	current := defaults
	var stack []string
	var left, right string
	for {
		body = strings.TrimSpace(body)
		if body == "" {
			break
		}
		name := controlWord(body)
		if name == "" {
			return "", errors.New("expected proof command")
		}
		body = strings.TrimSpace(body[len(name)+1:])
		cmd, always := strings.CutPrefix(name, "always")
		switch cmd {
		case "singleLine", "solidLine", "SingleLine", "SolidLine", "dashedLine", "DashedLine", "noLine", "NoLine":
			current.rule = `\hline `
			if strings.EqualFold(cmd, "dashedLine") {
				current.rule = `\hdashline `
			}
			if strings.EqualFold(cmd, "noLine") {
				current.rule = ""
			}
			if always {
				defaults.rule = current.rule
			}
			continue
		case "rootAtTop", "RootAtTop", "rootAtBottom", "RootAtBottom":
			current.top = strings.HasSuffix(cmd, "Top")
			if always {
				defaults.top = current.top
			}
			continue
		}
		if len(body) == 0 || (body[0] != '{' && body[0] != '$') {
			return "", errors.New("missing proof argument")
		}
		end := byte('}')
		if body[0] == '$' {
			end = '$'
		}
		n := cellSeparator(body[1:], end) + 1
		if n >= len(body) || body[n] != end {
			return "", errors.New("unclosed proof argument")
		}
		arg := strings.ReplaceAll(body[1:n], `\fCenter`, "")
		if end == '}' {
			arg = `\text{` + arg + "}"
		}
		body = body[n+1:]
		switch name {
		case "LeftLabel", "LL":
			left = `{\scriptstyle ` + arg + `}\;`
			continue
		case "RightLabel", "RL":
			right = `\;{\scriptstyle ` + arg + "}"
			continue
		}
		count, ok := proofArity[name]
		if !ok || count > len(stack) {
			return "", errors.New("invalid proof inference")
		}
		if count == 0 {
			stack = append(stack, arg)
			continue
		}
		at := len(stack) - count
		premises := strings.Join(stack[at:], `\quad `)
		if current.top {
			arg, premises = premises, arg
		}
		next := left + `\begin{array}{c}` + premises + `\\` + current.rule + arg + `\end{array}` + right
		if len(next) > limits.MaxSourceBytes {
			return "", errors.New("proof tree exceeds layout limits")
		}
		stack = append(stack[:at], next)
		left, right, current = "", "", defaults
	}
	if len(stack) != 1 || left != "" || right != "" {
		return "", errors.New("incomplete proof tree")
	}
	return stack[0], nil
}
