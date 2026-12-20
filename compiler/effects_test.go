package compiler

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func inspectFixture(t *testing.T, program string) EffectReport {
	t.Helper()
	report, checked := InspectEffects(source(t, t.TempDir(), "main.nutria", program))
	if len(checked.Diagnostics) != 0 {
		t.Fatalf("inspection diagnostics: %v", checked.Diagnostics)
	}
	return report
}

func findEffect(t *testing.T, report EffectReport, name string) EffectSummary {
	t.Helper()
	for _, s := range report.Functions {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("missing %s in %+v", name, report)
	return EffectSummary{}
}

func wantEffect(t *testing.T, s EffectSummary, unknown bool, effects ...string) {
	t.Helper()
	if s.Unknown != unknown || len(s.Effects) != len(effects) || strings.Join(s.Effects, ",") != strings.Join(effects, ",") || s.Pure != (len(effects) == 0 && !unknown) {
		t.Fatalf("unexpected effects for %s: %+v; want %v, unknown=%v", s.Name, s, effects, unknown)
	}
}

func TestEffectsTransitiveRecursiveAndUnused(t *testing.T) {
	root := t.TempDir()
	entry := source(t, root, "main.nutria", `pkg main
import (io/text, helpers)
fun Main() { helpers.A(2) }
fun Unused() { Println(text.Load("never-read")) }
fun Pure(x: Int) Int { ret x * x }
fun Nothing() { ret }
`)
	source(t, root, "helpers/helpers.nutria", `pkg helpers
import net/http
fun A(n) {
    if n > 0 { B(n - 1) }
}
fun B(n) {
    if n > 0 { A(n - 1) }
    let _ = http.TryGetJSON("https://invalid.example/")
}
`)
	r, c := InspectEffects(entry)
	if len(c.Diagnostics) != 0 {
		t.Fatal(c.Diagnostics)
	}
	wantEffect(t, r.Entry, false, "net.https")
	wantEffect(t, findEffect(t, r, "A"), false, "net.https")
	wantEffect(t, findEffect(t, r, "B"), false, "net.https")
	wantEffect(t, findEffect(t, r, "Unused"), false, "console.write", "fs.read")
	wantEffect(t, findEffect(t, r, "Pure"), false)
	if !findEffect(t, r, "Pure").MayFail || findEffect(t, r, "Nothing").MayFail {
		t.Fatal("may_fail not independent")
	}
	a, _ := json.Marshal(r)
	for i := 0; i < 10; i++ {
		r2, _ := InspectEffects(entry)
		b, _ := json.Marshal(r2)
		if string(a) != string(b) {
			t.Fatal("unstable output")
		}
	}
}

func TestEffectsClosuresAndDynamicCalls(t *testing.T) {
	r := inspectFixture(t, `pkg main
import collections/list
fun Main() { Known(); Uncalled() }
fun Known() {
    let fn = fun(a, b) { Println(a); ret a < b }
    let sorter = list.Sorted
    let xs = sorter([2, 1], fn)
}
fun Uncalled() {
    let f = fun() { Println("never") }
}
fun Dynamic(f) { f(1) }
fun Reassigned(x) {
    let f = Pure
    if x { f = Noisy }
    f(1)
}
fun Direct() { let f = Noisy; f(1) }
fun Pure(x) { ret x }
fun Noisy(x) { Println(x) }
`)
	wantEffect(t, findEffect(t, r, "Known"), false, "console.write")
	wantEffect(t, findEffect(t, r, "Uncalled"), false)
	wantEffect(t, findEffect(t, r, "Dynamic"), true)
	wantEffect(t, findEffect(t, r, "Reassigned"), true)
	wantEffect(t, findEffect(t, r, "Direct"), false, "console.write")
	wantEffect(t, r.Entry, false, "console.write")
}

func TestEffectsMutationAndMethods(t *testing.T) {
	r := inspectFixture(t, `pkg main
import (collections/list, collections/set, random)
rec Job { xs: List }
Job::Update(self) {
    self.xs[0] = 2
    list.Append(self.xs, 3)
}
fun Main() {
    let job = Job { xs: [0] }
    job.Update()
}
fun Local() {
    let xs = []
    list.Append(xs, 1)
}
fun Scalar(x) { x += 1; ret x }
fun Draw() { let rng = random.New(2); ret random.IntN(rng, 100) }
fun SetChange() { let s = set.New(); set.Add(s, "a") }
`)
	for _, name := range []string{"Main", "Job::Update", "Local", "Draw", "SetChange"} {
		wantEffect(t, findEffect(t, r, name), false, "mutation")
	}
	wantEffect(t, findEffect(t, r, "Scalar"), false)
}

func TestEffectsExternalCategoriesAndStreams(t *testing.T) {
	r := inspectFixture(t, `pkg main
import (io/text, enc/json, os/cli, os/env, datetime, random, net/http)
fun Main() {
    Println(text.Load("unreadable"))
    let _ = text.TryCreate("not-created", "hello")
    let _ = http.TryGetJSON("https://invalid.example")
    let _ = env.Lookup("UNSET")
    let now = datetime.Now()
    let seed = random.SystemSeed()
    let args = cli.Args()
    let _ = text.ReadLine()
    let _ = json.Load("missing")
}
fun Scan() {
    for line := text.Lines("unreadable") { Println(line) }
}
fun Count() { let lines = text.StdinLines(); let counts = text.WordCounts(lines) }
fun Consume(stream) { for line := stream { let x = line } }
fun Loop(xs: List) { for x := xs { let a = x } }
`)
	wantEffect(t, r.Entry, false, "args.read", "clock.read", "console.write", "env.read", "fs.create", "fs.read", "net.https", "random.read", "stdin.read")
	wantEffect(t, findEffect(t, r, "Scan"), false, "console.write", "fs.read")
	wantEffect(t, findEffect(t, r, "Count"), false, "stdin.read")
	wantEffect(t, findEffect(t, r, "Consume"), true)
	wantEffect(t, findEffect(t, r, "Loop"), false)
}

func TestEffectsEveryNativeExportClassified(t *testing.T) {
	for name := range core {
		if _, ok := nativeEffect("core." + name); !ok {
			t.Errorf("unclassified core.%s", name)
		}
	}
	for _, path := range strings.Fields("net/http enc/json collections/dict collections/list collections/set io/text core/test core/result math regex random glob strconv datetime os/cli os/env") {
		mod := standardModule(path)
		for name := range mod.native {
			if _, ok := nativeEffect(mod.name + "." + name); !ok {
				t.Errorf("unclassified %s.%s", mod.name, name)
			}
		}
	}
	if got, ok := nativeEffect("list.Future"); ok || got&effectUnknown == 0 {
		t.Fatal("new exports must default to unknown")
	}
}

func TestEffectsInvalidHasNoPartialReport(t *testing.T) {
	file := source(t, t.TempDir(), "main.nutria", "pkg main\nfun Main() { missing() }")
	r, c := InspectEffects(file)
	if len(c.Diagnostics) == 0 || !reflect.DeepEqual(r, EffectReport{}) {
		t.Fatalf("report=%+v diagnostics=%v", r, c.Diagnostics)
	}
}

func BenchmarkEffectInspection(b *testing.B) {
	for _, count := range []int{20, 200, 1000} {
		b.Run(fmt.Sprintf("%d-functions", count), func(b *testing.B) {
			var src strings.Builder
			src.WriteString("pkg main\nfun Main() { F0(1) }\n")
			for i := 0; i < count; i++ {
				if i+1 == count {
					fmt.Fprintf(&src, "fun F%d(x) { Println(x) }\n", i)
				} else {
					fmt.Fprintf(&src, "fun F%d(x) { F%d(x + 1) }\n", i, i+1)
				}
			}
			path := filepath.Join(b.TempDir(), "main.nutria")
			if err := os.WriteFile(path, []byte(src.String()), 0600); err != nil {
				b.Fatal(err)
			}
			b.Run("check", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if r := Check(path, nil); len(r.Diagnostics) > 0 {
						b.Fatal(r.Diagnostics)
					}
				}
			})
			b.Run("inspect", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if _, r := InspectEffects(path); len(r.Diagnostics) > 0 {
						b.Fatal(r.Diagnostics)
					}
				}
			})
		})
	}
}
