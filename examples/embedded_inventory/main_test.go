package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac"
)

func TestInventoryWithSeparateGrants(t *testing.T) {
	for _, tc := range []struct {
		name          string
		src           string
		grant         bool
		writes, stock int64
		want          string
		denied        bool
	}{
		{"read only", program, false, 0, 3, "TEA 3 pantry\n", true},
		{"write for two units", program, true, 1, 1, "TEA 3 pantry\nTEA 1\n", false},
		{"operational failure", strings.Replace(program, `Reserve("TEA", 2)`, `Reserve("TEA", 4)`, 1), true, 1, 3, "TEA 3 pantry\nout_of_stock\n", false},
		{"outside quantity grant", strings.Replace(program, `Reserve("TEA", 2)`, `Reserve("TEA", 5)`, 1), true, 0, 3, "TEA 3 pantry\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &warehouse{stock: 3}
			var out bytes.Buffer
			err := nutria.Run(context.Background(), options(w, tc.src, &out, tc.grant))
			if (err != nil) != tc.denied || tc.denied && !strings.Contains(err.Error(), "host grant denied") {
				t.Fatalf("unexpected error: %v", err)
			}
			if w.reads != 1 || w.writes != tc.writes || w.stock != tc.stock || out.String() != tc.want {
				t.Fatalf("unexpected warehouse %+v or output %q", w, out.String())
			}
		})
	}
}
