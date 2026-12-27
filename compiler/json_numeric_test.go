package compiler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

// Compare against the unchanged streaming token reader, including panics,
// recoverable input errors, and the logical steps before any failure.
func referenceJSONDecode(m *machine, at token.Pos, data []byte) any {
	if len(data) > sourceLimit {
		m.fail(at, "JSON input exceeds size limit")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value := m.jsonRead(at, dec, 0)
	if _, err := dec.Token(); err != io.EOF {
		failInput("invalid_json", "unexpected content after the JSON value")
	}
	return value
}

func captureJSON91(fn func() any) (v, failure any) {
	defer func() { failure = recover() }()
	return fn(), nil
}

// DeepEqual treats +0.0 and -0.0 as equal, so compare Float bits separately.
func equalJSON91(a, b any) bool {
	switch x := a.(type) {
	case float64:
		y, ok := b.(float64)
		return ok && math.Float64bits(x) == math.Float64bits(y)
	case *list:
		y, ok := b.(*list)
		if !ok || x.length() != y.length() {
			return false
		}
		for i := 0; i < x.length(); i++ {
			if !equalJSON91(x.item(i), y.item(i)) {
				return false
			}
		}
		return true
	case *ordered:
		y, ok := b.(*ordered)
		if !ok || !reflect.DeepEqual(x.keys, y.keys) {
			return false
		}
		for _, key := range x.keys {
			if !equalJSON91(x.items[key], y.items[key]) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(a, b)
	}
}

func assertJSON91Parity(t *testing.T, data []byte, remaining int) {
	t.Helper()
	at := token.Pos{File: "fixture.nutria", Line: 2, Column: 5}
	old, next := machine{stepBudgetDelta: remaining - DefaultRunSteps}, machine{stepBudgetDelta: remaining - DefaultRunSteps}
	want, wantErr := captureJSON91(func() any { return referenceJSONDecode(&old, at, data) })
	got, gotErr := captureJSON91(func() any { return next.decodeJSON(at, data) })
	if !equalJSON91(want, got) || !reflect.DeepEqual(wantErr, gotErr) || old.steps != next.steps {
		t.Fatalf("data %.160q budget %d: want (%#v, %#v, %d) got (%#v, %#v, %d)", data, remaining, want, wantErr, old.steps, got, gotErr, next.steps)
	}
}

func TestJSONNumericFastPathDifferential(t *testing.T) {
	long := strings.Repeat("12345,", 30)
	cases := []string{
		"[]", "[    ]", "[1,2]", "[" + long + "1]",
		" \t\r\n[" + long + "-9223372036854775808, 9223372036854775807,-0,-0.0,0.0,1e0,1E+0,2.5,5e-324,1e308,1e-9999]\r\n",
		"[" + long + "9223372036854775808]", "[" + long + "-9223372036854775809]",
		"[" + long + "1e9999]", "[9223372036854775808," + long + "1]",
		"[" + long + "1e+]", "[" + long + "01]", "[" + long + "-01]", "[" + long + "1.]",
		"[" + long + ".1]", "[" + long + "+1]", "[" + long + "1 2]", "[" + long + "]",
		" [" + long + "1]", "[" + long + "1]\u00a0",
		"[" + long + "1] null", "[" + long + "1] []", "[" + long + "1]\x00",
		"[" + long + "null]", "[" + long + "\"2\"]", "[" + long + "[1,2]]",
		"[" + long + `{"p":1,"p":2}]`, `{"price":[` + long + "1]}",
		"[" + strings.Repeat("9", 900) + "]", "[1," + strings.Repeat(" ", sourceLimit) + "2]",
	}
	for _, data := range cases {
		for _, remaining := range []int{0, 1, 2, 10, 30, 31, 32, 33, 50, 1000, DefaultRunSteps} {
			assertJSON91Parity(t, []byte(data), remaining)
		}
	}
	rng := rand.New(rand.NewSource(91))
	for i := 0; i < 300; i++ {
		values := make([]string, 4+rng.Intn(80))
		for j := range values {
			switch rng.Intn(4) {
			case 0:
				values[j] = fmt.Sprint(int64(rng.Uint64()))
			case 1:
				values[j] = fmt.Sprintf("%g", math.Float64frombits(rng.Uint64()))
				if !json.Valid([]byte(values[j])) {
					values[j] = "-0.0"
				}
			case 2:
				values[j] = fmt.Sprintf("%de%d", rng.Intn(100), rng.Intn(700)-350)
			default:
				values[j] = "0"
			}
		}
		data := []byte("[" + strings.Join(values, " ,\n") + "]")
		assertJSON91Parity(t, data, DefaultRunSteps)
		assertJSON91Parity(t, data, rng.Intn(len(values)+2))
	}
}

func TestJSONNumericFastPathResultAndOrder(t *testing.T) {
	m := machine{}
	data := []byte("[" + strings.Repeat("12345,", 40) + "-0.0, 9007199254740993]")
	got := m.decodeFlatJSONNumbers(token.Pos{}, data)
	if got == nil || len(got.boxed) != 42 || got.boxed[41] != int64(9007199254740993) || !math.Signbit(got.boxed[40].(float64)) || m.steps != 43 {
		t.Fatalf("fast path result or billed steps changed: %#v %d", got, m.steps)
	}
	other := m.decodeFlatJSONNumbers(token.Pos{}, data)
	got.boxed[0] = int64(9)
	if other.boxed[0] != int64(12345) {
		t.Fatal("different decoded arrays alias each other")
	}
}

func TestJSONNumericFastPathCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	at := token.Pos{}
	for _, data := range [][]byte{
		[]byte("[" + strings.Repeat("12345,", 1000) + "1]"),
		[]byte(strings.Repeat(" ", sourceLimit-3) + "[1]"),
		[]byte(strings.Repeat(" ", sourceLimit-4) + "null"),
	} {
		for _, remaining := range []int{0, 1, 2, DefaultRunSteps} {
			m := machine{stepBudgetDelta: remaining - DefaultRunSteps, embedded: &embeddedRun{ctx: ctx, done: ctx.Done()}}
			_, failure := captureJSON91(func() any { return m.decodeJSON(at, data) })
			if _, ok := failure.(embeddedCancellation); !ok || m.steps != 0 {
				t.Fatalf("wanted immediate cancellation before decoding, got %#v steps=%d", failure, m.steps)
			}
		}
		// Even an ineligible input must see cancellation before probing it.
		m := machine{embedded: &embeddedRun{ctx: ctx, done: ctx.Done()}}
		_, failure := captureJSON91(func() any { return m.decodeFlatJSONNumbers(at, data) })
		if _, ok := failure.(embeddedCancellation); !ok || m.steps != 0 {
			t.Fatalf("probe did not check cancellation before eligibility: %#v steps=%d", failure, m.steps)
		}
	}
}

func FuzzJSONNumericFastPathDifferential(f *testing.F) {
	f.Add([]byte("123,456,-0.0,1e2"), uint16(100))
	f.Add([]byte("1, 2, \"x\""), uint16(2))
	f.Fuzz(func(t *testing.T, suffix []byte, limit uint16) {
		if len(suffix) > 4096 {
			t.Skip()
		}
		data := append([]byte("["+strings.Repeat("12345,", 15)), suffix...)
		data = append(data, ']')
		assertJSON91Parity(t, data, int(limit))
		assertJSON91Parity(t, data, DefaultRunSteps)
	})
}
