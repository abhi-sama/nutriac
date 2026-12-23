package parser

import "testing"

func TestREPLSubmissionClassifiesInput(t *testing.T) {
	for _, tc := range []struct {
		src, want string
	}{
		{"", "empty"},
		{"rec Point {\n    x: Int,\n    y: Int\n}", "record"},
		{"rec Point {", "incomplete"},
		{"record Point {\n    x: Int,\n    y: Int\n}", "record"},
		{"record Point {", "incomplete"},
		{"record", "statement"},
		{"record = 1", "statement"},
		{"enum Status {\n    Ok,\n    Failed\n}", "enum"},
		{"enum Status {", "incomplete"},
		{"enum Status {}", "error"},
		{"Point::Move() {}", "error"},
		{"Point::Move(self: Point) {}", "error"},
		{"Point::Move(other) {}", "error"},
		{"Point::Move(self) {", "incomplete"},
		{"fun Point::Move(self) {", "incomplete"},
		{"fun Point::Move(self) {}", "method"},
		{"fun Point::Move(self) {}; Point::Next(self) {}", "error"},
		{"fun Point::Move(other) {}", "error"},
		{"fun Point::Move(self: Point) {}", "error"},
		{"Point::Move(self,\n    dx: Int\n) Int {\n    ret dx\n}", "method"},
		{"Point::Move(self) {}; Point::Next(self) {}", "error"},
		{"rec", "statement"},
		{"enum = 1", "statement"},
		{"fun Sum(a: Int, b: Int) Int {\n    ret a + b\n}", "function"},
		{"fun Call() { let f = fun() { ret 1 }; ret f() }", "function"},
		{"let f = fun() { ret 1 }", "error"},
		{"fun Foo() {", "incomplete"},
		{"fun Foo()", "incomplete"},
		{"fun Foo", "error"},
		{"fun Foo(,)", "error"},
		{"fun Foo() {\n    let = 1", "error"},
		{"fun Foo() {\n    ret 1\n", "incomplete"},
		{"fun Foo() { ret 1 }; Foo()", "error"},
		{"fun Foo() { return 1 }", "function"},
		{"return 1", "error"},
		{"let xs = [", "incomplete"},
		{"let xs = [\n    1,\n    2\n]", "statement"},
		{"1 +", "incomplete"},
		{"Println(\n    1,\n    2", "incomplete"},
		{"Println(\n    1,\n    2\n)", "statement"},
		{"let s = \"x", "error"},
		{"let s = \"\"\"", "incomplete"},
		{"let s = \"\"\"\n  hello\n  \"\"\"", "statement"},
		{"/* a comment", "incomplete"},
		{"let = /* a comment", "error"},
		{"import enc/json", "import"},
	} {
		submission, incomplete, err := ParseREPLSubmission("<repl>", tc.src)
		got := "empty"
		switch {
		case incomplete:
			got = "incomplete"
			if err == nil || submission != (REPLSubmission{}) {
				t.Fatalf("incomplete input %q returned usable content or no diagnostic", tc.src)
			}
		case err != nil:
			got = "error"
		case submission.Stmt != nil:
			got = "statement"
		case submission.Import != nil:
			got = "import"
		case submission.Function != nil:
			got = "function"
			if submission.Function.Receiver.Text == "Point" {
				got = "method"
			}
		case submission.Record != nil:
			got = "record"
		case submission.Enum != nil:
			got = "enum"
		}
		if got != tc.want {
			t.Errorf("%q: got %s (%v), want %s", tc.src, got, err, tc.want)
		}
	}
}

func TestREPLLineStillRejectsNamedFunctions(t *testing.T) {
	if _, _, err := ParseREPLLine("<repl>", "fun Foo() { ret 1 }"); err == nil {
		t.Fatal("line-oriented parser accepted a function")
	}
	if _, _, err := ParseREPLLine("<repl>", "Point::Move(self) {}"); err == nil {
		t.Fatal("line-oriented parser accepted a method")
	}
}
