package compiler

import (
	"encoding/json"
	"io"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

const jsonStreamByteLimit = 8 << 20

type jsonItemPart struct {
	key   string
	array bool
}

type jsonStdinItems struct {
	path []jsonItemPart
	at   token.Pos
}

func (m *machine) requireJSONStdin(at token.Pos) {
	const op = "json.TryStdinItems: "
	switch {
	case runtime.GOOS == "js" || runtime.GOOS == "wasip1" || m.input == nil || m.testing || m.testFixture:
		panic(&token.Diagnostic{At: at, Code: token.InvalidStdin, Message: op + "stdin is available only in a native script run"})
	case m.stdinActive || m.stdin != nil || m.stdinJSONUsed:
		panic(&token.Diagnostic{At: at, Code: token.InvalidStdin, Message: op + "stdin already has a reader; JSON streaming owns stdin for the run"})
	}
}

func (m *machine) tryStdinJSONItems(at token.Pos, args []any) any {
	if len(args) != 1 {
		m.fail(at, "json.TryStdinItems expects one item path String")
	}
	s, ok := args[0].(string)
	if !ok || len(s) == 0 || len(s) > 256 || !strings.HasSuffix(s, "[]") {
		m.fail(at, "json.TryStdinItems expects an item path of up to 256 bytes ending in []")
	}
	var path []jsonItemPart
	for i, raw := range strings.Split(s, ".") {
		key, array := strings.CutSuffix(raw, "[]")
		if strings.ContainsAny(key, "[]") || (key == "" && (i != 0 || !array)) {
			m.fail(at, "json.TryStdinItems: invalid item path")
		}
		if key != "" {
			path = append(path, jsonItemPart{key: key})
		}
		if array {
			path = append(path, jsonItemPart{array: true})
		}
	}
	if len(path) > 32 {
		m.fail(at, "json.TryStdinItems: item path exceeds 32 segments")
	}
	m.requireJSONStdin(at)
	return jsonStdinItems{path: path, at: at}
}

func (m *machine) loopStdinJSONItems(stream jsonStdinItems, each func(inputResult) bool) {
	m.requireJSONStdin(stream.at)
	m.stdinJSONUsed = true
	read := &jsonStreamInput{m: m, at: stream.at, r: m.input}
	dec := json.NewDecoder(read)
	dec.UseNumber()
	result := captureInput(func() any {
		if !m.walkJSONItems(stream.at, dec, stream.path, true, 0, each) {
			if _, err := dec.Token(); err != io.EOF {
				failInput("invalid_json", "unexpected content after the JSON value")
			}
		}
		return nil
	})
	if result.failure != nil {
		each(result)
	}
}

func (m *machine) walkJSONItems(at token.Pos, dec *json.Decoder, path []jsonItemPart, selected bool, depth int, each func(inputResult) bool) bool {
	if depth > 128 {
		m.fail(at, "JSON nesting limit exceeded")
	}
	if selected && len(path) == 0 {
		start := dec.InputOffset()
		item := m.jsonRead(at, dec, depth)
		if dec.InputOffset()-start > sourceLimit {
			m.fail(at, "json.TryStdinItems: selected item exceeds 1 MiB")
		}
		return each(inputResult{value: item})
	}

	m.step(at)
	t, err := dec.Token()
	if err != nil {
		failInput("invalid_json", "invalid or incomplete JSON near byte %d", dec.InputOffset())
	}
	if selected {
		expected := json.Delim('{')
		if path[0].array {
			expected = '['
		}
		if t != expected {
			kind := "object"
			if path[0].array {
				kind = "array"
			}
			failInput("invalid_json_shape", "expected a JSON %s near byte %d", kind, dec.InputOffset())
		}
	}
	switch t {
	case json.Delim('['):
		next := path
		if selected {
			next = path[1:]
		}
		for dec.More() {
			if m.walkJSONItems(at, dec, next, selected, depth+1, each) {
				return true
			}
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim(']') {
			failInput("invalid_json", "invalid or incomplete JSON array near byte %d", dec.InputOffset())
		}
	case json.Delim('{'):
		keys := make(map[string]struct{})
		for dec.More() {
			key, err := dec.Token()
			s, ok := key.(string)
			if !ok || err != nil {
				failInput("invalid_json", "invalid JSON object key near byte %d", dec.InputOffset())
			}
			m.step(at)
			if _, duplicate := keys[s]; duplicate {
				failInput("invalid_json", "duplicate JSON object key near byte %d", dec.InputOffset())
			}
			keys[s] = struct{}{}
			next, matched := path, selected && s == path[0].key
			if matched {
				next = path[1:]
			}
			if m.walkJSONItems(at, dec, next, matched, depth+1, each) {
				return true
			}
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim('}') {
			failInput("invalid_json", "invalid or incomplete JSON object near byte %d", dec.InputOffset())
		}
	}
	return false
}

// jsonStreamInput charges all bytes read, including ignored fields and
// whitespace, and rejects malformed UTF-8 and unpaired surrogate escapes
// before Go can replace them.
type jsonStreamInput struct {
	m              *machine
	at             token.Pos
	r              io.Reader
	n              int
	tail           [utf8.UTFMax]byte
	left           int
	surrogates     surrogateScanner
	surrogateError int // one-based byte offset of a deferred surrogate failure
}

func (r *jsonStreamInput) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.surrogateError != 0 {
		failInput("invalid_json", unpairedSurrogate, r.surrogateError)
	}
	limit := jsonStreamByteLimit + 1 - r.n
	if len(p) > limit {
		p = p[:limit]
	}
	n, err := r.r.Read(p)
	old := r.n
	r.n += n
	if r.n > jsonStreamByteLimit {
		r.m.fail(r.at, "json.TryStdinItems: stdin exceeds 8 MiB")
	}
	r.m.charge(r.at, (r.n+31)/32-(old+31)/32)
	r.validateUTF8(p[:n])
	if err != nil && err != io.EOF {
		failInput("io_error", "cannot read JSON from stdin")
	}
	if i := r.surrogates.scan(p[:n]); i >= 0 {
		r.surrogateError = old + i + 1
		// Earlier complete tokens must reach the decoder before the error.
		// The offending string cannot finish without the withheld proof byte.
		// All bytes physically read have already been charged above.
		if i > 0 {
			return i, nil
		}
		failInput("invalid_json", unpairedSurrogate, r.surrogateError)
	}
	if err == io.EOF && r.left != 0 {
		failInput("invalid_utf8", "JSON stdin ends inside a UTF-8 character")
	}
	return n, err
}

func (r *jsonStreamInput) validateUTF8(p []byte) {
	if r.left != 0 {
		for len(p) > 0 && !utf8.FullRune(r.tail[:r.left]) {
			r.tail[r.left] = p[0]
			r.left++
			p = p[1:]
		}
		if !utf8.FullRune(r.tail[:r.left]) {
			return
		}
		if !utf8.Valid(r.tail[:r.left]) {
			failInput("invalid_utf8", "JSON stdin is not valid UTF-8")
		}
		r.left = 0
	}
	end := len(p)
	if end > 0 && p[end-1] >= utf8.RuneSelf {
		i := end - 1
		for i > 0 && end-i < utf8.UTFMax && !utf8.RuneStart(p[i]) {
			i--
		}
		if !utf8.FullRune(p[i:]) {
			r.left = copy(r.tail[:], p[i:])
			end = i
		}
	}
	if !utf8.Valid(p[:end]) {
		failInput("invalid_utf8", "JSON stdin is not valid UTF-8")
	}
}
