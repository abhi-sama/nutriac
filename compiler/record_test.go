package compiler

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func recordProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "main.nutria")
}

func TestRecordConstructionMethodsAndNames(t *testing.T) {
	filename := recordProject(t, map[string]string{
		"main.nutria": `pkg main
import geometry
rec Empty {}
rec Point { x: Int, y: Int }
fun Point::WithX(self, x: Int) { ret Point { x: x, y: self.y } }
fun rec() { ret 11 }
fun Main() {
    let rec = rec()
    let self = Point { y: 4, x: 3 }
    let updated = self.WithX(5)
    let other = geometry.Point { x: 3, y: 4 }
    Println(rec, self.x, updated.x, other.Sum(), self == other)
    if (Empty {}) == (Empty {}) { Println(updated) }
    if self == Point { y: 4, x: 3 } { Println("same") }
}
`,
		"geometry/a.nutria": `pkg geometry
rec Point { x: Int, y: Int }
`,
		"geometry/b.nutria": `pkg geometry
Point::sum(self) { ret self.x + self.y }
fun Point::Sum(self) { ret self.sum() }
`,
	})
	if check := Check(filename, nil); len(check.Diagnostics) != 0 {
		t.Fatalf("check: %v", check.Diagnostics)
	}
	var out bytes.Buffer
	if err := Run(filename, &out); err != nil {
		t.Fatal(err)
	}
	if want := "11 3 5 7 false\nPoint { x: 5, y: 4 }\nsame\n"; out.String() != want {
		t.Fatalf("got %q, want %q", &out, want)
	}
}

func TestRecordEqualityAndCollectionAliasing(t *testing.T) {
	filename := recordProject(t, map[string]string{"main.nutria": `pkg main
import collections/list
rec Point { x, y }
rec Segment { a, b }
rec Batch { items: List }
Batch::Copy(self) { ret Batch { items: self.items } }
fun Main() {
    let p = Point { x: 3, y: 4 }
    let a = Segment { a: p, b: p }
    let b = Segment { a: Point { x: 3, y: 4 }, b: p }
    let c = Segment { a: Point { x: 3.0, y: 4 }, b: p }
    let batch = Batch { items: [] }
    let copy = batch.Copy()
    list.Append(copy.items, 7)
    Println(a == b, a != b, a == c, batch.items[0])
}
`})
	var out bytes.Buffer
	if err := Run(filename, &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "true false false 7\n" {
		t.Fatalf("got %q", got)
	}
}

func TestRecordDiagnostics(t *testing.T) {
	for _, tc := range []struct{ name, declarations, body, want string }{
		{"receiver", "rec P { x }\nfun P::Get(this) { ret this.x }", "", "first parameter of a method must be self"},
		{"duplicate method", "rec P { x }\nP::Get(self) {}\nfun P::Get(self) {}", "", "duplicate member P.Get"},
		{"field collision", "rec P { get }\nP::get(self) {}", "", "duplicate member P.get"},
		{"foreign method", "P::Get(self) {}", "", "record declared in this package"},
		{"fields", "rec P { x, y }", "Println(P { x: 1 })", "P requires field y"},
		{"unknown field", "rec P { x }", "Println(P { y: 1 })", "P has no field y"},
		{"duplicate field literal", "rec P { x }", "Println(P { x: 1, x: 2 })", "duplicate field P.x"},
		{"field contract", "rec P { x: Int }", `Println(P { x: "wrong" })`, "P.x expects Int, got String"},
		{"field write", "rec P { x }", "let p = P { x: 1 }; p.x = 2", "read-only"},
		{"field compound write", "rec P { x }", "let p = P { x: 1 }; p.x += 2", "read-only"},
		{"bound method", "rec P { x }\nP::Get(self) { ret self.x }", "let p = P { x: 1 }; Println(p.Get)", "call it with parentheses"},
		{"private method", "", "let p = geometry.Point { x: 1 }; p.get()", "Point.get is not exported"},
		{"arity", "rec P { x }\nP::Get(self, arg) { ret arg }", "let p = P { x: 1 }; p.Get()", "Get expects 1 arguments, got 0"},
		{"nested incomparable", "rec Batch { id, items }\nrec Report { batch }", "Println(Report { batch: Batch { id: 1, items: [] } } == Report { batch: Batch { id: 2, items: [] } })", "Report.batch.items does not support =="},
		{"list scalar", "rec Batch { id, items }", "Println(Batch { id: 1, items: [] } == Batch { id: 2, items: 3 })", "Batch.items does not support =="},
	} {
		t.Run(tc.name, func(t *testing.T) {
			filename := recordProject(t, map[string]string{"main.nutria": "pkg main\nimport geometry\n" + tc.declarations + "\nfun Main() { " + tc.body + " }\n", "geometry/point.nutria": "pkg geometry\nrec Point { x }\nPoint::get(self) { ret self.x }\n"})
			if err := Run(filename, io.Discard); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestCanonicalRecordAndLegacySpellingEquivalent(t *testing.T) {
	const source = `pkg main
import models
DECL Point { record: Int, rec: Int }
Point::Sum(self) Int { ret self.record + self.rec }
fun record() Int { ret 5 }
fun rec() Int { ret 2 }
fun Main() {
    let record = Point { record: record(), rec: rec() }
    let rec = Point { ...record, rec: 3 }
    let box = models.Box { n: rec.Sum() }
    Println(record.Sum(), rec.Sum(), box.n)
}
`
	// Mixing legacy and canonical spellings across packages is supported.
	for _, spelling := range []string{"rec", "record"} {
		t.Run(spelling, func(t *testing.T) {
			entry := recordProject(t, map[string]string{
				"main.nutria":       strings.ReplaceAll(source, "DECL", spelling),
				"models/box.nutria": "pkg models\nrecord Box { n: Int }\n",
			})
			if check := Check(entry, nil); len(check.Diagnostics) != 0 {
				t.Fatalf("check: %v", check.Diagnostics)
			}
			var out bytes.Buffer
			if err := Run(entry, &out); err != nil || out.String() != "7 8 8\n" {
				t.Fatalf("output %q, error %v", out.String(), err)
			}
		})
	}
}

func TestMethodDeclarationSpellingParity(t *testing.T) {
	const src = `pkg main
record Counter { n: Int }
PREFIXCounter::Added(self, delta: Int) Counter { ret Counter { ...self, n: self.n + delta } }
PREFIXCounter::Value(self) Int { ret self.n }
fun Main() {
    let a = Counter { n: 1 }
    let b = a.Added(3)
    Println(a.Value(), b.Value())
}
`
	for _, prefix := range []string{"", "fun "} {
		t.Run("prefix="+prefix, func(t *testing.T) {
			entry := recordProject(t, map[string]string{"main.nutria": strings.ReplaceAll(src, "PREFIX", prefix)})
			if check := Check(entry, nil); len(check.Diagnostics) != 0 {
				t.Fatalf("check: %v", check.Diagnostics)
			}
			var out bytes.Buffer
			if err := Run(entry, &out); err != nil || out.String() != "1 4\n" {
				t.Fatalf("output %q, error %v", out.String(), err)
			}
		})
	}
}
