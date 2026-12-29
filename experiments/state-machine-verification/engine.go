package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	nutria "github.com/nutria-lang/nutriac"
	"github.com/nutria-lang/nutriac/compiler"
)

//go:embed machine.nutria
var modelSource string

//go:embed wire.nutria
var trustedWire string

//go:embed model.go
var compiledGoSource string

const maxBatch = 64
const maxWireBytes = 64 << 10
const maxOutput = 128 << 10

var mutations = []string{"stale_evidence", "coverage", "duplicate_publish", "verify_fix", "resolve_thread", "terminal", "reject_all"}

type Engine interface {
	Name() string
	Snapshot() string
	Run(context.Context, []Case) ([]Outcome, error)
}

func digest(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

type goEngine struct{ mutant string }

func (g goEngine) Name() string     { return "go" }
func (g goEngine) Snapshot() string { return digest(compiledGoSource + "\x00" + g.mutant) }
func (g goEngine) Run(ctx context.Context, cases []Case) ([]Outcome, error) {
	out := make([]Outcome, 0, len(cases))
	for _, c := range cases {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		o := goStep(c.State, c.Event, g.mutant)
		o.Invariant = violation(c, o) == ""
		out = append(out, o)
	}
	return out, nil
}

type nutriaEngine struct{ source, hash string }

func (*nutriaEngine) Name() string       { return "nutria" }
func (n *nutriaEngine) Snapshot() string { return n.hash }

// Inspect a private immutable source snapshot and execute the exact same
// bytes, never reopen the caller's file. The trusted transport Main alone
// may read invocation args/write captured stdout; every other named function
// must have known effects consisting only of private local mutation.
func newNutriaEngine(model string) (*nutriaEngine, error) {
	source := model + "\n" + trustedWire
	if len(source) > 1<<20 {
		return nil, fmt.Errorf("source snapshot exceeds 1 MiB")
	}
	dir, err := os.MkdirTemp("", "nutria-smv-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	filename := filepath.Join(dir, "main.nutria")
	if err = os.WriteFile(filename, []byte(source), 0600); err != nil {
		return nil, err
	}
	report, checked := compiler.InspectEffects(filename)
	if len(checked.Diagnostics) > 0 {
		return nil, fmt.Errorf("inspection failed: %v", checked.Diagnostics[0])
	}
	if report.SchemaVersion != 2 {
		return nil, fmt.Errorf("unsupported effects schema %d", report.SchemaVersion)
	}
	if snap, err := os.ReadFile(filename); err != nil || string(snap) != source {
		return nil, fmt.Errorf("inspection snapshot changed")
	}
	required := map[string]bool{"Step": false, "StateInvariant": false, "TransitionInvariant": false, "Main": false}
	for _, f := range report.Functions {
		if f.Package != "main" || f.File != "main.nutria" || f.Unknown {
			return nil, fmt.Errorf("untrusted/unknown effects in %s::%s", f.Package, f.Name)
		}
		if _, ok := required[f.Name]; ok {
			required[f.Name] = true
		}
		for _, effect := range f.Effects {
			if effect == "mutation.local" {
				continue
			}
			if f.Name == "Main" && (effect == "args.read" || effect == "stdout.write") {
				continue
			}
			return nil, fmt.Errorf("forbidden effect %s in %s", effect, f.Name)
		}
		if f.Name != "Main" && !f.Pure {
			return nil, fmt.Errorf("not pure: %s", f.Name)
		}
	}
	for _, name := range []string{"Step", "StateInvariant", "TransitionInvariant", "Main"} {
		if !required[name] {
			return nil, fmt.Errorf("missing named function %s", name)
		}
	}
	if report.Entry.Name != "Main" || report.Entry.Unknown {
		return nil, fmt.Errorf("unknown transport entry")
	}
	return &nutriaEngine{source, digest(source)}, nil
}

type limitedOutput struct{ bytes.Buffer }

func (w *limitedOutput) Write(p []byte) (int, error) {
	if len(p) > maxOutput-w.Len() {
		return 0, fmt.Errorf("wire output cap exceeded")
	}
	return w.Buffer.Write(p)
}

// Re-encoding and comparing JSON shapes rejects missing fields, null scalars,
// and noncanonical types in addition to decoder's unknown-field check.
func decodeOutcome(line []byte) (Outcome, error) {
	var got Outcome
	d := json.NewDecoder(bytes.NewReader(line))
	d.DisallowUnknownFields()
	if err := d.Decode(&got); err != nil {
		return got, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return got, fmt.Errorf("trailing output")
	}
	raw, err := json.Marshal(got)
	if err != nil {
		return got, err
	}
	var want, actual any
	if err = json.Unmarshal(raw, &want); err != nil {
		return got, err
	}
	if err = json.Unmarshal(line, &actual); err != nil {
		return got, err
	}
	if !reflect.DeepEqual(want, actual) {
		return got, fmt.Errorf("wire state/action shape mismatch")
	}
	return got, nil
}
func (n *nutriaEngine) Run(ctx context.Context, cases []Case) ([]Outcome, error) {
	if len(cases) > maxBatch {
		return nil, fmt.Errorf("batch cap exceeded")
	}
	encoded, err := json.Marshal(cases)
	if err != nil {
		return nil, err
	}
	if len(encoded) > maxWireBytes {
		return nil, fmt.Errorf("wire argument cap exceeded")
	}
	var w limitedOutput
	// NO host modules, grants, clock, read/create FS or HTTPS hosts are set.
	runtimeErr := nutria.Run(ctx, nutria.RunOptions{Source: n.source, Args: []string{string(encoded)}, Stdout: &w})
	out := make([]Outcome, 0, len(cases))
	for _, line := range bytes.Split(w.Bytes(), []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		if len(out) >= len(cases) {
			return out, fmt.Errorf("extra wire output")
		}
		o, err := decodeOutcome(line)
		if err != nil {
			return out, fmt.Errorf("wire output %d: %w", len(out), err)
		}
		out = append(out, o)
	}
	if runtimeErr != nil {
		return out, runtimeErr
	}
	if len(out) != len(cases) {
		return out, fmt.Errorf("missing wire outcomes: %d/%d", len(out), len(cases))
	}
	return out, nil
}

func mutateNutria(s, mutant string) (string, error) {
	if mutant == "" {
		return s, nil
	}
	if mutant == "reject_all" {
		start := strings.Index(s, "fun Step(s: State, e: Event) Result {")
		end := strings.Index(s, "// Independent model properties:")
		if start < 0 || end < start {
			return "", fmt.Errorf("Step mutation anchor missing")
		}
		return s[:start] + "fun Step(s: State, e: Event) Result { return Reject(\"reject_all\") }\n\n" + s[end:], nil
	}
	var old, new string
	switch mutant {
	case "terminal":
		old = `if s.phase == Phase.Closed { return Reject("terminal") } // MUTATE:terminal`
		new = `// removed terminal guard`
	case "stale_evidence":
		old = `if s.evidence.revision != e.revision || s.evidence.coverage == Coverage.None { return Reject("stale_evidence") } // MUTATE:stale_evidence`
		new = `if s.evidence.coverage == Coverage.None { return Reject("stale_evidence") }`
	case "coverage":
		old = `if s.evidence.revision != e.revision || s.evidence.coverage != Coverage.Complete { return Reject("incomplete_coverage") } // MUTATE:coverage`
		new = `if s.evidence.revision != e.revision { return Reject("incomplete_coverage") }`
	case "duplicate_publish":
		old = `if s.finding.published { return Accept(s) } // MUTATE:duplicate_publish`
		new = `// removed duplicate-publish guard`
	case "verify_fix":
		old = `return Accept(State { ...s, finding: Finding { ...s.finding, status: FindingStatus.Fixed } }) // MUTATE:verify_fix`
		new = `return Accept(State { ...s, finding: Finding { ...s.finding, status: FindingStatus.Fixed, resolved: true } })`
	case "resolve_thread":
		old = `return Accept(State { ...s, finding: Finding { ...s.finding, resolved: true } }) // MUTATE:resolve_thread`
		new = `return Accept(State { ...s, finding: Finding { ...s.finding, resolved: true, status: FindingStatus.Fixed } })`
	default:
		return "", fmt.Errorf("unknown mutation %q", mutant)
	}
	if strings.Count(s, old) != 1 {
		return "", fmt.Errorf("missing/ambiguous mutation anchor %s", mutant)
	}
	return strings.Replace(s, old, new, 1), nil
}
