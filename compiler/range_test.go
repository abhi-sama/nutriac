package compiler

import (
	"bytes"
	"strings"
	"testing"
)

func TestHalfOpenRanges(t *testing.T) {
	const program = `pkg main
fun Bound(label, n) {
    Println(label)
    ret n
}
fun Main() {
    let values = [7, 8, 9]
    for i := 0..<Len(values) { Println(values[i]) }
    let empty = []
    for i := 0..<Len(empty) { Println("unexpected empty index", i) }
    for i := 3..<0 { Println("unexpected reversed index", i) }
    for i := Bound("start", 2)..<Bound("end", 4) { Println(i) }
    for i := Bound("empty start", 0)..<Bound("empty end", 0) { Println(i) }
    for i := 0..<2 + 1 { Println(i) }
    for i := 9223372036854775806..<9223372036854775807 { Println(i) }
    for i := -9223372036854775807 - 1 ..< -9223372036854775807 { Println(i) }
    for i := 1..3 { Println(i) }
    for i := 3..1..-2 { Println(i) }
    for i := 0..<5 {
        if i == 0 { continue }
        Println(i)
        break
    }
    let rangeValue = 1..<3
    Println(rangeValue)
    Println(Early())
}
fun Early() {
    for i := 4..<7 { ret i }
    ret -1
}
`
	path := source(t, t.TempDir(), "main.nutria", program)
	var out bytes.Buffer
	const want = "7\n8\n9\nstart\nend\n2\n3\nempty start\nempty end\n0\n1\n2\n9223372036854775806\n-9223372036854775808\n1\n2\n3\n3\n1\n1\n1..<3\n4\n"
	if err := Run(path, &out); err != nil || out.String() != want {
		t.Fatalf("got %q, %v; want %q", out.String(), err, want)
	}
}

func TestHalfOpenRangeDiagnostics(t *testing.T) {
	for _, tc := range []struct{ code, want string }{
		{"for i := 0..<3..2 { Println(i) }", "half-open range accepts only start and end"},
		{"for i := 0..3..<4 { Println(i) }", "half-open range accepts only start and end"},
		{"for i := 0..<3..<4 { Println(i) }", "half-open range accepts only start and end"},
		{"for i := 0.0..<3 { Println(i) }", "range values must be integers"},
		{"for i := 0..<3.0 { Println(i) }", "range values must be integers"},
		{"for i, x := 0..<0 { Println(i, x) }", "range iteration takes one binding"},
		{"for i := 3..1..1 { Println(i) }", "range step must move toward the endpoint"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			path := source(t, t.TempDir(), "main.nutria", "pkg main\nfun Main() { "+tc.code+" }")
			var out bytes.Buffer
			if err := Run(path, &out); err == nil || !strings.Contains(err.Error(), tc.want) || out.Len() != 0 {
				t.Fatalf("got output %q, error %v; want %q", &out, err, tc.want)
			}
		})
	}
}

func TestHalfOpenRangeHonorsStepBudget(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", "pkg main\nfun Main() { for i := 0..<9223372036854775807 {} }")
	var out bytes.Buffer
	if err := RunWithOptions(path, &out, RunOptions{MaxSteps: 100}); err == nil || !strings.Contains(err.Error(), "step limit") {
		t.Fatalf("want fatal budget diagnostic, got %v", err)
	}
}
