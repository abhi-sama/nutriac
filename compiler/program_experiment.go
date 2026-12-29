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
	// No entries defaults to Main; explicit named-only sources need no Main.
	Entrypoints []string
	// Nil is unrestricted; an empty non-nil allowlist permits pure entries.
	AllowedEffects []string
}

// ProgramRunOptions supplies one independent invocation. No source may be
// substituted. A registered but unbound or ungranted host slot denies when
// called; extra binding/grant keys are invalid configuration.
type ProgramRunOptions struct {
	Entry         string
	Inputs        []any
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
	Steps         int
	GuestSteps    int
	BoundarySteps int
	InputNodes    int
	InputBytes    int
	OutputNodes   int
	OutputBytes   int
	HostCalls     int
	WrittenBytes  int
}

type ProgramResult struct {
	Value any
	Stats ProgramStats
}

// Program is experimental, immutable linked code, not a live run, runtime
// cache, serialized artifact, or stable ABI. The zero value is invalid.
// Independent runs may execute concurrently with trusted independent adapters.
type Program struct {
	entries        map[string]*function
	closures       map[*ast.Expr]*closurePlan
	knownCalls     map[*ast.Expr]any
	recordLiterals map[*ast.Expr]recordLiteralPlan
	enumValues     map[*ast.Expr]*enumValue
	hasEnums       bool
	schema         []ProgramHostModule
	slots          map[string]programHostSlot
	hostRecords    map[*recordType]*hostType
	recordTypes    map[string]*recordType
	enumTypes      map[string]*enumType
	descriptor     ProgramDescriptor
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
	names, err := programEntryNames(opts.Entrypoints)
	if err != nil {
		return nil, err
	}
	if len(opts.AllowedEffects) > 1040 {
		return nil, embeddedConfigError("too many allowed entry effects")
	}
	for _, fx := range opts.AllowedEffects {
		if len(fx) > 128 {
			return nil, embeddedConfigError("invalid entry effect name")
		}
	}
	allowed := slices.Clone(opts.AllowedEffects)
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
	})
	var checkedEntries map[string]*function
	if len(state.diagnostics) == 0 {
		checker.tryCheck(func() { checkedEntries, err = resolveProgramEntries(&checker, checkedPkg, names, at) })
	}
	checked := finishCheckResult(&checker, state)
	if len(checked.Diagnostics) != 0 {
		return nil, checked.Diagnostics[0]
	}
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	effects, err := analyzeProgramEffects(&checker, checkedPkg, checkedEntries, schema, allowed)
	if len(state.diagnostics) > 0 {
		return nil, finishCheckResult(&checker, state).Diagnostics[0]
	}
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	pkg := &module{name: file.Package.Text, funcs: make(map[string]*function)}
	m.linkPackage(pkg, []*ast.Program{file}, "")
	entries, err := resolveProgramEntries(&m, pkg, names, at)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	p := &Program{entries: entries, closures: m.closures, knownCalls: m.knownCalls, recordLiterals: m.recordLiterals,
		enumValues: m.enumValues, hasEnums: m.hasEnums, schema: schema, slots: slots,
		recordTypes: make(map[string]*recordType), enumTypes: make(map[string]*enumType)}
	for _, kind := range pkg.records {
		p.recordTypes[kind.updateLabel()] = kind
	}
	for _, kind := range pkg.enums {
		p.enumTypes[kind.label()] = kind
	}
	if host != nil {
		p.hostRecords = host.records
		for kind := range host.records {
			p.recordTypes[kind.updateLabel()] = kind
		}
	}
	p.finalizeDescriptor(opts.Source, allowed, effects)
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return p, nil
}

func programEntryNames(names []string) ([]string, error) {
	if len(names) == 0 {
		return []string{"Main"}, nil
	}
	if len(names) > 128 {
		return nil, embeddedConfigError("too many program entrypoints")
	}
	for _, name := range names {
		if len(name) == 0 || len(name) > 128 {
			return nil, embeddedConfigError("invalid or duplicate program entrypoint")
		}
	}
	out := slices.Clone(names)
	slices.Sort(out)
	for i, name := range out {
		if i > 0 && name == out[i-1] {
			return nil, embeddedConfigError("invalid or duplicate program entrypoint")
		}
	}
	return out, nil
}

func resolveProgramEntries(m *machine, pkg *module, names []string, at token.Pos) (map[string]*function, error) {
	entries := make(map[string]*function, len(names))
	depths := make(map[*recordType]int)
	for _, name := range names {
		if name == "Main" {
			entries[name] = m.mainEntry(pkg, at)
			continue
		}
		fn := pkg.funcs[name]
		if fn == nil {
			return nil, embeddedConfigError("unknown program entrypoint " + name)
		}
		if len(fn.contracts) != len(fn.decl.Params) || fn.decl.Return == nil {
			return nil, embeddedConfigError("named entrypoint " + name + " requires explicit parameter and return contracts")
		}
		for _, c := range fn.contracts {
			if c.kind == "Set" || c.timestamp {
				return nil, embeddedConfigError("unsupported named entry parameter kind " + c.kind)
			}
			if _, err := programCheckRecordBoundary(c.record, depths, 1); err != nil {
				return nil, err
			}
		}
		if fn.decl.Return.Type.Text == "Set" || fn.returnTimestamp {
			return nil, embeddedConfigError("unsupported named entry return kind " + fn.decl.Return.Type.Text)
		}
		if _, err := programCheckRecordBoundary(fn.returnRecord, depths, 1); err != nil {
			return nil, err
		}
		entries[name] = fn
	}
	return entries, nil
}

// Required nominal fields must be representable at the boundary too.
// Untyped fields and generic collections may still carry supported values;
// their actual contents are validated by conversion. Host declarations have
// already passed the bounded host type validator.
func programCheckRecordBoundary(kind *recordType, depths map[*recordType]int, level int) (int, error) {
	if kind == nil {
		return 0, nil
	}
	tooDeep := func() error {
		return embeddedConfigError("named entry record " + kind.updateLabel() + " exceeds value nesting depth limit")
	}
	if level > ProgramValueMaxDepth {
		return 0, tooDeep()
	}
	switch depth := depths[kind]; {
	case depth == -1:
		// The ordinary checker already rejects required record cycles.
		return 0, embeddedConfigError("required named entry record cycle: " + kind.updateLabel())
	case depth > 0:
		if level+depth-1 > ProgramValueMaxDepth {
			return 0, tooDeep()
		}
		return depth, nil
	}
	depths[kind] = -1
	depth := 1
	for i, f := range kind.fields {
		if f.Contract.Text == "Set" || kind.fieldTimestamps[i] {
			return 0, embeddedConfigError("unsupported named entry record field " + kind.updateLabel() + "." + f.Name.Text + " of kind " + f.Contract.Text)
		}
		child, err := programCheckRecordBoundary(kind.fieldRecords[i], depths, level+1)
		if err != nil {
			return 0, err
		}
		// Even an untyped field or an empty generic collection needs one
		// value node, but its optional contents are runtime-checked.
		if child == 0 {
			child = 1
			// Tuple differs from a List or Dict: it requires at least two
			// child values, so its minimum nesting includes another level.
			if f.Contract.Text == "Tuple" {
				child = 2
			}
		}
		if child+1 > depth {
			depth = child + 1
		}
		if level+depth-1 > ProgramValueMaxDepth {
			return 0, tooDeep()
		}
	}
	depths[kind] = depth
	return depth, nil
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
			// Only guest effect analysis can establish private local mutation.
			if slices.Contains(f.Effects, "mutation.local") {
				return nil, nil, nil, fmt.Errorf("invalid host function %s.%s: mutation.local is reserved for guest effect analysis", spec.Path, f.Name)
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
	if err := programValidateBindingKeys(opts.HostBindings, p.slots, "binding"); err != nil {
		return nil, err
	}
	if err := programValidateBindingKeys(opts.HostGrants, p.slots, "grant"); err != nil {
		return nil, err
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

// Report one stable unknown key without sorting/allocating on the valid path.
// Extremely long caller-provided keys need not be included in diagnostics.
func programValidateBindingKeys[T any](values map[string]T, slots map[string]programHostSlot, kind string) error {
	var bad string
	found := false
	for key := range values {
		if len(key) > 128 {
			return fmt.Errorf("invalid host %s key length", kind)
		}
		if _, ok := slots[key]; !ok && (!found || key < bad) {
			bad, found = key, true
		}
	}
	if found {
		return fmt.Errorf("unknown host %s %q", kind, bad)
	}
	return nil
}

// Run executes an allowed entry with independent capability state, budgets and output.
// All failure paths return their actual consumed stats, never a reused frame.
// Already performed host effects or writes are not rolled back by a later
// failure (including output conversion). Run never implicitly retries.
func (p *Program) Run(ctx context.Context, opts ProgramRunOptions) (result ProgramResult, err error) {
	if ctx == nil {
		return result, embeddedConfigError("a context is required")
	}
	if err = ctx.Err(); err != nil {
		return result, err
	}
	if p == nil || len(p.entries) == 0 {
		return result, embeddedConfigError("a compiled program is required")
	}
	name := opts.Entry
	if name == "" {
		name = "Main"
	}
	if len(name) > 128 {
		return result, embeddedConfigError("invalid program entry name")
	}
	entry := p.entries[name]
	if entry == nil {
		return result, embeddedConfigError("program entry not allowed: " + name)
	}
	if len(opts.Inputs) != len(entry.decl.Params) {
		return result, wrongArgumentCount(entry.decl.Name.At, name, len(entry.decl.Params), len(opts.Inputs))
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
		result.Stats.Steps = m.steps
		result.Stats.GuestSteps = m.steps - result.Stats.BoundarySteps
		result.Stats.WrittenBytes = m.written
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
	if name == "Main" {
		m.call(entry, entry.decl.Name.At, nil)
		return result, ctx.Err()
	}
	b := programBoundary{p: p, m: &m, stats: &result.Stats, at: entry.decl.Name.At, site: name}
	defer b.restoreReservation(b.reserve(len(opts.Inputs)))
	args := make([]any, len(opts.Inputs))
	for i, v := range opts.Inputs {
		b.at, b.site = entry.decl.Params[i].At, entry.decl.Params[i].Text
		args[i] = b.into(v, nil, 0)
	}
	// The ordinary call validates all parameter contracts before executing
	// a body, and the ordinary return checker validates its typed result.
	value := m.call(entry, entry.decl.Name.At, args)
	if err := ctx.Err(); err != nil {
		return result, err
	}
	b.output, b.at, b.site = true, entry.decl.Return.Type.At, entry.decl.Return.Type.Text
	result.Value = b.out(value, nil, 0)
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
