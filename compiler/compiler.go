package compiler

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/parser"
	"github.com/nutria-lang/nutriac/token"
)

func Parse(filename, src string) (*ast.Program, error) { return parser.Parse(filename, src) }

type module struct {
	name      string
	funcs     map[string]*function
	records   map[string]*recordType
	enums     map[string]*enumType
	hostCalls map[string]*hostFunction
	native    map[string]builtin
	callModes map[string]nativeCallMode // Exceptional native calling conventions.
	tests     []*function
	hasTests  bool // The entry package declares tests, even if their domains are invalid.
	partial   bool
	datetime  bool            // The standard module, independent of its local import name.
	ambiguous map[string]bool // populated only for navigation in invalid programs
}
type function struct {
	typedReturn      typedJSONContractState
	decl             ast.Function
	pkg              *module
	imports          map[string]*module
	importSites      map[string]token.Pos
	ambiguousImports map[string]bool
	paramSlots       map[string]int
	contracts        []parameterContract
	returnEnum       *enumType
	returnRecord     *recordType
	returnTimestamp  bool
	testDomains      []propertyDomain
	anonymous        bool
	compactLocals    bool
	noLocals         bool
	captured         map[string]any
}

// A builtin may use individual arguments, but must not retain the argument slice.
type builtin func(*machine, token.Pos, []any) any

// lineBuiltin may read transient stream bindings via lineArgument, but never
// retain them or return them as language values.
type lineBuiltin builtin

// spanBuiltin retains ordinary function-value semantics while supplying the
// evaluated call site only to native APIs with exact argument diagnostics.
type spanBuiltin builtin

type nativeCallMode uint8

const (
	nativeLine nativeCallMode = iota + 1
	nativeSpan
)

type streamBinding struct {
	line  string
	boxed any
}

func lineArgument(v any) (string, bool) {
	if line, ok := v.(*streamBinding); ok {
		return line.line, true
	}
	s, ok := v.(string)
	return s, ok
}

const (
	callScratchDepth = 32
	callScratchWidth = 4
)

type machine struct {
	workspaceExperimentState
	typedLoopState
	parallelState
	bytecode                       *bytecodeState
	stringIndex                    stringIndexCursor
	embedded                       *embeddedRun
	extension                      string
	testing                        bool
	propertyCase                   *TestObservation
	testFixture                    bool
	sourceBytes                    int
	sources                        map[string]string
	check                          *checkState
	root                           string
	out                            io.Writer
	scriptArgs                     []string
	input                          io.Reader
	stdin                          *textLineReader
	stdinActive                    bool
	stdinJSONUsed                  bool
	network                        networkPolicy
	env                            map[string]envValue
	clock                          func() time.Time
	readGrants                     map[string]struct{}
	createGrants                   *nativeCreateGrants
	httpTests                      HTTPTestResponses
	callScratch                    *[callScratchDepth][callScratchWidth]any
	nativeCall                     *ast.Expr // current native invocation, for cold-path argument diagnostics
	compactFree                    *compactFrame
	closures                       map[*ast.Expr]*closurePlan
	knownCalls                     map[*ast.Expr]any
	recordLiterals                 map[*ast.Expr]recordLiteralPlan
	hasEnums                       bool
	printCalled                    bool // Print can emit zero bytes; the REPL still treats it as output.
	enumValues                     map[*ast.Expr]*enumValue
	loaded                         map[string]*module
	loading                        map[string]bool
	stepBudgetDelta                int // Relative to DefaultRunSteps; zero preserves the default.
	calls, nesting, steps, written int
}
type frame struct {
	fn          *function
	params      [4]any
	extraParams []any
	scopes      []map[string]any
	compact     *compactFrame
}

const sourceLimit = 1 << 20

// Run executes the package in the directory of the given source file.
func Run(filename string, out io.Writer) error { return RunWithOptions(filename, out, RunOptions{}) }

// RunWithSource attaches the already loaded source line to a diagnostic for
// CLI rendering. It never reopens the file after a failure.
func RunWithSource(filename string, out io.Writer) error {
	return RunWithOptions(filename, out, RunOptions{IncludeSource: true})
}

// DefaultRunSteps is the step limit used for ordinary runs and other runtime modes.
const DefaultRunSteps = 1_000_000

// MaxRunSteps is the largest step limit a native host may request.
const MaxRunSteps = 10_000_000

// RunOptions controls script arguments, host permissions, and runtime options.
type RunOptions struct {
	// ExperimentalBytecode enables the experimental fused native VM.
	ExperimentalBytecode bool
	// ExperimentalBytecodeFusion is retained for compatibility with the
	// earlier experimental API. The VM now always fuses source charges.
	// Unfused execution is available only to internal benchmarks and tests.
	ExperimentalBytecodeFusion bool
	// Args contains only tokens after the program path.
	Args []string
	// Input supplies stdin for a native script run. A nil Input disables it.
	// The runtime does not close this reader.
	Input io.Reader
	// AllowNet contains exact HTTPS hosts or the reserved grant "all".
	AllowNet []string
	// AllowEnv contains exact environment names to snapshot before a native run.
	AllowEnv []string
	// AllowClock grants wall-clock reads for native script runs only.
	AllowClock bool
	// AllowRead enables exact runtime data-file grants relative to the entry
	// script directory. A non-nil empty slice denies every data file. Nil
	// preserves the legacy compiler API only when AllowCreate is also nil.
	// The native CLI always supplies a slice.
	AllowRead []string
	// AllowCreate grants only exact, script-relative new files. Nil denies all.
	// A non-nil slice also selects explicit read authorization, even if empty.
	AllowCreate   []string
	IncludeSource bool
	// TestFixture restricts a subprocess fixture without enabling test assertions.
	TestFixture bool
	// MaxSteps overrides the budget for a native script run. Zero means
	// use DefaultRunSteps. Tests and browser/WASI runs cannot override it.
	MaxSteps int
}

// RunWithOptions executes one package with an independent argument snapshot.
func RunWithOptions(filename string, out io.Writer, options RunOptions) (err error) {
	policy, err := parseNetworkPolicy(options.AllowNet)
	if err != nil {
		return err
	}
	m := machine{network: policy, testFixture: options.TestFixture, input: options.Input}
	if options.ExperimentalBytecodeFusion && !options.ExperimentalBytecode {
		return fmt.Errorf("experimental VM fusion requires the experimental VM")
	}
	if options.ExperimentalBytecode {
		if !ExperimentalVMAvailable {
			return fmt.Errorf("experimental VM is not included; build with -tags nutria_experimental_vm")
		}
		if options.TestFixture {
			return fmt.Errorf("experimental VM is only available for native script runs")
		}
		m.enableBytecode(true)
	}
	if options.AllowClock {
		if options.TestFixture || runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
			return fmt.Errorf("clock access is only available for native script runs")
		}
		m.clock = time.Now
	}
	if options.AllowRead != nil || options.AllowCreate != nil {
		if err := ValidateReadGrants(options.AllowRead); err != nil {
			return err
		}
		if d := CheckReadGrantDirectories(filename, options.AllowRead); d != nil {
			return d
		}
		m.readGrants = make(map[string]struct{}, len(options.AllowRead))
		for _, name := range options.AllowRead {
			m.readGrants[name] = struct{}{}
		}
	}
	if len(options.AllowCreate) != 0 {
		if options.TestFixture || !nativeCreateAvailable {
			return fmt.Errorf("file creation grants require a native Linux or macOS script run")
		}
		if err := ValidateCreateGrants(options.AllowCreate); err != nil {
			return err
		}
		m.createGrants = &nativeCreateGrants{names: make(map[string]struct{}, len(options.AllowCreate))}
		for _, name := range options.AllowCreate {
			m.createGrants.names[name] = struct{}{}
		}
	}
	if options.MaxSteps != 0 {
		if options.MaxSteps < 1 || options.MaxSteps > MaxRunSteps {
			return fmt.Errorf("max steps must be between 1 and %d", MaxRunSteps)
		}
		if options.TestFixture || runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
			return fmt.Errorf("max steps can only be set for a native script run")
		}
		m.stepBudgetDelta = options.MaxSteps - DefaultRunSteps
	}
	if len(options.Args) != 0 {
		if err := checkScriptArgs(options.Args); err != nil {
			return err
		}
		m.scriptArgs = append([]string(nil), options.Args...)
	}
	m.env, err = prepareEnvSnapshot(options.AllowEnv, options.TestFixture)
	if err != nil {
		return err
	}
	defer m.captureDiagnostic(&err)
	entry := m.prepare(filename, out, options.IncludeSource)
	if entry != nil {
		m.call(entry, entry.decl.Name.At, nil)
	}
	return nil
}

func (m *machine) captureDiagnostic(err *error) {
	if v := recover(); v != nil {
		d, ok := v.(*token.Diagnostic)
		if !ok {
			panic(v)
		}
		// A literal URL on this line may contain query credentials.
		if src, found := m.sources[d.At.File]; found && d.Code != token.MissingHTTPFixture && d.Code != token.NetworkDenied {
			line := d.At.Line
			if d.Range.Valid() {
				line = int(d.Range[0])
			}
			d.SourceLine = diagnosticLine(src, line)
		}
		*err = d
	}
}

func (m *machine) prepare(filename string, out io.Writer, includeSource bool) *function {
	pkg, at := m.preparePackage(filename, out, includeSource)
	return m.mainEntry(pkg, at)
}

func (m *machine) mainEntry(pkg *module, at token.Pos) *function {
	if pkg.partial {
		return nil // An incomplete entry package already has a diagnostic.
	}
	if pkg.name != "main" {
		m.fail(at, "entry package must be named main")
	}
	entry := pkg.funcs["Main"]
	if entry == nil {
		m.fail(at, "entry package needs exactly one Main function")
	}
	if len(entry.decl.Params) != 0 {
		m.report(&token.Diagnostic{At: entry.decl.Name.At, Range: entry.decl.Name.Span(), Code: token.ArgumentCount,
			Message: "Main must take no arguments"})
		return nil
	}
	if contract := entry.decl.Return; contract != nil {
		m.report(&token.Diagnostic{
			At: contract.Type.At, Range: contract.Type.Span(), Code: token.InvalidMainReturn,
			Message: "Main cannot declare a return contract",
			Hint:    "Remove the return type. Move any returned value to a helper, or use cli.Fail to report failure.",
		})
	} else if stmt := firstValueReturn(entry.decl.Body); stmt != nil {
		m.report(&token.Diagnostic{
			At: stmt.At, Range: token.WordSpan(stmt.At, stmt.ReturnKeyword()), Code: token.InvalidMainReturn,
			Message: "Main cannot return a value",
			Hint:    "Use bare return to exit successfully, or cli.Fail to report failure.",
		})
	}
	return entry
}

// Follow statement blocks only. A return in a nested closure belongs to
// that closure, not Main.
func firstValueReturn(body []ast.Stmt) *ast.Stmt {
	for i := range body {
		s := &body[i]
		if s.Kind == "ret" && s.Value != nil {
			return s
		}
		if found := firstValueReturn(s.Body); found != nil {
			return found
		}
		if s.Match != nil {
			if found := firstValueReturn(s.Match.Success.Body); found != nil {
				return found
			}
			if found := firstValueReturn(s.Match.Failure.Body); found != nil {
				return found
			}
		}
		for j := range s.Cases {
			if found := firstValueReturn(s.Cases[j].Body); found != nil {
				return found
			}
		}
		if found := firstValueReturn(s.Else); found != nil {
			return found
		}
	}
	return nil
}

func (m *machine) preparePackage(filename string, out io.Writer, includeSource bool) (*module, token.Pos) {
	filename, err := filepath.Abs(filename)
	if err != nil {
		m.fail(token.Pos{File: filename, Line: 1, Column: 1}, "%v", err)
	}
	at := token.Pos{File: filename, Line: 1, Column: 1}
	if !isSource(filename) {
		m.fail(at, "expected a .nutria source file (legacy .nu also accepted)")
	}
	root, err := filepath.EvalSymlinks(filepath.Dir(filename))
	if err != nil {
		m.fail(at, "%v", err)
	}
	filename = filepath.Join(root, filepath.Base(filename))
	at.File = filename
	info, err := os.Lstat(filename)
	_, inOverlay := m.overlay(filename)
	if err != nil && !(os.IsNotExist(err) && inOverlay) {
		m.fail(at, "%v", err)
	}
	if err == nil && !info.Mode().IsRegular() {
		m.fail(at, "entry must be a regular source file")
	}
	m.root, m.extension, m.out = root, filepath.Ext(filename), out
	m.loaded, m.loading = make(map[string]*module), make(map[string]bool)
	if includeSource {
		m.sources = make(map[string]string)
	}
	return m.load(root, at), at
}

func isSource(name string) bool { e := filepath.Ext(name); return e == ".nutria" || e == ".nu" }

// Keep building this fatal diagnostic out of its more than 200 callers, which
// matters for release size.
//
//go:noinline
func (m *machine) fail(at token.Pos, format string, args ...any) {
	panic(&token.Diagnostic{At: at, Message: fmt.Sprintf(format, args...)})
}

// Keep the established Go embedding codes for failures also reported by the CLI.
func (m *machine) runtimeDiagnostic(at token.Pos, code, embeddedCode, message string) *token.Diagnostic {
	if m.embedded != nil {
		code = embeddedCode
	}
	return &token.Diagnostic{At: at, Code: code, Message: message}
}

func (m *machine) boundedRead(path string, max int64, at token.Pos) []byte {
	stat, err := os.Stat(path)
	if err != nil || !stat.Mode().IsRegular() {
		m.fail(at, "expected a regular file: %s", filepath.Base(path))
	}
	f, err := os.Open(path)
	if err != nil {
		m.fail(at, "cannot open %s: %v", filepath.Base(path), err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		m.fail(at, "expected a regular file: %s", filepath.Base(path))
	}
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		m.fail(at, "cannot read %s: %v", filepath.Base(path), err)
	}
	if int64(len(data)) > max {
		m.fail(at, "file exceeds %d byte limit: %s", max, filepath.Base(path))
	}
	return data
}
func (m *machine) relativeParts(path string, at token.Pos) []string {
	if path == "" || filepath.IsAbs(path) || strings.ContainsAny(path, "\\:\x00") {
		m.fail(at, "expected a safe relative path")
	}
	parts := strings.Split(path, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			m.fail(at, "path must not contain empty, . or .. segments")
		}
	}
	return parts
}

func (m *machine) packageLoadError(dir string, at token.Pos, message string) *token.Diagnostic {
	d := &token.Diagnostic{At: at, Message: message}
	if dir != m.root {
		d.Code = token.UnresolvedImport
	}
	return d
}

func (m *machine) inside(base, path string, at token.Pos) string {
	m.relativeParts(path, at)
	resolved, err := filepath.EvalSymlinks(filepath.Join(base, filepath.FromSlash(path)))
	if err != nil {
		d := &token.Diagnostic{At: at, Code: token.UnresolvedImport, Message: fmt.Sprintf("cannot resolve %q: %v", path, err)}
		// A path that starts in a local file or directory is about the local tree.
		first, _, _ := strings.Cut(path, "/")
		if _, missing := os.Lstat(base + "/" + first); os.IsNotExist(missing) {
			d.Hint = foreignImportHint(path)
		}
		panic(d)
	}
	m.requireInside(base, resolved, path, at)
	return resolved
}
func (m *machine) requireInside(base, resolved, path string, at token.Pos) {
	rel, err := filepath.Rel(base, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		m.fail(at, "path escapes the program directory: %q", path)
	}
}
func packageName(s string) bool {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}
func (m *machine) load(dir string, at token.Pos) *module {
	if m.loading[dir] {
		m.fail(at, "import cycle involving %s", filepath.Base(dir))
	}
	if p := m.loaded[dir]; p != nil {
		return p
	}
	if m.check != nil {
		if m.check.halted {
			return &module{partial: true}
		}
		if m.check.visited[dir] {
			return &module{partial: true} // A previous attempt already reported a failure.
		}
		if len(m.check.visited) >= 64 {
			m.check.halted = true
			m.fail(at, "package graph limit exceeded")
		}
		m.check.visited[dir] = true
	}
	if len(m.loading)+len(m.loaded) >= 64 {
		m.fail(at, "package graph limit exceeded")
	}
	m.loading[dir] = true
	defer delete(m.loading, dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		panic(m.packageLoadError(dir, at, fmt.Sprintf("cannot read package directory: %v", err)))
	}
	var files []*ast.Program
	pkg := &module{funcs: map[string]*function{}}
	type sourceFile struct {
		name    string
		regular bool
	}
	inputs := make([]sourceFile, 0, len(entries))
	for _, e := range entries {
		if filepath.Ext(e.Name()) == m.extension {
			inputs = append(inputs, sourceFile{e.Name(), e.Type().IsRegular()})
		}
	}
	if m.check != nil {
		exists := make(map[string]bool, len(inputs))
		for _, input := range inputs {
			exists[input.name] = true
		}
		for path := range m.check.overlay {
			name := filepath.Base(path)
			if filepath.Dir(path) == dir && filepath.Ext(name) == m.extension && !exists[name] {
				inputs = append(inputs, sourceFile{name, true})
			}
		}
		sort.Slice(inputs, func(i, j int) bool { return inputs[i].name < inputs[j].name })
	}
	for i, input := range inputs {
		name := input.name
		path := filepath.Join(dir, name)
		where := token.Pos{File: path, Line: 1, Column: 1}
		if i >= 128 {
			m.fail(where, "package file limit exceeded")
		}
		code, inOverlay := m.overlay(path)
		if !m.tryCheck(func() {
			if !input.regular {
				m.fail(where, "package source must be a regular file")
			}
			if !inOverlay {
				code = string(m.boundedRead(path, sourceLimit, where))
			}
			if len(code) > sourceLimit {
				m.fail(where, "file exceeds %d byte limit: %s", sourceLimit, name)
			}
		}) {
			pkg.partial = true
			continue
		}
		m.sourceBytes += len(code)
		if m.sourceBytes > 8*sourceLimit {
			if m.check != nil {
				m.check.halted = true
			}
			m.fail(where, "total package source exceeds size limit")
		}
		if m.sources != nil {
			m.sources[path] = code
		}
		if !m.tryCheck(func() {
			p, err := Parse(path, code)
			if err != nil {
				panic(err)
			}
			if !packageName(p.Package.Text) {
				m.fail(p.Package.At, "package name must start with a lowercase ASCII letter and contain only lowercase ASCII letters, digits, or underscores")
			}
			if pkg.name == "" {
				pkg.name = p.Package.Text
			}
			if pkg.name != p.Package.Text {
				m.fail(p.Package.At, "inconsistent package names: expected %s", pkg.name)
			}
			files = append(files, p)
		}) {
			pkg.partial = true
		}
	}
	if len(files) == 0 && !pkg.partial {
		panic(m.packageLoadError(dir, at, fmt.Sprintf("no Nutria source files in %s", filepath.Base(dir))))
	}
	m.linkPackage(pkg, files, dir)
	m.loaded[dir] = pkg
	return pkg
}

func (m *machine) linkPackage(pkg *module, files []*ast.Program, dir string) {
	for _, file := range files {
		m.registerEnums(pkg, file.Enums)
	}
	for _, file := range files {
		m.registerRecords(pkg, file.Records)
	}
	var declarations []*function
	var testNames map[string]bool
	if (m.check != nil || m.testing) && dir == m.root {
		testNames = make(map[string]bool)
	}
	for _, file := range files {
		imports := map[string]*module{}
		var importSites map[string]token.Pos
		if len(file.Imports) != 0 {
			importSites = make(map[string]token.Pos, len(file.Imports))
		}
		var ambiguousImports map[string]bool
		for _, spec := range file.Imports {
			a := spec.Alias
			if a.Text == "_" || a.Text == "" {
				m.bindingError(a.At, "import needs a usable alias")
				continue
			}
			if _, ok := imports[a.Text]; ok {
				if m.check != nil {
					if ambiguousImports == nil {
						ambiguousImports = make(map[string]bool)
					}
					ambiguousImports[a.Text] = true
				}
				m.bindingError(a.At, "duplicate import alias %s", a.Text)
				continue
			}
			importSites[a.Text] = a.At
			if standard := standardModule(spec.Path); standard != nil {
				imports[a.Text] = standard
				continue
			}
			if virtual, ok := m.workspaceImport(spec.Path, a.At); ok {
				imports[a.Text] = virtual
				continue
			}
			if m.embedded != nil {
				if host := m.embedded.host; host != nil && host.modules[spec.Path] != nil {
					imports[a.Text] = host.modules[spec.Path]
					continue
				}
				panic(&token.Diagnostic{At: a.At, Hint: foreignImportHint(spec.Path),
					Message: fmt.Sprintf("embedded runs accept only standard-library imports and registered host modules; %q is not available", spec.Path)})
			}
			if !m.tryCheck(func() { imports[a.Text] = m.load(m.inside(m.root, spec.Path, a.At), a.At) }) {
				imports[a.Text] = &module{partial: true}
			}
		}
		m.linkRecordContracts(pkg, file.Records, imports, ambiguousImports)
		if testNames != nil {
			for _, decl := range file.Tests {
				name := decl.Name.Text
				if strings.TrimSpace(name) == "" || len(name) > 128 || strings.ContainsAny(name, "\r\n\x00") {
					m.fail(decl.Name.At, "test name must be nonempty, single line, and at most 128 bytes")
				}
				if testNames[name] {
					m.fail(decl.Name.At, "duplicate test name %q", name)
				}
				if len(pkg.tests) >= 128 {
					m.fail(decl.Name.At, "test block limit exceeded")
				}
				testNames[name] = true
				pkg.hasTests = true
				testFunc := ast.Function{Name: decl.Name, Body: decl.Body, Params: decl.Inputs}
				var domains []propertyDomain
				if len(decl.Domains) != 0 {
					var ok bool
					domains, ok = m.resolvePropertyDomains(pkg, imports, decl.Domains)
					if !ok {
						continue
					}
				}
				for i, param := range decl.Inputs {
					kind := token.Token{Text: "Int", At: param.At, End: param.End}
					if len(decl.Domains) != 0 && decl.Domains[i].Name.Text != "" {
						kind = decl.Domains[i].Name
					}
					testFunc.Contracts = append(testFunc.Contracts, ast.ParameterContract{Index: i, Type: kind})
				}
				fn := m.newFunction(testFunc, pkg, imports, importSites, ambiguousImports)
				fn.testDomains = domains
				pkg.tests = append(pkg.tests, fn)
			}
		}
		for _, decl := range file.Functions {
			if decl.Name.Text == "_" {
				m.bindingError(decl.Name.At, "function name cannot be _")
				continue
			}
			if decl.Receiver.Text != "" {
				if fn := m.registerMethod(decl, pkg, imports, importSites, ambiguousImports); fn != nil {
					declarations = append(declarations, fn)
				}
				continue
			}
			if pkg.enums[decl.Name.Text] != nil {
				m.bindingError(decl.Name.At, "%s is already declared as an enum", decl.Name.Text)
				continue
			}
			if pkg.records[decl.Name.Text] != nil {
				m.bindingError(decl.Name.At, "%s is already declared as a record", decl.Name.Text)
				continue
			}
			if _, ok := pkg.funcs[decl.Name.Text]; ok {
				if m.check != nil {
					if pkg.ambiguous == nil {
						pkg.ambiguous = make(map[string]bool)
					}
					pkg.ambiguous[decl.Name.Text] = true
				}
				m.bindingError(decl.Name.At, "duplicate function %s", decl.Name.Text)
				continue
			}
			fn := m.newFunction(decl, pkg, imports, importSites, ambiguousImports)
			pkg.funcs[decl.Name.Text] = fn
			declarations = append(declarations, fn)
		}
	}
	m.rejectRequiredRecordCycles(pkg, files)
	if typedJSONEnabled {
		m.finalizeTypedJSONRecords(pkg, files)
	}
	for _, fn := range declarations {
		m.validateBindings(fn)
	}
	// Test bodies are checked on execution, or ahead of it by CheckOptions.Tests.
	// Editor queries always need their lexical scope and declared
	// finite-domain parameters.
	if m.check != nil && (m.check.tests || m.check.definition != nil) {
		for _, fn := range pkg.tests {
			m.validateBindings(fn)
		}
	}
}
func (m *machine) newFunction(decl ast.Function, pkg *module, imports map[string]*module, importSites map[string]token.Pos, ambiguousImports map[string]bool) *function {
	var returnEnum *enumType
	var returnRecord *recordType
	var typedReturn typedJSONContractState
	richReturn := false
	if typedJSONEnabled && decl.Return != nil {
		typedReturn, richReturn = m.linkTypedJSONContract(pkg, imports, decl.Return.Type)
	}
	returnTimestamp := decl.Return != nil && isTimestampContract(imports, decl.Return.Type.Text)
	if decl.Return != nil && !richReturn && !returnTimestamp && !knownReturnContract(decl.Return.Type.Text) {
		returnEnum = enumContract(pkg, imports, decl.Return.Type.Text)
		returnRecord = recordContract(pkg, imports, decl.Return.Type.Text)
		if returnEnum == nil && returnRecord == nil {
			m.bindingError(decl.Return.Type.At, "unknown return contract %s; expected Int, Float, Bool, String, List, Dict, Set, Tuple, Result, datetime.Timestamp, or a declared enum or record", decl.Return.Type.Text)
		}
		m.linkRecordContractUse(decl.Return.Type, returnRecord, ambiguousImports)
	}
	var contracts []parameterContract
	if len(decl.Contracts) != 0 {
		contracts = make([]parameterContract, 0, len(decl.Contracts))
		for _, c := range decl.Contracts {
			if typedJSONEnabled {
				if shape, ok := m.linkTypedJSONContract(pkg, imports, c.Type); ok {
					contracts = append(contracts, parameterContract{typedJSONContractState: shape, slot: c.Index, kind: c.Type.Text})
					continue
				}
			}
			var expected *enumType
			var record *recordType
			timestamp := isTimestampContract(imports, c.Type.Text)
			if !timestamp && !knownContract(c.Type.Text) {
				expected = enumContract(pkg, imports, c.Type.Text)
				record = recordContract(pkg, imports, c.Type.Text)
				if expected == nil && record == nil {
					m.bindingError(c.Type.At, "unknown parameter contract %s; expected Int, Float, Bool, String, List, Dict, Set, Tuple, datetime.Timestamp, or a declared enum or record", c.Type.Text)
					continue
				}
			}
			m.linkRecordContractUse(c.Type, record, ambiguousImports)
			contracts = append(contracts, parameterContract{slot: c.Index, kind: c.Type.Text, enum: expected, record: record, timestamp: timestamp})
		}
	}
	var paramSlots map[string]int
	for i, name := range decl.Params {
		if name.Text == "_" {
			continue
		}
		if _, exists := paramSlots[name.Text]; exists {
			m.bindingError(name.At, "duplicate parameter %s", name.Text)
			continue
		}
		if paramSlots == nil {
			paramSlots = make(map[string]int, len(decl.Params))
		}
		paramSlots[name.Text] = i
	}
	return &function{typedReturn: typedReturn, decl: decl, pkg: pkg, imports: imports, importSites: importSites, ambiguousImports: ambiguousImports, paramSlots: paramSlots, contracts: contracts, returnEnum: returnEnum, returnRecord: returnRecord, returnTimestamp: returnTimestamp}
}

func exported(s string) bool { r, _ := utf8.DecodeRuneInString(s); return unicode.IsUpper(r) }

func (m *machine) step(at token.Pos) { m.charge(at, 1) }
func (m *machine) charge(at token.Pos, n int) {
	if e := m.embedded; e != nil && e.done != nil {
		select {
		case <-e.done:
			panic(embeddedCancellation{e.ctx.Err()})
		default:
		}
	}
	limit := DefaultRunSteps + m.stepBudgetDelta
	if n > limit-m.steps && !(parallelExperimentEnabled && replenishParallelBudget(m, n)) {
		panic(m.runtimeDiagnostic(at, token.StepLimit, token.EmbeddedStepLimit,
			fmt.Sprintf("execution step limit exceeded (configured limit: %d)", limit)))
	}
	m.steps += n
}
func (m *machine) call(fn *function, at token.Pos, args []any, argExprs ...*ast.Expr) any {
	if parallelExperimentEnabled && m.parallelWorkerActive() {
		m.guardParallelFunction(fn, at)
	}
	if len(args) != len(fn.decl.Params) {
		offset := 0
		if fn.decl.Receiver.Text != "" {
			offset = 1
		}
		panic(wrongArgumentCount(at, fn.decl.Name.Text, len(fn.decl.Params)-offset, len(args)-offset))
	}
	m.calls++
	defer func() { m.calls-- }()
	if m.calls > 128 {
		m.fail(at, "call depth limit exceeded")
	}
	if len(fn.contracts) != 0 {
		m.checkContracts(fn, at, args, argExprs)
	}
	// A call owns its parameter bindings, even when the caller reuses
	// its arguments slice. Values themselves are still shallowly shared.
	f := frame{fn: fn}
	f.bindArgs(args)
	value, outcome, ranVM := m.tryBytecode(fn, args)
	if !ranVM {
		for {
			if fn.compactLocals {
				value, outcome = m.callCompact(&f)
			} else {
				value, outcome = m.block(&f, fn.decl.Body, nil)
			}
			// blockWhen has unwound every scope before reentry.
			if !tailEnabled || outcome != flowTail {
				break
			}
		}
	}
	if fn.decl.Return != nil && outcome != flowReturn {
		failReturnContract(fn, fn.decl.Return.Close, "}", "no value returned")
	}
	return value
}

// A self jump has the same arity, so reuse any existing overflow slots.
func (f *frame) bindArgs(args []any) {
	copy(f.params[:], args)
	if len(args) > len(f.params) {
		f.extraParams = append(f.extraParams[:0], args[len(f.params):]...)
	}
}

func (f *frame) find(name string, borrowLine bool) (any, bool) {
	if name == "_" {
		return nil, false
	}
	if f.compact != nil {
		for i := f.compact.used - 1; i >= 0; i-- {
			if f.compact.bindings[i].name == name {
				return resolveStreamBinding(f.compact.bindings[i].value, borrowLine), true
			}
		}
	} else {
		for i := len(f.scopes) - 1; i >= 0; i-- {
			if v, ok := f.scopes[i][name]; ok {
				return resolveStreamBinding(v, borrowLine), true
			}
		}
	}
	if slot, ok := f.fn.paramSlots[name]; ok {
		if slot < len(f.params) {
			return f.params[slot], true
		}
		return f.extraParams[slot-len(f.params)], true
	}
	if v, ok := f.fn.captured[name]; ok {
		return v, true
	}
	if v, ok := f.fn.imports[name]; ok {
		return v, true
	}
	if v, ok := f.fn.pkg.funcs[name]; ok {
		return v, true
	}
	v, ok := core[name]
	return v, ok
}
func (f *frame) declare(name string, value any) {
	if name == "_" {
		return
	}
	if f.compact != nil {
		f.compact.bindings[f.compact.used] = localBinding{name, value}
		f.compact.used++
		return
	}
	i := len(f.scopes) - 1
	if f.scopes[i] == nil {
		f.scopes[i] = make(map[string]any)
	}
	f.scopes[i][name] = value
}

func (f *frame) assign(name string, v any) bool {
	if name == "_" {
		return true
	}
	if f.compact != nil {
		for i := f.compact.used - 1; i >= 0; i-- {
			if f.compact.bindings[i].name == name {
				f.compact.bindings[i].value = v
				return true
			}
		}
	} else {
		for i := len(f.scopes) - 1; i >= 0; i-- {
			if _, ok := f.scopes[i][name]; ok {
				f.scopes[i][name] = v
				return true
			}
		}
	}
	if slot, ok := f.fn.paramSlots[name]; ok {
		if slot < len(f.params) {
			f.params[slot] = v
		} else {
			f.extraParams[slot-len(f.params)] = v
		}
		return true
	}
	return false
}

type flow uint8

const (
	flowNext flow = iota
	flowReturn
	flowBreak
	flowContinue
	flowTail
	flowSkipArm // internal to guarded ordinary match
)

func (m *machine) block(f *frame, stmts []ast.Stmt, scope map[string]any) (any, flow) {
	return m.blockWhen(f, stmts, scope, nil)
}

func (m *machine) blockWhen(f *frame, stmts []ast.Stmt, scope map[string]any, guard *ast.Expr) (any, flow) {
	// Validated functions with no local bindings need no scope stack.
	if f.fn != nil && f.fn.noLocals && scope == nil {
		return m.runBlock(f, stmts, guard)
	}
	floor := 0
	if f.compact == nil {
		f.scopes = append(f.scopes, scope)
	} else {
		floor = f.compact.used
	}
	defer func() {
		if f.compact != nil {
			f.compact.reset(floor)
		} else {
			i := len(f.scopes) - 1
			f.scopes[i] = nil
			f.scopes = f.scopes[:i]
		}
	}()
	return m.runBlock(f, stmts, guard)
}

func (m *machine) runBlock(f *frame, stmts []ast.Stmt, guard *ast.Expr) (any, flow) {
	if guard != nil && !m.boolean(guard.At, m.eval(f, guard)) {
		return nil, flowSkipArm
	}
	for _, s := range stmts {
		m.step(s.At)
		switch s.Kind {
		case "ret":
			if s.Value == nil {
				if f.fn.decl.Return != nil {
					failReturnContract(f.fn, s.At, s.ReturnKeyword(), "no value returned")
				}
				return nil, flowReturn
			}
			value := m.eval(f, s.Value)
			if tailEnabled && value == flowTail {
				return nil, flowTail
			}
			if isClosure(value) {
				panic(closureReturnDiagnostic(s.Value))
			}
			if f.fn.decl.Return != nil {
				m.checkReturnContract(f.fn, s.At, s.ReturnKeyword(), value)
			}
			return value, flowReturn
		case "break":
			return nil, flowBreak
		case "continue":
			return nil, flowContinue
		case "expr":
			if _, isResult := m.eval(f, s.Value).(inputResult); isResult {
				panic(discardedResult(s))
			}
		case "let":
			f.declare(s.Names[0].Text, m.eval(f, s.Value))
		case "letTuple":
			m.unpackTuple(f, s)
		case "assign":
			name := s.Names[0]
			var value any
			if s.Op == "" {
				value = m.eval(f, s.Value)
			} else {
				// Lexical validation restricts this to existing locals.
				current, _ := f.find(name.Text, false)
				m.step(s.At)
				value = m.binary(s.At, s.Op, current, m.eval(f, s.Value))
			}
			if !f.assign(name.Text, value) {
				m.fail(name.At, "assignment to undeclared local %q; use let to declare it", name.Text)
			}
		case "indexAssign":
			container := m.eval(f, s.Target.Args[0])
			key := m.eval(f, s.Target.Args[1])
			if xs, ok := container.(*list); ok {
				m.assignListIndex(f, s, xs, key)
				break
			}
			if s.Op == "" {
				m.assignIndex(s.At, container, key, m.eval(f, s.Value))
			} else {
				d := m.assignmentDict(s.At, container)
				key = m.key(s.At, key)
				current, exists := d.items[key]
				if !exists {
					m.fail(s.At, "missing dictionary key in compound assignment")
				}
				m.step(s.At)
				value := m.binary(s.At, s.Op, current, m.eval(f, s.Value))
				// The captured dictionary and key may have aliases. Updating
				// an existing entry cannot change its iteration order.
				d.items[key] = value
			}
		case "if":
			body := s.Else
			if m.boolean(s.Value.At, m.eval(f, s.Value)) {
				body = s.Body
			}
			if value, signal := m.block(f, body, nil); signal != flowNext {
				return value, signal
			}
		case "match":
			if value, signal := m.matchResult(f, s); signal != flowNext {
				return value, signal
			}
		case "matchValue":
			if value, signal := m.matchValue(f, s); signal != flowNext {
				return value, signal
			}
		case "for", "forCondition":
			if value, returned := m.loop(f, s); returned {
				return value, flowReturn
			}
		}
	}
	return nil, flowNext
}

// Shared one-code-point values avoid allocating or retaining the input string.
var asciiLoopValues = func() (values [128]any) {
	for i := range values {
		values[i] = string(rune(i))
	}
	return values
}()

func (m *machine) loop(f *frame, s ast.Stmt) (result any, returned bool) {
	if s.Kind == "forCondition" {
		for m.boolean(s.Value.At, m.eval(f, s.Value)) {
			m.step(s.At)
			value, signal := m.block(f, s.Body, nil)
			switch signal {
			case flowBreak:
				return nil, false
			case flowReturn:
				return value, true
			}
		}
		return nil, false
	}
	iterable := m.eval(f, s.Value)
	if typedLoopExperimentEnabled && m.tryTypedLoop(f, s, iterable) {
		return nil, false
	}
	// Each invocation owns its storage. After block pops the scope, clear
	// all bindings before the next iteration; closures only retain scalars.
	var scope map[string]any
	floor := 0
	if f.compact != nil {
		floor = f.compact.used
	}
	runBody := func() bool {
		resultValue, signal := m.block(f, s.Body, scope)
		if f.compact != nil {
			f.compact.reset(floor)
		} else {
			clear(scope)
		}
		if signal == flowReturn {
			result, returned = resultValue, true
		}
		return signal == flowReturn || signal == flowBreak
	}
	each := func(key, value any) bool {
		m.step(s.At)
		if f.compact != nil {
			i := 0
			if len(s.Names) == 2 {
				f.declare(s.Names[0].Text, key)
				i++
			}
			f.declare(s.Names[i].Text, value)
			return runBody()
		}
		if scope == nil {
			scope = make(map[string]any)
		}
		if len(s.Names) == 2 {
			scope[s.Names[0].Text] = key
			scope[s.Names[1].Text] = value
		} else {
			scope[s.Names[0].Text] = value
		}
		delete(scope, "_")
		return runBody()
	}
	switch v := iterable.(type) {
	case halfOpenInterval:
		if len(s.Names) != 1 {
			m.fail(s.At, "range iteration takes one binding")
		}
		// i is strictly below end, so incrementing cannot overflow.
		for i := v.start; i < v.end; i++ {
			if each(nil, i) {
				break
			}
		}
	case interval:
		if len(s.Names) != 1 {
			m.fail(s.At, "range iteration takes one binding")
		}
		for i := v.start; ; {
			if each(nil, i) {
				break
			}
			if i == v.end {
				break
			}
			next, ok := addInt(i, v.step)
			if !ok || (v.step > 0 && next > v.end) || (v.step < 0 && next < v.end) {
				break
			}
			i = next
		}
	case string:
		// Keep positions consistent with Len and indexing, not byte offsets.
		// Construct each one-code-point string without retaining the input.
		if len(s.Names) == 1 {
			for _, r := range v {
				var value any
				if r < rune(len(asciiLoopValues)) {
					value = asciiLoopValues[r]
				} else {
					value = string(r)
				}
				if each(nil, value) {
					break
				}
			}
			break
		}
		var index int64
		for _, r := range v {
			if each(index, string(r)) {
				break
			}
			index++
		}
	case *list:
		v.iterating++
		defer func() { v.iterating-- }()
		if len(s.Names) == 1 {
			for i := 0; i < v.length(); i++ {
				item := v.item(i)
				if each(nil, item) {
					break
				}
			}
			break
		}
		for i := 0; i < v.length(); i++ {
			item := v.item(i)
			if each(int64(i), item) {
				break
			}
		}
	case *ordered:
		if v.set && len(s.Names) != 1 {
			m.fail(s.At, "set iteration takes one binding")
		}
		v.iterating++
		defer func() { v.iterating-- }()
		for _, key := range v.keys {
			item := v.items[key]
			if v.set || len(s.Names) == 1 {
				item = key
			}
			if each(key, item) {
				break
			}
		}
	case textLines:
		if len(s.Names) != 1 {
			if v.stdin {
				stdinError(s.At, "StdinLines", "iteration takes one binding")
			}
			m.fail(s.At, "text.Lines iteration takes one binding")
		}
		name := s.Names[0].Text
		var binding streamBinding
		m.loopTextLines(s.At, v, func(line string) bool {
			m.step(s.At)
			if f.compact != nil {
				if name != "_" {
					binding.line, binding.boxed = line, nil
					f.declare(name, &binding)
				}
				return runBody()
			}
			if scope == nil {
				scope = make(map[string]any)
			}
			if name != "_" {
				// The reader already copied the line out of its reusable buffer.
				// Only reuse the holder, never the bytes of any retained String.
				binding.line, binding.boxed = line, nil
				scope[name] = &binding
			}
			return runBody()
		})
	case jsonStdinItems:
		if len(s.Names) != 1 {
			m.fail(s.At, "json.TryStdinItems iteration takes one binding")
		}
		m.loopStdinJSONItems(v, func(item inputResult) bool { return each(nil, item) })
	case textTryLines:
		if len(s.Names) != 1 {
			m.fail(s.At, "text.TryLines iteration takes one binding")
		}
		m.loopTryTextLines(v, func(line inputResult) bool { return each(nil, line) })
	default:
		m.fail(s.At, "for expected a range, string, list, dictionary, set, or input stream; got %s", typeName(iterable))
	}
	return result, returned
}
func (m *machine) eval(f *frame, e *ast.Expr) any {
	return m.evalArg(f, e, false)
}

const maxEvalNesting = 512

func (m *machine) evalArg(f *frame, e *ast.Expr, borrowLine bool) any {
	m.step(e.At)
	// A leaf still occupies one logical level, but it cannot evaluate a
	// child. Check the original boundary before lookup or literal parsing.
	if m.nesting >= maxEvalNesting {
		m.fail(e.At, "expression evaluation limit exceeded")
	}
	if typedJSONEnabled && e.Kind == "typedJSONTarget" {
		return e.StringValue
	}
	switch e.Kind {
	case "identifier":
		if v, ok := f.find(e.Text, borrowLine); ok {
			return v
		}
		m.fail(e.At, "undefined name %s", e.Text)
		return nil
	case "string":
		return e.StringValue
	case "integer":
		return m.intLiteral(e)
	case "float":
		return m.floatLiteral(e)
	case "true":
		return true
	case "false":
		return false
	case "null":
		return nil
	case "enumVariant":
		// A resolved variant is a constant; its qualifier isn't evaluated.
		return m.enumValues[e]
	default:
		if e.Kind == "membership" {
			return m.evalMembership(f, e)
		}
		return m.evalExpr(f, e, borrowLine)
	}
}

// Only expressions that may evaluate child expressions or construct values
// need a live nesting frame. Restore it on every return, including failures.
func (m *machine) evalExpr(f *frame, e *ast.Expr, borrowLine bool) any {
	m.nesting++
	defer func() { m.nesting-- }()
	switch e.Kind {
	case "closure":
		return m.closeFunction(f, e)
	case "unary":
		return m.unary(f, e)
	case "binary":
		a := m.eval(f, e.Args[0])
		if e.Text == "&&" {
			return m.boolean(e.At, a) && m.boolean(e.At, m.eval(f, e.Args[1]))
		}
		if e.Text == "||" {
			return m.boolean(e.At, a) || m.boolean(e.At, m.eval(f, e.Args[1]))
		}
		return m.binary(e.At, e.Text, a, m.eval(f, e.Args[1]))
	case "record":
		return m.constructRecord(f, e)
	case "member":
		value, _ := m.member(f, e, m.eval(f, e.Args[0]), false)
		return value
	case "call":
		return m.evalCall(f, e)
	case "tuple":
		return m.constructTuple(f, e)
	case "list":
		out := make([]any, 0, len(e.Args))
		for _, item := range e.Args {
			value := m.eval(f, item)
			m.requireStorable(item.At, value)
			out = append(out, value)
		}
		return &list{boxed: out}
	case "set", "dict":
		isSet := e.Kind == "set"
		size := len(e.Args) / 2
		var v *ordered
		// Dictionary literals know their final cardinality if they succeed.
		// Cap eager allocation, since a large literal can fail or stop on a
		// small execution budget before reaching most of its entries.
		if !isSet && size >= 2 && size <= 64 {
			v = newOrderedSized(false, size)
		} else {
			v = newOrdered(isSet)
		}
		for i := 0; i < len(e.Args); i++ {
			key := m.key(e.Args[i].At, m.eval(f, e.Args[i]))
			if v.set {
				v.put(key, nil)
				continue
			}
			if _, ok := v.items[key]; ok {
				m.fail(e.Args[i].At, "duplicate dictionary key")
			}
			i++
			value := m.eval(f, e.Args[i])
			m.requireStorable(e.Args[i].At, value)
			v.put(key, value)
		}
		return v
	case "index":
		return m.index(e.At, e.Args[1], m.eval(f, e.Args[0]), m.eval(f, e.Args[1]))
	case "halfOpenRange":
		var bounds [2]int64
		for i, x := range e.Args {
			v, ok := m.eval(f, x).(int64)
			if !ok {
				m.fail(x.At, "range values must be integers")
			}
			bounds[i] = v
		}
		return halfOpenInterval{start: bounds[0], end: bounds[1]}
	case "range":
		var values []int64
		for _, x := range e.Args {
			v, ok := m.eval(f, x).(int64)
			if !ok {
				m.fail(x.At, "range values must be integers")
			}
			values = append(values, v)
		}
		start, end := values[0], values[1]
		step := int64(1)
		if start > end {
			step = -1
		}
		if len(values) == 3 {
			step = values[2]
		}
		if step == 0 || start < end && step < 0 || start > end && step > 0 {
			m.fail(e.At, "range step must move toward the endpoint and must not be zero")
		}
		return interval{start, end, step}
	}
	return nil
}

// Keep argument scratch and its deferred cleanup off the evaluation path
// for arithmetic, comparisons and other non-call expressions.
func (m *machine) evalCall(f *frame, e *ast.Expr) any {
	callee := e.Args[0]
	var target any
	var receiver *recordValue
	if m.knownCalls != nil {
		target = m.knownCalls[e]
	}
	tail := false
	if target == nil {
		if m.recordLiterals != nil && callee.Kind == "member" {
			target, receiver = m.callMember(f, callee)
		} else {
			target = m.eval(f, callee)
		}
	} else {
		// Preserve the skipped identifier or member and alias steps, including the
		// diagnostic locations for exact budget and nesting boundaries.
		m.step(callee.At)
		if m.nesting >= 512 {
			m.fail(callee.At, "expression evaluation limit exceeded")
		}
		if tailEnabled && target == f.fn {
			// Only the binder may cache a direct named self call.
			tail = true
		} else {
			alias := callee.Args[0]
			m.step(alias.At)
			if m.nesting >= 511 {
				m.fail(alias.At, "expression evaluation limit exceeded")
			}
		}
	}
	offset := 0
	if receiver != nil {
		offset = 1
	}
	n := len(e.Args) - 1 + offset
	var args []any
	if n != 0 {
		if n <= callScratchWidth && m.nesting <= callScratchDepth {
			// Calls entered while evaluating arguments or running a
			// callee use a deeper slot; they cannot overwrite ours.
			if m.callScratch == nil {
				m.callScratch = new([callScratchDepth][callScratchWidth]any)
			}
			args = m.callScratch[m.nesting-1][:n:n]
			defer clear(args)
		} else {
			args = make([]any, n)
		}
	}
	if receiver != nil {
		args[0] = receiver
	}
	_, acceptsLine := target.(lineBuiltin)
	for i, x := range e.Args[1:] {
		args[i+offset] = m.evalArg(f, x, acceptsLine)
	}
	// Keep plain native calls on a short path; span-aware native values are
	// uncommon and take the general callable dispatch below.
	if v, ok := target.(builtin); ok {
		if parallelExperimentEnabled && m.parallelWorkerActive() {
			m.guardParallelNative(v, e.At)
		}
		return v(m, e.At, args)
	}
	switch v := target.(type) {
	case *function:
		// Only a binder-marked whole return can produce this private
		// signal. The ordinary evaluator already staged arguments in order.
		if tail {
			if parallelExperimentEnabled && m.parallelWorkerActive() {
				m.guardParallelFunction(v, e.At)
			}
			if len(v.contracts) != 0 {
				m.checkContracts(v, e.At, args, e.Args[1:])
			}
			f.bindArgs(args)
			return flowTail
		}
		return m.call(v, e.At, args, e.Args[1:]...)
	case lineBuiltin:
		if parallelExperimentEnabled && m.parallelWorkerActive() {
			m.guardParallelNative(v, e.At)
		}
		return v(m, e.At, args)
	case spanBuiltin:
		if parallelExperimentEnabled && m.parallelWorkerActive() {
			m.guardParallelNative(v, e.At)
		}
		return m.callSpanBuiltin(v, e, args)
	}
	m.fail(e.At, "cannot call %s", typeName(target))
	return nil
}

// Keep panic-safe span bookkeeping out of the ordinary call path. A nested
// span-aware invocation restores its caller's site even on failure.
func (m *machine) callSpanBuiltin(v spanBuiltin, e *ast.Expr, args []any) any {
	prior := m.nativeCall
	m.nativeCall = e
	defer func() { m.nativeCall = prior }()
	return v(m, e.At, args)
}

var core = map[string]builtin{
	"Print": func(m *machine, at token.Pos, args []any) any {
		m.printCalled = true
		for _, v := range args {
			m.write(at, v)
		}
		return nil
	},
	"Println": func(m *machine, at token.Pos, args []any) any {
		for i, v := range args {
			if i > 0 {
				m.write(at, " ")
			}
			m.write(at, v)
		}
		m.write(at, "\n")
		return nil
	},
	"Len": func(m *machine, at token.Pos, args []any) any {
		if len(args) != 1 {
			panic(wrongArgumentCount(at, "Len", 1, len(args)))
		}
		switch v := args[0].(type) {
		case string:
			return int64(utf8.RuneCountInString(v))
		case *list:
			return int64(v.length())
		case *ordered:
			return int64(len(v.keys))
		}
		panic(invalidLenType(at))
	},
}

func (m *machine) write(at token.Pos, v any) {
	m.writeValue(at, v, false)
}

func (m *machine) writeValue(at token.Pos, v any, repr bool) {
	// A top-level plain string needs no recursive rendering or copy.
	if text, ok := v.(string); ok && !repr {
		m.step(at)
		if len(text) > sourceLimit || m.written+len(text) > 16*sourceLimit {
			m.fail(at, "output size limit exceeded")
		}
		m.writeOutputText(at, text)
		return
	}
	var b strings.Builder
	var render func(any, int)
	appendText := func(s string) {
		if b.Len()+len(s) > sourceLimit || m.written+b.Len()+len(s) > 16*sourceLimit {
			m.fail(at, "output size limit exceeded")
		}
		b.WriteString(s)
	}
	render = func(v any, depth int) {
		m.step(at)
		if depth > 128 {
			m.fail(at, "display nesting limit exceeded")
		}
		switch x := v.(type) {
		case nil:
			appendText("null")
		case string:
			if repr {
				appendText(strconv.Quote(x))
			} else {
				appendText(x)
			}
		case float64:
			if repr {
				appendText(floatText(x))
			} else {
				appendText(fmt.Sprint(x))
			}
		case *list:
			appendText("[")
			for i := 0; i < x.length(); i++ {
				y := x.item(i)
				if i > 0 {
					appendText(", ")
				}
				render(y, depth+1)
			}
			appendText("]")
		case *tupleValue:
			appendText("(")
			for i, y := range x.items {
				if i > 0 {
					appendText(", ")
				}
				render(y, depth+1)
			}
			appendText(")")
		case *ordered:
			appendText("{")
			for i, key := range x.keys {
				if i > 0 {
					appendText(", ")
				}
				render(key, depth+1)
				if !x.set {
					appendText(": ")
					render(x.items[key], depth+1)
				}
			}
			appendText("}")
		case *enumValue:
			appendText(x.kind.name.Text)
			appendText(".")
			appendText(x.name.Text)
		case *recordValue:
			appendText(x.kind.name.Text + " {")
			for i, field := range x.kind.fields {
				if i > 0 {
					appendText(",")
				}
				appendText(" " + field.Name.Text + ": ")
				render(x.values[i], depth+1)
			}
			if len(x.values) > 0 {
				appendText(" ")
			}
			appendText("}")
		case *module:
			appendText("<package " + x.name + ">")
		case *function:
			appendText("<function " + x.decl.Name.Text + ">")
		case builtin, lineBuiltin, spanBuiltin:
			appendText("<builtin>")
		case *regexPattern:
			appendText("<compiled regex>")
		case *randomGenerator:
			appendText("<random generator>")
		case *globPattern:
			appendText("<compiled glob>")
		case *textReplacer:
			appendText("<text replacer>")
		case *timestampValue:
			appendText("<timestamp>")
		case durationValue:
			appendText("<duration>")
		case inputResult:
			if x.failure == nil {
				appendText("<result ok>")
			} else {
				appendText("<result error: " + x.failure.code + ">")
			}
		case halfOpenInterval:
			appendText(fmt.Sprintf("%d..<%d", x.start, x.end))
		case interval:
			appendText(fmt.Sprintf("%d..%d..%d", x.start, x.end, x.step))
		default:
			appendText(fmt.Sprint(v))
		}
	}
	render(v, 0)
	m.writeOutputText(at, b.String())
}

// Both rendering paths use the same writer, accounting and diagnostics.
func (m *machine) writeOutputText(at token.Pos, text string) {
	n, err := io.WriteString(m.out, text)
	m.written += n
	if err != nil {
		m.fail(at, "cannot write output: %v", err)
	}
	if n != len(text) {
		m.fail(at, "could not write complete output")
	}
}
