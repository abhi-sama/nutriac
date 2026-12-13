package compiler

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestMathSqrtValues(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"9.0", "3.0"},
		{"2.0", "1.4142135623730951"},
		{"0.25", "0.5"},
		{"0.0", "0.0"},
		{"-0.0", "-0.0"},
		{"5e-324", "2.2227587494850775e-162"},
		{"1.7976931348623157e308", "1.3407807929942596e+154"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			body := fmt.Sprintf("pkg main\nimport (math, enc/json)\nfun Main() { Println(json.Dumps(math.Sqrt(%s))) }\n", tc.input)
			entry := source(t, t.TempDir(), "main.nutria", body)
			var out bytes.Buffer
			if err := Run(entry, &out); err != nil || out.String() != tc.want+"\n" {
				t.Fatalf("err=%v output=%q, want %q", err, out.String(), tc.want)
			}
		})
	}
}

func TestMathSqrtDiagnostics(t *testing.T) {
	for _, tc := range []struct{ args, want string }{
		{"-4.0", "expects a nonnegative Float"},
		{"-5e-324", "expects a nonnegative Float"},
		{"9", "expects Float, got integer"},
		{"true", "expects Float, got boolean"},
		{"", "expects one Float argument"},
		{"1.0, 2.0", "expects one Float argument"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			line := "    math.Sqrt(" + tc.args + ")"
			body := "pkg main\nimport math\nfun Main() {\n" + line + "\n    Println(\"not reached\")\n}\n"
			entry := source(t, t.TempDir(), "main.nutria", body)
			var out bytes.Buffer
			var d *token.Diagnostic
			err := RunWithOptions(entry, &out, RunOptions{IncludeSource: true})
			if !errors.As(err, &d) || d.Code != token.NumericConversion ||
				d.At.Line != 4 || d.At.Column != 14 || d.SourceLine != line ||
				!strings.Contains(d.Message, tc.want) || out.Len() != 0 {
				t.Fatalf("err=%v output=%q, want %q at 4:14", err, out.String(), tc.want)
			}
		})
	}
}
