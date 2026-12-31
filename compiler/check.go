package compiler

import (
	"fmt"
	"io"
	"path/filepath"
	"sort"

	"github.com/nutria-lang/nutriac/token"
)

// DiagnosticLimit is the most diagnostics that one check reports.
const DiagnosticLimit = 100

type checkState struct {
	overlay     map[string]string
	visited     map[string]bool
	halted      bool
	diagnostics []*token.Diagnostic
	definition  *definitionQuery
	tests       bool // also check the entry package's test bodies
	nativeRules map[nativeRuleKey]nativeCallFacts
}

// CheckResult includes the exact source snapshot for converting diagnostic
// ranges to an editor's position encoding. No user code is evaluated.
type CheckResult struct {
	Diagnostics []*token.Diagnostic
	Sources     map[string]string
}

func newCheckState(overlay map[string]string) *checkState {
	state := &checkState{overlay: make(map[string]string), visited: make(map[string]bool)}
	for path, code := range overlay {
		if !filepath.IsAbs(path) || !isSource(path) {
			continue
		}
		if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
			state.overlay[filepath.Join(dir, filepath.Base(path))] = code
		}
	}
	return state
}

// Check validates an entry package and its reachable local imports. Overlay
// entries replace source files for this invocation only; nothing is written.
// Test declarations are checked, but not their bodies; see CheckOptions.
func Check(filename string, overlay map[string]string) CheckResult {
	return CheckWithOptions(filename, overlay, CheckOptions{})
}

// CheckOptions selects checks beyond those of Check.
type CheckOptions struct {
	// Tests includes the bodies of the entry package's tests. Like RunTest, it
	// accepts a package that declares tests but no Main.
	Tests bool
}

// CheckWithOptions is Check with additional checks. It never evaluates user code.
func CheckWithOptions(filename string, overlay map[string]string, options CheckOptions) CheckResult {
	state := newCheckState(overlay)
	state.tests = options.Tests
	m := machine{check: state}
	m.tryCheck(func() {
		pkg, at := m.preparePackage(filename, io.Discard, true)
		if !options.Tests || !pkg.hasTests || pkg.name == "main" && pkg.funcs["Main"] != nil {
			m.mainEntry(pkg, at)
		}
	})
	return finishCheckResult(&m, state)
}

func finishCheckResult(m *machine, state *checkState) CheckResult {
	diags := state.diagnostics
	sort.SliceStable(diags, func(i, j int) bool {
		a, b := diags[i].At, diags[j].At
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Column < b.Column
	})
	for _, d := range diags {
		if src, ok := m.sources[d.At.File]; ok {
			line := d.At.Line
			if d.Range.Valid() {
				line = int(d.Range[0])
			}
			d.SourceLine = diagnosticLine(src, line)
		}
	}
	return CheckResult{diags, m.sources}
}

func (m *machine) overlay(path string) (string, bool) {
	if m.check != nil {
		code, ok := m.check.overlay[path]
		return code, ok
	}
	return "", false
}

func (m *machine) diagnosticLimitReached() bool {
	return m.check != nil && len(m.check.diagnostics) >= DiagnosticLimit
}

// Keep the diagnostic limit and append logic out of each checker error site.
//
//go:noinline
func (m *machine) report(d *token.Diagnostic) {
	if m.check == nil {
		panic(d)
	}
	if !m.diagnosticLimitReached() {
		m.check.diagnostics = append(m.check.diagnostics, d)
	}
}

func (m *machine) bindingError(at token.Pos, format string, args ...any) {
	m.report(&token.Diagnostic{At: at, Message: fmt.Sprintf(format, args...)})
}

// Recover one independent check unit, never a Go/internal panic. During
// execution there is no recovery here: the original fail-fast path applies.
func (m *machine) tryCheck(fn func()) (ok bool) {
	if m.check != nil {
		defer func() {
			if value := recover(); value != nil {
				d, ok := value.(*token.Diagnostic)
				if !ok {
					panic(value)
				}
				m.report(d)
			}
		}()
	}
	fn()
	return true
}
