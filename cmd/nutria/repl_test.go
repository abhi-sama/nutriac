package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/compiler"
)

func TestREPLCLI(t *testing.T) {
	const input = `// state lives in the session
let price = 12
price * 3
price = 7
price
Println("once")
import collections/list as ls
let xs = [1]
Println(ls.Append(xs, 8), 1 / 0)
xs
Println(ls.Append(xs, 9), missing)
xs
let price = Println("do not replay this")
price
let z = Println("neither statement runs"); Println("second")
z
1 + (2
11
null
"é"
:quit
99
`
	const expected = "36\n7\nonce\n[1, 8]\n[1, 8]\n7\n11\nnull\n\"é\"\n"
	var out, stderr bytes.Buffer
	if code := runCLIWithInput([]string{"--repl", "--color=never"}, strings.NewReader(input), &out, &stderr); code != 0 {
		t.Fatalf("code %d, diagnostics %s", code, stderr.String())
	}
	if out.String() != expected {
		t.Errorf("stdout = %q, want %q", out, expected)
	}
	diag := stderr.String()
	for _, s := range []string{"error[N3035]: division by zero", "undefined name missing", "already exists", "one operation per line",
		"undefined name z", "expected )", "^"} {
		if !strings.Contains(diag, s) {
			t.Errorf("diagnostics missing %q: %s", s, diag)
		}
	}
}

func TestREPLUsesExistingFileBoundaries(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(root, "inside.txt"), filepath.Join(parent, "outside.txt")} {
		if err := os.WriteFile(p, []byte("hello"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(parent, "outside.txt"), filepath.Join(root, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	in := strings.NewReader("import io/text\ntext.Load(\"inside.txt\")\ntext.Load(\"../outside.txt\")\ntext.Load(\"escape.txt\")\nimport \"other\" as o\n7")
	if code := runREPLFrom(root, in, &out, &stderr, "text", false, false, false); code != 0 || out.String() != "\"hello\"\n7\n" {
		t.Fatalf("run = %d, %q, %q", code, out.String(), stderr.String())
	}
	for _, s := range []string{"must not contain", "escapes the program directory", "error[N2012]: the REPL only imports standard-library"} {
		if !strings.Contains(stderr.String(), s) {
			t.Errorf("missing %q: %q", s, stderr.String())
		}
	}
}

func TestREPLRecoversOversizedLineAndPreservesDiagnosticSpan(t *testing.T) {
	var out, stderr bytes.Buffer
	input := strings.Repeat(" ", compiler.REPLInputLimit+1) + "Println(999)\r\nPrintln(1\r\n5"
	if code := runREPLFrom(t.TempDir(), strings.NewReader(input), &out, &stderr, "json", false, false, false); code != 0 || out.String() != "5\n" {
		t.Fatalf("got %d, %s, %s", code, out.String(), stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("diagnostics: %s", stderr.String())
	}
	var diag wireDiagnostic
	if err := json.Unmarshal([]byte(lines[1]), &diag); err != nil || diag.Code != "N1001" ||
		diag.Span == nil || (*diag.Span)[0] != 1 || (*diag.Span)[1] != 10 || !strings.Contains(diag.Message, "expected ')'") {
		t.Errorf("unexpected diagnostic: %s (%v)", lines[1], err)
	}
}

func TestREPLRejectsFilesAndCheck(t *testing.T) {
	for _, args := range [][]string{{"--repl", "main.nutria"}, {"--check", "--repl"}, {"--repl", "--color=bad"}} {
		var out, stderr bytes.Buffer
		if code := runCLIWithInput(args, strings.NewReader(""), &out, &stderr); code != 2 || !strings.Contains(stderr.String(), "usage:") {
			t.Errorf("%v: got %d, %q", args, code, stderr.String())
		}
	}
}

func TestREPLDisplayDistinguishesValuesWithoutChangingPrint(t *testing.T) {
	var out, stderr bytes.Buffer
	input := `["a, b"]
["a", "b"]
{"x": null, "y": "null", "z": ["\t"]}
Println(["a", "b"])
Print("raw")
1.0
`
	want := "[\"a, b\"]\n[\"a\", \"b\"]\n{\"x\": null, \"y\": \"null\", \"z\": [\"\\t\"]}\n[a, b]\nraw1.0\n"
	if code := runREPLFrom(t.TempDir(), strings.NewReader(input), &out, &stderr, "text", false, false, false); code != 0 ||
		out.String() != want || stderr.Len() != 0 {
		t.Fatalf("code %d, stdout %q, stderr %q; want %q", code, out.String(), stderr.String(), want)
	}
}

func TestREPLPromptDoesNotRunIntoPrint(t *testing.T) {
	var out, stderr bytes.Buffer
	in := strings.NewReader("Print(\"hello\")\n12\n:quit\n")
	code := runREPLFrom(t.TempDir(), in, &out, &stderr, "text", false, true, false)
	if code != 0 || out.String() != "nutria> hello\nnutria> 12\nnutria> " || stderr.Len() != 0 {
		t.Fatalf("code %d: stdout %q, stderr %q", code, out.String(), stderr.String())
	}
}

func TestREPLPreviewLeaveValuesAndExplicitOutputUnchanged(t *testing.T) {
	var out, stderr bytes.Buffer
	input := "let xs = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13]\nxs\nLen(xs)\nPrintln(xs)\n:quit\n"
	want := "nutria> nutria> [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, ...]\nnutria> 13\nnutria> [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13]\nnutria> "
	if code := runREPLFrom(t.TempDir(), strings.NewReader(input), &out, &stderr, "text", false, true, false); code != 0 ||
		out.String() != want || stderr.Len() != 0 {
		t.Fatalf("code %d, stdout %q, stderr %q; want %q", code, out.String(), stderr.String(), want)
	}
}

func TestREPLPreviewPreservesPipedOutputAndSeparatesTerminalOutput(t *testing.T) {
	const list = "[1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13]"
	const source = "import collections/list\nlist\nlist.Append\n" + list + "\n"
	long := strings.Repeat("é", 120)
	for _, tc := range []struct {
		name string
		in   string
		want string
		tty  bool
	}{
		{"pipe", source + "\"" + long + "\"\n", "<package list>\n<builtin>\n" + list + "\n\"" + long + "\"\n", false},
		{"terminal", source + "[Print(\"raw\"), 2]\n[Println(\"line\"), 2]\n:quit\n",
			"nutria> nutria> <package list>\nnutria> <builtin>\nnutria> [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, ...]\n" +
				"nutria> raw\n[null, 2]\nnutria> line\n[null, 2]\nnutria> ", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := runREPLFrom(t.TempDir(), strings.NewReader(tc.in), &out, &stderr, "text", false, tc.tty, false)
			if code != 0 || out.String() != tc.want || stderr.Len() != 0 {
				t.Fatalf("code %d, stdout %q, stderr %q; want %q", code, out.String(), stderr.String(), tc.want)
			}
		})
	}
}

func TestREPLEmptyPrintIsQuietOnlyInTerminal(t *testing.T) {
	const in = "Print(\"\")\nPrint()\nnull\n[Print(\"\"), 2]\n:quit\n"
	for _, tc := range []struct {
		name string
		tty  bool
		want string
	}{
		{"terminal", true, "nutria> nutria> nutria> null\nnutria> [null, 2]\nnutria> "},
		{"pipe", false, "null\nnull\nnull\n[null, 2]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := runREPLFrom(t.TempDir(), strings.NewReader(in), &out, &stderr, "text", false, tc.tty, false)
			if code != 0 || out.String() != tc.want || stderr.Len() != 0 {
				t.Fatalf("code %d, stdout %q, stderr %q; want %q", code, out.String(), stderr.String(), tc.want)
			}
		})
	}
}
