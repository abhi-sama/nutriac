package parser

import "testing"

func TestREPLSubmissionClassifiesInput(t *testing.T) {
	for _, tc := range []struct {
		src, want string
	}{
		{"", "empty"},
		{"rec Point { x: Int }", "error"},
		{"enum Status { Ok }", "error"},
		{"Point::Move(self) {}", "error"},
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
