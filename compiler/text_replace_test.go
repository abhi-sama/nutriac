package compiler

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestTextReplace(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
import (io/text, core/result, enc/json, collections/list)
fun Main() {
    let pairs = [["&", "&amp;"], [";", "&#59;"], ["😃", ""], ["café", "tea"]]
    let r = text.NewReplacer(pairs)
    list.Append(pairs, ["a", "WRONG"])
    Println(text.Replace(r, "a&b;😃 café"))
    Println(text.Replace(r, "CAFÉ"))
    Println(text.Replace(text.NewReplacer([["ab", "X"], ["abc", "Y"]]), "abc"))
    Println(text.Replace(text.NewReplacer([["abc", "Y"], ["ab", "X"]]), "abc"))
    Println(text.Replace(text.NewReplacer([["b", "X"], ["ab", "Y"]]), "ab"))
    Println(text.Replace(text.NewReplacer([["ab", "ab"], ["abc", "Y"]]), "abc"))
    Println(text.Replace(text.NewReplacer([]), "unchanged"))
    let okRules = result.Value(text.TryNewReplacer([["x", ""]]))
    Println(json.Dumps(text.Replace(okRules, "xxx")))
    Println(result.Code(text.TryNewReplacer([["", "x"]])))
    Println(result.Code(text.TryNewReplacer([["x", "Y"], ["x", "Z"]])))
    let large = text.NewReplacer([["!", text.Repeat("x", 1024)]])
    Println(Len(text.Replace(large, text.Repeat("!", 1024))))
}
`)
	var out bytes.Buffer
	if err := Run(path, &out); err != nil {
		t.Fatal(err)
	}
	const want = "a&amp;b&#59; tea\nCAFÉ\nXc\nY\nY\nabc\nunchanged\n\"\"\ninvalid_rule\ninvalid_rule\n1048576\n"
	if got := out.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTextReplaceDiagnostics(t *testing.T) {
	for _, tc := range []struct{ call, code, msg string }{
		{`text.NewReplacer([["", "x"]])`, token.InvalidTextReplace, "rule 0 has an empty search"},
		{`text.NewReplacer([["ab", "x"], ["ab", "y"]])`, token.InvalidTextReplace, "rule 1 duplicates the search String in rule 0"},
		{`text.TryNewReplacer([["bad"]])`, token.InvalidTextReplace, "two-item List"},
		{`text.TryNewReplacer([["a", 5]])`, token.InvalidTextReplace, "two Strings"},
		{`text.TryNewReplacer("a")`, token.InvalidTextReplace, "expected a List"},
		{`text.TryNewReplacer([["a", text.Repeat("x", 1048576)]])`, token.InvalidTextReplace, "combined rule text exceeds 1 MiB"},
		{`text.Replace(text.NewReplacer([["a", text.Repeat("x", 1024)]]), text.Repeat("a", 1025))`, token.InvalidTextReplace, "output exceeds 1 MiB"},
		{`text.Replace(text.NewReplacer([["a", text.Repeat("x", 1048575)]]), "abc")`, token.InvalidTextReplace, "output exceeds 1 MiB"},
		{`text.Replace(text.NewReplacer([]), 17)`, token.InvalidTextReplace, "expected a replacer and a String"},
		{`text.Replace(text.NewReplacer([[text.Repeat("a", 8192) + "b", "c"]]), text.Repeat("a", 11000))`, token.StepLimit, "execution step limit exceeded"},
	} {
		t.Run(tc.msg, func(t *testing.T) {
			path := source(t, t.TempDir(), "main.nutria", "pkg main\nimport io/text\nfun Main() {\n    "+tc.call+"\n}\n")
			var diag *token.Diagnostic
			var out bytes.Buffer
			if err := Run(path, &out); !errors.As(err, &diag) || diag.Code != tc.code || diag.At.Line != 4 || !strings.Contains(diag.Message, tc.msg) || out.Len() != 0 {
				t.Fatalf("unexpected diagnostic: %v; stdout %q", err, out.String())
			}
		})
	}
}

func TestTextReplaceRuleLimitAndPriority(t *testing.T) {
	var rules []string
	for i := 0; i < 64; i++ {
		rules = append(rules, fmt.Sprintf("[%q, %q]", fmt.Sprintf("a%02d", i), "replaced"))
	}
	for _, tc := range []struct {
		n    int
		fail bool
	}{{64, false}, {65, true}} {
		rows := append([]string{}, rules...)
		if tc.fail {
			rows = append(rows, `["another", "rule"]`)
		}
		path := source(t, t.TempDir(), "main.nutria", `pkg main
import io/text
fun Main() {
    let r = text.NewReplacer([`+strings.Join(rows, ", ")+`])
    Println(text.Replace(r,"a63!"))
}
`)
		var output bytes.Buffer
		err := Run(path, &output)
		if tc.fail {
			var diag *token.Diagnostic
			if !errors.As(err, &diag) || diag.Code != token.InvalidTextReplace || !strings.Contains(diag.Message, "more than 64 rules") {
				t.Fatalf("unexpected diagnostic: %v", err)
			}
		} else if err != nil || output.String() != "replaced!\n" {
			t.Fatalf("got %q, %v", output.String(), err)
		}
	}
}

func compiledTextReplacer(pairs ...string) *textReplacer {
	rows := &list{}
	for i := 0; i < len(pairs); i += 2 {
		rows.items = append(rows.items, &list{items: []any{pairs[i], pairs[i+1]}})
	}
	m := &machine{out: io.Discard}
	return newTextReplacer("text.NewReplacer", false)(m, token.Pos{}, []any{rows}).(*textReplacer)
}

func TestTextReplaceMatchesGo(t *testing.T) {
	rng := rand.New(rand.NewSource(12))
	alphabet := []rune("abcé&🙂")
	word := func(n int) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			b.WriteRune(alphabet[rng.Intn(len(alphabet))])
		}
		return b.String()
	}
	for i := 0; i < 300; i++ {
		seen := map[string]bool{}
		var pairs []string
		for j := rng.Intn(12); j > 0; j-- {
			key := word(1 + rng.Intn(4))
			if !seen[key] {
				pairs = append(pairs, key, word(rng.Intn(6)))
				seen[key] = true
			}
		}
		input := word(rng.Intn(150))
		want := strings.NewReplacer(pairs...).Replace(input)
		m := &machine{out: io.Discard}
		if got := compiledTextReplacer(pairs...).replace(m, token.Pos{}, input); got != want {
			t.Fatalf("rules %q / input %q: got %q, want %q", pairs, input, got, want)
		}
	}
}

var replaceBenchSink string

func BenchmarkTextReplace(b *testing.B) {
	r := compiledTextReplacer("\r\n", "\n", "|", "/", "—", "-", "\t", " ")
	for _, tc := range []struct{ name, input string }{
		{"miss", "source finding with no replacement required"},
		{"hit", "source\r\nfinding with | and\ta long — dash"},
	} {
		b.Run(tc.name+"/compiled", func(b *testing.B) {
			b.ReportAllocs()
			var m machine
			for i := 0; i < b.N; i++ {
				m.steps = 0
				replaceBenchSink = r.replace(&m, token.Pos{}, tc.input)
			}
		})
		b.Run(tc.name+"/chained", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				s := strings.ReplaceAll(tc.input, "\r\n", "\n")
				s = strings.ReplaceAll(s, "|", "/")
				s = strings.ReplaceAll(s, "—", "-")
				replaceBenchSink = strings.ReplaceAll(s, "\t", " ")
			}
		})
	}
}

func TestTextReplaceHelperAllocations(t *testing.T) {
	r := compiledTextReplacer("a", "b", "cc", "cc")
	for _, tc := range []struct {
		input string
		want  float64
	}{
		{"no hit", 0}, {"cc", 0}, {"aaa", 1},
	} {
		m := &machine{}
		allocs := testing.AllocsPerRun(100, func() {
			m.steps = 0
			replaceBenchSink = r.replace(m, token.Pos{}, tc.input)
		})
		if allocs > tc.want {
			t.Errorf("%q: %g allocations, want at most %g", tc.input, allocs, tc.want)
		}
	}
}
