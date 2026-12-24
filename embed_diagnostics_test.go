package nutria_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	nutria "github.com/nutria-lang/nutriac"
)

func TestEmbeddedTypedDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		run        nutria.RunOptions
		line       int
	}{
		{"syntax", "N1001", nutria.RunOptions{Source: "pkg main\nfun Main( {"}, 2},
		{"read denied", "N3020", nutria.RunOptions{Source: "pkg main\nimport io/text\nfun Main() { text.Load(\"x\") }"}, 3},
		{"create denied", "N3020", nutria.RunOptions{Source: "pkg main\nimport io/text\nfun Main() { text.TryCreate(\"x\", \"y\") }"}, 3},
		{"config", "N3021", nutria.RunOptions{Args: make([]string, 1025)}, 0},
		{"runtime", "N3019", nutria.RunOptions{Source: "pkg main\nfun Main() { let x = 1 / 0 }"}, 2},
		{"float division by zero", "N3019", nutria.RunOptions{Source: "pkg main\nfun Main() { let x = 1.0 / 0.0 }"}, 2},
		{"unknown export", "N3019", nutria.RunOptions{Source: "pkg main\nimport collections/list\nfun Main() { list.Push([], 1) }"}, 3},
		{"step exhaustion", "N3022", nutria.RunOptions{Source: "pkg main\nfun Main() { for true {} }"}, 2},
		{"missing file", "N3023", nutria.RunOptions{ReadFS: fstest.MapFS{}, Source: "pkg main\nimport io/text\nfun Main() { text.Load(\"x\") }"}, 3},
		{"script failure", "N4001", nutria.RunOptions{Source: "pkg main\nimport os/cli\nfun Main() { cli.Fail(\"no\") }"}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := nutria.Run(context.Background(), tc.run)
			var d *nutria.Diagnostic
			if !errors.As(err, &d) || d.Code != tc.code || d.At.Line != tc.line {
				t.Fatalf("wanted %s on line %d, got %#v / %v", tc.code, tc.line, d, err)
			}
			if tc.line > 0 && (d.At.File != "embedded.nutria" || d.At.Column < 1) {
				t.Fatalf("invalid source position: %+v", d.At)
			}
			if tc.line == 0 && strings.Contains(err.Error(), ":0:0:") {
				t.Fatalf("unexpected source position: %s", err)
			}
		})
	}
}

func TestEmbeddedMainRejectsReturnBeforeOutput(t *testing.T) {
	var out bytes.Buffer
	err := nutria.Run(context.Background(), nutria.RunOptions{
		Source: "pkg main\nimport strconv\nfun Main() { Println(42); ret strconv.TryParseInt(\"oops\") }",
		Stdout: &out,
	})
	var d *nutria.Diagnostic
	if !errors.As(err, &d) || d.Code != "N2008" || d.At.Line != 3 || out.Len() != 0 {
		t.Fatalf("diagnostic %v, output %q", err, out.String())
	}
}
