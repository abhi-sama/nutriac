package compiler

import (
	"strings"

	"github.com/nutria-lang/nutriac/internal/docsyntax"
	"github.com/nutria-lang/nutriac/lexer"
	"github.com/nutria-lang/nutriac/token"
)

// NativeSignatureHelp describes a statically resolved native call at the
// cursor. ActiveParameter is -1 when no declared parameter corresponds.
type NativeSignatureHelp struct {
	Signature       string
	Documentation   string
	Parameters      []string
	ActiveParameter int
}

type signatureFrame struct {
	index  int
	close  token.Kind
	commas int
}

func signatureClose(kind token.Kind) token.Kind {
	switch kind {
	case "(":
		return ")"
	case "[":
		return "]"
	case "{":
		return "}"
	}
	return ""
}

func pointBefore(a, b token.Point) bool {
	return a.Line < b.Line || a.Line == b.Line && a.Column < b.Column
}

func signatureOffset(src string, at token.Point) int {
	start, ok := completionLineStart(src, at.Line)
	if !ok {
		return -1
	}
	line, _, _ := strings.Cut(src[start:], "\n")
	offset := runeByteIndex(line, at.Column-1)
	if offset < 0 {
		return -1
	}
	return start + offset
}

// FindNativeSignatureHelp uses lexer delimiters for argument positions and
// existing checked symbol resolution for the callee. It never executes code.
// For a broken argument list, only the selected call's arguments are repaired
// in a private overlay. Unrelated syntax errors remain errors.
func FindNativeSignatureHelp(entry string, overlay map[string]string, file string, at token.Point) *NativeSignatureHelp {
	src, ok := overlay[file]
	if !ok || len(src) > sourceLimit || at.Line < 1 || at.Column < 1 {
		return nil
	}
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	ts, pieces, err := lexer.ScanLayout(file, src)
	if err != nil {
		// While typing a quoted argument at the end of a line, repair only
		// that literal in the private copy; any other lexer error stays an error.
		diag, isDiagnostic := err.(*token.Diagnostic)
		cursor := signatureOffset(src, at)
		if !isDiagnostic || diag.Message != "unterminated string" || diag.At.Line != int(at.Line) ||
			!pointBefore(diag.At.Point(), at) || cursor < 0 || (cursor < len(src) && src[cursor] != '\n') {
			return nil
		}
		src = src[:cursor] + "\"" + src[cursor:]
		at.Column++
		ts, pieces, err = lexer.ScanLayout(file, src)
	}
	if err != nil || inCompletionComment(pieces, at) {
		return nil
	}
	var stack []signatureFrame
	after := len(ts) - 1
	for i, t := range ts {
		if !pointBefore(t.At.Point(), at) {
			after = i
			break
		}
		if close := signatureClose(t.Kind); close != "" {
			if len(stack) >= 256 {
				return nil
			}
			stack = append(stack, signatureFrame{index: i, close: close})
		} else if t.Kind == ")" || t.Kind == "]" || t.Kind == "}" {
			if len(stack) == 0 || stack[len(stack)-1].close != t.Kind {
				return nil
			}
			stack = stack[:len(stack)-1]
		} else if t.Kind == "," && len(stack) > 0 {
			stack[len(stack)-1].commas++
		}
	}
	// A grouping/collection inside a call is not a call. Walk outward to
	// the innermost syntactically direct callee, without guessing its type.
	selected := -1
	for i := len(stack) - 1; i >= 0; i-- {
		f := stack[i]
		if f.close == ")" && f.index > 0 && ts[f.index-1].Kind == token.Identifier {
			selected = i
			break
		}
	}
	if selected < 0 {
		return nil
	}
	f := stack[selected]
	callee := ts[f.index-1].At.Point()
	found := FindFunctionHover(entry, overlay, file, callee)
	if found == nil {
		// Replace the arguments up to the matching close, if present.
		open := signatureOffset(src, ts[f.index].At.Point())
		end := -1
		var nesting []token.Kind
		for _, t := range ts[f.index:] {
			if len(nesting) == 1 && (t.Kind == "let" || t.Kind == "return" || t.Kind == "ret" || t.Kind == ";" || t.Kind == "pkg" || t.Kind == "import") {
				break
			}
			if close := signatureClose(t.Kind); close != "" {
				if len(nesting) >= 256 {
					return nil
				}
				nesting = append(nesting, close)
			} else if t.Kind == ")" || t.Kind == "]" || t.Kind == "}" {
				if len(nesting) == 0 || nesting[len(nesting)-1] != t.Kind {
					break
				}
				nesting = nesting[:len(nesting)-1]
				if len(nesting) == 0 {
					end = signatureOffset(src, t.End)
					break
				}
			}
		}
		// The bare callee is enough for the checked symbol query, even for
		// special call syntax such as typed JSON type operands.
		repair := ""
		if end < 0 && after < len(ts) && ts[after].Kind == "]" &&
			selected == len(stack)-1 && selected > 0 && stack[selected-1].close == "]" {
			// The immediate enclosing list already has its closing bracket.
			// Remove only the unfinished call arguments; preserve the suffix.
			end = signatureOffset(src, at)
		} else if end < 0 {
			// A missing close may be repaired at the cursor only when the
			// remaining tokens start at a statement/block boundary.
			if after >= len(ts) || (ts[after].Kind != token.NL && ts[after].Kind != "}" && ts[after].Kind != ";" && ts[after].Kind != token.EOF) {
				return nil
			}
			end = signatureOffset(src, at)
			// Close surrounding incomplete calls/collections before the
			// enclosing block; never invent or modify enclosing statements.
			for i := selected - 1; i >= 0 && stack[i].close != "}"; i-- {
				repair += string(stack[i].close)
			}
		}
		if open < 0 || end < open || end > len(src) {
			return nil
		}
		snapshot := make(map[string]string, len(overlay))
		for path, text := range overlay {
			snapshot[path] = text
		}
		snapshot[file] = src[:open] + repair + src[end:]
		found = FindFunctionHover(entry, snapshot, file, callee)
		// When an inner call is opened inside an existing outer call,
		// its apparent closing parenthesis may actually belong to the
		// outer call. Retry only at a closing parenthesis next to the
		// cursor, preserving the suffix and re-resolving the real callee.
		if found == nil && repair == "" && selected > 0 && stack[selected-1].close == ")" &&
			after < len(ts) && ts[after].Kind == ")" {
			cursor := signatureOffset(src, at)
			if cursor >= open && cursor < end {
				snapshot[file] = src[:open] + src[cursor:]
				found = FindFunctionHover(entry, snapshot, file, callee)
			}
		}
	}
	if found == nil || !found.Native {
		return nil
	}
	_, rest, ok := strings.Cut(found.Signature, "(")
	last := strings.LastIndexByte(rest, ')')
	if !ok || last < 0 {
		return nil
	}
	params, err := docsyntax.SplitParameters(rest[:last])
	if err != nil {
		return nil
	}
	active := f.commas
	if active >= len(params) {
		if len(params) > 0 && strings.HasSuffix(params[len(params)-1], "...") {
			active = len(params) - 1
		} else {
			active = -1
		}
	}
	return &NativeSignatureHelp{Signature: found.Signature, Documentation: found.Documentation, Parameters: params, ActiveParameter: active}
}
