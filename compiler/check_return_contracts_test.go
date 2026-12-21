package compiler

import (
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestCheckProvenBuiltInReturnContracts(t *testing.T) {
	const setup = `pkg main
import datetime
rec Point { x: Int }
Point::Wrong(self) String { ret self.x }
fun Unknown(x) { ret x }
fun Number() Int { ret 1 }
fun Main() {}
`
	cases := []struct{ decl, want string }{
		{"fun Bad() Int { ret \"wrong\" }", "expects Int, got String"},
		{"fun Bad() Float { ret -1 }", "expects Float, got Int"},
		{"fun Bad() String { ret 1.5 }", "expects String, got Float"},
		{"fun Bad() Bool { ret null }", "expects Bool, got null"},
		{"fun Bad() List { ret (1, 2) }", "expects List, got Tuple"},
		{"fun Bad() Dict { ret [1] }", "expects Dict, got List"},
		{"fun Bad() Set { ret {} }", "expects Set, got Dict"},
		{"fun Bad() Tuple { ret {1} }", "expects Tuple, got Set"},
		{"fun Bad() Result { ret true }", "expects Result, got Bool"},
		{"fun Bad() String { ret Point { x: 1 } }", "expects String, got main.Point"},
		{"fun Bad(x: List) Int { ret x }", "expects Int, got List"},
		{"fun Bad() Float { let x = 1\nret x }", "expects Float, got Int"},
		{"fun Bad(x: String) Int { let y = x\nret y }", "expects Int, got String"},
		{"fun Bad() Bool { ret Number() }", "expects Bool, got Int"},
		{"fun Bad(x: Point) String { ret x.x }", "expects String, got Int"},
		{"fun Bad() Int { ret datetime.Parse(\"not evaluated\") }", "expects Int, got datetime.Timestamp"},
		{"fun Bad(x: Int) String { ret x + 1 }", "expects String, got Int"},
		{"fun Bad(x: Float) Int { ret x / 2.0 }", "expects Int, got Float"},
		{"fun Bad(x: Int) Int { ret x >= 0 }", "expects Int, got Bool"},
		{"fun Bad(x: String) Int { ret x[0] }", "expects Int, got String"},
		{"fun Bad() Int { ret }", "no value returned"},
		{"fun Bad() Int {}", "no value returned"},
		{"fun Bad() Int { let x = 1 }", "no value returned"},
		{"fun Bad() Int { if false { ret 1 } }", "no value returned"},
	}
	for _, tc := range cases {
		t.Run(tc.decl, func(t *testing.T) {
			path := source(t, t.TempDir(), "main.nutria", strings.Replace(setup, "Point::Wrong(self) String { ret self.x }\n", "", 1)+tc.decl+"\n")
			d := Check(path, nil).Diagnostics
			if len(d) != 1 || d[0].Code != token.ReturnContractMismatch || !d[0].Range.Valid() || !strings.Contains(d[0].Message, tc.want) {
				t.Fatalf("got %v, want one located return diagnostic %q", d, tc.want)
			}
		})
	}
	path := source(t, t.TempDir(), "main.nutria", setup)
	d := Check(path, nil).Diagnostics
	if len(d) != 1 || d[0].Code != token.ReturnContractMismatch || !strings.Contains(d[0].Message, "Point::Wrong") {
		t.Fatalf("method contract: %v", d)
	}
}

func TestCheckReturnContractsKeepDynamicValues(t *testing.T) {
	const setup = `pkg main
import (os/cli, datetime, strconv)
fun Unknown(x) { ret x }
fun Number() Int { ret 1 }
fun Main() {}
`
	cases := []string{
		"fun Good(x: Int) Int { ret x + 1 }",
		"fun Good(x: Float) Float { ret -x }",
		"fun Good() Result { ret strconv.TryParseInt(\"1\") }",
		"fun Good(xs: List) Int { ret xs[0] }",
		"fun Good(x) Int { ret x }",
		"fun Good() Int { ret Unknown(\"dynamic\") }",
		"fun Good(x: String) Int { x = 1\nret x }",
		"fun Good(x: String, b: Bool) Int { if b { x = 1 }\nret x }",
		"fun Good() Int { let x = \"before\"\nfor i := 1..1 { x = 1\nret x }\nret 0 }",
		"fun Good() Int { let Number = fun() { ret 1 }\nret Number() }",
		"fun Good(n: Int) Int { if n < 0 { ret -1 } }",
		"fun Good() Int { if true { ret 7 } }",
		"fun Good() Int { for true { } }",
		"fun Good() Int { cli.Fail(\"intentional\") }",
		"fun Good() { ret \"unannotated\" }",
	}
	for _, decl := range cases {
		t.Run(decl, func(t *testing.T) {
			path := source(t, t.TempDir(), "main.nutria", setup+decl+"\n")
			if d := Check(path, nil).Diagnostics; len(d) != 0 {
				t.Fatalf("unexpected static diagnostic: %v", d)
			}
		})
	}
}
