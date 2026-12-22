package compiler

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

const hostTestSource = `pkg main
import host/catalog
fun Main() {
	match catalog.Read("tea") {
		ok(item) { Println(item.labels[0]) }
		err(code, _) { Println(code) }
	}
}
`

func hostTestOptions(call func(context.Context, []any) HostResult) EmbeddedOptions {
	return EmbeddedOptions{
		Source: hostTestSource,
		HostModules: []HostModule{{
			Path:      "host/catalog",
			Records:   []HostRecord{{Name: "Item", Fields: []HostField{{Name: "labels", Type: "List<String>"}}}},
			Functions: []HostFunction{{Name: "Read", Params: []string{"String"}, Result: "Item", Effects: []string{"catalog.read"}, Call: call}},
		}},
		HostGrants: map[string]HostGrant{"host/catalog.Read": func(_ context.Context, args []any) bool { return args[0] == "tea" }},
	}
}

func TestHostPreflightDoesNotInvokeGo(t *testing.T) {
	ctx := context.Background()
	opts := hostTestOptions(func(context.Context, []any) HostResult {
		t.Fatal("executed callback during preflight")
		return HostResult{}
	})
	opts.HostGrants["host/catalog.Read"] = func(context.Context, []any) bool { t.Fatal("executed grant during preflight"); return false }
	signatures, err := CheckEmbeddedHost(ctx, opts)
	if err != nil || len(signatures) != 1 || signatures[0].Effects[0] != "catalog.read" {
		t.Fatalf("%+v %v", signatures, err)
	}
	for _, input := range []string{
		strings.Replace(hostTestSource, `Read("tea")`, `Read(12)`, 1),
		strings.Replace(hostTestSource, `Read("tea")`, `Read()`, 1),
		strings.Replace(hostTestSource, `Read("tea")`, `Read("tea", 12)`, 1),
		strings.Replace(hostTestSource, `Read("tea")`, `NoSuchFunction("tea")`, 1),
		strings.Replace(hostTestSource, `import host/catalog`, `import host/missing`, 1),
	} {
		opts.Source = input
		if _, err = CheckEmbeddedHost(ctx, opts); err == nil {
			t.Fatal("accepted invalid preflight")
		}
		if err = RunEmbedded(ctx, opts); err == nil {
			t.Fatal("accepted invalid source")
		}
	}
}

func TestHostGrantAndPayloadBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, arg       string
		grant           bool
		output, message string
		result          HostResult
		calls           int
	}{
		{"registered but no grant", "tea", false, "", "host grant denied", HostResult{}, 0},
		{"scope mismatch", "coffee", true, "", "host grant denied", HostResult{}, 0},
		{"valid", "tea", true, "bulk\n", "", HostResult{Value: map[string]any{"labels": []any{"bulk"}}}, 1},
		{"recoverable", "tea", true, "out_of_stock\n", "", HostResult{Code: "out_of_stock"}, 1},
		{"unexpected field", "tea", true, "", "incompatible or oversized", HostResult{Value: map[string]any{"labels": []any{"bulk"}, "hidden": "not exposed"}}, 1},
		{"wrong nested type", "tea", true, "", "incompatible or oversized", HostResult{Value: map[string]any{"labels": []any{int64(1)}}}, 1},
		{"oversized", "tea", true, "", "incompatible or oversized", HostResult{Value: map[string]any{"labels": []any{strings.Repeat("x", 65537)}}}, 1},
		{"opaque Go object", "tea", true, "", "incompatible or oversized", HostResult{Value: &bytes.Buffer{}}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			opts := hostTestOptions(func(context.Context, []any) HostResult { calls++; return tc.result })
			opts.Source = strings.Replace(opts.Source, "tea", tc.arg, 1)
			if !tc.grant {
				opts.HostGrants = nil
			}
			var out bytes.Buffer
			opts.Stdout = &out
			err := RunEmbedded(context.Background(), opts)
			if tc.message == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.message == "host grant denied" {
				var d *token.Diagnostic
				if !errors.As(err, &d) || d.Code != token.EmbeddedDenied {
					t.Fatalf("diagnostic: %v", err)
				}
			}
			if out.String() != tc.output || calls != tc.calls {
				t.Fatalf("out %q, calls %d", out.String(), calls)
			}
		})
	}
}

func TestHostIndependentArgumentCopiesAndCallLimit(t *testing.T) {
	const src = `pkg main
import host/catalog
fun Main() {
	let labels = ["original"]
	let _ = catalog.Read(labels)
	Println(labels[0])
	let _ = catalog.Read(labels)
}
`
	calls := 0
	opts := hostTestOptions(func(_ context.Context, args []any) HostResult {
		calls++
		items := args[0].([]any)
		if items[0] != "original" {
			t.Fatalf("grant changed callback arguments: %v", items)
		}
		items[0] = "changed by callback"
		return HostResult{Value: map[string]any{"labels": []any{"ok"}}}
	})
	opts.Source = src
	opts.HostModules[0].Functions[0].Params = []string{"List<String>"}
	opts.HostGrants["host/catalog.Read"] = func(_ context.Context, args []any) bool {
		args[0].([]any)[0] = "changed by grant"
		return true
	}
	var out bytes.Buffer
	opts.Stdout = &out
	opts.HostCallLimit = 1
	err := RunEmbedded(context.Background(), opts)
	if err == nil || !strings.Contains(err.Error(), "host call limit") || calls != 1 || out.String() != "original\n" {
		t.Fatalf("error %v, calls %d, stdout %q", err, calls, out.String())
	}
}

func TestHostCancellationAndRunIsolation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	opts := hostTestOptions(func(ctx context.Context, _ []any) HostResult {
		cancel()
		if ctx.Err() != context.Canceled {
			t.Fatal("lost cancellation")
		}
		return HostResult{Code: "unavailable"}
	})
	if err := RunEmbedded(ctx, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	var wg sync.WaitGroup
	for _, allowed := range []bool{true, false} {
		allowed := allowed
		wg.Add(1)
		go func() {
			defer wg.Done()
			calls := 0
			opts := hostTestOptions(func(context.Context, []any) HostResult { calls++; return HostResult{Code: "unavailable"} })
			if !allowed {
				opts.HostGrants = nil
			}
			err := RunEmbedded(context.Background(), opts)
			if allowed && (err != nil || calls != 1) || !allowed && (err == nil || calls != 0) {
				t.Errorf("allowed=%t error=%v calls=%d", allowed, err, calls)
			}
		}()
	}
	wg.Wait()
}

func TestHostRejectsInvalidRegistration(t *testing.T) {
	for _, change := range []func(*EmbeddedOptions){
		func(o *EmbeddedOptions) { o.HostModules[0].Path = "math" },
		func(o *EmbeddedOptions) { o.HostModules[0].Path = "host/if" },
		func(o *EmbeddedOptions) { o.HostModules[0].Records[0].Fields[0].Name = "ret" },
		func(o *EmbeddedOptions) { o.HostModules = append(o.HostModules, o.HostModules[0]) },
		func(o *EmbeddedOptions) { o.HostModules[0].Records[0].Fields[0].Type = "List<Item>" },
		func(o *EmbeddedOptions) {
			o.HostGrants["host/catalog.Reserve"] = func(context.Context, []any) bool { return true }
		},
		func(o *EmbeddedOptions) { o.HostCallLimit = 129 },
		func(o *EmbeddedOptions) { o.HostModules[0].Records[0].Name = "Result" },
	} {
		o := hostTestOptions(func(context.Context, []any) HostResult { t.Fatal("ran invalid registration"); return HostResult{} })
		change(&o)
		if err := RunEmbedded(context.Background(), o); err == nil {
			t.Fatal("invalid host config accepted")
		}
	}
}

// A panic in trusted provider code must not crash the embedding application
// or disclose provider data through a guest-visible diagnostic.
func TestHostProviderPanicStopsRun(t *testing.T) {
	for _, phase := range []string{"grant", "callback"} {
		t.Run(phase, func(t *testing.T) {
			calls := 0
			opts := hostTestOptions(func(context.Context, []any) HostResult {
				calls++
				panic("private provider detail")
			})
			if phase == "grant" {
				opts.HostGrants["host/catalog.Read"] = func(context.Context, []any) bool {
					panic("private grant detail")
				}
			}
			err := RunEmbedded(context.Background(), opts)
			var diagnostic *token.Diagnostic
			if !errors.As(err, &diagnostic) || diagnostic.Code != token.EmbeddedRuntime ||
				!strings.Contains(err.Error(), "host "+phase+" panicked") || strings.Contains(err.Error(), "private") {
				t.Fatalf("unexpected diagnostic: %v", err)
			}
			if phase == "grant" && calls != 0 || phase == "callback" && calls != 1 {
				t.Fatalf("unexpected callback count %d", calls)
			}
		})
	}
}

func TestHostCumulativeOutputBudget(t *testing.T) {
	calls := 0
	opts := hostTestOptions(func(context.Context, []any) HostResult {
		calls++
		return HostResult{Value: strings.Repeat("x", 32768)}
	})
	opts.HostModules[0].Functions[0].Result = "String"
	opts.Source = `pkg main
import host/catalog
fun Main() {
    let _ = catalog.Read("tea")
    let _ = catalog.Read("tea")
    Println("two fit")
    let _ = catalog.Read("tea")
    Println("unreachable")
}
`
	var out bytes.Buffer
	opts.Stdout = &out
	err := RunEmbedded(context.Background(), opts)
	if err == nil || !strings.Contains(err.Error(), "oversized host result") || calls != 3 || out.String() != "two fit\n" {
		t.Fatalf("err=%v calls=%d output=%q", err, calls, out.String())
	}
	// A new run receives a fresh independent output budget.
	calls = 0
	out.Reset()
	if err := RunEmbedded(context.Background(), opts); err == nil || calls != 3 || out.String() != "two fit\n" {
		t.Fatalf("budget leaked across runs: %v, %d, %q", err, calls, out.String())
	}
}

func TestHostOutputCopyAndDynamicInputValidation(t *testing.T) {
	labels := []any{"original"}
	calls, grants := 0, 0
	opts := hostTestOptions(func(context.Context, []any) HostResult {
		calls++
		return HostResult{Value: map[string]any{"labels": labels}}
	})
	opts.HostGrants["host/catalog.Read"] = func(context.Context, []any) bool { grants++; return true }
	opts.Source = `pkg main
import host/catalog
fun Main() {
    match catalog.Read("tea") {
        ok(item) {
            let local = item.labels
            local[0] = "guest change"
        }
        err(code, _) { Println(code) }
    }
    let dynamic = 12
    let _ = catalog.Read(dynamic)
}
`
	err := RunEmbedded(context.Background(), opts)
	if err == nil || !strings.Contains(err.Error(), "incompatible or oversized host argument") || calls != 1 || grants != 1 || labels[0] != "original" {
		t.Fatalf("err=%v calls=%d grants=%d labels=%v", err, calls, grants, labels)
	}
}

func TestHostCancellationDuringGrant(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := hostTestOptions(func(context.Context, []any) HostResult {
		t.Fatal("invoked callback after canceled grant")
		return HostResult{}
	})
	opts.HostGrants["host/catalog.Read"] = func(context.Context, []any) bool {
		cancel()
		return true
	}
	if err := RunEmbedded(ctx, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestHostPreflightLiteralAndMemberProofs(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
	}{
		{"missing export as value", `let fn = catalog.Missing`, "does not export Missing"},
		{"missing export in list", `let values = [catalog.Missing]`, "does not export Missing"},
		{"record name is not a function value", `let fn = catalog.Item`, "does not export Item"},
		{"valid export as value", `let fn = catalog.Read`, ""},
		{"local lookalike", `let _ = catalog.Read(Item { labels: ["tea"] })`, "argument 1 expects Item"},
		{"wrong other host record", `let _ = catalog.Read(catalog.Other { labels: ["tea"] })`, "argument 1 expects Item"},
		{"wrong module same name", `let _ = catalog.Read(other.Item { labels: ["tea"] })`, "argument 1 expects Item"},
		{"wrong scalar field", `let item = catalog.Item { labels: 1 }`, "field labels expects List<String>"},
		{"wrong list element", `let _ = catalog.Read(catalog.Item { labels: [1] })`, "field labels expects List<String>"},
		{"wrong nested record", `let box = catalog.Box { items: [catalog.Other { labels: ["tea"] }] }`, "field items expects List<Item>"},
		{"wrong nested list element", `let box = catalog.Box { items: [catalog.Item { labels: [1] }] }`, "field labels expects List<String>"},
		{"wrong spread base", `let item = catalog.Item { ...catalog.Other { labels: ["tea"] }, labels: ["tea"] }`, "record update"},
		{"wrong spread override", `let old = catalog.Item { labels: ["tea"] }
let item = catalog.Item { ...old, labels: [1] }`, "field labels expects List<String>"},
		{"valid nested fields", `let box = catalog.Box { items: [catalog.Item { labels: ["tea"] }] }`, ""},
		{"valid record argument", `let _ = catalog.Read(catalog.Item { labels: ["tea"] })`, ""},
		{"dynamic field left to runtime", `let x = "tea"
let item = catalog.Item { labels: [x] }`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := hostTestOptions(func(context.Context, []any) HostResult {
				t.Fatal("preflight invoked a callback")
				return HostResult{}
			})
			opts.HostGrants["host/catalog.Read"] = func(context.Context, []any) bool {
				t.Fatal("preflight invoked a grant")
				return false
			}
			opts.HostModules[0].Records = append(opts.HostModules[0].Records,
				HostRecord{Name: "Other", Fields: []HostField{{Name: "labels", Type: "List<String>"}}},
				HostRecord{Name: "Box", Fields: []HostField{{Name: "items", Type: "List<Item>"}}})
			opts.HostModules[0].Functions[0].Params = []string{"Item"}
			opts.HostModules = append(opts.HostModules, HostModule{
				Path: "host/other", Records: []HostRecord{{Name: "Item", Fields: []HostField{{Name: "labels", Type: "List<String>"}}}},
				Functions: []HostFunction{{Name: "Read", Result: "Item", Effects: []string{"other.read"}, Call: func(context.Context, []any) HostResult {
					t.Fatal("preflight invoked other callback")
					return HostResult{}
				}}},
			})
			opts.Source = `pkg main
import (host/catalog, host/other)
rec Item { labels: List }
fun Main() {
` + tc.body + "\n}\n"
			_, err := CheckEmbeddedHost(context.Background(), opts)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

// Preflight only rejects proven mismatches, never predicts dynamic values.
// A nested value changed through a shared list must still be checked at the
// boundary before the grant predicate or provider receives it.
func TestHostRecordArgumentStillValidatedAtRuntime(t *testing.T) {
	for _, valid := range []bool{true, false} {
		calls, grants := 0, 0
		opts := hostTestOptions(func(_ context.Context, args []any) HostResult {
			calls++
			if args[0].(map[string]any)["labels"].([]any)[0] != "tea" {
				t.Fatal("provider received an invalid nested argument")
			}
			return HostResult{Code: "not_found"}
		})
		opts.HostGrants["host/catalog.Read"] = func(context.Context, []any) bool { grants++; return true }
		opts.HostModules[0].Functions[0].Params = []string{"Item"}
		value := "123"
		if valid {
			value = `"tea"`
		}
		opts.Source = `pkg main
import host/catalog as cat
fun Main() {
    let value = ` + value + `
    let labels = ["tea"]
    let item = cat.Item { labels: labels }
    labels[0] = value
    let f = cat.Read
    let _ = f(item)
}
`
		if _, err := CheckEmbeddedHost(context.Background(), opts); err != nil || grants != 0 || calls != 0 {
			t.Fatalf("preflight failed or invoked provider: %v, %d, %d", err, grants, calls)
		}
		err := RunEmbedded(context.Background(), opts)
		if valid && (err != nil || calls != 1 || grants != 1) || !valid && (err == nil || !strings.Contains(err.Error(), "incompatible or oversized host argument") || calls != 0 || grants != 0) {
			t.Fatalf("valid=%t err=%v grants=%d calls=%d", valid, err, grants, calls)
		}
	}
}
