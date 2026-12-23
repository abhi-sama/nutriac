//go:build !nutria_experimental_typed_loop || nutria_experimental_parallel

package compiler

import (
	"fmt"
	"os"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestRealWorldParallelExperiment(t *testing.T) {
	if os.Getenv("NUTRIA_REAL_BENCH") != "1" {
		t.Skip("set NUTRIA_REAL_BENCH=1 for the pinned workload benchmark")
	}
	old := runtime.GOMAXPROCS(4)
	defer runtime.GOMAXPROCS(old)
	m, pkg, at := parallelMachine(t, strings.Replace(parallelFixture, "io/text)", "io/text, regex)", 1)+`
fun LogMatch(s: String) Bool {
    let p = regex.Compile("status=40[13] ")
    ret regex.Match(p, s)
}
fun ScanCaptured(xs: List) List {
    let p = regex.Compile("status=40[13] ")
    ret list.Filter(xs, fun(s) { ret regex.Match(p, s) })
}
fun ScanCapturedParallel(xs: List) List {
    let p = regex.Compile("status=40[13] ")
    ret list.ParallelFilter(xs, fun(s) { ret regex.Match(p, s) })
}
fun ScanOnce(xs: List) List {
    let p = regex.Compile("status=40[13] ")
    let out = []
    for s := xs {
        if regex.Match(p, s) {
            list.Append(out, s)
        }
    }
    ret out
}
`)
	logs := &list{items: make([]any, 100_000)}
	expected := make([]any, 0, 20_000)
	status := []int{200, 200, 200, 200, 401, 200, 404, 200, 403, 500}
	for i := range logs.items {
		row := fmt.Sprintf("2026-12-20T12:00:00Z status=%d id=%06d path=/api", status[i%10], i)
		logs.items[i] = row
		if status[i%10] == 401 || status[i%10] == 403 {
			expected = append(expected, row)
		}
	}
	even := &list{items: make([]any, 2048)}
	skew := &list{items: make([]any, 2048)}
	for i := range even.items {
		even.items[i] = int64(128)
		if i >= 1536 {
			skew.items[i] = int64(512)
		} else {
			skew.items[i] = int64(0)
		}
	}
	m.parallelWorkers = 4
	m.parallelProofs()
	run := func(label string, limit int, fn func() *list, want []any, wantSteps int, n int) int {
		m.steps, m.parallelRuns, m.parallelReplays, m.parallelDiscardedSteps = 0, 0, 0, 0
		m.stepBudgetDelta = limit - DefaultRunSteps
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		got := fn()
		elapsed := time.Since(start)
		runtime.ReadMemStats(&after)
		if want != nil && !reflect.DeepEqual(got.items, want) {
			t.Fatalf("%s wrong output", label)
		}
		if strings.Contains(label, "_4") && (m.parallelRuns != 1 || m.parallelReplays != 0) {
			t.Fatalf("%s did not complete speculatively: runs=%d replays=%d", label, m.parallelRuns, m.parallelReplays)
		}
		if wantSteps > 0 && m.steps != wantSteps {
			t.Fatalf("%s steps %d != %d", label, m.steps, wantSteps)
		}
		fmt.Printf("RESULT %s sample=%d ms=%.3f bytes=%d allocs=%d steps=%d replay=%d discarded=%d count=%d\n", label, n, float64(elapsed)/float64(time.Millisecond), after.TotalAlloc-before.TotalAlloc, after.Mallocs-before.Mallocs, m.steps, m.parallelReplays, m.parallelDiscardedSteps, len(got.items))
		return m.steps
	}
	mode := os.Getenv("REAL_BENCH_MODE")
	only := func(label string) bool { return mode == "" || mode == label }
	filter := func(par bool) func() *list {
		return func() *list { return transformList(true, par)(m, at, []any{logs, pkg.funcs["LogMatch"]}).(*list) }
	}
	scanOnce := func() *list { return m.call(pkg.funcs["ScanOnce"], at, []any{logs}).(*list) }
	if mode == "" || mode == "log_compile_each_seq" || mode == "log_compile_each_4" || mode == "log_compile_once_loop" || mode == "log_capture_seq" || mode == "log_capture_4" {
		for i := -1; i < 7; i++ {
			labels := []string{"log_compile_each_seq", "log_compile_each_4", "log_compile_once_loop", "log_capture_seq", "log_capture_4"}
			if i%2 != 0 {
				sort.Sort(sort.Reverse(sort.StringSlice(labels)))
			}
			for _, label := range labels {
				if !only(label) {
					continue
				}
				f := scanOnce
				if label == "log_compile_each_seq" {
					f = filter(false)
				} else if label == "log_compile_each_4" {
					f = filter(true)
				} else if label == "log_capture_seq" {
					f = func() *list { return m.call(pkg.funcs["ScanCaptured"], at, []any{logs}).(*list) }
				} else if label == "log_capture_4" {
					f = func() *list { return m.call(pkg.funcs["ScanCapturedParallel"], at, []any{logs}).(*list) }
				}
				steps := 4200000
				if label == "log_compile_once_loop" {
					steps = 2240026
				} else if strings.HasPrefix(label, "log_capture_") {
					steps = 2200027
				}
				run(label, MaxRunSteps, f, expected, steps, i)
			}
		}
	}
	for _, data := range []struct {
		name string
		xs   *list
	}{{"even", even}, {"skew", skew}} {
		if mode != "" && !strings.HasPrefix(mode, data.name+"_") {
			continue
		}
		args := []any{data.xs, pkg.funcs["Uneven"]}
		want := make([]any, len(data.xs.items))
		for i, x := range data.xs.items {
			n := x.(int64)
			want[i] = n * (n - 1) / 2
		}
		f := func(par bool) func() *list {
			return func() *list { return transformList(false, par)(m, at, args).(*list) }
		}
		steps := 1069056
		if only(data.name + "_seq") {
			run(data.name+"_seq", MaxRunSteps, f(false), want, steps, -1)
		}
		if only(data.name + "_4_roomy") {
			run(data.name+"_4_roomy", MaxRunSteps, f(true), want, steps, -1)
		}
		if only(data.name + "_4_tight") {
			run(data.name+"_4_tight", steps, f(true), want, steps, -1)
		}
		for i := 0; i < 7; i++ {
			if only(data.name + "_seq") {
				run(data.name+"_seq", MaxRunSteps, f(false), want, steps, i)
			}
			if only(data.name + "_4_roomy") {
				run(data.name+"_4_roomy", MaxRunSteps, f(true), want, steps, i)
			}
			if only(data.name + "_4_tight") {
				run(data.name+"_4_tight", steps, f(true), want, steps, i)
			}
		}
	}
}
