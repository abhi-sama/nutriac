package compiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const sieveResourceProgram = `pkg main
import collections/list
fun Sieve(n: Int) List {
    let composite = []
    for _ := 0..n {
        list.Append(composite, false)
    }
    let primes = []
    for p := 2..n {
        if !composite[p] {
            list.Append(primes, p)
            let m = p * p
            for m <= n {
                composite[m] = true
                m += p
            }
        }
    }
    ret primes
}
fun Main() { Println(Sieve(30)) }
`

func inspectResourceFixture(t *testing.T, src string) EffectReport {
	t.Helper()
	r, checked := InspectResources(source(t, t.TempDir(), "main.nutria", src))
	if len(checked.Diagnostics) != 0 {
		t.Fatal(checked.Diagnostics)
	}
	if r.SchemaVersion != 3 {
		t.Fatal(r.SchemaVersion)
	}
	return r
}

func wantResources(t *testing.T, s EffectSummary, want ...string) {
	t.Helper()
	if s.Resources == nil {
		t.Fatal("missing resources", s.Name)
	}
	got := []*string{s.Resources.ListElements, s.Resources.DictEntries, s.Resources.SetMembers}
	for i, v := range got {
		text := "unknown"
		if v != nil {
			text = *v
		}
		if text != want[i] {
			t.Errorf("%s category %d: %s; want %s", s.Name, i, text, want[i])
		}
	}
}

func TestResourceSieve(t *testing.T) {
	r := inspectResourceFixture(t, sieveResourceProgram)
	wantResources(t, r.Entry, "60", "0", "0")
	wantResources(t, findEffect(t, r, "Sieve"), "((abs(n) + 1) + (abs((n - 2)) + 1))", "0", "0")
}

func TestResourceStructuralSymbolic(t *testing.T) {
	r := inspectResourceFixture(t, `pkg main
import (collections/list, collections/set, io/text)
fun Copy(xs: List) List {
    let result = []
    for x := xs { list.Append(result, x) }
    ret result
}
fun Grid(n: Int, m: Int) {
    let out = []
    for i := 0..<n {
        for j := 0..<m { list.Append(out, i+j) }
    }
}
fun Main() {
    let _ = Copy([1,2,3])
    Grid(3,4)
    let words = text.Words("one two")
    let s = set.FromList([1,2,1])
    let d = {"x": 0}
    d["x"] += 1
    d["new"] = 0
    set.Add(s,3)
}
`)
	wantResources(t, findEffect(t, r, "Copy"), "Len(xs)", "0", "0")
	wantResources(t, findEffect(t, r, "Grid"), "(max(0, m) * max(0, n))", "0", "0")
	// 6 Copy + 12 Grid + <=7 words + 3 input slots; 2 dict entries;
	// set.FromList <=3 plus Add <=1.
	wantResources(t, r.Entry, "28", "2", "4")
}

func TestResourceBranchesAndUnknown(t *testing.T) {
	r := inspectResourceFixture(t, `pkg main
import collections/list
fun Main() {
    let d = {"x": 1}
    let _ = DynamicList(1)
}
fun Branch(b: Bool) {
    if b { let a = [1,2] } else { let c = [3,4,5] }
    let d = {"a":0, "b":1}
}
fun DynamicList(n: Int) {
    let out = []
    let i = 0
    for i < n {
        list.Append(out,i)
        i += 1
    }
    let d = {"q":1}
}
fun Invoke(f) { f() }
fun Recursive(n: Int) {
    if n > 0 { Recursive(n-1) }
    let xs = [1]
}
fun Changed(xs: List) {
    list.Append(xs, 0)
    let out = []
    for x := xs { list.Append(out,x) }
}
fun Alias(xs: List) {
    let a = xs
    list.Append(a,0)
    let result = []
    for x := xs { list.Append(result,x) }
}
fun Reassigned(n: Int) {
    n = 100
    let out = []
    for _ := 0..<n { list.Append(out,0) }
}
`)
	wantResources(t, r.Entry, "unknown", "2", "0")
	wantResources(t, findEffect(t, r, "Branch"), "3", "2", "0")
	wantResources(t, findEffect(t, r, "DynamicList"), "unknown", "1", "0")
	wantResources(t, findEffect(t, r, "Invoke"), "unknown", "unknown", "unknown")
	wantResources(t, findEffect(t, r, "Recursive"), "unknown", "0", "0")
	wantResources(t, findEffect(t, r, "Changed"), "unknown", "0", "0")
	wantResources(t, findEffect(t, r, "Alias"), "unknown", "0", "0")
	wantResources(t, findEffect(t, r, "Reassigned"), "unknown", "0", "0")
}

func TestResourceLinkedMethodsAndCallbacks(t *testing.T) {
	root := t.TempDir()
	path := source(t, root, "main.nutria", `pkg main
import (helpers, collections/list)
rec Work { items: List }
Work::Grow(self, n: Int) {
    for i := 0..<n { list.Append(self.items,i) }
}
fun Main() {
    let w = Work { items: [0] }
    w.Grow(3)
    helpers.Make(2)
    let compare = fun(a,b) { ret a < b }
    let _ = list.Sorted([3,2,1],compare)
}
`)
	source(t, root, "helpers/helpers.nutria", `pkg helpers
fun Make(n: Int) { for i := 0..<n { let x = [i] } }
`)
	r, checked := InspectResources(path)
	if len(checked.Diagnostics) != 0 {
		t.Fatal(checked.Diagnostics)
	}
	wantResources(t, r.Entry, "12", "0", "0")
	wantResources(t, findEffect(t, r, "Work::Grow"), "max(0, n)", "0", "0")
}

func TestResourceNativeClassifications(t *testing.T) {
	for name := range core {
		if resourceNativeClass("core."+name) == "" {
			t.Error("unclassified core." + name)
		}
	}
	for _, path := range strings.Fields("net/http enc/json collections/dict collections/list collections/set io/text core/test core/result math regex random glob strconv datetime os/cli os/env") {
		mod := standardModule(path)
		for name := range mod.native {
			if resourceNativeClass(mod.name+"."+name) == "" {
				t.Errorf("unclassified %s.%s", mod.name, name)
			}
		}
	}
	if resourceNativeClass("list.Future") != "" {
		t.Fatal("unknown export classified")
	}
	r := inspectResourceFixture(t, `pkg main
import (enc/json, io/text, collections/list, regex)
fun Main() {
    let data = json.Loads("[1,2]")
    for item := json.TryStdinItems("[]") { Println(item) }
}
fun WordCount() { let _ = text.WordCounts(text.StdinLines()) }
fun Pattern() { let _ = regex.FindFirst(regex.Compile("a"),"a") }
fun Sort(xs: List, compare) { let _ = list.Sorted(xs,compare) }
fun Text(line: String) { let _ = text.Split(line,",") }
`)
	wantResources(t, r.Entry, "8388613", "8388613", "0")
	wantResources(t, findEffect(t, r, "WordCount"), "0", "65536", "0")
	wantResources(t, findEffect(t, r, "Pattern"), "64", "195", "0")
	wantResources(t, findEffect(t, r, "Sort"), "unknown", "unknown", "unknown")
	wantResources(t, findEffect(t, r, "Text"), "min(16384, (Len(line) + 1))", "0", "0")
}

func TestResourceExtremeAndComplexTerms(t *testing.T) {
	if resourceOp(resourceAdd, resourceConst(math.MaxInt64), resourceOne) != nil {
		t.Fatal("addition wrapped")
	}
	if resourceOp(resourceAbs, resourceConst(math.MinInt64), nil) != nil {
		t.Fatal("abs wrapped")
	}
	if resourceOp(resourceMul, resourceConst(math.MaxInt64), resourceConst(2)) != nil {
		t.Fatal("multiplication wrapped")
	}
	if !resourceOp(resourceMul, nil, resourceZero).zero() {
		t.Fatal("zero repetition")
	}
	a := resourceSymbol(resourceParameter, 0, "n")
	for i := 0; i < 100; i++ {
		a = resourceOp(resourceAdd, a, a)
	}
	if a != nil {
		t.Fatal("unbounded symbolic expansion")
	}
}

// The program itself observes cumulative growth independently of the
// inspector: actual appends are counted before each pop, and the ordered
// collections are measured by length deltas. No interpreter instrumentation
// or changes to billed steps are needed in ordinary builds.
func TestResourceRuntimeOracle(t *testing.T) {
	const program = `pkg main
import (collections/list, collections/set)
fun Exercise(n: Int) {
    let xs = []
    let d = {"initial":0}
    let seen = {0}
    let a = 0
    let b = Len(d)
    let c = Len(seen)
    for i := 0..n {
        let before = Len(xs)
        list.Append(xs,i)
        a += Len(xs)-before
        let _ = list.Pop(xs)
        d["repeat"] = i
        let old = Len(seen)
        set.Add(seen,i)
        c += Len(seen)-old
    }
    b += Len(d)-1
    for i := 0..<n {
        for j := 0..<3 {
            let ys = [i,j]
            a += Len(ys)
            let copy = list.Reverse(ys)
            a += Len(copy)
        }
    }
    Println(a,b,c)
}
fun Main() { Exercise(%d) }
`
	for n := -12; n <= 12; n++ {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			path := source(t, t.TempDir(), "main.nutria", fmt.Sprintf(program, n))
			r, checked := InspectResources(path)
			if len(checked.Diagnostics) != 0 {
				t.Fatal(checked.Diagnostics)
			}
			var out bytes.Buffer
			if err := Run(path, &out); err != nil {
				t.Fatal(err)
			}
			var actual [3]int64
			if _, err := fmt.Fscan(&out, &actual[0], &actual[1], &actual[2]); err != nil {
				t.Fatal(err)
			}
			bounds := []*string{r.Entry.Resources.ListElements, r.Entry.Resources.DictEntries, r.Entry.Resources.SetMembers}
			for i, b := range bounds {
				if b == nil {
					t.Fatalf("oracle unexpectedly unknown on category %d", i)
				}
				upper, err := strconv.ParseInt(*b, 10, 64)
				if err != nil || actual[i] > upper {
					t.Fatalf("category %d actual %d, bound %s", i, actual[i], *b)
				}
			}
		})
	}
}

func TestResourceDefaultSchemaUnchanged(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", sieveResourceProgram)
	original, _ := InspectEffects(path)
	data, err := json.Marshal(original)
	if err != nil || original.SchemaVersion != 2 || strings.Contains(string(data), "\"resources\"") {
		t.Fatalf("%s %v", data, err)
	}
	for i := 0; i < 5; i++ {
		r, _ := InspectResources(path)
		a, _ := json.Marshal(r)
		next, _ := InspectResources(path)
		b, _ := json.Marshal(next)
		if !bytes.Equal(a, b) {
			t.Fatal("nondeterministic resource report")
		}
	}
}

func BenchmarkResourceInspection(b *testing.B) {
	for _, count := range []int{2, 21, 201, 1001} {
		b.Run(fmt.Sprintf("%d-functions", count), func(b *testing.B) {
			src := sieveResourceProgram
			for i := 1; i < count-1; i++ {
				src += fmt.Sprintf("\nfun F%d(n: Int) { for i := 0..<n { let xs = [i,i] } }\n", i)
			}
			path := filepath.Join(b.TempDir(), "main.nutria")
			if err := os.WriteFile(path, []byte(src), 0600); err != nil {
				b.Fatal(err)
			}
			for _, mode := range []struct {
				name    string
				inspect func(string) (EffectReport, CheckResult)
			}{
				{"effects", InspectEffects}, {"resources", InspectResources},
			} {
				b.Run(mode.name, func(b *testing.B) {
					b.ReportAllocs()
					for i := 0; i < b.N; i++ {
						_, checked := mode.inspect(path)
						if len(checked.Diagnostics) != 0 {
							b.Fatal(checked.Diagnostics)
						}
					}
				})
			}
		})
	}
}

func TestResourceScalarRecursion(t *testing.T) {
	r := inspectResourceFixture(t, `pkg main

fun Helper(sum, n){
  if n > 10 { ret sum }
  ret Helper(sum + (n * n), n + 1)
}

fun sumToTenSquares() {
    ret Helper(0, 1)
}
fun Main() {
    Println(sumToTenSquares())
}
`)
	for _, f := range r.Functions {
		wantResources(t, f, "0", "0", "0")
	}
	wantResources(t, r.Entry, "0", "0", "0")
}

func TestResourceRecursiveGrowthCategories(t *testing.T) {
	r := inspectResourceFixture(t, `pkg main
import collections/list
fun Main() { A(1) }
fun A(n: Int) {
    if n > 0 { B(n-1) }
}
fun B(n: Int) {
    Leaf()
    if n > 0 { A(n-1) }
}
fun Leaf() { let xs = [1] }
fun DictCycle(n: Int) {
    if n > 0 { DictCycle(n-1) }
    let d = {"value":n}
}
fun CallbackCycle(n: Int) {
    if n > 0 { CallbackCycle(n-1) }
    let cmp = fun(a,b) {
        let d = {"x":a}
        ret a < b
    }
    let _ = list.Sorted([1,2],cmp)
}
fun UnusedClosureCycle(n: Int) {
    let unused = fun() { let xs = [1] }
    if n > 0 { UnusedClosureCycle(n-1) }
}
fun UnresolvedCycle(n: Int,f) {
    if n > 0 { UnresolvedCycle(n-1,f) }
    f()
}
`)
	for _, name := range []string{"A", "B", "Main"} {
		wantResources(t, findEffect(t, r, name), "unknown", "0", "0")
	}
	wantResources(t, findEffect(t, r, "Leaf"), "1", "0", "0")
	wantResources(t, findEffect(t, r, "DictCycle"), "0", "unknown", "0")
	wantResources(t, findEffect(t, r, "CallbackCycle"), "unknown", "unknown", "0")
	wantResources(t, findEffect(t, r, "UnusedClosureCycle"), "0", "0", "0")
	wantResources(t, findEffect(t, r, "UnresolvedCycle"), "unknown", "unknown", "unknown")
}

func TestResourceExtremeRangeStaticOnly(t *testing.T) {
	r := inspectResourceFixture(t, `pkg main
import collections/list
fun Main() {
    let xs = []
    for i := -9223372036854775808..9223372036854775807 {
        list.Append(xs,i)
    }
}
`)
	wantResources(t, r.Entry, "unknown", "0", "0")
}
