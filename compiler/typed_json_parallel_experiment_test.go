//go:build nutria_experimental_typed_json && (!nutria_experimental_typed_loop || nutria_experimental_parallel)

package compiler

import (
	"bytes"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

const typedJSONParallelSource = `pkg main
import (enc/json, core/result, collections/list)
fun Main() {}
fun Valid(s: String) Bool {
    return result.Ok(json.TryParse(s))
}
fun ErrorCode(s: String) String {
    let r = json.TryParse(s)
    if result.Ok(r) { return "ok" }
    return result.Details(r)["errors"][0]["code"]
}
fun Strict(s: String) Bool {
    let _ = json.Parse(s)
    return true
}
fun Noisy(s: String) Bool {
    let _ = json.TryParse(s)
    Println(s)
    return true
}
`

func TestTypedJSONParallelFallback(t *testing.T) {
	for _, tc := range []struct {
		name   string
		filter bool
	}{
		{"Valid", true}, {"ErrorCode", false}, {"Strict", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, pkg, at := parallelMachine(t, typedJSONParallelSource)
			xs := &list{boxed: []any{"1", "invalid", "null"}}
			original := append([]any(nil), xs.boxed...)
			args := []any{xs, pkg.funcs[tc.name]}
			m.steps = 0
			want, werr := attemptTransform(m, at, args, tc.filter, false)
			steps := m.steps
			for _, workers := range []int{-1, 1, 4} {
				m.steps, m.parallelWorkers, m.parallelRuns, m.parallelReplays = 0, workers, 0, 0
				got, err := attemptTransform(m, at, args, tc.filter, true)
				if !sameListResult(want, got) || !reflect.DeepEqual(werr, err) || m.steps != steps || m.parallelWorker || xs.mapping != 0 || !reflect.DeepEqual(xs.boxed, original) {
					t.Fatalf("workers=%d got=%v err=%v want=%v err=%v steps=%d/%d", workers, got, err, want, werr, m.steps, steps)
				}
				if workers > 0 && runtime.GOOS != "js" && runtime.GOOS != "wasip1" && (m.parallelRuns != 1 || m.parallelReplays != 1) {
					t.Fatalf("workers=%d expected one guarded replay, runs=%d replays=%d", workers, m.parallelRuns, m.parallelReplays)
				}
			}
		})
	}
}

func TestTypedJSONParallelReplayKeepsOtherGuards(t *testing.T) {
	m, pkg, at := parallelMachine(t, typedJSONParallelSource)
	var out bytes.Buffer
	m.out = &out
	fn := pkg.funcs["Noisy"]
	m.parallelProofs().pure[fn.decl.Name.At] = true // Deliberately corrupt static proof.
	for _, workers := range []int{-1, 4} {
		m.steps, m.parallelWorkers = 0, workers
		got, err := attemptTransform(m, at, []any{&list{boxed: []any{"1", "2"}}, fn}, true, true)
		if got != nil || err == nil || !strings.Contains(err.Error(), "worker isolation") || out.Len() != 0 || m.parallelWorker {
			t.Fatalf("workers=%d got=%v err=%v out=%q", workers, got, err, out.String())
		}
	}
}

func TestTypedJSONParallelFallbackBudget(t *testing.T) {
	m, pkg, at := parallelMachine(t, typedJSONParallelSource)
	xs := &list{boxed: []any{"1", "invalid", "null"}}
	args := []any{xs, pkg.funcs["Valid"]}
	_, err := attemptTransform(m, at, args, true, false)
	if err != nil {
		t.Fatal(err)
	}
	cost := m.steps
	for _, budget := range []int{cost, cost - 1} {
		m.steps = 0
		m.stepBudgetDelta = budget - DefaultRunSteps
		want, werr := attemptTransform(m, at, args, true, false)
		steps := m.steps
		for _, workers := range []int{-1, 4} {
			m.steps, m.parallelWorkers = 0, workers
			got, err := attemptTransform(m, at, args, true, true)
			if !sameListResult(want, got) || !reflect.DeepEqual(werr, err) || steps != m.steps || m.parallelWorker || xs.mapping != 0 {
				t.Fatalf("limit=%d workers=%d got=%v err=%v want=%v err=%v steps=%d/%d", budget, workers, got, err, want, werr, m.steps, steps)
			}
		}
	}
}

func TestTypedJSONDecodeParallelFallback(t *testing.T) {
	m, pkg, at := parallelMachine(t, typedFindingSource+`
fun Main() {}
fun IsFinding(s: String) Bool {
    let parsed = wire.TryParse(s)
    if !result.Ok(parsed) { return false }
    return result.Ok(wire.TryDecode(result.Value(parsed), Finding))
}
`)
	xs := &list{boxed: []any{goodFinding, `{"title":"bad"}`, "no", goodFinding}}
	args := []any{xs, pkg.funcs["IsFinding"]}
	want, err := attemptTransform(m, at, args, true, false)
	if err != nil || want.length() != 2 {
		t.Fatalf("serial got %v %v", want, err)
	}
	steps := m.steps
	for _, workers := range []int{-1, 1, 4} {
		m.steps, m.parallelWorkers, m.parallelRuns, m.parallelReplays = 0, workers, 0, 0
		got, err := attemptTransform(m, at, args, true, true)
		if !sameListResult(want, got) || err != nil || m.steps != steps || m.parallelWorker {
			t.Fatalf("workers %d got %v err %v steps %d/%d", workers, got, err, m.steps, steps)
		}
	}
}

func TestTypedJSONEncodeParallelFallback(t *testing.T) {
	m, pkg, at := parallelMachine(t, `pkg main
import (enc/json, core/result)
fun Encode(s: String) String { return json.Encode(s,String) }
fun IsInt(x) Bool { return result.Ok(json.TryEncode(x,Int)) }
fun Main() {}
`)
	for _, tc := range []struct {
		name   string
		xs     *list
		filter bool
	}{
		{"Encode", &list{boxed: []any{"a", "b", "🙂"}}, false},
		{"IsInt", &list{boxed: []any{int64(1), "bad", int64(2)}}, true},
	} {
		m.steps = 0
		args := []any{tc.xs, pkg.funcs[tc.name]}
		want, err := attemptTransform(m, at, args, tc.filter, false)
		if err != nil {
			t.Fatal(err)
		}
		steps := m.steps
		for _, workers := range []int{-1, 1, 4} {
			m.steps, m.parallelWorkers, m.parallelRuns, m.parallelReplays = 0, workers, 0, 0
			got, err := attemptTransform(m, at, args, tc.filter, true)
			if err != nil || !sameListResult(want, got) || m.steps != steps || m.parallelWorker {
				t.Fatalf("%s workers=%d got=%v err=%v step=%d/%d", tc.name, workers, got, err, m.steps, steps)
			}
		}
	}
}
