package compiler

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func hintOf(t *testing.T, err error) string {
	t.Helper()
	var d *token.Diagnostic
	if !errors.As(err, &d) {
		t.Fatalf("expected a diagnostic, got %v", err)
	}
	return d.Hint
}

func TestForeignImportTable(t *testing.T) {
	missing := func(path string) string {
		return `No standard package "` + path + `" exists.`
	}
	for closest, paths := range map[string][]string{
		"io/text":          {"bufio", "io/ioutil", "strings"},
		"enc/json":         {"encoding/json", "json"},
		"regex":            {"re", "regexp"},
		"random":           {"math/rand", "math/rand/v2"},
		"datetime":         {"time"},
		"collections/list": {"slices", "sort"},
		"core/test":        {"testing", "unittest"},
		"glob":             {"fnmatch"},
		"os/cli":           {"argparse", "flag", "sys"},
		"net/http":         {"http", "urllib"},
	} {
		if standardModule(closest) == nil {
			t.Fatalf("%q is not a standard package", closest)
		}
		for _, path := range paths {
			want := missing(path) + ` The closest is "` + closest + `".`
			if got := foreignImportHint(path); got != want || len(got) > 100 || standardModule(path) != nil {
				t.Errorf("%s: got %q", path, got)
			}
		}
	}
	for path, note := range map[string]string{
		"os/exec": " Nutria has no subprocess API.", "subprocess": " Nutria has no subprocess API.",
		"fmt": " Print and Println are built in.",
		"csv": "", "encoding/csv": "", "errors": "", "io": "", "log": "", "logging": "", "os": "",
		"path/filepath": "", "pathlib": "", "sync": "",
	} {
		if got := foreignImportHint(path); got != missing(path)+note || len(got) > 100 || standardModule(path) != nil {
			t.Errorf("%s: got %q", path, got)
		}
	}
	for _, path := range []string{"", "Strings", "os=", "bufio=io/text", "os=\nos/exec", "\nos", "os/exec/x", "my/strings", "helpers", "math", "strconv", "io/text"} {
		if got := foreignImportHint(path); got != "" {
			t.Errorf("%q: got %q", path, got)
		}
	}
}

func TestForeignHintsInREPL(t *testing.T) {
	var out bytes.Buffer
	session, err := NewREPL(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	if got := hintOf(t, session.Eval("import strings")); got != `No standard package "strings" exists. The closest is "io/text".` {
		t.Fatalf("import hint %q", got)
	}
	if got := hintOf(t, session.Eval("import helpers")); got != "" {
		t.Fatalf("local import hint %q", got)
	}
	if err := session.Eval("import io/text"); err != nil {
		t.Fatal(err)
	}
	if got := hintOf(t, session.Eval(`text.Spilt("a b", " ")`)); got != `Did you mean "Split"?` {
		t.Fatalf("export hint %q", got)
	}
	incomplete, err := session.SubmitInteractive("fun F(a) {\n if a {\n } else if a {\n }\n}", "=> ", nil)
	if incomplete || hintOf(t, err) != `Use "elseif" instead of "else if".` {
		t.Fatalf("incomplete %v, %v", incomplete, err)
	}
}

func TestForeignHintsInEmbeddedRuns(t *testing.T) {
	for _, tc := range []struct{ source, hint string }{
		{"pkg main\nimport os/exec\nfun Main() {}\n", `No standard package "os/exec" exists. Nutria has no subprocess API.`},
		{"pkg main\nimport widgets\nfun Main() {}\n", ""},
		{"pkg main\nimport collections/list\nfun Main() { list.Apend([], 1) }\n", `Did you mean "Append"?`},
		{"pkg main\nfun Main() { if true {} else if false {} }\n", `Use "elseif" instead of "else if".`},
	} {
		err := RunEmbedded(context.Background(), EmbeddedOptions{Source: tc.source})
		if got := hintOf(t, err); got != tc.hint {
			t.Errorf("%q: hint %q, want %q (%v)", tc.source, got, tc.hint, err)
		}
	}
	options := hostTestOptions(func(context.Context, []any) HostResult { return HostResult{} })
	name := options.HostModules[0].Functions[0].Name
	options.Source = "pkg main\nimport " + options.HostModules[0].Path + " as h\nfun Main() { h." + name + "x() }\n"
	_, err := CheckEmbeddedHost(context.Background(), options)
	if got := hintOf(t, err); got != `Did you mean "`+name+`"?` {
		t.Fatalf("host export hint %q (%v)", got, err)
	}
	// A host function has no members to read, so it is no suggestion there.
	options.Source = "pkg main\nimport " + options.HostModules[0].Path + " as h\nfun Main() { Println(h." + name + "x.y) }\n"
	_, err = CheckEmbeddedHost(context.Background(), options)
	if got := hintOf(t, err); got != "" {
		t.Fatalf("host receiver hint %q (%v)", got, err)
	}
}
