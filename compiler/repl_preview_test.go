package compiler

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

func TestREPLPreviewValueTypes(t *testing.T) {
	point := &recordType{name: token.Token{Text: "Point"}, fields: []ast.Field{
		{Name: token.Token{Text: "x"}}, {Name: token.Token{Text: "y"}},
	}}
	event := &enumType{name: token.Token{Text: "Event"}}
	dict := newOrdered(false)
	dict.put("point", &recordValue{kind: point, values: []any{int64(3), int64(4)}})
	dict.put("kind", &enumValue{kind: event, name: token.Token{Text: "Retry"}})
	dict.put("tuple", &tupleValue{items: []any{1.0, "1"}})
	var out bytes.Buffer
	m := machine{out: &out}
	m.writeREPLPreview(token.Pos{}, dict, "=> ")
	const want = "=> {\"point\": Point { x: 3, y: 4 }, \"kind\": Event.Retry, \"tuple\": (1.0, \"1\")}\n"
	if got := out.String(); got != want {
		t.Fatalf("preview = %q, want %q", got, want)
	}
}

func TestREPLPreviewBoundaries(t *testing.T) {
	cycle := &list{}
	cycle.items = []any{cycle}
	shared := &list{items: []any{int64(5)}}
	long := strings.Repeat("a", replPreviewText-1) + "é" + strings.Repeat("a", 10000)
	deep := &list{items: []any{int64(1)}}
	for i := 0; i < 10; i++ {
		deep = &list{items: []any{deep}}
	}
	dict := newOrdered(false)
	dict.put("self", dict)
	expanding := &list{items: make([]any, 12)}
	for i := range expanding.items {
		expanding.items[i] = &list{items: make([]any, 12)}
	}
	big := &list{items: make([]any, 10000)}
	for i := range big.items {
		big.items[i] = strings.Repeat("\x1b", replPreviewText)
	}
	var out bytes.Buffer
	for _, tc := range []struct {
		name string
		v    any
		want string
	}{
		{"list cycle", cycle, "[<cycle>]\n"},
		{"shared not cyclic", &list{items: []any{shared, shared}}, "[[5], [5]]\n"},
		{"dict cycle", dict, "{\"self\": <cycle>}\n"},
		{"deep", deep, "[[[[[...]]]]]\n"},
		{"UTF-8 string boundary", long, "\"" + strings.Repeat("a", replPreviewText-1) + "\"...\n"},
		{"terminal escapes", "\x1b[31m", "\"\\x1b[31m\"\n"},
		{"node budget", expanding, ""},
		{"byte budget", big, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out.Reset()
			m := machine{out: &out}
			m.writeREPLPreview(token.Pos{}, tc.v, "=> ")
			got := out.String()
			if tc.want != "" {
				if got != "=> "+tc.want {
					t.Fatalf("preview = %q, want %q", got, tc.want)
				}
			} else if len(got) > 1600 || !strings.Contains(got, "...") || !strings.HasSuffix(got, "]\n") {
				t.Fatalf("preview was not bounded: %d bytes", len(got))
			}
			if !utf8.ValidString(got) || strings.ContainsRune(got, '\x1b') {
				t.Fatalf("invalid text output: %q", got)
			}
		})
	}
}

func BenchmarkREPLPreviewLargeList(b *testing.B) {
	for _, tc := range []struct {
		name string
		size int
	}{{"1K", 1000}, {"100K", 100000}} {
		b.Run(tc.name, func(b *testing.B) {
			v := &list{items: make([]any, tc.size)}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				m := machine{out: io.Discard}
				m.writeREPLPreview(token.Pos{}, v, "=> ")
			}
		})
	}
}
