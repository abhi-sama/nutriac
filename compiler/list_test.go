package compiler

import (
	"bytes"
	"strings"
	"testing"
)

const listImports = "pkg main\nimport (collections/list, enc/json)\n"

func TestListAliasAndIndependentShallowSlice(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", listImports+`fun Main() {
  let original = json.Loads("[{\"word\":\"pear\",\"count\":1}, 2]")
  let alias = original
  Add(alias, 3)
  let prefix = list.Slice(original, 0, 2)
  Println(list.Append(prefix, 9))
  prefix[0]["count"] = 7
  Println(Len(original), Len(alias), Len(prefix), original[2], prefix[2])
  Println(json.Dumps([original, alias, prefix]))
  let empty = list.Slice(original, 3, 3)
  Println(json.Dumps(empty))
  list.Append(empty, 42)
  Println(Len(empty), Len(original))
  Println(json.Dumps(list.Slice(original, 1, 3)))
  Println(prefix)
}
fun Add(items, item) { list.Append(items, item) }
`)
	var out bytes.Buffer
	want := "null\n3 3 3 3 9\n[[{\"count\":7,\"word\":\"pear\"},2,3],[{\"count\":7,\"word\":\"pear\"},2,3],[{\"count\":7,\"word\":\"pear\"},2,9]]\n[]\n1 3\n[2,3]\n[{word: pear, count: 7}, 2, 9]\n"
	if err := Run(entry, &out); err != nil || out.String() != want {
		t.Fatalf("got %q, %v; want %q", out.String(), err, want)
	}
}

func TestListIterationCanBuildSeparateListAndReleasesGuard(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", listImports+`fun Main() {
  let input = [2, 4]
  let output = []
  for i, item := input {
    list.Append(output, i + item)
    list.Append(list.Slice(input, 0, 1), 88)
    if i == 0 { continue }
    break
  }
  list.Append(input, 6)
  Visit(input)
  list.Append(input, 8)
  Println(json.Dumps(input), json.Dumps(output))
}
fun Visit(items) { for item := items { ret item } }
`)
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil || out.String() != "[2,4,6,8] [2,5]\n" {
		t.Fatalf("got %q, %v", out.String(), err)
	}
}

func TestListReverse(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", listImports+`fun Main() {
  let original = [1, {"count": 2}, 3, 1]
  for item := original {
    let reversed = list.Reverse(original)
    Println(json.Dumps(reversed))
    list.Append(reversed, 9)
    reversed[2]["count"] = 7
    Println(json.Dumps(original), json.Dumps(list.Reverse(reversed)))
    break
  }
  let single = [null]
  let reversedSingle = list.Reverse(single)
  list.Append(reversedSingle, 8)
  let empty = []
  let reversedEmpty = list.Reverse(empty)
  Println(json.Dumps(reversedEmpty))
  list.Append(reversedEmpty, 42)
  Println(json.Dumps(single), json.Dumps(empty), json.Dumps(reversedSingle), json.Dumps(reversedEmpty))
}
`)
	var out bytes.Buffer
	want := "[1,3,{\"count\":2},1]\n[1,{\"count\":7},3,1] [9,1,{\"count\":7},3,1]\n[]\n[null] [] [null,8] [42]\n"
	if err := Run(entry, &out); err != nil || out.String() != want {
		t.Fatalf("got %q, %v; want %q", out.String(), err, want)
	}
}

func TestListDiagnostics(t *testing.T) {
	for _, tc := range []struct{ name, body, helper, want string }{
		{"alias guard", `let xs = [1]; let alias = xs; for item := xs { Add(alias, item) }`, `fun Add(items, item) { list.Append(items, item) }`, "cannot append to a list during iteration"},
		{"nested iteration retains guard", `let xs = [1]; for item := xs { for second := xs { break }; list.Append(xs, item) }`, "", "cannot append to a list during iteration"},
		{"reversed", `list.Slice([1,2], 2, 1)`, "", "bounds [2, 1) out of range"},
		{"negative", `list.Slice([1], -1, 1)`, "", "bounds [-1, 1) out of range"},
		{"past end", `list.Slice([1], 0, 2)`, "", "out of range for length 1"},
		{"past end even empty", `list.Slice([], 1, 1)`, "", "out of range for length 0"},
		{"float bounds", `list.Slice([1], 0.0, 1)`, "", "bounds must be integers"},
		{"wrong receiver", `list.Append({}, 1)`, "", "list.Append expects a list, got dictionary"},
		{"extra append argument", `list.Append([], 1, 2)`, "", "expects a list and one item"},
		{"missing slice argument", `list.Slice([], 0)`, "", "expects a list, start, and end"},
		{"reverse receiver", `list.Reverse({})`, "", "list.Reverse expects a list, got dictionary"},
		{"reverse missing argument", `list.Reverse()`, "", "list.Reverse expects one list"},
		{"reverse extra argument", `list.Reverse([], [])`, "", "list.Reverse expects one list"},
		{"reverse work bounded", `let xs = []; for i := 1..1000 { list.Append(xs, i) }; for j := 1..2000 { list.Reverse(xs) }`, "", "execution step limit exceeded"},
		{"self reference", `let xs = []; list.Append(xs, xs); json.Dumps(xs)`, "", "cannot encode cyclic collection as JSON"},
		{"mixed cycle", `let xs = []; let d = {"list":xs}; list.Append(xs, d); json.Dumps(d)`, "", "cannot encode cyclic collection as JSON"},
		{"copy work bounded", `let xs = []; for i := 1..1000 { list.Append(xs, i) }; for j := 1..2000 { list.Slice(xs, 0, Len(xs)) }`, "", "execution step limit exceeded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", listImports+"fun Main() { "+tc.body+"; Println(\"continued\") }\n"+tc.helper)
			var out bytes.Buffer
			err := Run(entry, &out)
			if err == nil || !strings.Contains(err.Error(), tc.want) || out.Len() != 0 {
				t.Fatalf("got %q, %v; want %q and no output", out.String(), err, tc.want)
			}
		})
	}
}
