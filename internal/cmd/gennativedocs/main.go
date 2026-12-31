// Generate the compiler's compact documentation and a source catalog.
// Run from compiler with go generate. No runtime JSON decoder is introduced.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/format"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/nutria-lang/nutriac/internal/docsyntax"
)

type kindCode struct {
	Code string `json:"code"`
	Name string `json:"name"`
}
type source struct {
	KindCodes []kindCode `json:"kind_codes"`
	Packages  []pkg      `json:"packages"`
}
type pkg struct {
	Path    string   `json:"path"`
	Summary string   `json:"summary"`
	Exports []export `json:"exports"`
}
type export struct {
	Name           string        `json:"name"`
	Declaration    string        `json:"declaration"`
	Summary        string        `json:"summary"`
	Example        string        `json:"example,omitempty"`
	Arguments      *argumentRule `json:"arguments,omitempty"`
	BuildCondition string        `json:"build_condition,omitempty"`
	Contract       *contract     `json:"contract,omitempty"`
}
type argumentRule struct {
	MinArgs         *int         `json:"min_args"`
	MaxArgs         *int         `json:"max_args"`
	Alternatives    [][][]string `json:"alternatives"`
	CountDiagnostic *string      `json:"count_diagnostic"`
	KindDiagnostic  *string      `json:"kind_diagnostic"`
}
type contract struct {
	Returns      []shape      `json:"returns"`
	Failures     failures     `json:"failures"`
	Capabilities capabilities `json:"capabilities"`
	Availability availability `json:"availability"`
}
type shape struct {
	Kind    string `json:"kind"`
	Element *shape `json:"element,omitempty"`
	Success *shape `json:"success,omitempty"`
	Reason  string `json:"reason,omitempty"`
}
type failures struct {
	RecoverableCodes    []string `json:"recoverable_codes"`
	RecoverableComplete *bool    `json:"recoverable_complete"`
	FatalCategories     []string `json:"fatal_categories"`
	FatalCodes          []string `json:"fatal_codes"`
}
type capability struct {
	Category      string `json:"category"`
	ArgumentIndex *int   `json:"argument_index,omitempty"`
	Resource      string `json:"resource"`
	Conditional   *bool  `json:"conditional"`
}
type capabilities struct {
	Requirements []capability `json:"requirements"`
	Complete     *bool        `json:"complete"`
}
type availability struct {
	Platforms           []string           `json:"platforms"`
	RuntimeRequirements map[string]*string `json:"runtime_requirements,omitempty"`
	BuildCondition      string             `json:"build_condition,omitempty"`
	Installed           *bool              `json:"installed,omitempty"`
}

const typedJSONTag = "nutria_experimental_typed_json"
const jsonPathTag = "nutria_experimental_jsonpath"
const mapCondition = "!nutria_experimental_typed_loop || nutria_experimental_parallel"

func fail(format string, args ...any) { fmt.Fprintf(os.Stderr, format+"\n", args...); os.Exit(1) }
func checkShape(s shape) bool {
	switch s.Kind {
	case "Int", "Float", "String", "Bool":
		return s.Element == nil && s.Success == nil && s.Reason == ""
	case "List":
		return s.Element != nil && checkShape(*s.Element) && s.Success == nil && s.Reason == ""
	case "Result":
		return s.Success != nil && checkShape(*s.Success) && s.Element == nil && s.Reason == ""
	case "unknown":
		return s.Reason != "" && s.Element == nil && s.Success == nil
	}
	return false
}
func distinct(values []string) bool {
	if values == nil {
		return false
	}
	seen := map[string]bool{}
	for _, v := range values {
		if v == "" || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}
func main() {
	check := flag.Bool("check", false, "check generated files without writing")
	flag.Parse()
	generate(*check)
}

func generate(check bool) {
	raw, err := os.ReadFile("native_docs.json")
	if err != nil {
		fail("%v", err)
	}
	if err := rejectDuplicateKeys(raw); err != nil {
		fail("%v", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var src source
	if err = dec.Decode(&src); err != nil {
		fail("%v", err)
	}
	if err = dec.Decode(new(any)); err != io.EOF {
		fail("unexpected trailing source data")
	}
	var standard, jp, typedJSON, typedResult, examples strings.Builder
	tags := map[string]string{}
	var keys, labels, offsets strings.Builder
	offsets.WriteByte(0)
	for _, k := range src.KindCodes {
		if len(k.Code) != 1 || !((k.Code[0] >= 'A' && k.Code[0] <= 'Z') || (k.Code[0] >= 'a' && k.Code[0] <= 'z')) || k.Name == "" || tags[k.Name] != "" || strings.Contains(keys.String(), k.Code) || len(k.Name)+labels.Len() > 255 {
			fail("invalid kind code")
		}
		tags[k.Name] = k.Code
		keys.WriteString(k.Code)
		labels.WriteString(k.Name)
		offsets.WriteByte(byte(labels.Len()))
	}
	if len(tags) == 0 {
		fail("missing kind codes")
	}
	seen := map[string]bool{}
	pilot := 0
	standard.WriteByte('\n')
	jp.WriteByte('\n')
	typedJSON.WriteByte('\n')
	typedResult.WriteByte('\n')
	for _, p := range src.Packages {
		if p.Path == "" || p.Summary == "" || seen[p.Path] || !validPackageHeader(p) {
			fail("invalid package %q", p.Path)
		}
		seen[p.Path] = true
		fmt.Fprintf(&standard, "%s // %s\n", p.Path, p.Summary)
		for i := range p.Exports {
			e := &p.Exports[i]
			key := p.Path + "." + e.Name
			if seen[key] || e.Summary == "" || !cleanLine(e.Summary) || strings.Contains(e.Summary, " | ") {
				fail("invalid export %q", key)
			}
			if err := validateDeclaration(*e, tags); err != nil {
				fail("invalid declaration %s: %v", key, err)
			}
			seen[key] = true
			switch e.BuildCondition {
			case "", jsonPathTag, mapCondition, typedJSONTag:
			default:
				fail("unknown build condition for %s", key)
			}
			// Map-family entries remain in the historical packed rows for rule
			// parity. Document projects only names actually registered in this
			// build, never the raw rows; the isolated typed-loop profile cannot
			// expose them. JSONPath rows are separately link-time gated.
			out := &standard
			if e.BuildCondition == jsonPathTag {
				if p.Path != "enc/json" {
					fail("unexpected JSONPath package")
				}
				out = &jp
			} else if e.BuildCondition == typedJSONTag {
				switch p.Path {
				case "enc/json":
					out = &typedJSON
				case "core/result":
					out = &typedResult
				default:
					fail("unexpected typed JSON package")
				}
			}
			if e.Example != "" {
				if e.Arguments == nil || !cleanLine(e.Example) || len(e.Example) > 256 || strings.ContainsAny(e.Example, "\r\n\t`") {
					fail("invalid example: %s", key)
				}
				fmt.Fprintf(&examples, "\n%s.%s\t%s", p.Path, e.Name, e.Example)
			}
			fmt.Fprintf(out, "\t%s // %s", e.Declaration, e.Summary)
			if e.Arguments != nil {
				fmt.Fprintf(out, " | %s", encodeArgumentRule(key, e.Arguments, tags))
			}
			if c := e.Contract; c != nil {
				pilot++
				if e.Arguments == nil || len(c.Returns) == 0 || len(c.Returns) != 1 && len(c.Returns) != len(e.Arguments.Alternatives) {
					fail("return alternatives do not match arguments: %s", key)
				}
				for _, s := range c.Returns {
					if !checkShape(s) {
						fail("invalid return shape: %s", key)
					}
				}
				if c.Failures.RecoverableComplete == nil || c.Capabilities.Complete == nil || !distinct(c.Failures.RecoverableCodes) || !distinct(c.Failures.FatalCategories) || !distinct(c.Failures.FatalCodes) || c.Capabilities.Requirements == nil || !distinct(c.Availability.Platforms) || len(c.Availability.Platforms) == 0 || c.Availability.Installed != nil || c.Availability.BuildCondition != "" {
					fail("incomplete contract: %s", key)
				}
				for _, code := range c.Failures.FatalCodes {
					if len(code) != 5 || code[0] != 'N' || strings.Trim(code[1:], "0123456789") != "" {
						fail("invalid fatal diagnostic: %s", key)
					}
				}
				for _, code := range c.Failures.RecoverableCodes {
					if strings.Trim(code, "abcdefghijklmnopqrstuvwxyz0123456789_") != "" || code[0] < 'a' || code[0] > 'z' {
						fail("invalid recoverable code: %s", key)
					}
				}
				for key, value := range c.Availability.RuntimeRequirements {
					if key == "" || !cleanLine(key) || value == nil || *value == "" || !cleanLine(*value) {
						fail("invalid runtime requirement: %s.%s", p.Path, e.Name)
					}
				}
				for _, cap := range c.Capabilities.Requirements {
					if cap.Conditional == nil {
						fail("missing or null conditional flag: %s", key)
					}
					if cap.Category == "" || cap.Resource == "" || cap.ArgumentIndex != nil && (*cap.ArgumentIndex < 0 || *cap.ArgumentIndex >= *e.Arguments.MinArgs) {
						fail("invalid capability selector: %s", key)
					}
				}
				c.Availability.BuildCondition = e.BuildCondition
				installed := true
				c.Availability.Installed = &installed
				b, err := json.Marshal(c)
				if err != nil {
					fail("%v", err)
				}
				if strings.ContainsRune(string(b), '`') {
					fail("backtick in contract")
				}
				fmt.Fprintf(out, " | %s", b)
				c.Availability.Installed = nil
			}
			out.WriteByte('\n')
		}
	}
	if pilot != 7 {
		fail("pilot has %d descriptors; want seven", pilot)
	}
	var outputs []generatedOutput
	gen := func(path, tag, name, doc string) {
		header := "// Code generated by gennativedocs; DO NOT EDIT.\n\n"
		if tag != "" {
			header = "//go:build " + tag + "\n\n" + header
		}
		contents := header + "package compiler\n\nconst " + name + " = `" + doc + "`\n"
		if tag == "" {
			contents += "\nconst nativeExamples = " + strconv.Quote(examples.String()) + "\n"
			contents += "\nconst nativeKindKeys = " + strconv.Quote(keys.String()) + "\nconst nativeKindText = " + strconv.Quote(labels.String()) + "\nconst nativeKindOffsets = " + strconv.Quote(offsets.String()) + "\n"
		}
		b, err := format.Source([]byte(contents))
		if err != nil {
			fail("%v", err)
		}
		outputs = append(outputs, generatedOutput{path, b})
	}
	gen("doc_native_generated.go", "", "standardDocs", standard.String())
	gen("doc_jsonpath_generated.go", jsonPathTag, "jpDocs", jp.String())
	gen("doc_typed_json_generated.go", typedJSONTag, "typedJSONDocs", typedJSON.String())
	gen("doc_typed_result_generated.go", typedJSONTag, "typedResultDocs", typedResult.String())
	// External source catalog is deliberately marked partial until every export
	// has enriched metadata. Build conditions are not claims about this binary.
	catalog := struct {
		SchemaVersion    int    `json:"schema_version"`
		Scope            string `json:"scope"`
		EnrichedComplete bool   `json:"enriched_complete"`
		Packages         []pkg  `json:"packages"`
	}{1, "all_builds", false, src.Packages}
	out, err := json.MarshalIndent(catalog, "", "  ")
	if err != nil {
		fail("%v", err)
	}
	outputs = append(outputs, generatedOutput{filepath.Join("..", "docs", "generated", "native-api-catalog.json"), append(out, '\n')})
	if err := publishOutputs(outputs, check, os.Rename); err != nil {
		fail("%v", err)
	}
}

func encodeArgumentRule(key string, r *argumentRule, tags map[string]string) string {

	suffix := func(s *string) string {
		if s == nil {
			return "0"
		}
		if len(*s) != 5 || (*s)[0] != 'N' {
			fail("invalid diagnostic code: %s", key)
		}
		for _, c := range (*s)[1:] {
			if !unicode.IsDigit(c) || c > '9' {
				fail("invalid diagnostic code: %s", key)
			}
		}
		return (*s)[1:]
	}
	if r.MinArgs == nil || r.MaxArgs == nil {
		fail("missing min_args or max_args: %s", key)
	}
	min, maxArgs := *r.MinArgs, *r.MaxArgs
	if min < 0 || min > 9 || maxArgs != -1 && (maxArgs < min || maxArgs > 9) || len(r.Alternatives) == 0 {
		fail("invalid argument rule: %s", key)
	}
	max := strconv.Itoa(maxArgs)
	if maxArgs == -1 {
		max = "*"
	}
	forms := make([]string, 0, len(r.Alternatives))
	for _, form := range r.Alternatives {
		if form == nil || maxArgs >= 0 && len(form) != maxArgs || maxArgs == -1 && (len(form) < min || len(form) == 0) {
			fail("invalid argument alternative: %s", key)
		}
		positions := make([]string, 0, len(form))
		for _, kinds := range form {
			if kinds == nil {
				positions = append(positions, "?")
				continue
			}
			if !distinct(kinds) || len(kinds) == 0 {
				fail("invalid kind set: %s", key)
			}
			var mask strings.Builder
			for _, kind := range kinds {
				tag, ok := tags[kind]
				if !ok {
					fail("unknown argument kind %s: %s", kind, key)
				}
				mask.WriteString(tag)
			}
			positions = append(positions, mask.String())
		}
		forms = append(forms, strings.Join(positions, ","))
	}
	return strconv.Itoa(min) + max + "/" + suffix(r.CountDiagnostic) + "/" + suffix(r.KindDiagnostic) + "/" + strings.Join(forms, ";")
}

// These are the documented native signature forms, including the optional
// and variadic notation already supported by doc, not arbitrary source code.
const identifierPattern = "[A-Za-z_][A-Za-z0-9_]*"
const qualifiedPattern = identifierPattern + "(?:\\." + identifierPattern + ")*"

var packagePath = regexp.MustCompile("^[a-z][a-z0-9_]*(?:/[a-z][a-z0-9_]*)*$")
var identifier = regexp.MustCompile("^" + identifierPattern + "$")
var functionDeclaration = regexp.MustCompile("^(" + identifierPattern + ")\\((.*)\\)(?: (" + qualifiedPattern + "))?$")
var parameterDeclaration = regexp.MustCompile("^" + identifierPattern + "(?:: (" + qualifiedPattern + "))?(?:(\\.\\.\\.)| = (\"(?:[^\"\\\\]|\\\\.)*\"))?$")

func cleanLine(s string) bool {
	return strings.TrimSpace(s) == s && !strings.ContainsRune(s, '`') && strings.IndexFunc(s, unicode.IsControl) < 0
}

func validPackageHeader(p pkg) bool {
	return packagePath.MatchString(p.Path) && cleanLine(p.Summary)
}

func validateDeclaration(e export, tags map[string]string) error {
	if !identifier.MatchString(e.Name) || !cleanLine(e.Declaration) || strings.Contains(e.Declaration, " // ") {
		return fmt.Errorf("malformed name or declaration")
	}
	if e.Arguments == nil {
		if e.Declaration != e.Name {
			return fmt.Errorf("function requires an argument rule")
		}
		return nil
	}
	r := e.Arguments
	if r.MinArgs == nil || r.MaxArgs == nil {
		return fmt.Errorf("min_args and max_args must be present and non-null")
	}
	parts := functionDeclaration.FindStringSubmatch(e.Declaration)
	if parts == nil || parts[1] != e.Name {
		return fmt.Errorf("malformed function signature")
	}
	params, err := docsyntax.SplitParameters(parts[2])
	if err != nil {
		return err
	}
	min, max := len(params), len(params)
	if kind := parts[3]; kind != "" && tags[kind] == "" {
		return fmt.Errorf("unknown declared return kind %q", kind)
	}
	for i, param := range params {
		p := parameterDeclaration.FindStringSubmatch(param)
		if p == nil {
			return fmt.Errorf("malformed parameter %q", param)
		}
		if kind := p[1]; kind != "" {
			if tags[kind] == "" {
				return fmt.Errorf("unknown declared parameter kind %q", kind)
			}
			for _, form := range r.Alternatives {
				// The last mask repeats for variadic calls. Every explicit
				// tail mask must honor the advertised element kind as well.
				end := i + 1
				if p[2] != "" && len(form) > end {
					end = len(form)
				}
				for j := i; j < end; j++ {
					if j >= len(form) || len(form[j]) != 1 || form[j][0] != kind {
						return fmt.Errorf("argument rule contradicts declared parameter kind %s at position %d", kind, j+1)
					}
				}
			}
		}
		if p[2] != "" || p[3] != "" {
			if i != len(params)-1 {
				return fmt.Errorf("optional or variadic parameter must be last")
			}
			min = i
			if p[2] != "" {
				max = -1
			}
			if p[3] != "" {
				if p[1] != "" && p[1] != "String" {
					return fmt.Errorf("quoted optional argument requires String")
				}
				if _, err := strconv.Unquote(p[3]); err != nil {
					return fmt.Errorf("invalid optional argument literal")
				}
			}
		}
	}
	// When a native display signature promises an outer return kind, an
	// enriched shape must retain it. Untyped returns may be correlated or
	// unknown without adding a language-level type inference rule.
	if e.Contract != nil && parts[3] != "" {
		for _, shape := range e.Contract.Returns {
			if shape.Kind != parts[3] {
				return fmt.Errorf("return shape contradicts declared return kind %s", parts[3])
			}
		}
	}
	if *r.MinArgs != min || *r.MaxArgs != max {
		return fmt.Errorf("argument rule arity differs from declaration: got %d/%d; want %d/%d", *r.MinArgs, *r.MaxArgs, min, max)
	}
	return nil
}
