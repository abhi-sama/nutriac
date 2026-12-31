package compiler

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/internal/docsyntax"
	"github.com/nutria-lang/nutriac/token"
)

func documentedExports(t *testing.T) (packages []*PackageDoc) {
	t.Helper()
	all, unknown := Document("")
	if unknown != nil || all.SchemaVersion != 1 || all.Example == "" {
		t.Fatalf("overview: %+v, %v", all, unknown)
	}
	for _, listed := range all.Packages {
		if listed.Exports != nil {
			t.Errorf("the overview lists the exports of %s", listed.Path)
		}
		one, unknown := Document(listed.Path)
		if unknown != nil || one.Example != "" || len(one.Packages) != 1 || one.Packages[0].Path != listed.Path {
			t.Fatalf("%s: %+v, %v", listed.Path, one, unknown)
		}
		packages = append(packages, one.Packages[0])
	}
	return packages
}

func TestDocDescribesEveryExport(t *testing.T) {
	described := 0
	paths := []string{}
	names := map[string]bool{}
	for _, pkg := range documentedExports(t) {
		if !strings.HasSuffix(pkg.Summary, ".") || len(pkg.Exports) == 0 {
			t.Errorf("package %s: summary %q, %d exports", pkg.Path, pkg.Summary, len(pkg.Exports))
		}
		prefix := ""
		if pkg.Path != "builtin" {
			paths = append(paths, pkg.Path)
			prefix = pkg.Name + "."
			if pkg.Name != path.Base(pkg.Path) || names[pkg.Name] {
				t.Errorf("%s: name %q is not its default alias, or is not unique", pkg.Path, pkg.Name)
			}
			names[pkg.Name] = true
		} else if pkg.Name != "" {
			t.Errorf("builtin has the qualifier %q", pkg.Name)
		}
		described++
		for _, export := range pkg.Exports {
			described++
			head := prefix + export.Name
			if !strings.HasSuffix(export.Summary, ".") || len(export.Summary) > 80 ||
				export.Kind == "function" && !strings.HasPrefix(export.Signature, head+"(") ||
				export.Kind == "type" && export.Signature != head {
				t.Errorf("missing or malformed description of %s: %+v", head, export)
			}
			queries := []string{head, pkg.Path + "." + export.Name}
			for _, query := range queries {
				one, unknown := Document(query)
				if unknown != nil || len(one.Packages) != 1 || len(one.Packages[0].Exports) != 1 ||
					!reflect.DeepEqual(one.Packages[0].Exports[0], export) {
					t.Errorf("%s: %+v, %v", query, one, unknown)
				}
			}
		}
	}
	want := []string{}
	for _, standard := range standardPackages {
		want = append(want, standard.path)
	}
	if !reflect.DeepEqual(paths, want) || !sort.StringsAreSorted(want) {
		t.Errorf("packages %q, want sorted %q", paths, want)
	}
	// A line that no export claims is left over from a removed name.
	if lines := strings.Count(strings.TrimSpace(standardDocs), "\n") + 1 + strings.Count(jpDocs, "\t") + strings.Count(typedJSONDocs, "\t") + strings.Count(typedResultDocs, "\t"); parallelExperimentEnabled && lines != described {
		t.Errorf("%d descriptions for %d packages and exports", lines, described)
	}
}

func TestDocMatchesCompletion(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	entry := source(t, root, "main.nutria", "pkg main\nfun Main() {}\n")
	for _, pkg := range documentedExports(t) {
		if pkg.Path == "builtin" {
			continue
		}
		src, at := completionCaret(t, "pkg main\nimport "+pkg.Path+"\nfun Main() {\n    "+pkg.Name+".|\n}\n")
		var completed, documented []string
		for _, item := range Complete(entry, map[string]string{entry: src}, entry, at).Items {
			completed = append(completed, item.Name)
			for _, export := range pkg.Exports {
				if item.Name == export.Name && export.Kind == "function" &&
					(item.Signature != export.Signature || !strings.Contains(item.Documentation, export.Summary) ||
						item.HasArguments != (export.Arguments.MaxArgs != 0)) {
					t.Errorf("%s.%s: completion differs from catalog: %+v", pkg.Path, item.Name, item)
				}
			}
		}
		for _, export := range pkg.Exports {
			if export.Kind == "function" {
				documented = append(documented, export.Name)
			}
		}
		sort.Strings(completed)
		if !reflect.DeepEqual(documented, completed) {
			t.Errorf("%s: documented %q, completion offers %q", pkg.Path, documented, completed)
		}
	}
}

// Each value lists valid arguments, one per line. The test calls the function
// with them and with deliberately wrong ones, so a signature cannot promise
// an arity, a type or a grant that the function does not have.
var docCalls = map[string]string{
	"json.Decode":            `json.Parse("1")` + "\nInt",
	"json.TryDecode":         `json.Parse("1")` + "\nInt",
	"json.Encode":            "1\nInt",
	"json.TryEncode":         "1\nInt",
	"json.Schema":            "Int\n\"standard\"",
	"json.Parse":             `"[1]"`,
	"json.TryParse":          `"[1]"`,
	"result.Details":         `result.Failure("invalid_age", "Age must be positive")`,
	"Len":                    `"é"`,
	"Print":                  "1\n2",
	"Println":                "1\n2",
	"dict.Get":               "{\"a\": 1}\n\"b\"\n2",
	"list.Append":            "[1]\n2",
	"list.Filter":            "[1]\nfun(x) { return x > 0 }",
	"list.Map":               "[1]\nfun(x) { return x }",
	"list.ParallelFilter":    "[1]\nfun(x) { return x > 0 }",
	"list.ParallelMap":       "[1]\nfun(x) { return x }",
	"list.Pop":               "[1]",
	"list.Reverse":           "[1]",
	"list.Slice":             "[1]\n0\n1",
	"list.Sorted":            "[2, 1]\nfun(a, b) { return a < b }",
	"list.TryPop":            "[1]",
	"set.Add":                "{1, 2}\n3",
	"set.Contains":           "{1, 2}\n3",
	"set.FromList":           "[1]",
	"set.New":                "",
	"result.Code":            `strconv.TryParseInt("x")`,
	"result.Error":           `strconv.TryParseInt("x")`,
	"result.Failure":         "\"invalid_age\"\n\"Age must be positive\"",
	"result.Success":         "null",
	"result.Ok":              `strconv.TryParseInt("1")`,
	"result.Value":           `strconv.TryParseInt("1")`,
	"test.Equal":             "1\n1",
	"test.EqualAll":          "[(1, 1)]",
	"test.ExpectError":       "strconv.TryParseInt(\"x\")\n\"invalid_integer\"",
	"datetime.Between":       "datetime.Parse(\"2026-01-01T00:00:00Z\")\ndatetime.Parse(\"2026-01-02T00:00:00Z\")",
	"datetime.Compare":       "datetime.Parse(\"2026-01-01T00:00:00Z\")\ndatetime.Parse(\"2026-01-02T00:00:00Z\")",
	"datetime.DurationParts": `datetime.Between(datetime.Parse("2026-01-01T00:00:00Z"), datetime.Parse("2026-01-02T00:00:00Z"))`,
	"datetime.Format":        `datetime.Parse("2026-01-01T00:00:00Z")`,
	"datetime.FormatUTC":     `datetime.Parse("2026-01-01T00:00:00Z")`,
	"datetime.Now":           "",
	"datetime.Parse":         `"2026-01-01T00:00:00Z"`,
	"datetime.TryParse":      `"2026-01-01T00:00:00Z"`,
	"json.CompilePath":       `"$.a"`,
	"json.Dumps":             "[1]",
	"json.Load":              `"data.json"`,
	"json.Loads":             `"[1]"`,
	"json.Query":             "{\"a\": 1}\n\"$.a\"",
	"json.QueryPaths":        "{\"a\": 1}\n\"$.a\"",
	"json.TryCompilePath":    `"$.a"`,
	"json.TryLoad":           `"data.json"`,
	"json.TryQuery":          "{\"a\": 1}\n\"$.a\"",
	"json.TryQueryPaths":     "{\"a\": 1}\n\"$.a\"",
	"json.TryStdinItems":     `"runs[]"`,
	"glob.Compile":           `"*.txt"`,
	"glob.Match":             "glob.Compile(\"*.txt\")\n\"a.txt\"",
	"glob.TryCompile":        `"*.txt"`,
	"text.ByteLen":           `"é"`,
	"text.Contains":          "\"abc\"\n\"b\"",
	"text.Format":            "\"{} {:.2f}\"\n1\n2.5",
	"text.HasAnySuffix":      "\"a.txt\"\n[\".txt\"]",
	"text.HasPrefix":         "\"abc\"\n\"a\"",
	"text.HasSuffix":         "\"abc\"\n\"c\"",
	"text.IsBlank":           `" "`,
	"text.Join":              "[\"a\", \"b\"]\n\",\"",
	"text.Lines":             `"data.json"`,
	"text.Load":              `"data.json"`,
	"text.Lower":             `"A"`,
	"text.NewReplacer":       `[["a", "b"]]`,
	"text.ReadLine":          "",
	"text.Repeat":            "\"a\"\n2",
	"text.Replace":           "text.NewReplacer([[\"a\", \"b\"]])\n\"a\"",
	"text.Split":             "\"a,b\"\n\",\"",
	"text.StdinLines":        "",
	"text.TrimSpace":         `" a "`,
	"text.TryCreate":         "\"new.txt\"\n\"text\"",
	"text.TryLines":          `"data.json"`,
	"text.TryLoad":           `"data.json"`,
	"text.TryNewReplacer":    `[["a", "b"]]`,
	"text.WordCounts":        "text.StdinLines()\n\"lower\"",
	"text.Words":             `"a b"`,
	"math.Abs":               "-1",
	"math.CeilToInt":         "1.5",
	"math.FloorToInt":        "1.5",
	"math.Max":               "1\n2",
	"math.Min":               "1\n2",
	"math.Sqrt":              "4.0",
	"math.ToFloat":           "1",
	"math.ToInt":             "1.0",
	"math.TruncToInt":        "1.5",
	"math.TryAbs":            "-1",
	"math.TryCeilToInt":      "1.5",
	"math.TryFloorToInt":     "1.5",
	"math.TryTruncToInt":     "1.5",
	"http.TryGetJSON":        `"https://127.0.0.1/"`,
	"cli.Args":               "",
	"cli.Fail":               `"stop"`,
	"env.Lookup":             `"NUTRIA_DOC_TEST"`,
	"random.IntN":            "random.New(1)\n6",
	"random.New":             "1",
	"random.SystemSeed":      "",
	"regex.Compile":          `"a"`,
	"regex.FindFirst":        "regex.Compile(\"a\")\n\"cat\"",
	"regex.Match":            "regex.Compile(\"a\")\n\"cat\"",
	"regex.TryCompile":       `"a"`,
	"strconv.FormatInt":      "1",
	"strconv.ParseFloat":     `"1.5"`,
	"strconv.ParseInt":       `"1"`,
	"strconv.TryParseFloat":  `"1.5"`,
	"strconv.TryParseInt":    `"1"`,
	"text.CodePoint":         `"A"`,
	"text.FromCodePoint":     "65",
	"text.TryCodePoint":      `"A"`,
	"text.TryFromCodePoint":  "65",
}

// How a valid call stops here, where it cannot simply succeed.
var docCallStops = map[string]struct{ code, message string }{
	// Loopback passes a matching grant, then stops before any connection.
	"http.TryGetJSON": {token.NetworkDenied, "http.TryGetJSON: non-public network destinations are not allowed"},
	"cli.Fail":        {token.ProgramFailure, "stop"},
}

// How a call stops without the grant for its effect.
var docGrantDenials = map[string]string{
	"--allow-read=PATH":   token.FileReadDenied,
	"--allow-create=PATH": token.FileCreateDenied,
	"--allow-net=HOST":    token.NetworkDenied,
	"--allow-env=NAME":    token.InvalidEnvLookup,
	"--allow-clock":       token.ClockDenied,
}

func TestDocSignaturesMatchFunctions(t *testing.T) {
	t.Setenv("NUTRIA_DOC_TEST", "set")
	signature := regexp.MustCompile(`^([\w.]+)\((.*)\)(?: ([\w.]+))?$`)
	for _, pkg := range documentedExports(t) {
		for _, export := range pkg.Exports {
			if export.Kind != "function" {
				continue
			}
			parts := signature.FindStringSubmatch(export.Signature)
			if parts == nil {
				t.Errorf("cannot parse %q", export.Signature)
				continue
			}
			name, returns := parts[1], parts[3]
			listed, ok := docCalls[name]
			if !ok {
				t.Errorf("add a valid call of %s to docCalls", name)
				continue
			}
			t.Run(name, func(t *testing.T) {
				if name == "text.TryCreate" && !nativeCreateAvailable {
					t.Skip("native file creation is Linux/macOS only")
				}
				var args, params []string
				if listed != "" {
					args = strings.Split(listed, "\n")
				}
				if parts[2] != "" {
					var err error
					params, err = docsyntax.SplitParameters(parts[2])
					if err != nil {
						t.Fatal(err)
					}
				}
				required, variadic := len(params), false
				for i, param := range params {
					if strings.Contains(param, " = ") || strings.HasSuffix(param, "...") {
						if i != len(params)-1 {
							t.Fatalf("only the last parameter may be optional: %s", export.Signature)
						}
						required, variadic = i, strings.HasSuffix(param, "...")
					}
				}
				maxArgs := len(params)
				if variadic {
					maxArgs = -1
				}
				if export.Arguments == nil || export.Arguments.MinArgs != required || export.Arguments.MaxArgs != maxArgs {
					t.Fatalf("argument metadata does not match documented arity: %+v", export.Arguments)
				}
				if len(args) != len(params) && !(variadic && len(args) > len(params)) {
					t.Fatalf("docCalls has %d arguments for %s", len(args), export.Signature)
				}
				run := func(returns string, args []string, grant string) *token.Diagnostic {
					t.Helper()
					return runDocCall(t, export, name, returns, args, grant)
				}
				stop := docCallStops[name]
				valid := func(d *token.Diagnostic) bool {
					if d == nil {
						return stop.code == ""
					}
					return d.Code == stop.code && d.Message == stop.message
				}
				if d := run(returns, args, export.Grant); !valid(d) {
					t.Fatalf("a valid call reports %v, want %q", d, stop)
				}
				if !export.CLI {
					t.Errorf("cli is %v", export.CLI)
				}
				if export.Grant != "" {
					if d := run(returns, args, ""); d == nil || valid(d) || d.Code != docGrantDenials[export.Grant] {
						t.Errorf("without %s the call reports %v", export.Grant, d)
					}
				}
				rejects := func(why string, args []string) {
					t.Helper()
					if d := run("", args, export.Grant); valid(d) || d == nil {
						t.Errorf("%s: accepted %q", why, args)
					}
				}
				if required > 0 {
					rejects("one argument too few", args[:required-1])
				}
				minimal := args[:required]
				if name == "text.Format" {
					minimal = []string{`"plain"`} // The full template needs its values.
				}
				if d := run("", minimal, export.Grant); !valid(d) {
					t.Errorf("only the required arguments: %v", d)
				}
				if !variadic {
					rejects("one argument too many", append(append([]string(nil), args...), "1"))
				}
				for i, param := range params {
					_, kind, typed := strings.Cut(param, ": ")
					if !typed {
						continue
					}
					// The declared contract must accept the valid argument,
					// and the function itself must reject another type.
					if d := runDocProgram(t, export, fmt.Sprintf("fun Typed(v: %s) {}\nfun Main() { Typed(%s) }", kind, args[i]), ""); d != nil {
						t.Errorf("%s rejects %s: %v", param, args[i], d)
					}
					wrong := append([]string(nil), args...)
					wrong[i] = "null"
					rejects(param, wrong)
				}
			})
		}
	}
}

func runDocCall(t *testing.T, export *ExportDoc, name, returns string, args []string, grant string) *token.Diagnostic {
	t.Helper()
	call := name + "(" + strings.Join(args, ", ") + ")"
	if strings.HasPrefix(name, "test.") {
		return runDocProgram(t, export, "fun Main() {}\ntest \"call\" { "+call+" }", grant)
	}
	body := "fun Probe() { let _ = " + call + " }"
	if returns != "" {
		// The runtime enforces the documented result type.
		body = "fun Probe() " + returns + " { return " + call + " }"
	}
	return runDocProgram(t, export, body+"\nfun Main() { let _ = Probe() }", grant)
}

func runDocProgram(t *testing.T, export *ExportDoc, body, grant string) *token.Diagnostic {
	t.Helper()
	var imports strings.Builder
	for _, standard := range standardPackages {
		imports.WriteString("import " + standard.path + "\n")
	}
	root := t.TempDir()
	source(t, root, "data.json", "[1]\n")
	entry := source(t, root, "main.nutria", "pkg main\n"+imports.String()+body+"\n")
	var err error
	if strings.Contains(body, "test \"call\"") {
		err = RunTest(entry, "call", io.Discard)
	} else {
		options := RunOptions{AllowRead: []string{}, Input: bytes.NewReader([]byte(`{"runs":[1]}`))}
		switch grant {
		case "--allow-create=PATH":
			options.AllowCreate = []string{"new.txt"}
		case "--allow-read=PATH":
			options.AllowRead = []string{"data.json"}
		case "--allow-env=NAME":
			options.AllowEnv = []string{"NUTRIA_DOC_TEST"}
		case "--allow-clock":
			options.AllowClock = true
		case "--allow-net=HOST":
			options.AllowNet = []string{"127.0.0.1"}
		case "":
		default:
			t.Fatalf("unknown grant %q", grant)
		}
		err = RunWithOptions(entry, io.Discard, options)
	}
	var d *token.Diagnostic
	if err != nil && !errors.As(err, &d) {
		t.Fatalf("%s: %v", export.Signature, err)
	}
	return d
}

func TestDocUnknownNames(t *testing.T) {
	for _, tc := range []struct{ query, code, message, hint string }{
		{"text.Spilt", token.UndefinedName, `package io/text does not export "Spilt"`, `Did you mean "Split"?`},
		{"io/text.Spilt", token.UndefinedName, `package io/text does not export "Spilt"`, `Did you mean "Split"?`},
		{"json.Lods", token.UndefinedName, `package enc/json does not export "Lods"`, `Did you mean "Loads"?`},
		{"builtin.Lne", token.UndefinedName, `package builtin does not export "Lne"`, `Did you mean "Len"?`},
		{"math.", token.UndefinedName, `package math does not export ""`, ""},
		{"Prnt", token.UnresolvedImport, `no standard package or builtin is named "Prnt"`, `Did you mean "Print"?`},
		{"io/txt", token.UnresolvedImport, `no standard package or builtin is named "io/txt"`, `Did you mean "io/text"?`},
		{"strcnv", token.UnresolvedImport, `no standard package or builtin is named "strcnv"`, `Did you mean "strconv"?`},
		{"tex.Split", token.UnresolvedImport, `no standard package or builtin is named "tex.Split"`, `Did you mean "text"?`},
		{"io/txt.Split", token.UnresolvedImport, `no standard package or builtin is named "io/txt.Split"`, `Did you mean "io/text"?`},
		{"strings", token.UnresolvedImport, `no standard package or builtin is named "strings"`, `No standard package "strings" exists. The closest is "io/text".`},
		{"math/rand.Intn", token.UnresolvedImport, `no standard package or builtin is named "math/rand.Intn"`, `No standard package "math/rand" exists. The closest is "random".`},
		{"os/exec", token.UnresolvedImport, `no standard package or builtin is named "os/exec"`, `No standard package "os/exec" exists. Nutria has no subprocess API.`},
		{".Len", token.UnresolvedImport, `no standard package or builtin is named ".Len"`, `Did you mean "Len"?`},
		{"nothing", token.UnresolvedImport, `no standard package or builtin is named "nothing"`, ""},
	} {
		doc, d := Document(tc.query)
		if d == nil || doc.Packages != nil || d.Code != tc.code || d.Message != tc.message || d.Hint != tc.hint {
			t.Errorf("%q: %+v, %+v", tc.query, doc, d)
		}
	}
}

// A runtime export absent from its own section must never inherit the
// description of an identically named function in another package.
func TestDocMissingDescriptionIsNotInherited(t *testing.T) {
	mod := &module{name: "dict", native: map[string]builtin{"Append": nil}}
	for _, single := range []bool{false, true} {
		_, err := documentPackage("collections/dict", mod, "Append", single)
		if err == nil || err.Code != token.ProgramFailure || !strings.Contains(err.Message, "collections/dict.Append") {
			t.Fatalf("single=%v: %v", single, err)
		}
	}
	_, err := documentPackage("missing/package", mod, "", false)
	if err == nil || err.Code != token.ProgramFailure {
		t.Fatal("missing package documentation accepted")
	}
	_, entries := docSection(standardDocs, "collections/dict")
	if _, _, _, _, ok := docExportLine(entries, "collections/dict", "Get", "("); !ok {
		t.Fatal("own export missing")
	}
	if _, _, _, _, ok := docExportLine(entries, "collections/dict", "TryQuery", "("); ok {
		t.Fatal("JSONPath extension attached to wrong package")
	}
}

func TestDocJSONPathRecoverableErrors(t *testing.T) {
	if jpDocs == "" {
		t.Skip("JSONPath feature disabled")
	}
	for _, name := range []string{"TryQuery", "TryQueryPaths"} {
		d, err := Document("json." + name)
		if err != nil || len(d.Packages) != 1 || len(d.Packages[0].Exports) != 1 {
			t.Fatalf("%s: %v", name, err)
		}
		summary := d.Packages[0].Exports[0].Summary
		if !strings.Contains(summary, "invalid_jsonpath") || !strings.Contains(summary, "invalid_json_value") {
			t.Fatal(summary)
		}
	}
}
