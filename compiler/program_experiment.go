//go:build nutria_experimental_prepared_program

package compiler

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// ProgramHostFunction is a declaration only. A compiled program cannot
// accept or retain live host functions or their grants.
type ProgramHostFunction struct {
	Name    string
	Params  []string
	Result  string
	Effects []string
}

type ProgramHostModule struct {
	Path      string
	Records   []HostRecord
	Functions []ProgramHostFunction
}

type HostCallback = func(context.Context, []any) HostResult

// CompileOptions contains only source and declarations, never run authority.
type CompileOptions struct {
	Source      string
	HostModules []ProgramHostModule
}

// ProgramRunOptions supplies one independent invocation. No source may be
// substituted. A registered but unbound or ungranted host slot denies when
// called; extra binding/grant keys are invalid configuration.
type ProgramRunOptions struct {
	Args          []string
	Stdout        io.Writer
	ReadFS        fs.FS
	CreateFS      CreateFS
	HTTPSHosts    []string
	Clock         func() time.Time
	HostBindings  map[string]HostCallback
	HostGrants    map[string]HostGrant
	HostCallLimit int
	MaxSteps      int
}

type ProgramStats struct {
	Steps        int
	HostCalls    int
	WrittenBytes int
}

type ProgramResult struct {
	Value any
	Stats ProgramStats
}

// Program is experimental, immutable linked code, not a live run, runtime
// cache, serialized artifact, or stable ABI. The zero value is invalid.
// Independent runs may execute concurrently with trusted independent adapters.
type Program struct {
	entry          *function
	closures       map[*ast.Expr]*closurePlan
	knownCalls     map[*ast.Expr]any
	recordLiterals map[*ast.Expr]recordLiteralPlan
	enumValues     map[*ast.Expr]*enumValue
	hasEnums       bool
	schema         []ProgramHostModule
	slots          map[string]programHostSlot
	hostRecords    map[*recordType]*hostType
}

type programHostSlot struct {
	path, name string
	signature  *hostFunction
}

// CompileProgram parses once, checks the source using the ordinary checker,
// then links it in execution mode to finalize read-only plans. Checking may
// annotate the raw syntax, but enum lowering and literal plan caching occur
// only in the execution link pass. No guest code or provider is invoked.
func CompileProgram(ctx context.Context, opts CompileOptions) (_ *Program, err error) {
	if ctx == nil {
		return nil, embeddedConfigError("a context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	schema, host, slots, err := compileProgramHostSchema(opts.HostModules)
	if err != nil {
		return nil, embeddedConfigError(err.Error())
	}
	// The embedded import guard excludes package discovery in both passes.
	compileRun := &embeddedRun{ctx: ctx, done: ctx.Done(), host: host}
	m := machine{out: io.Discard, embedded: compileRun}
	defer programCancellation(&err)
	defer programDiagnostic(&err)
	defer m.captureDiagnostic(&err)
	const filename = "embedded.nutria"
	at := token.Pos{File: filename, Line: 1, Column: 1}
	if len(opts.Source) > sourceLimit {
		m.fail(at, "embedded source exceeds %d byte limit", sourceLimit)
	}
	if !utf8.ValidString(opts.Source) {
		m.fail(at, "embedded source must be valid UTF-8")
	}
	file, err := Parse(filename, opts.Source)
	if err != nil {
		if d, ok := err.(*token.Diagnostic); ok && d.Code == "" {
			diagnostic := *d
			diagnostic.Code = token.Unexpected
			return nil, &diagnostic
		}
		return nil, err
	}
	if file.Package.Text != "main" {
		m.fail(file.Package.At, "entry package must be named main")
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	state := newCheckState(nil)
	checker := machine{out: io.Discard, embedded: compileRun, check: state}
	checkedPkg := &module{name: file.Package.Text, funcs: make(map[string]*function)}
	checker.tryCheck(func() {
		checker.linkPackage(checkedPkg, []*ast.Program{file}, "")
		checker.mainEntry(checkedPkg, at)
	})
	checked := finishCheckResult(&checker, state)
	if len(checked.Diagnostics) != 0 {
		return nil, checked.Diagnostics[0]
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	pkg := &module{name: file.Package.Text, funcs: make(map[string]*function)}
	m.linkPackage(pkg, []*ast.Program{file}, "")
	entry := m.mainEntry(pkg, at)
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	p := &Program{entry: entry, closures: m.closures, knownCalls: m.knownCalls, recordLiterals: m.recordLiterals,
		enumValues: m.enumValues, hasEnums: m.hasEnums, schema: schema, slots: slots}
	if host != nil {
		p.hostRecords = host.records
	}
	return p, nil
}

func compileProgramHostSchema(input []ProgramHostModule) ([]ProgramHostModule, *hostRun, map[string]programHostSlot, error) {
	if len(input) > 8 {
		return nil, nil, nil, fmt.Errorf("invalid host module, grant, or call limit")
	}
	// Reuse the existing bounded schema validator with an inert callback.
	// Remove it, and replace cached native method values with slot lookups
	// BEFORE either link pass. No caller's callback crosses this boundary.
	schema := make([]ProgramHostModule, len(input))
	registry := make([]HostModule, len(input))
	for i, spec := range input {
		if len(spec.Records) > 16 || len(spec.Functions) > 16 {
			return nil, nil, nil, fmt.Errorf("invalid or duplicate host module %q", spec.Path)
		}
		r := ProgramHostModule{Path: spec.Path, Records: make([]HostRecord, len(spec.Records)), Functions: make([]ProgramHostFunction, len(spec.Functions))}
		decl := HostModule{Path: spec.Path, Functions: make([]HostFunction, len(spec.Functions))}
		for j, rec := range spec.Records {
			if len(rec.Fields) > 16 {
				return nil, nil, nil, fmt.Errorf("%s: invalid or duplicate record %q", spec.Path, rec.Name)
			}
			r.Records[j] = HostRecord{Name: rec.Name, Fields: slices.Clone(rec.Fields)}
		}
		decl.Records = r.Records
		for j, f := range spec.Functions {
			if len(f.Params) > 8 || len(f.Effects) > 8 {
				return nil, nil, nil, fmt.Errorf("invalid host function %s.%s", spec.Path, f.Name)
			}
			v := ProgramHostFunction{Name: f.Name, Result: f.Result, Params: slices.Clone(f.Params), Effects: slices.Clone(f.Effects)}
			r.Functions[j] = v
			decl.Functions[j] = HostFunction{Name: v.Name, Params: v.Params, Result: v.Result, Effects: v.Effects, Call: programNeverInvoke}
		}
		schema[i], registry[i] = r, decl
	}
	host, err := prepareHostRun(EmbeddedOptions{HostModules: registry})
	if err != nil {
		return nil, nil, nil, err
	}
	var slots map[string]programHostSlot
	if host != nil {
		slots = make(map[string]programHostSlot)
		for path, pkg := range host.modules {
			for name, fn := range pkg.hostCalls {
				fn.call, fn.grant = nil, nil
				pkg.native[name] = programSlotNative(path, name)
				slots[fn.key] = programHostSlot{path, name, fn}
			}
		}
	}
	return schema, host, slots, nil
}

func programNeverInvoke(context.Context, []any) HostResult {
	panic("compiled schema cannot invoke a provider")
}

func programSlotNative(path, name string) builtin {
	return func(m *machine, at token.Pos, values []any) any {
		if m.embedded != nil && m.embedded.host != nil {
			if pkg := m.embedded.host.modules[path]; pkg != nil {
				if fn := pkg.hostCalls[name]; fn != nil && fn.grant != nil && fn.call != nil {
					return fn.invoke(m, at, values)
				}
			}
		}
		failEmbedded(at, token.EmbeddedDenied, path+"."+name+": host grant denied")
		return nil
	}
}

// Bind only validated keys. A known missing callback or grant is absence
// of authority; do not invoke either one on a denied call. Each bound fn
// references canonical immutable types, but owns only this run's provider.
func (p *Program) bindHost(opts ProgramRunOptions) (*hostRun, error) {
	if len(opts.HostBindings) > 128 || len(opts.HostGrants) > 128 || opts.HostCallLimit < 0 || opts.HostCallLimit > 128 {
		return nil, fmt.Errorf("invalid host binding, grant, or call limit")
	}
	for key := range opts.HostBindings {
		if _, ok := p.slots[key]; !ok {
			return nil, fmt.Errorf("unknown host binding %q", key)
		}
	}
	for key := range opts.HostGrants {
		if _, ok := p.slots[key]; !ok {
			return nil, fmt.Errorf("unknown host grant %q", key)
		}
	}
	if len(opts.HostBindings) == 0 && len(opts.HostGrants) == 0 && opts.HostCallLimit == 0 {
		return nil, nil
	}
	run := &hostRun{modules: make(map[string]*module), callLimit: opts.HostCallLimit, output: newHostBudget()}
	if run.callLimit == 0 {
		run.callLimit = 16
	}
	for key, call := range opts.HostBindings {
		grant := opts.HostGrants[key]
		if call == nil || grant == nil {
			continue
		}
		slot := p.slots[key]
		fn := *slot.signature
		fn.call, fn.grant = call, grant
		runtime := run.modules[slot.path]
		if runtime == nil {
			runtime = &module{hostCalls: make(map[string]*hostFunction)}
			run.modules[slot.path] = runtime
		}
		runtime.hostCalls[slot.name] = &fn
	}
	return run, nil
}

// Run executes Main with independent capability state, budgets and output.
// All failure paths return their actual consumed stats, never a reused frame.
func (p *Program) Run(ctx context.Context, opts ProgramRunOptions) (result ProgramResult, err error) {
	if ctx == nil {
		return result, embeddedConfigError("a context is required")
	}
	if err = ctx.Err(); err != nil {
		return result, err
	}
	if p == nil || p.entry == nil {
		return result, embeddedConfigError("a compiled program is required")
	}
	if opts.MaxSteps < 0 || opts.MaxSteps > MaxRunSteps {
		return result, embeddedConfigError("invalid program step limit")
	}
	if len(opts.HTTPSHosts) > 64 {
		return result, embeddedConfigError("at most 64 HTTPS hosts are allowed")
	}
	for _, name := range opts.HTTPSHosts {
		if name == "all" {
			return result, embeddedConfigError("embedded HTTPS grants require exact hosts")
		}
	}
	policy, err := parseNetworkPolicy(opts.HTTPSHosts)
	if err != nil {
		return result, embeddedConfigError(fmt.Sprintf("invalid embedded HTTPS grants: %v", err))
	}
	if err = checkScriptArgs(opts.Args); err != nil {
		return result, embeddedConfigError(err.Error())
	}
	host, err := p.bindHost(opts)
	if err != nil {
		return result, embeddedConfigError(err.Error())
	}
	m := machine{out: opts.Stdout, scriptArgs: append([]string(nil), opts.Args...), network: policy, clock: opts.Clock,
		embedded: &embeddedRun{ctx: ctx, done: ctx.Done(), read: opts.ReadFS, create: opts.CreateFS, host: host},
		closures: p.closures, knownCalls: p.knownCalls, recordLiterals: p.recordLiterals, enumValues: p.enumValues, hasEnums: p.hasEnums}
	if opts.MaxSteps != 0 {
		m.stepBudgetDelta = opts.MaxSteps - DefaultRunSteps
	}
	if m.out == nil {
		m.out = io.Discard
	}
	defer func() {
		result.Stats = ProgramStats{Steps: m.steps, WrittenBytes: m.written}
		if host != nil {
			result.Stats.HostCalls = host.calls
		}
		if err != nil {
			result.Value = nil
		}
	}()
	defer programCancellation(&err)
	defer programDiagnostic(&err)
	defer m.captureDiagnostic(&err)
	m.call(p.entry, p.entry.decl.Name.At, nil)
	return result, ctx.Err()
}

func programDiagnostic(err *error) {
	if d, ok := (*err).(*token.Diagnostic); ok && d.Code == "" {
		diagnostic := *d
		diagnostic.Code = token.EmbeddedRuntime
		*err = &diagnostic
	}
}
func programCancellation(err *error) {
	if v := recover(); v != nil {
		if stop, ok := v.(embeddedCancellation); ok {
			*err = stop.err
			return
		}
		panic(v)
	}
}
