package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/nutria-lang/nutriac/compiler"
	"github.com/nutria-lang/nutriac/lexer"
	"github.com/nutria-lang/nutriac/token"
)

const suiteManifest = ".nutria-tests.json"
const suiteFileLimit = 1 << 20
const suiteCopyLimit = 16 << 20

type testManifest struct {
	Fixtures map[string][]string
	HTTP     map[string]map[string]compiler.HTTPTestFixture
	Fatal    []fatalFixture
}

type fatalFixture struct {
	Name   string
	Entry  string
	Files  []string // Additional source and data file paths, relative to Entry.
	Report string   // Optional seeded output to preserve, relative to Entry.
}

type suiteCase struct {
	name     string
	property *compiler.PropertySpec
	stage    func(func(entry string) error) error // nil for a fatal fixture
	run      func([]compiler.PropertyValue) (compiler.TestObservation, error)
}

func runTestSuite(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("nutria test", flag.ContinueOnError)
	flags.SetOutput(io.Discard) // Help text is maintained in help.go.
	format := flags.String("diagnostic-format", "text", "")
	match := flags.String("match", "", "")
	seedText := flags.String("seed", strconv.FormatUint(compiler.DefaultPropertySeed, 10), "")
	replay := flags.String("replay", "", "")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return showHelp(stdout, stderr, "auto", testHelp)
		}
		fmt.Fprintln(stderr, safeText(err.Error(), 240))
		usageHint(stderr, "nutria test [OPTIONS] <file.nutria>", "nutria test")
		return 2
	}
	if flags.NArg() != 1 || (*format != "text" && *format != "json") {
		usageHint(stderr, "nutria test [OPTIONS] <file.nutria>", "nutria test")
		return 2
	}
	seed, err := strconv.ParseUint(*seedText, 10, 64)
	if err != nil {
		writeDiagnostic(stderr, fmt.Errorf("--seed needs an unsigned decimal 64-bit integer"), *format, false)
		return 2
	}
	var replayRequested bool
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "replay" {
			replayRequested = true
		}
	})
	if replayRequested && (*replay == "" || *match == "") {
		writeDiagnostic(stderr, fmt.Errorf("--replay needs exact property values and an exact --match name"), *format, false)
		return 2
	}
	cases, err := prepareTestSuite(flags.Arg(0))
	if err != nil {
		writeDiagnostic(stderr, err, *format, useColor(stderr, "auto"))
		return 2
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetEscapeHTML(false)
	passed, failed := 0, 0
	for _, test := range cases {
		if *match != "" && test.name != *match {
			continue
		}
		var failure *compiler.PropertyFailure
		var coverage *compiler.PropertyCoverage
		var err error
		if test.property != nil {
			var exact []compiler.PropertyValue
			if replayRequested {
				var replayErr error
				exact, replayErr = test.property.ParseReplay(*replay)
				if replayErr != nil {
					writeDiagnostic(stderr, replayErr, *format, false)
					return 2
				}
			}
			var counts compiler.PropertyCoverage
			counts, failure, err = compiler.CheckPropertyValues(*test.property, seed, exact, test.run)
			if counts.Attempts != 0 {
				coverage = &counts
			}
		} else {
			if replayRequested {
				writeDiagnostic(stderr, fmt.Errorf("--replay requires a property test, not %q", test.name), *format, false)
				return 2
			}
			_, err = test.run(nil)
		}
		if err == nil {
			passed++
		} else {
			failed++
		}
		if *format == "json" {
			report := struct {
				Case       string                     `json:"test"`
				Status     string                     `json:"status"`
				Diagnostic json.RawMessage            `json:"diagnostic,omitempty"`
				Property   *compiler.PropertyFailure  `json:"property,omitempty"`
				Coverage   *compiler.PropertyCoverage `json:"coverage,omitempty"`
			}{Case: test.name, Status: "pass", Property: failure, Coverage: coverage}
			if err != nil {
				report.Status = "fail"
				var buf bytes.Buffer
				writeDiagnostic(&buf, err, "json", false)
				report.Diagnostic = bytes.TrimSpace(buf.Bytes())
			}
			if encoder.Encode(report) != nil {
				return 2
			}
		} else if err == nil {
			fmt.Fprint(stdout, "PASS ", safeText(test.name, 128))
			if coverage != nil {
				fmt.Fprintf(stdout, " (%s)", coverage)
			}
			fmt.Fprintln(stdout)
		} else {
			fmt.Fprintln(stderr, "FAIL", safeText(test.name, 128))
			writeDiagnostic(stderr, err, "text", useColor(stderr, "auto"))
			if coverage != nil {
				fmt.Fprintln(stderr, coverage)
			}
			if failure != nil && replayRequested {
				fmt.Fprintf(stderr, "Replayed input: %s\n", failure.Input)
			} else if failure != nil {
				fmt.Fprintln(stderr, failure)
				if failure.ShrunkInput != "" {
					fmt.Fprintf(stderr, "smaller input: %s\n", failure.ShrunkInput)
				}
				if strings.IndexFunc(test.name+flags.Arg(0), unicode.IsControl) < 0 {
					fmt.Fprintf(stderr, "replay: nutria test --match %s --replay=%s -- %s\n",
						testShellQuote(test.name), failure.Input, testShellQuote(flags.Arg(0)))
					if failure.ShrunkInput != "" {
						fmt.Fprintf(stderr, "replay smaller: nutria test --match %s --replay=%s -- %s\n",
							testShellQuote(test.name), failure.ShrunkInput, testShellQuote(flags.Arg(0)))
					}
				}
			}
		}
	}
	if passed+failed == 0 {
		writeDiagnostic(stderr, fmt.Errorf("no tests matched %q", *match), *format, false)
		return 2
	}
	if *format == "text" {
		fmt.Fprintf(stdout, "%d passed, %d failed\n", passed, failed)
	}
	if failed != 0 {
		return 1
	}
	return 0
}

func testShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

// checkTestSetup returns the errors that nutria test reports before running any
// body, after a check that already reported some source diagnostics. It loads
// each test's isolated copy of the sources, since a package can load in place
// but not from the copy.
func checkTestSetup(entry string, reported int, prepare func(string) ([]suiteCase, error)) []error {
	// A full source diagnostic quota leaves no observable setup result.
	remaining := compiler.DiagnosticLimit - reported
	if remaining <= 0 {
		return nil
	}
	var failures []error
	cases, err := prepare(entry)
	// Test discovery stops at a source error that the check has reported.
	var source *token.Diagnostic
	if err != nil && (reported == 0 || !errors.As(err, &source)) {
		failures = append(failures, err)
	}
	for _, test := range cases {
		if len(failures) >= remaining || test.stage == nil {
			break // Quota exhausted, or remaining cases are separate fatal programs.
		}
		if err := test.stage(func(entry string) error {
			_, err := compiler.DiscoverTests(entry)
			return err
		}); err != nil {
			failures = append(failures, err)
		}
	}
	return failures
}

func prepareTestSuite(entry string) ([]suiteCase, error) {
	abs, err := filepath.Abs(entry)
	if err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return nil, err
	}
	filename := filepath.Base(abs)
	if filepath.Ext(filename) != ".nutria" {
		return nil, fmt.Errorf("nutria test expects a .nutria file")
	}
	manifest, err := readTestManifest(root)
	if err != nil {
		return nil, err
	}
	plan, err := compiler.DiscoverTests(filepath.Join(root, filename))
	if err != nil {
		return nil, err
	}
	var cases []suiteCase
	names := make(map[string]bool)
	httpBodyBytes := 0
	for _, name := range plan.Cases {
		n := name
		files := append(append([]string(nil), plan.Sources...), manifest.Fixtures[n]...)
		responses, err := compiler.PrepareHTTPTestResponses(manifest.HTTP[n], func(path string) ([]byte, error) {
			body, err := readTestFile(root, path)
			httpBodyBytes += len(body)
			if httpBodyBytes > suiteCopyLimit {
				return nil, fmt.Errorf("HTTP fixture bodies exceed 16 MiB per suite")
			}
			return body, err
		})
		if err != nil {
			return nil, fmt.Errorf("test %q: %w", n, err)
		}
		names[n] = true
		var property *compiler.PropertySpec
		if spec, ok := plan.PropertySpecs[n]; ok {
			property = &spec
		}
		stage := func(use func(entry string) error) error {
			return withTestFiles(root, files, func(tmp string) error {
				return testDiagnosticPath(use(filepath.Join(tmp, filename)), tmp, root)
			})
		}
		cases = append(cases, suiteCase{name: n, property: property, stage: stage, run: func(input []compiler.PropertyValue) (compiler.TestObservation, error) {
			var observed compiler.TestObservation
			err := stage(func(entry string) error {
				var err error
				observed, err = compiler.ObservePropertyInput(entry, n, io.Discard, input, responses)
				return err
			})
			return observed, err
		}})
	}
	for name := range manifest.Fixtures {
		if !names[name] {
			return nil, fmt.Errorf("fixtures declared for unknown test %q", name)
		}
	}
	for name := range manifest.HTTP {
		if !names[name] {
			return nil, fmt.Errorf("HTTP fixtures declared for unknown test %q", name)
		}
	}
	if len(manifest.Fatal) > 128 {
		return nil, fmt.Errorf("fatal fixture limit exceeded")
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	for _, f := range manifest.Fatal {
		fixture := f
		if !goodCaseName(f.Name) || names[f.Name] {
			return nil, fmt.Errorf("invalid or duplicate fatal fixture name %q", f.Name)
		}
		if !localTestPath(f.Entry) || filepath.Ext(f.Entry) != ".nutria" {
			return nil, fmt.Errorf("invalid fatal fixture entry %q", f.Entry)
		}
		if f.Report != "" && !localTestPath(f.Report) {
			return nil, fmt.Errorf("invalid report fixture path %q", f.Report)
		}
		names[f.Name] = true
		cases = append(cases, suiteCase{name: f.Name, run: func(_ []compiler.PropertyValue) (compiler.TestObservation, error) {
			return compiler.TestObservation{}, runFatalFixture(exe, root, fixture)
		}})
	}
	return cases, nil
}

func goodCaseName(name string) bool {
	return len(name) <= 128 && strings.TrimSpace(name) != "" && strings.IndexFunc(name, unicode.IsControl) < 0
}

func readTestManifest(root string) (testManifest, error) {
	var out testManifest
	_, err := os.Lstat(filepath.Join(root, suiteManifest))
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	data, err := readTestFile(root, suiteManifest)
	if err != nil {
		return out, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return out, fmt.Errorf("%s: %w", suiteManifest, err)
	}
	if dec.Decode(new(any)) != io.EOF {
		return out, fmt.Errorf("%s: expected one JSON object", suiteManifest)
	}
	return out, nil
}

func localTestPath(path string) bool {
	return filepath.IsLocal(path) && path != "." && path == filepath.Clean(path) && !strings.ContainsAny(path, "\\:\x00")
}

func canonicalTestPath(root, path string) (string, error) {
	if !localTestPath(path) {
		return "", fmt.Errorf("unsafe test file path %q", path)
	}
	full := filepath.Join(root, path)
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", err
	}
	if resolved != full {
		return "", fmt.Errorf("test files cannot use symbolic links: %q", path)
	}
	return full, nil
}

func readTestFile(root, path string) ([]byte, error) {
	full, err := canonicalTestPath(root, path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > suiteFileLimit {
		return nil, fmt.Errorf("test file %q must be regular and at most 1 MiB", path)
	}
	file, err := os.Open(full)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, suiteFileLimit+1))
	if err == nil && len(data) > suiteFileLimit {
		err = fmt.Errorf("test file %q exceeds 1 MiB", path)
	}
	return data, err
}

func withTestFiles(root string, files []string, run func(string) error) error {
	tmp, err := os.MkdirTemp("", "nutria-test-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	dir, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return err
	}
	seen := make(map[string]bool)
	total := 0
	for _, path := range files {
		if seen[path] {
			continue
		}
		if len(seen) >= 256 {
			return fmt.Errorf("test fixture file limit exceeded")
		}
		seen[path] = true
		data, err := readTestFile(root, path)
		if err != nil {
			return err
		}
		total += len(data)
		if total > suiteCopyLimit {
			return fmt.Errorf("test inputs exceed 16 MiB")
		}
		dst := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, 0600); err != nil {
			return err
		}
	}
	return run(dir)
}

func testDiagnosticPath(err error, tmp, original string) error {
	var d *token.Diagnostic
	if errors.As(err, &d) {
		rel, pathErr := filepath.Rel(tmp, d.At.File)
		if pathErr == nil && localTestPath(rel) {
			copyOf := *d
			copyOf.At.File = filepath.Join(original, rel)
			return &copyOf
		}
	}
	return err
}

func wantedDiagnostic(filename string, source []byte) (string, int, error) {
	_, tokens, err := lexer.ScanLayout(filename, string(source))
	if err != nil {
		return "", 0, err
	}
	var code string
	line, lastSourceLine := 0, 0
	for _, t := range tokens {
		if t.Kind != lexer.Comment && t.Kind != token.NL {
			lastSourceLine = int(t.At.Line)
		}
		if t.Kind != lexer.Comment || !strings.HasPrefix(t.Raw, "//") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(t.Raw, "//"))
		if len(fields) == 0 || fields[0] != "want-error" {
			continue
		}
		if code != "" || len(fields) != 2 || !diagnosticCode(fields[1]) || lastSourceLine != int(t.At.Line) {
			return "", 0, fmt.Errorf("%s:%d: expected one inline '// want-error Nxxxx' on the failing source line", filename, t.At.Line)
		}
		code, line = fields[1], int(t.At.Line)
	}
	if code == "" {
		return "", 0, fmt.Errorf("%s: missing inline '// want-error Nxxxx'", filename)
	}
	return code, line, nil
}

func diagnosticCode(s string) bool {
	if len(s) != 5 || s[0] != 'N' || s == "N0000" {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func runFatalFixture(exe, root string, f fatalFixture) error {
	original, err := canonicalTestPath(root, f.Entry)
	if err != nil {
		return err
	}
	packageRoot, filename := filepath.Dir(original), filepath.Base(original)
	files := append([]string{filename}, f.Files...)
	if f.Report != "" {
		if f.Report == filename || filepath.Ext(f.Report) == ".nutria" || filepath.Ext(f.Report) == ".nu" {
			return fmt.Errorf("report fixture must not be a Nutria source file")
		}
		files = append(files, f.Report)
	}
	return withTestFiles(packageRoot, files, func(dir string) error {
		source, err := readTestFile(dir, filename)
		if err != nil {
			return err
		}
		code, line, err := wantedDiagnostic(filename, source)
		if err != nil {
			return err
		}
		var before []byte
		if f.Report != "" {
			before, err = readTestFile(dir, f.Report)
			if err != nil {
				return err
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		// Run the same executable in its normal program mode, never a shell.
		args := []string{"--test-fixture", "--diagnostic-format=json"}
		for _, name := range files[1:] {
			if ext := filepath.Ext(name); ext != ".nutria" && ext != ".nu" {
				args = append(args, "--allow-read="+name)
			}
		}
		command := exec.CommandContext(ctx, exe, append(args, filename)...)
		command.Dir = dir
		var output, diagnostics bytes.Buffer
		command.Stdout, command.Stderr = &output, &diagnostics
		err = command.Run()
		if ctx.Err() != nil {
			return fmt.Errorf("fatal fixture exceeded its 5 second timeout")
		}
		// When capturing a report, stage stdout and only publish it if the
		// child succeeds, like the documented report save command.
		if err == nil && f.Report != "" {
			if writeErr := publishTestReport(dir, f.Report, output.Bytes()); writeErr != nil {
				return writeErr
			}
		}
		if f.Report != "" {
			after, readErr := readTestFile(dir, f.Report)
			if readErr != nil || !bytes.Equal(before, after) {
				return fmt.Errorf("previous report %q was not preserved", f.Report)
			}
		}
		at := token.Pos{File: original, Line: line, Column: 1}
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return &token.Diagnostic{At: at, Code: token.TestAssertion, Message: fmt.Sprintf("expected exit status 1, got %v", err)}
		}
		var actual wireDiagnostic
		if err := json.Unmarshal(diagnostics.Bytes(), &actual); err != nil {
			return fmt.Errorf("expected one JSON diagnostic: %w", err)
		}
		if actual.File != filename || actual.Code != code || actual.Span == nil || int((*actual.Span)[0]) != line {
			return &token.Diagnostic{At: at, Code: token.TestAssertion, Message: fmt.Sprintf("expected %s at %s:%d, got %s at %s:%v", code, filename, line, actual.Code, actual.File, actual.Span)}
		}
		return nil
	})
}

func publishTestReport(dir, path string, data []byte) error {
	target := filepath.Join(dir, path) // path validated and seeded by withTestFiles
	tmp, err := os.CreateTemp(filepath.Dir(target), ".report-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), target)
}
