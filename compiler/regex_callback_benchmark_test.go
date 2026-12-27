//go:build !nutria_experimental_typed_loop || nutria_experimental_parallel

package compiler

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

const smsPattern = `(?i)\b(free|win|winner|claim|prize|cash|urgent|txt|offer)\b`
const smsCorpusHash = "ec071a543cbf3557b09ddd7724127409b50934f790028a830d9a8a0c189f4a3f"
const smsResultHash = "77377e27d8ebc186f702acea86480022dd5988868adf4bc5e42169ef31735c26"

var smsProbeSink any

func BenchmarkCompiledRegexCallbacks(b *testing.B) {
	path := os.Getenv("NUTRIA_SMS_JSON")
	if path == "" {
		b.Skip("set NUTRIA_SMS_JSON to the pinned SMS projection")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != smsCorpusHash {
		b.Fatal("SMS fixture hash mismatch")
	}
	var messages []string
	if err = json.Unmarshal(data, &messages); err != nil {
		b.Fatal(err)
	}
	if len(messages) != 5574 {
		b.Fatal(len(messages))
	}
	xs := &list{boxed: make([]any, len(messages))}
	for i, s := range messages {
		xs.boxed[i] = s
	}
	pattern := smsPattern
	if mode := os.Getenv("NUTRIA_SMS_PATTERN"); mode == "all" {
		pattern = "^"
	} else if mode == "none" {
		pattern = "a^"
	} else if mode != "" {
		b.Fatal("unknown SMS pattern mode")
	}
	re := regexp.MustCompile(pattern)
	work, why, _ := inspectRegex(pattern)
	if why != "" {
		b.Fatal(why)
	}
	rx := &regexPattern{compiled: re, work: work, sourceBytes: len(pattern)}
	expected := make([]string, 0)
	for _, s := range messages {
		if re.MatchString(s) {
			expected = append(expected, s)
		}
	}
	if pattern == smsPattern {
		var out bytes.Buffer
		enc := json.NewEncoder(&out)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(expected); err != nil {
			b.Fatal(err)
		}
		if len(expected) != 558 || fmt.Sprintf("%x", sha256.Sum256(bytes.TrimSuffix(out.Bytes(), []byte("\n")))) != smsResultHash {
			b.Fatal("original ordered result differs")
		}
	}
	program := `pkg main
import (regex, collections/list)
fun Main() {}
fun Work(xs, rx) {
   let cb = fun(s) { return regex.Match(rx, s) }
   return list.Filter(xs, cb)
}
fun Always(s) { return true }
fun Cheap() { let f = fun(s) { return true }; return f("x") }
`
	dir := b.TempDir()
	path = filepath.Join(dir, "main.nutria")
	if err := os.WriteFile(path, []byte(program), 0600); err != nil {
		b.Fatal(err)
	}
	m := &machine{}
	pkg, at := m.preparePackage(path, io.Discard, false)
	m.parallelProofs()
	parent := frame{fn: pkg.funcs["Work"]}
	parent.bindArgs([]any{xs, rx})
	var cb, cheap *function
	for e := range m.closures {
		if e.Lambda.Body[0].Value.Kind == "true" {
			cheap = m.closeFunction(&parent, e)
		} else {
			cb = m.closeFunction(&parent, e)
		}
	}
	if cb == nil || cheap == nil {
		b.Fatal("missing closure")
	}
	base := transformList(true, false)
	parallel := transformList(true, true)
	args := []any{xs, cb}
	m.steps = 0
	want := base(m, at, args).(*list)
	steps := m.steps
	if len(want.boxed) != len(expected) {
		b.Fatal(want.length())
	}
	for i, s := range expected {
		if want.boxed[i] != s {
			b.Fatal(i)
		}
	}
	b.Run("engine", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for j := 0; j < b.N; j++ {
			n := 0
			for _, s := range messages {
				if re.MatchString(s) {
					n++
				}
			}
			smsProbeSink = n
		}
	})
	match := regexSearch("regex.Match", false)
	nativeArgs := []any{rx, nil}
	b.Run("native", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for j := 0; j < b.N; j++ {
			m.steps = 0
			n := 0
			for _, s := range xs.boxed {
				nativeArgs[1] = s
				if match(m, at, nativeArgs).(bool) {
					n++
				}
			}
			smsProbeSink = n
		}
	})
	for _, control := range []struct {
		name string
		fn   *function
	}{{"namedCallbackOnly", pkg.funcs["Always"]}, {"closureCallbackOnly", cheap}} {
		b.Run(control.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for j := 0; j < b.N; j++ {
				m.steps = 0
				n := 0
				for _, s := range xs.boxed {
					if m.transformItem(at, control.fn, s, true, false).(bool) {
						n++
					}
				}
				smsProbeSink = n
			}
		})
	}
	for _, workers := range []int{0, 1, 2, 4, 8} {
		b.Run(fmt.Sprintf("filter/%d", workers), func(b *testing.B) {
			selected := base
			if workers != 0 {
				selected = parallel
			}
			m.parallelWorkers = workers
			m.steps, m.parallelRuns, m.parallelReplays = 0, 0, 0
			got := selected(m, at, args).(*list)
			if !sameListResult(got, want) || m.steps != steps || m.parallelReplays != 0 {
				b.Fatalf("mismatch steps %d/%d replays %d", m.steps, steps, m.parallelReplays)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for j := 0; j < b.N; j++ {
				m.steps = 0
				smsProbeSink = selected(m, at, args)
			}
			b.StopTimer()
			b.ReportMetric(float64(steps), "steps/op")
			b.ReportMetric(float64(m.parallelRuns)/float64(b.N+1), "workerRuns/op")
			if m.parallelReplays != 0 {
				b.Fatal("replay")
			}
		})
	}
}
