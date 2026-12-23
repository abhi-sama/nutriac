package compiler

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func captureJSONEncode(fn func() string) (out string, failure any) {
	defer func() { failure = recover() }()
	return fn(), nil
}

func assertJSONEncodeParity(t *testing.T, v any, budget int) {
	t.Helper()
	at := token.Pos{File: "fixture.nutria", Line: 2, Column: 4}
	before := machine{stepBudgetDelta: budget - DefaultRunSteps}
	after := machine{stepBudgetDelta: budget - DefaultRunSteps}
	want, wantErr := captureJSONEncode(func() string { return legacyEncodeJSON(&before, at, v) })
	got, gotErr := captureJSONEncode(func() string { return after.encodeJSON(at, v) })
	if !reflect.DeepEqual(gotErr, wantErr) || got != want || before.steps != after.steps {
		t.Fatalf("encode parity violated: before %q (%v, %d steps); after %q (%v, %d steps)", want, wantErr, before.steps, got, gotErr, after.steps)
	}
}

func TestJSONEncodeStringEscaping(t *testing.T) {
	// All individual byte values, invalid UTF-8 combinations, controls,
	// HTML-safe quoting, Unicode separators and valid multibyte strings.
	for i := 0; i < 256; i++ {
		for j := 0; j < 256; j++ {
			s := string([]byte{byte(i), byte(j)})
			want, err := json.Marshal(s)
			got := appendJSONString(nil, s)
			if err != nil || string(got) != string(want) {
				t.Fatalf("string bytes %x: want %q, got %q, err %v", s, want, got, err)
			}
		}
	}
	for _, s := range []string{"<script>&\"'\n\r\t", "héllo日本語🙂", "\u2028\u2029", "\ufffd", "x\xffa\xe2\x80\xa9y", "\x00", strings.Repeat("hello", 200)} {
		want, err := json.Marshal(s)
		got := appendJSONString([]byte("prefix"), s)
		if err != nil || string(got) != "prefix"+string(want) {
			t.Fatalf("string %q: want %q, got %q", s, want, got)
		}
	}
}

func TestJSONEncodeDifferentialValues(t *testing.T) {
	rng := rand.New(rand.NewSource(48))
	var value func(int) any
	value = func(depth int) any {
		kinds := 5
		if depth < 5 {
			kinds = 7
		}
		switch rng.Intn(kinds) {
		case 0:
			return nil
		case 1:
			return rng.Intn(2) == 0
		case 2:
			return int64(rng.Uint64())
		case 3:
			return math.Float64frombits(rng.Uint64())
		case 4:
			raw := make([]byte, rng.Intn(24))
			rng.Read(raw)
			return string(raw)
		case 5:
			x := &list{}
			for i, n := 0, rng.Intn(8); i < n; i++ {
				x.items = append(x.items, value(depth+1))
			}
			return x
		default:
			x := newOrdered(false)
			for i, n := 0, rng.Intn(12); i < n; i++ {
				x.put(fmt.Sprintf("key-%x-%s", rng.Uint64(), "\xff<🙂\u2028"), value(depth+1))
			}
			return x
		}
	}
	for i := 0; i < 1000; i++ {
		assertJSONEncodeParity(t, value(0), DefaultRunSteps)
	}
	d := newOrdered(false)
	for i := 63; i >= 0; i-- {
		d.put(fmt.Sprintf("key%02d", i), int64(i))
	}
	assertJSONEncodeParity(t, d, DefaultRunSteps)
	if d.keys[0] != "key63" || d.keys[63] != "key00" {
		t.Fatal("encoding changed insertion order")
	}
	invalidKeys := newOrdered(false)
	for _, key := range []string{"\xff", "\x80", "\ufffd", "z", "é", "\x81"} {
		invalidKeys.put(key, key)
	}
	assertJSONEncodeParity(t, invalidKeys, DefaultRunSteps)
	shared := &list{items: []any{float64(1), int64(1), math.Copysign(0, -1)}}
	assertJSONEncodeParity(t, &list{items: []any{shared, shared}}, DefaultRunSteps)
}

func TestJSONEncodeExactOutputLimit(t *testing.T) {
	// HTML escaping can expand the encoded length beyond the logical budget.
	n := (sourceLimit - 2) / 6
	within := strings.Repeat("<", n) + strings.Repeat("x", sourceLimit-2-6*n)
	assertJSONEncodeParity(t, within, DefaultRunSteps)
	assertJSONEncodeParity(t, within+"x", DefaultRunSteps)
}

func TestJSONEncodeDifferentialFailures(t *testing.T) {
	cycle := &list{}
	cycle.items = []any{cycle}
	badKey := newOrdered(false)
	badKey.put(int64(1), true)
	set := newOrdered(true)
	set.put("a", true)
	badType := &tupleValue{}
	sortedNonfinite := newOrdered(false)
	sortedNonfinite.put("z", math.Inf(1))
	sortedNonfinite.put("a", math.Inf(-1))
	unsortedBad := newOrdered(false)
	unsortedBad.put("z", badKey)
	unsortedBad.put("a", cycle)
	lateInvalid := &list{items: []any{math.NaN(), set}}
	largeEscaped := strings.Repeat("<", sourceLimit/6+10)
	oversizedThenNonfinite := &list{items: []any{largeEscaped, math.Inf(1)}}
	oversizedValue := strings.Repeat("x", sourceLimit)
	nesting := any(nil)
	for i := 0; i < 130; i++ {
		nesting = &list{items: []any{nesting}}
	}
	for _, v := range []any{cycle, badKey, set, badType, sortedNonfinite, unsortedBad, lateInvalid, largeEscaped, oversizedThenNonfinite, oversizedValue, nesting} {
		assertJSONEncodeParity(t, v, DefaultRunSteps)
	}
	valid := newOrdered(false)
	valid.put("z", &list{items: []any{int64(1), "abc", nil}})
	valid.put("a", float64(2))
	for budget := 0; budget <= 10; budget++ {
		assertJSONEncodeParity(t, valid, budget)
		assertJSONEncodeParity(t, unsortedBad, budget)
	}
}
