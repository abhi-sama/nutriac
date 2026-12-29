package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	nutria "github.com/nutria-lang/nutriac"
)

var matchedHostArgs []string
var matchedHostOutcome Outcome
var matchedHostRows []Outcome
var matchedHostWriter *limitedOutput

// The stages are deliberately pinned to a single original representative
// fixture. The real Engine.Run boundary remains unchanged.
func BenchmarkMatchedHostBoundary(b *testing.B) {
	input, err := os.ReadFile("cost-input-1.json")
	if err != nil {
		b.Fatal(err)
	}
	output, err := os.ReadFile("cost-output-1.json")
	if err != nil {
		b.Fatal(err)
	}
	var cases []Case
	var wants []Outcome
	if err = json.Unmarshal(input, &cases); err != nil || len(cases) != 1 {
		b.Fatalf("input fixture: %v (len %d)", err, len(cases))
	}
	if err = json.Unmarshal(output, &wants); err != nil || len(wants) != 1 {
		b.Fatalf("output fixture: %v (len %d)", err, len(wants))
	}
	encoded, err := json.Marshal(cases)
	if err != nil || !bytes.Equal(encoded, input) {
		b.Fatal("input fixture encoding changed", err)
	}
	// Freeze the original model independently of the evolving verifier.
	raw, err := os.ReadFile("cost-single.nutria.txt")
	if err != nil {
		b.Fatal(err)
	}
	modelEnd := strings.Index(string(raw), "\nfun CostCheck(")
	if modelEnd < 0 {
		b.Fatal("historic model boundary missing")
	}
	e, err := newNutriaEngine(string(raw[:modelEnd]))
	if err != nil {
		b.Fatal(err)
	}
	want := wants[0]
	var w limitedOutput
	if err = nutria.Run(context.Background(), nutria.RunOptions{Source: e.source, Args: []string{string(encoded)}, Stdout: &w}); err != nil {
		b.Fatal(err)
	}
	wire := append([]byte(nil), w.Bytes()...)
	line := bytes.TrimSpace(wire)
	actual, err := decodeOutcome(line)
	if err != nil || actual != want {
		b.Fatalf("wire parity: %+v %v", actual, err)
	}

	b.Run("RequestString", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			raw, err := json.Marshal(cases)
			if err != nil || len(raw) > maxWireBytes {
				b.Fatal("request", err)
			}
			matchedHostArgs = []string{string(raw)}
		}
		b.StopTimer()
		if len(matchedHostArgs) != 1 || matchedHostArgs[0] != string(encoded) {
			b.Fatal("request parity")
		}
	})
	b.Run("StrictResponse", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			o, err := decodeOutcome(line)
			if err != nil {
				b.Fatal(err)
			}
			matchedHostOutcome = o
		}
		b.StopTimer()
		if matchedHostOutcome != want {
			b.Fatal("response parity")
		}
	})
	b.Run("FramedResponse", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out := make([]Outcome, 0, len(cases))
			for _, line := range bytes.Split(wire, []byte{'\n'}) {
				if len(line) == 0 {
					continue
				}
				if len(out) >= len(cases) {
					b.Fatal("extra wire output")
				}
				o, err := decodeOutcome(line)
				if err != nil {
					b.Fatal(err)
				}
				out = append(out, o)
			}
			if len(out) != len(cases) {
				b.Fatal("missing wire outcome")
			}
			matchedHostRows = out
		}
		b.StopTimer()
		if len(matchedHostRows) != 1 || matchedHostRows[0] != want {
			b.Fatal("response parity")
		}
	})
	b.Run("CaptureWriter", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			w := &limitedOutput{}
			n, err := w.Write(wire)
			if err != nil || n != len(wire) {
				b.Fatal(fmt.Errorf("capture: %d %v", n, err))
			}
			matchedHostWriter = w
		}
		b.StopTimer()
		if !bytes.Equal(matchedHostWriter.Bytes(), wire) {
			b.Fatal("capture parity")
		}
	})
}
