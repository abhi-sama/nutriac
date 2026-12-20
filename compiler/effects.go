package compiler

import (
	"io"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// EffectReport is a conservative, source-only summary. Unknown is never pure.
// MayFail describes ordinary runtime failures, not universal execution limits.
type EffectReport struct {
	SchemaVersion int             `json:"schema_version"`
	Entry         EffectSummary   `json:"entry"`
	Functions     []EffectSummary `json:"functions"`
}

type EffectSummary struct {
	Package   string               `json:"package"`
	Name      string               `json:"name"`
	File      string               `json:"file"`
	Line      int                  `json:"line"`
	Effects   []string             `json:"effects"`
	Unknown   bool                 `json:"unknown"`
	MayFail   bool                 `json:"may_fail"`
	Pure      bool                 `json:"pure"`
	Resources *CollectionResources `json:"resources,omitempty"`
}

type effectSet uint16

const (
	effectStdout effectSet = 1 << iota
	effectStdin
	effectRead
	effectCreate
	effectNetwork
	effectEnv
	effectClock
	effectEntropy
	effectArgs
	effectSharedMutation
	effectLocalMutation
	effectAssert
	effectUnknown
	effectFailure
	// Internal native-call metadata, never propagated into the report.
	effectBorrowFirst
	effectBorrowAll
)

var effectLabels = []struct {
	bit  effectSet
	name string
}{
	{effectArgs, "args.read"}, {effectClock, "clock.read"},
	{effectEnv, "env.read"},
	{effectCreate, "fs.create"}, {effectRead, "fs.read"},
	{effectLocalMutation, "mutation.local"}, {effectSharedMutation, "mutation.shared"}, {effectNetwork, "net.https"},
	{effectEntropy, "random.read"}, {effectStdin, "stdin.read"},
	{effectStdout, "stdout.write"},
	{effectAssert, "test.assert"},
}

// InspectEffects validates and links the same source graph as --check but
// never executes it. An invalid program produces diagnostics, not a report.
func InspectEffects(filename string) (EffectReport, CheckResult) {
	return inspect(filename, false)
}

// InspectResources adds source-only cumulative collection growth bounds.
func InspectResources(filename string) (EffectReport, CheckResult) {
	return inspect(filename, true)
}

func inspect(filename string, resources bool) (EffectReport, CheckResult) {
	state := newCheckState(nil)
	m := machine{check: state}
	var entry *function
	m.tryCheck(func() { entry = m.prepare(filename, io.Discard, true) })
	checked := finishCheckResult(&m, state)
	if len(checked.Diagnostics) != 0 || entry == nil {
		return EffectReport{}, checked
	}
	a := effectAnalysis{m: &m, named: make(map[*function]*effectNode), closures: make(map[*ast.Expr]*effectNode)}
	if resources {
		a.resourceStable = make(map[*ast.Expr]bool)
	}
	for _, pkg := range m.loaded {
		for _, f := range pkg.funcs {
			a.addNamed(f)
		}
		for _, r := range pkg.records {
			for _, f := range r.methods {
				a.addNamed(f)
			}
		}
	}
	sort.Slice(a.nodes, func(i, j int) bool {
		x, y := a.nodes[i].fn.decl.Name.At, a.nodes[j].fn.decl.Name.At
		if x.File != y.File {
			return x.File < y.File
		}
		if x.Line != y.Line {
			return x.Line < y.Line
		}
		return x.Column < y.Column
	})
	namedCount := len(a.nodes)
	for i := 0; i < namedCount; i++ {
		node := a.nodes[i]
		a.scan(node, nil)
	}
	a.propagate()
	report := EffectReport{SchemaVersion: 2, Functions: make([]EffectSummary, 0, namedCount)}
	var resource *resourceAnalysis
	if resources {
		report.SchemaVersion = 3
		resource = &resourceAnalysis{effects: &a, cache: make(map[*effectNode]resourceCosts), active: make(map[*effectNode]bool)}
	}
	for _, n := range a.nodes[:namedCount] {
		summary := n.summary(m.root)
		if resource != nil {
			summary.Resources = resource.analyze(n, 0).report()
		}
		report.Functions = append(report.Functions, summary)
		if n.fn == entry {
			report.Entry = summary
		}
	}
	return report, checked
}

func (a *effectAnalysis) propagate() {
	// Propagate only new bits along reverse edges. Recursive components
	// converge without repeated whole-program scans or recursive graph walks.
	// The discovery slice is finished; extending this local queue cannot
	// change the original slice length or any of its existing entries.
	queue := a.nodes
	for head := 0; head < len(queue); head++ {
		n := queue[head]
		n.queued = false
		for _, caller := range n.callers {
			combined := caller.effects | n.effects
			if combined != caller.effects {
				caller.effects = combined
				if !caller.queued {
					caller.queued = true
					queue = append(queue, caller)
				}
			}
		}
	}
}

type effectNode struct {
	fn      *function
	effects effectSet
	callers []*effectNode
	queued  bool
}

func (n *effectNode) summary(root string) EffectSummary {
	d := n.fn.decl
	name := d.Name.Text
	if d.Receiver.Text != "" {
		name = d.Receiver.Text + "::" + name
	}
	file, err := filepath.Rel(root, d.Name.At.File)
	if err != nil {
		file = d.Name.At.File
	}
	s := EffectSummary{Package: n.fn.pkg.name, Name: name, File: filepath.ToSlash(file), Line: d.Name.At.Line,
		Effects: make([]string, 0), Unknown: n.effects&effectUnknown != 0, MayFail: n.effects&effectFailure != 0,
		Pure: n.effects&^(effectFailure|effectLocalMutation) == 0}
	for _, e := range effectLabels {
		if n.effects&e.bit != 0 {
			s.Effects = append(s.Effects, e.name)
		}
	}
	return s
}

type effectAnalysis struct {
	m        *machine
	named    map[*function]*effectNode
	closures map[*ast.Expr]*effectNode
	nodes    []*effectNode
	// Only populated for resource inspection. A fresh outer collection
	// which never escaped or mutated retains its length across statements.
	resourceStable map[*ast.Expr]bool
}

func (a *effectAnalysis) addNamed(fn *function) *effectNode {
	n := &effectNode{fn: fn, queued: true}
	a.named[fn] = n
	a.nodes = append(a.nodes, n)
	return n
}

type effectValue struct {
	target *effectNode
	native string
	module *module
	record *recordType
	// nonstream excludes deferred file or stdin consumption when iterating.
	nonstream bool
	stream    effectSet
	owner     uint32 // one-based proof index, or freshObject for a new expression
}

// A proof refers to the outer mutable object, not its nested elements.
// All aliases tracked by this scanner share the same proof.
const freshObject = ^uint32(0)

type privateMutation struct {
	mutated bool
	escaped bool
}
type effectScanner struct {
	a                *effectAnalysis
	n                *effectNode
	locals           map[string]effectValue
	assigned         map[string]bool
	owned            []privateMutation
	resourceBindings map[*ast.Expr]uint32
}

// Nutria forbids shadowing visible locals. A binding assigned anywhere in
// this body loses its proof, including on a potential loop backedge.
func effectWrites(body []ast.Stmt, assigned map[string]bool) {
	for _, s := range body {
		if s.Kind == "assign" && len(s.Names) > 0 {
			assigned[s.Names[0].Text] = true
		}
		effectWrites(s.Body, assigned)
		effectWrites(s.Else, assigned)
		if s.Match != nil {
			effectWrites(s.Match.Success.Body, assigned)
			effectWrites(s.Match.Failure.Body, assigned)
		}
		for _, arm := range s.Cases {
			effectWrites(arm.Body, assigned)
		}
	}
}
func (a *effectAnalysis) scan(n *effectNode, captured map[string]effectValue) {
	s := effectScanner{a: a, n: n, locals: make(map[string]effectValue), assigned: make(map[string]bool)}
	effectWrites(n.fn.decl.Body, s.assigned)
	// Captured values are scalar snapshots, never callable or record proofs.
	for k := range captured {
		s.locals[k] = effectValue{nonstream: true}
	}
	for _, p := range n.fn.decl.Params {
		s.locals[p.Text] = effectValue{}
	}
	if r := n.fn.pkg.records[n.fn.decl.Receiver.Text]; r != nil {
		s.bind("self", effectValue{record: r, nonstream: true})
	}
	for _, c := range n.fn.contracts {
		s.bind(n.fn.decl.Params[c.slot].Text, effectValue{record: c.record, nonstream: true})
		n.effects |= effectFailure
	}
	if n.fn.decl.Return != nil {
		n.effects |= effectFailure
	}
	s.block(n.fn.decl.Body, nil, nil)
	for e, index := range s.resourceBindings {
		proof := s.owned[index-1]
		if !proof.escaped && !proof.mutated {
			a.resourceStable[e] = true
		}
	}
	for _, proof := range s.owned {
		if proof.mutated {
			if proof.escaped {
				n.effects |= effectSharedMutation
			} else {
				n.effects |= effectLocalMutation
			}
		}
	}
}
func (s *effectScanner) bind(name string, v effectValue) {
	if name == "_" {
		return
	}
	if s.assigned[name] {
		v = effectValue{}
	}
	s.locals[name] = v
}
func (s *effectScanner) edge(v effectValue) {
	if v.target == nil {
		s.n.effects |= effectUnknown
		return
	}
	// One edge per call site; repeated edges are harmless and avoid a
	// separate deduplication map for each function.
	v.target.callers = append(v.target.callers, s.n)
}
func (s *effectScanner) closure(e *ast.Expr) *effectNode {
	if n := s.a.closures[e]; n != nil {
		return n
	}
	parent := s.n.fn
	var f *function
	if parallelExperimentEnabled {
		if plan := s.a.m.closures[e]; plan != nil {
			f = plan.fn
		}
	}
	if f == nil {
		f = s.a.m.newFunction(*e.Lambda, parent.pkg, parent.imports, parent.importSites, parent.ambiguousImports)
	}
	n := &effectNode{fn: f, queued: true}
	s.a.closures[e] = n
	s.a.nodes = append(s.a.nodes, n)
	s.a.scan(n, s.locals)
	return n
}
func (s *effectScanner) value(e *ast.Expr, depth int) effectValue {
	if e == nil || depth > 64 {
		return effectValue{}
	}
	f := s.n.fn
	switch e.Kind {
	case "closure":
		return effectValue{target: s.closure(e), nonstream: true}
	case "identifier":
		if v, ok := s.locals[e.Text]; ok {
			return v
		}
		if m := f.imports[e.Text]; m != nil {
			return effectValue{module: m, nonstream: true}
		}
		if n := f.pkg.funcs[e.Text]; n != nil {
			return effectValue{target: s.a.named[n], nonstream: true}
		}
		if core[e.Text] != nil {
			return effectValue{native: "core." + e.Text, nonstream: true}
		}
	case "member":
		b := s.value(e.Args[0], depth+1)
		if b.module != nil && exported(e.Text) {
			if target := b.module.funcs[e.Text]; target != nil {
				return effectValue{target: s.a.named[target], nonstream: true}
			}
			if b.module.native[e.Text] != nil {
				return effectValue{native: b.module.name + "." + e.Text, nonstream: true}
			}
		}
		if r := b.record; r != nil {
			if target := r.methods[e.Text]; target != nil && (r.pkg == f.pkg || exported(e.Text)) {
				return effectValue{target: s.a.named[target], nonstream: true}
			}
			if i, ok := r.slots[e.Text]; ok && r.fields[i].Contract.Text != "" {
				return effectValue{record: r.fieldRecords[i], nonstream: true}
			}
		}
	case "record":
		target := e.Args[0]
		pkg := f.pkg
		if target.Kind == "member" {
			pkg = f.imports[target.Args[0].Text]
		}
		if pkg != nil {
			return effectValue{record: pkg.records[target.Text], nonstream: true}
		}
	case "call":
		c := s.value(e.Args[0], depth+1)
		if c.target != nil && c.target.fn.decl.Return != nil {
			return effectValue{record: c.target.fn.returnRecord, nonstream: true}
		}
		switch c.native {
		case "text.Lines", "text.TryLines":
			return effectValue{stream: effectRead}
		case "text.StdinLines", "json.TryStdinItems":
			return effectValue{stream: effectStdin}
		// These return collections or scalars, not deferred streams.
		case "text.Load", "json.Load", "json.Loads":
			return effectValue{nonstream: true}
		default:
			if (parallelExperimentEnabled && isParallelTransform(c.native)) || strings.Contains("|set.New|set.FromList|random.New|list.Reverse|list.Slice|list.Sorted|text.Split|text.Words|text.WordCounts|cli.Args|", "|"+c.native+"|") {
				return effectValue{nonstream: true, owner: freshObject}
			}
		}
	case "list", "set", "dict":
		return effectValue{nonstream: true, owner: freshObject}
	case "integer", "float", "string", "true", "false", "null", "tuple", "range", "halfOpenRange", "enumVariant", "binary", "unary":
		return effectValue{nonstream: true}
	}
	return effectValue{}
}
func (s *effectScanner) streamEffects(v effectValue) {
	if v.stream != 0 {
		s.n.effects |= v.stream
	} else if !v.nonstream {
		// An indirect stream may read either a file or stdin.
		s.n.effects |= effectUnknown
	}
}

func (s *effectScanner) mutate(e *ast.Expr) {
	v := s.value(e, 0)
	switch v.owner {
	case 0:
		s.n.effects |= effectSharedMutation
	case freshObject:
		s.n.effects |= effectLocalMutation
	default:
		s.owned[v.owner-1].mutated = true
	}
}

// Borrowing a known outer object for an operation that cannot retain it
// preserves its proof. Every other use (including passing it to a user
// function, storing it in an aggregate or assigning it to a mutable binding)
// conservatively invalidates the proof for the entire function.
func (s *effectScanner) escape(e *ast.Expr) {
	if e != nil && e.Kind == "identifier" {
		if v := s.locals[e.Text]; v.owner != 0 {
			s.owned[v.owner-1].escaped = true
		}
	}
}

func (s *effectScanner) expr(root *ast.Expr, borrowed bool) {
	if root == nil {
		return
	}
	if !borrowed {
		s.escape(root)
	}
	pending := []*ast.Expr{root}
	for len(pending) > 0 {
		i := len(pending) - 1
		e := pending[i]
		pending = pending[:i]
		if e == nil {
			continue
		}
		var borrowFirst bool
		var borrowCallArgs bool
		switch e.Kind {
		case "closure":
			s.n.effects |= effectFailure // capture validation may fail
			s.closure(e)
			continue // A closure's body executes only when invoked.
		case "call":
			s.n.effects |= effectFailure
			c := s.value(e.Args[0], 0)
			if c.native == "" {
				s.edge(c)
			} else {
				effects, known := nativeEffect(c.native)
				if !known {
					effects |= effectUnknown
				}
				borrowFirst = effects&effectBorrowFirst != 0
				borrowCallArgs = effects&effectBorrowAll != 0
				if effects&effectSharedMutation != 0 && len(e.Args) > 1 {
					s.mutate(e.Args[1])
					effects &^= effectSharedMutation
					borrowFirst = true
				}
				s.n.effects |= effects &^ (effectBorrowFirst | effectBorrowAll)
				switch c.native {
				case "list.Sorted":
					if len(e.Args) == 3 {
						s.edge(s.value(e.Args[2], 0))
					}
				case "text.WordCounts":
					if len(e.Args) > 1 {
						s.streamEffects(s.value(e.Args[1], 0))
					}
				default:
					if parallelExperimentEnabled && isParallelTransform(c.native) && len(e.Args) == 3 {
						s.edge(s.value(e.Args[2], 0))
					}
				}
			}
		case "binary", "unary", "index", "member", "record", "dict", "set", "tuple", "list", "range", "halfOpenRange":
			s.n.effects |= effectFailure
		case "integer":
			if _, err := strconv.ParseInt(e.Text, 10, 64); err != nil {
				s.n.effects |= effectFailure
			}
		case "float":
			if v, err := strconv.ParseFloat(e.Text, 64); err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				s.n.effects |= effectFailure
			}
		case "identifier", "string", "true", "false", "null", "recordBase", "recordField", "enumVariant":
			// No external effect from these nodes.
		default:
			s.n.effects |= effectUnknown
		}
		// Iterative walk avoids stack growth on long left-folded expressions.
		for j := len(e.Args) - 1; j >= 0; j-- {
			// An index operation borrows the container, not the value
			// at that index; nested references are never proven private.
			childBorrow := (e.Kind == "index" && j == 0) ||
				(e.Kind == "call" && j > 0 && (borrowCallArgs || (j == 1 && borrowFirst)))
			if !childBorrow {
				s.escape(e.Args[j])
			}
			pending = append(pending, e.Args[j])
		}
	}
}
func (s *effectScanner) block(body []ast.Stmt, bindings []token.Token, guard *ast.Expr) {
	var introduced []string
	add := func(t token.Token, v effectValue) {
		if t.Text != "_" {
			s.bind(t.Text, v)
			introduced = append(introduced, t.Text)
		}
	}
	for _, b := range bindings {
		add(b, effectValue{})
	}
	if guard != nil {
		s.n.effects |= effectFailure
		s.expr(guard, false)
	}
	for _, stmt := range body {
		s.expr(stmt.Target, false)
		borrowValue := stmt.Kind == "ret" || stmt.Kind == "for" ||
			(stmt.Kind == "let" && !s.assigned[stmt.Names[0].Text])
		s.expr(stmt.Value, borrowValue)
		switch stmt.Kind {
		case "let":
			v := s.value(stmt.Value, 0)
			if stmt.Names[0].Text != "_" && !s.assigned[stmt.Names[0].Text] && v.owner == freshObject {
				s.owned = append(s.owned, privateMutation{})
				v.owner = uint32(len(s.owned))
			}
			if s.a.resourceStable != nil && v.owner != 0 && v.owner != freshObject &&
				stmt.Names[0].Text != "_" && !s.assigned[stmt.Names[0].Text] {
				if s.resourceBindings == nil {
					s.resourceBindings = make(map[*ast.Expr]uint32)
				}
				s.resourceBindings[stmt.Value] = v.owner
			}
			add(stmt.Names[0], v)
		case "letTuple":
			s.n.effects |= effectFailure
			for _, b := range stmt.Names {
				add(b, effectValue{})
			}
		case "indexAssign":
			s.mutate(stmt.Target.Args[0])
			s.n.effects |= effectFailure
		case "assign":
			if stmt.Op != "" {
				s.n.effects |= effectFailure
			}
		case "for":
			s.n.effects |= effectFailure
			s.streamEffects(s.value(stmt.Value, 0))
		case "if", "forCondition", "match", "matchValue", "expr":
			s.n.effects |= effectFailure
		case "ret":
			// Returning an unknown dynamic value can hit the closure-return
			// restriction, even with no return contract.
			if stmt.Value != nil && !s.value(stmt.Value, 0).nonstream {
				s.n.effects |= effectFailure
			}
		case "break", "continue":
		default:
			s.n.effects |= effectUnknown
		}
		if stmt.Kind == "for" {
			s.block(stmt.Body, stmt.Names, nil)
		} else {
			s.block(stmt.Body, nil, nil)
		}
		s.block(stmt.Else, nil, nil)
		if stmt.Match != nil {
			s.block(stmt.Match.Success.Body, stmt.Match.Success.Names, nil)
			s.block(stmt.Match.Failure.Body, stmt.Match.Failure.Names, nil)
		}
		for _, arm := range stmt.Cases {
			s.block(arm.Body, arm.Names, arm.Guard)
		}
	}
	for _, name := range introduced {
		delete(s.locals, name)
	}
}

// Native functions are classified explicitly, never by an import alias.
// Unclassified exports are unknown until reviewed. All calls may fail.
func nativeEffect(name string) (effectSet, bool) {
	if parallelExperimentEnabled && isParallelTransform(name) {
		return effectBorrowFirst, true
	}
	// Delimit names to match only complete module-qualified exports.
	// Tables avoid a large generated string switch in every native binary.
	key := "|" + name + "|"
	for _, group := range nativeEffectGroups {
		if strings.Contains(group.names, key) {
			return group.effect, true
		}
	}
	return effectUnknown, false
}

var nativeEffectGroups = []struct {
	effect effectSet
	names  string
}{
	{effectStdout | effectBorrowAll, "|core.Print|core.Println|"},
	{effectRead, "|text.Load|text.TryLoad|text.Lines|text.TryLines|json.Load|json.TryLoad|"},
	{effectCreate, "|text.TryCreate|"},
	{effectStdin, "|text.ReadLine|text.StdinLines|json.TryStdinItems|"},
	{effectNetwork, "|http.TryGetJSON|"},
	{effectEnv, "|env.Lookup|"},
	{effectClock, "|datetime.Now|"},
	{effectEntropy, "|random.SystemSeed|"},
	{effectArgs, "|cli.Args|"},
	{effectSharedMutation, "|list.Append|list.Pop|list.TryPop|set.Add|random.IntN|"},
	{effectAssert, "|test.Equal|test.ExpectError|"},
	{effectBorrowAll, "|core.Len|"},
	{effectBorrowFirst, "|list.Reverse|list.Sorted|list.Slice|dict.Get|set.FromList|set.Contains|"},
	{0, "|set.New|"},
	{0, "|text.WordCounts|text.Repeat|text.Split|text.TrimSpace|text.Join|text.Format|text.HasPrefix|text.HasAnySuffix|text.IsBlank|text.HasSuffix|text.Contains|text.NewReplacer|text.TryNewReplacer|text.Replace|text.Words|text.Lower|"},
	{0, "|json.Loads|json.Dumps|random.New|datetime.Parse|datetime.TryParse|datetime.Format|datetime.FormatUTC|datetime.Compare|datetime.Between|datetime.DurationParts|"},
	{0, "|cli.Fail|result.Ok|result.Value|result.Code|result.Error|glob.Compile|glob.TryCompile|glob.Match|regex.Compile|regex.TryCompile|regex.Match|regex.FindFirst|"},
	{0, "|strconv.FormatInt|strconv.ParseInt|strconv.TryParseInt|strconv.ParseFloat|strconv.TryParseFloat|math.Abs|math.TryAbs|math.Sqrt|math.Min|math.Max|math.ToFloat|math.ToInt|math.FloorToInt|math.CeilToInt|math.TruncToInt|math.TryFloorToInt|math.TryCeilToInt|math.TryTruncToInt|"},
}
