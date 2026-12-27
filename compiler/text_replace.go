package compiler

import (
	"fmt"
	"math/bits"
	"strings"

	"github.com/nutria-lang/nutriac/token"
)

const textReplaceRuleLimit = 64

type textReplacementRule struct {
	search, replacement string
	noop                bool
}

// A bit per rule preserves priority and lets Replace skip rules whose first
// byte cannot match. The compiled table owns its strings and is immutable.
type textReplacer struct {
	rules     []textReplacementRule
	start     [256]uint64
	ruleBytes int
}

// Keep error construction out of successful native call sites.
//
//go:noinline
func failTextReplace(at token.Pos, message string) {
	panic(&token.Diagnostic{At: at, Code: token.InvalidTextReplace, Message: message})
}

func newTextReplacer(op string, recoverable bool) builtin {
	return func(m *machine, at token.Pos, args []any) any {
		if len(args) != 1 {
			failTextReplace(at, op+": expected one List of [search, replacement] pairs")
		}
		rows, ok := args[0].(*list)
		if !ok {
			failTextReplace(at, op+": expected a List of [search, replacement] pairs")
		}
		if rows.length() > textReplaceRuleLimit {
			failTextReplace(at, op+": more than 64 rules")
		}
		var rules [textReplaceRuleLimit]textReplacementRule
		size := 0
		for i := 0; i < rows.length(); i++ {
			row := rows.item(i)
			pair, ok := row.(*list)
			if !ok || pair.length() != 2 {
				failTextReplace(at, fmt.Sprintf("%s: rule %d must be a two-item List", op, i))
			}
			search, sok := pair.item(int(0)).(string)
			replacement, rok := pair.item(int(1)).(string)
			if !sok || !rok {
				failTextReplace(at, fmt.Sprintf("%s: rule %d must contain two Strings", op, i))
			}
			if len(search) > sourceLimit-size || len(replacement) > sourceLimit-size-len(search) {
				failTextReplace(at, op+": combined rule text exceeds 1 MiB")
			}
			size += len(search) + len(replacement)
			rules[i] = textReplacementRule{search: search, replacement: replacement}
		}
		m.charge(at, 1+rows.length()+3*((size+15)/16))
		bad := func(message string) inputResult {
			if !recoverable {
				failTextReplace(at, message)
			}
			return inputResult{failure: &inputFailure{code: "invalid_rule", message: message}}
		}
		seen := make(map[string]int, rows.length())
		for i, rule := range rules[:rows.length()] {
			if rule.search == "" {
				return bad(fmt.Sprintf("%s: rule %d has an empty search String", op, i))
			}
			if first, exists := seen[rule.search]; exists {
				return bad(fmt.Sprintf("%s: rule %d duplicates the search String in rule %d", op, i, first))
			}
			seen[rule.search] = i
		}
		out := &textReplacer{rules: make([]textReplacementRule, rows.length()), ruleBytes: size}
		for i, rule := range rules[:rows.length()] {
			out.start[rule.search[0]] |= uint64(1) << uint(i)
			// Do not keep a larger String alive if the rule is a slice of it.
			out.rules[i] = textReplacementRule{strings.Clone(rule.search), strings.Clone(rule.replacement), rule.search == rule.replacement}
		}
		if recoverable {
			return inputResult{value: out}
		}
		return out
	}
}

func (m *machine) replaceText(at token.Pos, args []any) any {
	if len(args) != 2 {
		failTextReplace(at, "text.Replace: expected a replacer and a String")
	}
	r, rok := args[0].(*textReplacer)
	s, sok := args[1].(string)
	if !rok || !sok {
		failTextReplace(at, "text.Replace: expected a replacer and a String")
	}
	return r.replace(m, at, s)
}

func (r *textReplacer) replace(m *machine, at token.Pos, s string) string {
	if len(s) > sourceLimit {
		failTextReplace(at, "text.Replace: input exceeds 1 MiB")
	}
	m.charge(at, 1)
	if len(s) == 0 || len(r.rules) == 0 {
		return s
	}
	m.charge(at, (len(s)+15)/16)
	var b strings.Builder
	last, probe := 0, 0
	changed := false

	write := func(a, replacement string) {
		amount := len(a) + len(replacement)
		size := b.Len() + amount
		if size > sourceLimit {
			failTextReplace(at, "text.Replace: output exceeds 1 MiB")
		}
		m.charge(at, (size+15)/16-(b.Len()+15)/16)
		if size > b.Cap() {
			// Grow a fresh builder so doubling is under our control. No
			// allocation on a miss, and no final buffer-to-string copy.
			capacity := max(size, max(len(s), min(sourceLimit, 2*b.Cap())))
			m.charge(at, (b.Len()+15)/16)
			prefix := b.String()
			b = strings.Builder{}
			b.Grow(capacity)
			b.WriteString(prefix)
		}
		b.WriteString(a)
		b.WriteString(replacement)
	}

	for i := 0; i < len(s); {
		next := i + 1
		for candidates := r.start[s[i]]; candidates != 0; candidates &= candidates - 1 {
			rule := r.rules[bits.TrailingZeros64(candidates)]
			end := i + len(rule.search)
			probe++
			if end <= len(s) {
				probe += len(rule.search) - 1
			}
			// Bound repeated near-misses on long or overlapping patterns.
			// Reserve work before each large comparison; batch short probes.
			if probe >= 256 {
				m.charge(at, probe/16)
				probe %= 16
			}
			if end > len(s) || s[i+1:end] != rule.search[1:] {
				continue
			}
			if !rule.noop {
				write(s[last:i], rule.replacement)
				last, changed = end, true
			}
			next = end
			break
		}
		i = next
	}
	m.charge(at, (probe+15)/16)
	if !changed {
		return s
	}
	write(s[last:], "")
	return b.String()
}
