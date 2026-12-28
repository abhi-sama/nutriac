package compiler

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"

	"github.com/nutria-lang/nutriac/token"
)

// splitMix64 is shared with the property-test input stream. Its transition
// and output transform, including unsigned wraparound, are version-stable.
type splitMix64 uint64

func (s *splitMix64) next() uint64 {
	*s += 0x9e3779b97f4a7c15
	z := uint64(*s)
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

type randomGenerator struct{ state splitMix64 }

func randomModule() *module {
	return &module{name: "random", native: map[string]builtin{
		"New": func(m *machine, at token.Pos, args []any) any {
			if len(args) != 1 {
				failRandom(at, "random.New expects one Int seed")
			}
			seed, ok := args[0].(int64)
			if !ok {
				failRandom(at, "random.New expects an Int seed, got %s", typeName(args[0]))
			}
			return &randomGenerator{state: splitMix64(uint64(seed))}
		},
		"SystemSeed": func(m *machine, at token.Pos, args []any) any {
			if len(args) != 0 {
				failRandom(at, "random.SystemSeed expects no arguments")
			}
			if m.testing || m.testFixture {
				failRandom(at, "random.SystemSeed is not available in tests; use a fixed Int seed")
			}
			if m.embedded != nil {
				failRandom(at, "random.SystemSeed is not available in embedded runs; use an explicit seed")
			}
			var seed [8]byte
			if _, err := rand.Read(seed[:]); err != nil {
				failRandom(at, "random.SystemSeed could not read system entropy")
			}
			return int64(binary.LittleEndian.Uint64(seed[:]))
		},
		"IntN": func(m *machine, at token.Pos, args []any) any {
			if len(args) != 2 {
				failRandom(at, "random.IntN expects a generator and an Int bound")
			}
			rng, ok := args[0].(*randomGenerator)
			if !ok {
				failRandom(at, "random.IntN expects a random generator, got %s", typeName(args[0]))
			}
			n, ok := args[1].(int64)
			if !ok || n <= 0 {
				failRandom(at, "random.IntN requires a positive Int bound")
			}
			bound := uint64(n)
			// Discard the low 2^64 mod bound words before taking a remainder.
			// Each accepted remainder then has the same number of preimages.
			// This mapping (including consumption at bound 1) is part of replay.
			threshold := -bound % bound
			for {
				m.step(at)
				if x := rng.state.next(); x >= threshold {
					return int64(x % bound)
				}
			}
		},
	}}
}

// Keep cold diagnostic construction out of callers.
//
//go:noinline
func failRandom(at token.Pos, format string, args ...any) {
	panic(&token.Diagnostic{At: at, Code: token.InvalidRandom, Message: fmt.Sprintf(format, args...)})
}
