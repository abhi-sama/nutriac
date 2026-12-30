// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

//go:build nutria_experimental_regex_spans

package compiler

import (
	"context"
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

const regexScanMaxMatches = 256

// Test-only immutable, detached text proof. Raw Strings remain accepted by
// the direct helpers, but are validated and metered on each call. Iteration
// and capture slicing reuse this proof rather than repeatedly scanning input.
type validatedScanText struct{ text string }

// Extract the bounded input shape without charging validation. Callers
// check scalar arguments (including byte boundaries) before scanning it.
func scanTextValue(at token.Pos, value any, op string) (string, bool) {
	if proof, ok := value.(*validatedScanText); ok && proof != nil {
		// Only prepareScanText constructs proofs. No guest operation can
		// modify their text. Keep the length guard at every entry point.
		if len(proof.text) > regexTextLimit {
			failRegex(at, "%s: text exceeds 1 MiB", op)
		}
		return proof.text, true
	}
	s, ok := value.(string)
	if !ok || len(s) > regexTextLimit {
		failRegex(at, "%s: expected String within 1 MiB", op)
	}
	return s, false
}

func validateScanText(m *machine, at token.Pos, s string, proven bool, op string) {
	if !proven {
		m.charge(at, 1+(len(s)+15)/16)
		if !utf8.ValidString(s) {
			failRegex(at, "%s: invalid UTF-8 input", op)
		}
	}
	m.charge(at, 0)
}

func prepareScanText(m *machine, at token.Pos, args []any) any {
	if len(args) != 1 {
		failRegex(at, "regex.PrepareText expects one String")
	}
	if _, ok := args[0].(string); !ok {
		failRegex(at, "regex.PrepareText expects one String")
	}
	s, proven := scanTextValue(at, args[0], "regex.PrepareText")
	validateScanText(m, at, s, proven, "regex.PrepareText")
	// Detach bounded text so a substring cannot retain a large backing
	// allocation. Charge the copy before creating it.
	m.charge(at, 1+(len(s)+15)/16)
	detached := strings.Clone(s)
	m.charge(at, 0)
	return &validatedScanText{text: detached}
}

// A test-only prepared scan plan. For nonnullable patterns whose possible
// first consuming runes are all ASCII, narrow the worst-case search starts.
// The epsilon traversal ignores assertions conservatively. Any uncertainty
// uses the general bound, including Unicode fold-case and nullable patterns.
type scanPlan struct {
	pattern    *regexPattern
	starters   [128]bool
	narrow     bool
	offsetSafe bool
}

func compileScan(m *machine, at token.Pos, args []any) any {
	p := regexCompile("regex.CompileScan", false)(m, at, args).(*regexPattern)
	// Charge preparation before parsing/compiling the bounded pattern again.
	m.charge(at, 1+p.sourceBytes/16+p.work)
	plan := &scanPlan{pattern: p}
	tree, err := syntax.Parse(p.compiled.String(), syntax.Perl)
	if err != nil {
		return plan
	}
	prog, err := syntax.Compile(tree.Simplify())
	if err != nil {
		return plan
	}
	plan.offsetSafe = offsetSearchSafe(prog)
	pending := []uint32{uint32(prog.Start)}
	seen := make([]bool, len(prog.Inst))
	for len(pending) > 0 {
		pc := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[pc] {
			continue
		}
		seen[pc] = true
		ins := &prog.Inst[pc]
		switch ins.Op {
		case syntax.InstAlt, syntax.InstAltMatch:
			pending = append(pending, ins.Out, ins.Arg)
		case syntax.InstCapture, syntax.InstEmptyWidth, syntax.InstNop:
			pending = append(pending, ins.Out)
		case syntax.InstFail:
		case syntax.InstRune, syntax.InstRune1:
			if syntax.Flags(ins.Arg)&syntax.FoldCase != 0 {
				return plan
			}
			if len(ins.Rune) == 1 {
				r := ins.Rune[0]
				if r < 0 || r >= 128 {
					return plan
				}
				plan.starters[r] = true
			} else {
				if len(ins.Rune)%2 != 0 {
					return plan
				}
				for i := 0; i < len(ins.Rune); i += 2 {
					lo, hi := ins.Rune[i], ins.Rune[i+1]
					if lo < 0 || hi >= 128 {
						return plan
					}
					for r := lo; r <= hi; r++ {
						plan.starters[r] = true
					}
				}
			}
		default:
			// Match reachable without consuming, or an unrestricted rune.
			return plan
		}
	}
	plan.narrow = true
	return plan
}

// Cursor search is deliberately limited to nonnullable patterns with no
// context-dependent empty-width instruction anywhere. On such patterns
// suffix matching from a valid UTF-8 boundary is equivalent to starting a
// search there in the original input. Other patterns must not silently lose
// their anchor/word-boundary meaning.
func offsetSearchSafe(prog *syntax.Prog) bool {
	for _, ins := range prog.Inst {
		if ins.Op == syntax.InstEmptyWidth {
			return false
		}
	}
	pending := []uint32{uint32(prog.Start)}
	seen := make([]bool, len(prog.Inst))
	for len(pending) > 0 {
		pc := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[pc] {
			continue
		}
		seen[pc] = true
		ins := prog.Inst[pc]
		switch ins.Op {
		case syntax.InstAlt, syntax.InstAltMatch:
			pending = append(pending, ins.Out, ins.Arg)
		case syntax.InstCapture, syntax.InstNop:
			pending = append(pending, ins.Out)
		case syntax.InstMatch:
			return false
		}
	}
	return true
}

func regexNextSpan(m *machine, at token.Pos, args []any) any {
	if len(args) != 3 {
		failRegex(at, "regex.NextSpan expects a scan plan, String and byte offset")
	}
	plan, ok := args[0].(*scanPlan)
	if !ok || !plan.offsetSafe {
		failRegex(at, "regex.NextSpan requires a nonempty, context-independent pattern")
	}
	s, proven := scanTextValue(at, args[1], "regex.NextSpan")
	off, offok := args[2].(int64)
	if !offok || off < 0 || off > int64(len(s)) || off < int64(len(s)) && !utf8.RuneStart(s[int(off)]) {
		failRegex(at, "regex.NextSpan: invalid input or UTF-8 offset")
	}
	validateScanText(m, at, s, proven, "regex.NextSpan")
	offset := int(off)
	p := plan.pattern
	cost := int64(p.work) * int64(1+(len(s)-offset)/64)
	if cost > MaxRunSteps {
		m.charge(at, MaxRunSteps+1)
	}
	m.charge(at, int(cost))
	ix := p.compiled.FindStringSubmatchIndex(s[offset:])
	m.charge(at, 0)
	if ix == nil {
		return nil
	}
	m.charge(at, 1+len(ix))
	row := &list{boxed: make([]any, 0, len(ix)/2)}
	for i := 0; i < len(ix); i += 2 {
		pair := newTupleValue(2)
		a, b := ix[i], ix[i+1]
		if a >= 0 {
			a += offset
			b += offset
		}
		pair.items[0], pair.items[1] = int64(a), int64(b)
		row.boxed = append(row.boxed, pair)
	}
	return row
}

func regexScanCost(m *machine, at token.Pos, p *regexPattern, plan *scanPlan, s string, max int) int64 {
	if plan != nil && plan.narrow {
		// A nonempty match must consume one ASCII starter. The successive
		// actual search positions cannot precede the ordered potential starts.
		// Charge the preflight pass itself before scanning.
		m.charge(at, 1+len(s)/16)
		cost := int64(p.work) * int64(1+len(s)/64)
		seen := 0
		for i := 0; i < len(s) && seen < max; i++ {
			c := s[i]
			if c < 128 && plan.starters[c] {
				seen++
				cost += int64(p.work) * int64(1+(len(s)-i-1)/64)
			}
		}
		return cost
	}
	// A suppressed empty match adjacent to the previous match can trigger
	// another search without consuming a result slot. Allow two searches
	// per accepted match plus the final miss, capped by forward progress.
	searches := 2*(max+1) + 1
	if searches > len(s)+1 {
		searches = len(s) + 1
	}
	return int64(p.work) * int64(1+len(s)/64) * int64(searches)
}

// Test-only candidate. Use Go's original-input FindAll semantics rather
// than matching suffixes, which would redefine anchors and word boundaries.
// Charge a conservative upper bound before invoking an uninterruptible
// engine call: successive searches may rescan most of the remaining text.
func scanIndices(m *machine, at token.Pos, args []any) (*regexPattern, string, [][]int) {
	if len(args) != 3 {
		failRegex(at, "regex.Scan: expected pattern, text and maxMatches")
	}
	p, ok := args[0].(*regexPattern)
	plan, planned := args[0].(*scanPlan)
	if planned {
		p, ok = plan.pattern, true
	}
	if !ok {
		failRegex(at, "regex.Scan: expected compiled pattern")
	}
	s, proven := scanTextValue(at, args[1], "regex.Scan")
	max, ok := args[2].(int64)
	if !ok || max < 1 || max > regexScanMaxMatches {
		failRegex(at, "regex.Scan: maxMatches must be 1..256")
	}
	validateScanText(m, at, s, proven, "regex.Scan")
	cost := regexScanCost(m, at, p, plan, s, int(max))
	if cost > MaxRunSteps {
		m.charge(at, MaxRunSteps+1)
	}
	m.charge(at, int(cost))
	matches := p.compiled.FindAllStringSubmatchIndex(s, int(max)+1)
	m.charge(at, 0) // cancellation after the bounded engine call
	if int64(len(matches)) > max {
		failRegex(at, "regex.Scan: match limit exceeded")
	}
	return p, s, matches
}

func regexScanSpans(m *machine, at token.Pos, args []any) any {
	p, s, matches := scanIndices(m, at, args)
	// Whole matches plus gaps (including tail) cover exactly the input.
	// Captured subgroups may overlap: count their copied bytes separately.
	retained := len(s)
	names := p.compiled.SubexpNames()
	for _, indices := range matches {
		for i := 2; i < len(indices); i += 2 {
			if indices[i] >= 0 {
				retained += indices[i+1] - indices[i]
				if retained > regexTextLimit {
					failRegex(at, "regex.Scan: captured text exceeds 1 MiB")
				}
			}
		}
	}
	// Bound result metadata as well as bytes; no guest allocation until
	// its cost is charged. All copied text detaches from input storage.
	m.charge(at, 1+retained/32+len(matches)*(8+8*(len(names)-1)))
	rows := &list{boxed: make([]any, 0, len(matches))}
	cursor := 0
	for _, ix := range matches {
		groups := &list{boxed: make([]any, 0, len(names)-1)}
		for i, name := range names[1:] {
			start, end := ix[2*i+2], ix[2*i+3]
			value := ""
			if start >= 0 {
				value = strings.Clone(s[start:end])
			}
			groups.boxed = append(groups.boxed, scanDict([]any{"name", "matched", "start", "end", "text"}, name, start >= 0, int64(start), int64(end), value))
		}
		start, end := ix[0], ix[1]
		rows.boxed = append(rows.boxed, scanDict([]any{"start", "end", "before", "text", "groups"}, int64(start), int64(end), strings.Clone(s[cursor:start]), strings.Clone(s[start:end]), groups))
		cursor = end
	}
	return scanDict([]any{"matches", "tail"}, rows, strings.Clone(s[cursor:]))
}

// Compact candidate: expose byte spans only, including whole-match pair at
// position zero and subgroups in declaration order. No captured input copy.
// Unmatched groups are (-1,-1); empty groups have equal nonnegative endpoints.
func regexCompactSpans(m *machine, at token.Pos, args []any) any {
	_, _, matches := scanIndices(m, at, args)
	cost := 1
	for _, ix := range matches {
		cost += len(ix) + 1
	}
	m.charge(at, cost)
	out := &list{boxed: make([]any, 0, len(matches))}
	for _, ix := range matches {
		row := &list{boxed: make([]any, 0, len(ix)/2)}
		for i := 0; i < len(ix); i += 2 {
			pair := newTupleValue(2)
			pair.items[0], pair.items[1] = int64(ix[i]), int64(ix[i+1])
			row.boxed = append(row.boxed, pair)
		}
		out.boxed = append(out.boxed, row)
	}
	return out
}

func textByteSliceExperiment(m *machine, at token.Pos, args []any) any {
	if len(args) != 3 {
		m.fail(at, "text.ByteSlice expects a String, start and end")
	}
	s, proven := scanTextValue(at, args[0], "text.ByteSlice")
	a, aok := args[1].(int64)
	b, bok := args[2].(int64)
	if !aok || !bok || a < 0 || b < a || b > int64(len(s)) {
		m.fail(at, "text.ByteSlice: invalid byte bounds")
	}
	if a < int64(len(s)) && !utf8.RuneStart(s[int(a)]) || b < int64(len(s)) && !utf8.RuneStart(s[int(b)]) {
		m.fail(at, "text.ByteSlice: expected UTF-8 boundary")
	}
	validateScanText(m, at, s, proven, "text.ByteSlice")
	m.charge(at, 1+int(b-a)/16)
	cloned := strings.Clone(s[int(a):int(b)])
	m.charge(at, 0)
	return cloned
}

func scanDict(keys []any, values ...any) *ordered {
	out := &ordered{keys: keys, items: make(map[any]any, len(keys))}
	for i, key := range keys {
		out.items[key] = values[i]
	}
	return out
}

// Serial test/benchmark registration only. No normal build, CLI or public
// descriptor advertises the candidate. Restore the module factory afterwards.
func installRegexScan(tb testing.TB) {
	tb.Helper()
	found := 0
	for i := range standardPackages {
		idx := i
		old := standardPackages[idx].build
		switch standardPackages[idx].path {
		case "regex":
			standardPackages[idx].build = func() *module {
				mod := old()
				mod.native["Scan"] = regexScanSpans
				mod.native["Spans"] = regexCompactSpans
				mod.native["NextSpan"] = regexNextSpan
				mod.native["CompileScan"] = compileScan
				mod.native["PrepareText"] = prepareScanText
				return mod
			}
		case "io/text":
			standardPackages[idx].build = func() *module {
				mod := old()
				mod.native["ByteSlice"] = textByteSliceExperiment
				return mod
			}
		default:
			continue
		}
		found++
		tb.Cleanup(func() { standardPackages[idx].build = old })
	}
	if found != 2 {
		tb.Fatal("missing regex or text module")
	}
}

func TestRegexScanOriginalInput(t *testing.T) {
	cases := []struct {
		pattern, text string
		want          []int
	}{
		{"^a", "ba", nil},
		{`\ba`, "ba a", []int{3, 4}},
		{`(?m)^a`, "ba\na", []int{3, 4}},
		{"a*", "baa", []int{0, 0, 1, 3}},
		{"", "é🙂", []int{0, 0, 2, 2, 6, 6}},
		{"(é)(🙂)?", "xé🙂é", []int{1, 7, 7, 9}},
		{"(a*)b", "b", []int{0, 1}},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%q/%q", tc.pattern, tc.text), func(t *testing.T) {
			m := machine{}
			at := token.Pos{}
			p := regexCompile("regex.Compile", false)(&m, at, []any{tc.pattern})
			out := regexScanSpans(&m, at, []any{p, tc.text, int64(16)}).(*ordered)
			rows := out.items["matches"].(*list).boxed
			if len(rows)*2 != len(tc.want) {
				t.Fatalf("matches %d vs %v", len(rows), tc.want)
			}
			oracle := regexp.MustCompile(tc.pattern).FindAllStringSubmatchIndex(tc.text, -1)
			var reconstruct strings.Builder
			for i, row := range rows {
				d := row.(*ordered)
				start, end := int(d.items["start"].(int64)), int(d.items["end"].(int64))
				if start != tc.want[2*i] || end != tc.want[2*i+1] {
					t.Fatalf("span %d,%d vs %v", start, end, tc.want)
				}
				reconstruct.WriteString(d.items["before"].(string))
				reconstruct.WriteString(d.items["text"].(string))
				for j, v := range d.items["groups"].(*list).boxed {
					g := v.(*ordered)
					a, b := oracle[i][2*j+2], oracle[i][2*j+3]
					if g.items["start"] != int64(a) || g.items["end"] != int64(b) || g.items["matched"] != (a >= 0) {
						t.Fatalf("group %+v vs %d,%d", g.items, a, b)
					}
					want := ""
					if a >= 0 {
						want = tc.text[a:b]
					}
					if g.items["text"] != want {
						t.Fatalf("capture %q vs %q", g.items["text"], want)
					}
				}
			}
			reconstruct.WriteString(out.items["tail"].(string))
			if reconstruct.String() != tc.text {
				t.Fatalf("reconstructed %q", reconstruct.String())
			}
		})
	}
}

func TestRegexScanLimitsAndPlans(t *testing.T) {
	at := token.Pos{}
	// Starter proof must not accept nullable or non-ASCII casefold patterns.
	for _, tc := range []struct {
		pattern string
		narrow  bool
	}{
		{"a|b", true}, {"(?:a|b)c", true}, {`(?m)^a`, true}, {`\ba`, true},
		{"a*", false}, {"(?:a)?", false}, {"é", false}, {`(?i)k`, false}, {".", false},
	} {
		m := machine{}
		plan := compileScan(&m, at, []any{tc.pattern}).(*scanPlan)
		if plan.narrow != tc.narrow {
			t.Fatalf("%s plan narrow=%t", tc.pattern, plan.narrow)
		}
		for _, s := range []string{"", "abcaba", "é🙂 a\na", "Kk", "ba a", "abababa"} {
			// Compare compact prepared results, all spans including absent groups,
			// to the Go oracle on the original string.
			rows := regexCompactSpans(&m, at, []any{plan, s, int64(32)}).(*list).boxed
			want := plan.pattern.compiled.FindAllStringSubmatchIndex(s, -1)
			if len(rows) != len(want) {
				t.Fatalf("%q %q: %d vs %d", tc.pattern, s, len(rows), len(want))
			}
			for i, row := range rows {
				pairs := row.(*list).boxed
				if len(pairs)*2 != len(want[i]) {
					t.Fatal("capture arity")
				}
				for j, p := range pairs {
					ix := p.(*tupleValue).items
					if ix[0] != int64(want[i][j*2]) || ix[1] != int64(want[i][j*2+1]) {
						t.Fatalf("offset pair %v vs %v", ix, want[i])
					}
				}
			}
		}
	}
	m := machine{}
	p := compileScan(&m, at, []any{"a"}).(*scanPlan)
	if got := regexCompactSpans(&m, at, []any{p, "aaa", int64(3)}).(*list).length(); got != 3 {
		t.Fatal(got)
	}
	for _, tc := range []struct {
		args []any
		want string
	}{
		{[]any{p, "aaaa", int64(3)}, "match limit"},
		{[]any{p, "a", int64(0)}, "1..256"},
		{[]any{p, "a", int64(257)}, "1..256"},
		{[]any{p, strings.Repeat("x", regexTextLimit+1), int64(1)}, "1 MiB"},
	} {
		_, failure := captureLeafEval(func() any { return regexCompactSpans(&machine{}, at, tc.args) })
		d, ok := failure.(*token.Diagnostic)
		if !ok || !strings.Contains(d.Message, tc.want) {
			t.Fatalf("%v want %s", failure, tc.want)
		}
	}
	// Nested captures may overlap; all copied bytes must be charged and
	// bounded even though original span-only results need no copied text.
	m = machine{}
	overlapping := compileScan(&m, at, []any{"((a+))"}).(*scanPlan)
	_, failure := captureLeafEval(func() any {
		return regexScanSpans(&machine{stepBudgetDelta: MaxRunSteps - DefaultRunSteps}, at, []any{overlapping, strings.Repeat("a", regexTextLimit/2), int64(1)})
	})
	if d, ok := failure.(*token.Diagnostic); !ok || !strings.Contains(d.Message, "captured text exceeds") {
		t.Fatalf("overlap: %v", failure)
	}
	if got := textByteSliceExperiment(&machine{}, at, []any{"é🙂", int64(2), int64(6)}); got != "🙂" {
		t.Fatal(got)
	}
	for _, bounds := range [][2]int64{{1, 2}, {2, 3}, {-1, 0}, {0, 7}, {3, 2}} {
		_, failure := captureLeafEval(func() any { return textByteSliceExperiment(&machine{}, at, []any{"é🙂", bounds[0], bounds[1]}) })
		if failure == nil {
			t.Fatalf("accepted %v", bounds)
		}
	}
	// Exact budget succeeds and one fewer step fails before returning.
	args := []any{p, "a a a", int64(3)}
	metered := machine{}
	regexCompactSpans(&metered, at, args)
	for _, delta := range []int{0, -1} {
		one := machine{stepBudgetDelta: metered.steps + delta - DefaultRunSteps}
		_, failure := captureLeafEval(func() any { return regexCompactSpans(&one, at, args) })
		if delta == 0 && failure != nil || delta == -1 && failure == nil {
			t.Fatalf("delta %d: %v", delta, failure)
		}
	}
}

func TestRegexCursorSafety(t *testing.T) {
	at := token.Pos{}
	for _, tc := range []struct {
		pattern string
		safe    bool
	}{
		{"a|b", true}, {"(é)(🙂)?", true}, {"(a*)b", true},
		{"^a", false}, {`a$`, false}, {`\ba`, false}, {`(?m)^a`, false},
		{"a*", false}, {"", false}, {"(?:a)?", false}, {`(?i)k`, true},
	} {
		m := machine{}
		p := compileScan(&m, at, []any{tc.pattern}).(*scanPlan)
		if p.offsetSafe != tc.safe {
			t.Fatalf("%q offset safety = %t", tc.pattern, p.offsetSafe)
		}
		if !tc.safe {
			_, failure := captureLeafEval(func() any { return regexNextSpan(&machine{}, at, []any{p, "ba", int64(1)}) })
			if d, ok := failure.(*token.Diagnostic); !ok || !strings.Contains(d.Message, "context-independent") {
				t.Fatalf("%q failed open: %v", tc.pattern, failure)
			}
			continue
		}
		for _, s := range []string{"", "ba ab", "é🙂é", "Kk", "b", "a\nb"} {
			oracle := p.pattern.compiled.FindAllStringSubmatchIndex(s, -1)
			cursor := int64(0)
			for i, ix := range oracle {
				row := regexNextSpan(&m, at, []any{p, s, cursor}).(*list)
				for j, v := range row.boxed {
					pair := v.(*tupleValue).items
					if pair[0] != int64(ix[2*j]) || pair[1] != int64(ix[2*j+1]) {
						t.Fatalf("%q %q result %d: %v vs %v", tc.pattern, s, i, pair, ix)
					}
				}
				next := row.boxed[0].(*tupleValue).items[1].(int64)
				if next <= cursor {
					t.Fatal("cursor did not advance")
				}
				cursor = next
			}
			if got := regexNextSpan(&m, at, []any{p, s, cursor}); got != nil {
				t.Fatalf("%q %q extra match: %v", tc.pattern, s, got)
			}
		}
	}
	m := machine{}
	p := compileScan(&m, at, []any{"🙂"}).(*scanPlan)
	row := regexNextSpan(&m, at, []any{p, "é🙂🙂", int64(2)}).(*list)
	pair := row.boxed[0].(*tupleValue).items
	if pair[0] != int64(2) || pair[1] != int64(6) {
		t.Fatalf("offset %v", pair)
	}
	for _, off := range []int64{-1, 1, 3, 11} {
		_, failure := captureLeafEval(func() any { return regexNextSpan(&machine{}, at, []any{p, "é🙂🙂", off}) })
		if failure == nil {
			t.Fatalf("invalid offset %d", off)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	canceled := machine{embedded: &embeddedRun{ctx: ctx, done: ctx.Done()}}
	_, failure := captureLeafEval(func() any { return regexNextSpan(&canceled, at, []any{p, "é🙂", int64(2)}) })
	if _, ok := failure.(embeddedCancellation); !ok {
		t.Fatalf("cancellation: %v", failure)
	}
}

func TestRegexScanInputValidation(t *testing.T) {
	at := token.Pos{}
	plan := compileScan(&machine{}, at, []any{"."}).(*scanPlan)
	operations := []struct {
		name string
		call func(*machine, any) any
	}{
		{"Prepare", func(m *machine, v any) any { return prepareScanText(m, at, []any{v}) }},
		{"Scan", func(m *machine, v any) any { return regexScanSpans(m, at, []any{plan, v, int64(1)}) }},
		{"Spans", func(m *machine, v any) any { return regexCompactSpans(m, at, []any{plan, v, int64(1)}) }},
		{"NextSpan", func(m *machine, v any) any { return regexNextSpan(m, at, []any{plan, v, int64(0)}) }},
		{"ByteSlice", func(m *machine, v any) any { return textByteSliceExperiment(m, at, []any{v, int64(0), int64(0)}) }},
	}
	badInputs := []struct{ name, text, want string }{
		{"stray continuation", "a\x80b", "invalid UTF-8"},
		{"truncated scalar", "a\xf0\x9f", "invalid UTF-8"},
		{"surrogate", "a\xed\xa0\x80", "invalid UTF-8"},
		{"overlong", "a\xc0\xaf", "invalid UTF-8"},
		{"oversized", strings.Repeat("x", regexTextLimit+1), "1 MiB"},
	}
	for _, op := range operations {
		t.Run(op.name, func(t *testing.T) {
			for _, tc := range badInputs {
				t.Run(tc.name, func(t *testing.T) {
					_, failure := captureLeafEval(func() any {
						return op.call(&machine{}, tc.text)
					})
					if d, ok := failure.(*token.Diagnostic); !ok || !strings.Contains(d.Message, tc.want) {
						t.Fatalf("failure %v; want %s", failure, tc.want)
					}
				})
			}
		})
	}
	// A nonempty well-formed prefix also cannot hide invalid suffix
	// bytes when its scalar bounds and both byte boundaries are valid.
	_, invalidPrefix := captureLeafEval(func() any {
		return textByteSliceExperiment(&machine{}, at, []any{"aa\x80b", int64(0), int64(1)})
	})
	if d, ok := invalidPrefix.(*token.Diagnostic); !ok || !strings.Contains(d.Message, "invalid UTF-8") {
		t.Fatalf("accepted invalid suffix: %v", invalidPrefix)
	}
	// Invalid scalar arguments retain their diagnostics even when the
	// budget cannot cover raw UTF-8 validation. Valid scalar arguments
	// still fail closed if the validation precharge cannot be paid.
	for _, tc := range []struct {
		name, want string
		call       func(*machine) any
	}{
		{"scan zero cap", "1..256", func(m *machine) any { return regexScanSpans(m, at, []any{plan, "a", int64(0)}) }},
		{"spans wrong cap", "1..256", func(m *machine) any { return regexCompactSpans(m, at, []any{plan, "a", "bad"}) }},
		{"cursor negative", "invalid input or UTF-8 offset", func(m *machine) any { return regexNextSpan(m, at, []any{plan, "a", int64(-1)}) }},
		{"cursor interior", "invalid input or UTF-8 offset", func(m *machine) any { return regexNextSpan(m, at, []any{plan, "é", int64(1)}) }},
		{"slice range", "invalid byte bounds", func(m *machine) any { return textByteSliceExperiment(m, at, []any{"a", int64(0), int64(2)}) }},
		{"slice interior", "expected UTF-8 boundary", func(m *machine) any { return textByteSliceExperiment(m, at, []any{"é", int64(0), int64(1)}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := machine{stepBudgetDelta: 1 - DefaultRunSteps}
			_, failure := captureLeafEval(func() any { return tc.call(&m) })
			if d, ok := failure.(*token.Diagnostic); !ok || !strings.Contains(d.Message, tc.want) || m.steps != 0 {
				t.Fatalf("diagnostic %v steps %d; want %s without work", failure, m.steps, tc.want)
			}
		})
	}
	limited := machine{stepBudgetDelta: 1 - DefaultRunSteps}
	_, budgetFailure := captureLeafEval(func() any {
		return textByteSliceExperiment(&limited, at, []any{"a", int64(0), int64(1)})
	})
	if d, ok := budgetFailure.(*token.Diagnostic); !ok || d.Code != token.StepLimit {
		t.Fatalf("valid raw input without budget: %v", budgetFailure)
	}

	// A real encoded replacement character is not malformed UTF-8.
	input := "a\ufffdé🙂"
	meter := machine{}
	proof := prepareScanText(&meter, at, []any{input}).(*validatedScanText)
	if proof.text != input {
		t.Fatal("prepared input changed")
	}
	if got := textByteSliceExperiment(&meter, at, []any{proof, int64(1), int64(4)}); got != "\ufffd" {
		t.Fatal(got)
	}
	row := regexNextSpan(&meter, at, []any{plan, proof, int64(4)}).(*list)
	pair := row.boxed[0].(*tupleValue).items
	if pair[0] != int64(4) || pair[1] != int64(6) {
		t.Fatal(pair)
	}
	// Exactly 1 MiB is accepted, even when the requested slice is tiny.
	full := strings.Repeat("x", regexTextLimit)
	m := machine{}
	large := prepareScanText(&m, at, []any{full}).(*validatedScanText)
	before := m.steps
	for i := 0; i < 5; i++ {
		if got := textByteSliceExperiment(&m, at, []any{large, int64(i), int64(i + 1)}); got != "x" {
			t.Fatal(got)
		}
	}
	if m.steps-before != 5 {
		t.Fatalf("proof reused validation: steps=%d", m.steps-before)
	}
	raw := machine{}
	textByteSliceExperiment(&raw, at, []any{full, int64(0), int64(1)})
	if raw.steps <= 1 {
		t.Fatal("unmetered raw validation")
	}
	// Preparation, including detaching the string, is subject to exact
	// budget and cancellation checks.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	canceled := machine{embedded: &embeddedRun{ctx: ctx, done: ctx.Done()}}
	_, failure := captureLeafEval(func() any { return prepareScanText(&canceled, at, []any{input}) })
	if _, ok := failure.(embeddedCancellation); !ok {
		t.Fatalf("prepare cancellation: %v", failure)
	}
	prep := machine{}
	prepareScanText(&prep, at, []any{input})
	for _, delta := range []int{0, -1} {
		one := machine{stepBudgetDelta: prep.steps + delta - DefaultRunSteps}
		_, failure := captureLeafEval(func() any { return prepareScanText(&one, at, []any{input}) })
		if (delta == 0) != (failure == nil) {
			t.Fatalf("delta %d: %v", delta, failure)
		}
	}
}
