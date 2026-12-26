package compiler

import (
	"bytes"
	"encoding/json"
	"strconv"

	"github.com/nutria-lang/nutriac/token"
)

// Probe a complete flat numeric array. The reference decoder handles
// malformed input, other value types, and insufficient budgets.
func (m *machine) decodeFlatJSONNumbers(at token.Pos, data []byte) *list {
	left := DefaultRunSteps + m.stepBudgetDelta - m.steps
	if left < 2 {
		return nil // the reference reader preserves failure ordering
	}
	m.charge(at, 0) // cancellation before any input scan
	trim := bytes.TrimSpace(data)
	if len(trim) < 2 || trim[0] != '[' || trim[len(trim)-1] != ']' {
		return nil
	}
	body := bytes.TrimSpace(trim[1 : len(trim)-1])
	// Every non-number JSON value begins with one of [, {, ", n, f, t.
	// The original bytes must still pass the authoritative JSON grammar.
	if len(body) == 0 || len(body)/32 >= left || bytes.ContainsAny(body, "[{\"nft") {
		return nil
	}
	count := bytes.Count(body, []byte{','}) + 1
	if count >= left || !json.Valid(data) {
		return nil
	}
	m.step(at)
	// Compact only flat all-Int arrays in the first decoder producer slice.
	// Mixed and Float JSON retain the original conversion and allocation path.
	if numericStorageEnabled && m.loaded != nil && m.embedded == nil && !m.parallelWorkerActive() && count >= numericListMinItems && !bytes.ContainsAny(body, ".eE") {
		bits := make([]uint64, count)
		for i := range bits {
			m.step(at)
			var number []byte
			number, body, _ = bytes.Cut(body, []byte{','})
			n, err := strconv.ParseInt(string(bytes.TrimSpace(number)), 10, 64)
			if err != nil {
				failInput("invalid_json", "JSON integer is out of range")
			}
			bits[i] = uint64(n)
		}
		return newNumericList(loopInt, bits)
	}
	out := &list{boxed: make([]any, count)}
	for i := range out.boxed {
		m.step(at)
		var number []byte
		number, body, _ = bytes.Cut(body, []byte{','})
		out.boxed[i] = decodeJSONNumber(string(bytes.TrimSpace(number)))
	}
	return out
}

// Both decoder paths use exactly the same numeric conversion and errors.
func decodeJSONNumber(s string) any {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '.', 'e', 'E':
			f, err := strconv.ParseFloat(s, 64)
			if err != nil {
				failInput("invalid_json", "JSON number is out of range")
			}
			return f
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		failInput("invalid_json", "JSON integer is out of range")
	}
	return n
}
