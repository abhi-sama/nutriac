// Package docsyntax handles the native API display signature grammar used by
// build-time tooling and documentation parity tests, not the language parser.
package docsyntax

import "fmt"

// SplitParameters splits the documented comma-space separator outside double
// quoted defaults. Preserve the original spelling for downstream validation.
func SplitParameters(s string) ([]string, error) {
	if s == "" {
		return nil, nil
	}
	var params []string
	start := 0
	quoted, escaped := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quoted {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				quoted = false
			}
			continue
		}
		switch c {
		case '"':
			quoted = true
		case ',':
			if i+1 >= len(s) || s[i+1] != ' ' {
				return nil, fmt.Errorf("expected comma-space between parameters")
			}
			params = append(params, s[start:i])
			i++
			start = i + 1
		}
	}
	if quoted {
		return nil, fmt.Errorf("unterminated quoted parameter")
	}
	return append(params, s[start:]), nil
}
