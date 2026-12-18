package compiler

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestStringIterationUnicode(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
import (os/cli, enc/json)
fun equal(a, b) {
    if a != b {
        cli.Fail("got " + json.Dumps(a) + ", expected " + json.Dumps(b))
    }
}
fun Main() {
    for s := ["", "ASCII", "éa🙂", "é", "👩‍💻", "a\xc3\xa9b", "�"] {
        let rebuilt = ""
        let count = 0
        let expected = json.Dumps(s)
        for i, ch := s {
            equal(i, count)
            equal(ch, s[i])
            equal(Len(ch), 1)
            rebuilt += ch
            count += 1
        }
        equal(json.Dumps(rebuilt), expected)
        equal(count, Len(s))
        let oneBinding = ""
        for ch := s {
            oneBinding += ch
        }
        equal(oneBinding, rebuilt)
        Println(count)
    }
    let decoded = json.Loads(json.Dumps({"\xc3\xa9": 1, "�": 2}))
    equal(decoded["é"], 1)
    equal(decoded["�"], 2)
}
`)
	var out bytes.Buffer
	err := Run(entry, &out)
	if err != nil || out.String() != "0\n5\n3\n2\n3\n3\n1\n" {
		t.Fatalf("run=%v, got %q", err, out.String())
	}
}

func TestStringIterationLoopControlAndSnapshot(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
fun atSecond(s) {
    for i, ch := s {
        if i == 0 { continue }
        ret ch
    }
    ret "none"
}
fun Main() {
    let s = "éa🙂"
    let calls = {}
    calls["count"] = 0
    for i, ch := capture(calls, s) {
        s = "reassigned"
        Println(i, ch)
        if i == 1 { break }
    }
    Println(calls["count"], s)
    Println(atSecond("é🙂a"), atSecond("é"))
}
fun capture(calls, s) {
    calls["count"] += 1
    ret s
}
`)
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil || out.String() != "0 é\n1 a\n1 reassigned\n🙂 none\n" {
		t.Fatalf("run=%v, got %q", err, out.String())
	}
}

func TestStringIterationExecutionBudget(t *testing.T) {
	// A large plain ASCII string fits within the source limit, but the
	// iterations and their body must still hit the existing step limit.
	body := "pkg main\nfun Main() { let n = 0; for _ := \"" +
		strings.Repeat("a", 300000) +
		"\" { n += 1 }; Println(n) }\n"
	entry := source(t, t.TempDir(), "main.nutria", body)
	if err := Run(entry, io.Discard); err == nil || !strings.Contains(err.Error(), "execution step limit exceeded") {
		t.Fatalf("expected execution limit, got %v", err)
	}
}
