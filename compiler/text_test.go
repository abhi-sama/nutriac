package compiler

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"io"
)

const textImports = "pkg main\nimport (io/text, enc/json)\n"

func TestTextLoadWordsPreserveCaseAndMarks(t *testing.T) {
	root := t.TempDir()
	source(t, root, "fixture.txt", "\u0301 Café CAFE\u0301; naïve 日本語 42 don't co-op CAFÉ\r\n")
	entry := source(t, root, "main.nutria", textImports+`fun Main() {
  let raw = text.Load("fixture.txt")
  Println(json.Dumps(text.Words(raw)))
  Println(json.Dumps(text.Words(text.Lower(raw))))
  Println(json.Dumps(text.Words("123?!")))
}`)
	var out bytes.Buffer
	want := "[\"Café\",\"CAFE\u0301\",\"naïve\",\"日本語\",\"don\",\"t\",\"co\",\"op\",\"CAFÉ\"]\n" +
		"[\"café\",\"cafe\u0301\",\"naïve\",\"日本語\",\"don\",\"t\",\"co\",\"op\",\"café\"]\n[]\n"
	if err := Run(entry, &out); err != nil || out.String() != want {
		t.Fatalf("got %q, %v; want %q", out.String(), err, want)
	}
}

func TestTextInputFailures(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"missing", `text.Load("missing.txt")`, "file not found"},
		{"invalid UTF-8", `text.Load("bad.txt")`, "text input must be valid UTF-8"},
		{"size limit", `text.Load("large.txt")`, "file exceeds 1048576 byte limit"},
		{"execution budget", `for i := 1..900000 {}; text.Words(text.Load("budget.txt"))`, "execution step limit exceeded"},
		{"path traversal", `text.Load("../secret.txt")`, "must not contain"},
		{"path type", `text.Load(1)`, "text.Load expects a string path"},
		{"words type", `text.Words([])`, "text.Words expects a string"},
		{"lower arity", `text.Lower()`, "text.Lower expects one string"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			switch tc.name {
			case "invalid UTF-8":
				source(t, root, "bad.txt", string([]byte{0xff}))
			case "size limit":
				source(t, root, "large.txt", strings.Repeat("a", sourceLimit+1))
			case "execution budget":
				source(t, root, "budget.txt", strings.Repeat("a", 110000))
			}
			entry := source(t, root, "main.nutria", textImports+"fun Main() { "+tc.body+"; Println(\"not reached\") }")
			var out bytes.Buffer
			err := Run(entry, &out)
			if err == nil || !strings.Contains(err.Error(), tc.want) || out.Len() != 0 {
				t.Fatalf("got %q, %v; want %q and no output", out.String(), err, tc.want)
			}
		})
	}
}

func TestTextLoadUsesSameSymlinkBoundaryAsJSON(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	source(t, other, "outside.txt", "outside")
	if err := os.Symlink(other, filepath.Join(root, "external")); err != nil {
		t.Skip(err)
	}
	entry := source(t, root, "main.nutria", textImports+`fun Main() { Println(text.Load("external/outside.txt")) }`)
	var out bytes.Buffer
	err := Run(entry, &out)
	if err == nil || !strings.Contains(err.Error(), "escapes the program directory") || out.Len() != 0 {
		t.Fatalf("got %q, %v", out.String(), err)
	}
}

func TestTextCodePointConversions(t *testing.T) {
    entry := source(t, t.TempDir(), "main.nutria", `pkg main
	import (io/text, core/result, core/test)

	test "code points" {
    	for cp := [65, 233, 128512, 0, 65533, 888, 64976, 1114111] {
        	let ch = text.FromCodePoint(cp)
        	test.Equal(Len(ch), 1)
        	test.Equal(text.CodePoint(ch), cp)
        	test.Equal(result.Value(text.TryCodePoint(ch)), cp)
        	test.Equal(result.Value(text.TryFromCodePoint(cp)), ch)
    	}

    	test.Equal(text.FromCodePoint(0), "\x00")
    	test.Equal(text.FromCodePoint(233), "\u00e9")
    	test.Equal(text.CodePoint("\uFFFD"), 65533)
    	test.ExpectError(text.TryCodePoint(""), "invalid_code_point_count")
    	test.ExpectError(text.TryCodePoint("e\u0301"), "invalid_code_point_count")

    	for cp := [-1, 55296, 57343, 1114112, 4294967361] {
        	test.ExpectError(text.TryFromCodePoint(cp), "invalid_code_point")
    	}
	}
	`)
    if err := RunTest(entry, "code points", io.Discard); err != nil {
        t.Fatal(err)
    }
}
