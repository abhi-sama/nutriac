package compiler

import (
	"bytes"
	"fmt"
	"io"
	"math/rand"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

var surrogateCases = []struct {
	name, text string // the text between the quotes of a JSON string
	want       string // the decoded text, or empty if it must be rejected
}{
	{"high alone", `\ud800`, ""},
	{"low alone", `\udfff`, ""},
	{"uppercase", `\uDBFF`, ""},
	{"lowest low", `\udc00`, ""},
	{"high then text", `\ud83ex`, ""},
	{"high then another escape", `\ud83e\n`, ""},
	{"high then a non-surrogate", `\ud83e\u0041`, ""},
	{"high then high", `\ud83e\ud83e\udda6`, ""},
	{"reversed pair", `\udda6\ud83e`, ""},
	{"pair then low", `\ud83e\udda6\udda6`, ""},
	{"after an escaped backslash", `\\\ud800`, ""},
	{"pair", `\ud83e\udda6`, "🦦"},
	{"pair with mixed case", `\uD83E\uDdA6`, "🦦"},
	{"lowest and highest pairs", `\ud800\udc00\udbff\udfff`, "\U00010000\U0010FFFF"},
	{"neighbors of the range", `\ud7ff\ue000`, "\uD7FF\uE000"},
	{"D in another position", `\u0d80\u1d8d`, "\u0D80\u1D8D"},
	{"escaped replacement character", `\ufffd`, "\uFFFD"},
	{"literal replacement character", "\uFFFD", "\uFFFD"},
	{"escaped backslash before u", `\\ud800`, `\ud800`},
}

func TestJSONSurrogateEscapes(t *testing.T) {
	for _, tc := range surrogateCases {
		for shape, format := range map[string]string{"value": `["%s"]`, "key": `[{"%s":1}]`} {
			t.Run(tc.name+" "+shape, func(t *testing.T) {
				input := fmt.Sprintf(format, tc.text)
				check := func(reader string, item any, failure *inputFailure) {
					t.Helper()
					if tc.want == "" {
						if failure == nil || failure.code != "invalid_json" || !strings.Contains(failure.message, "unpaired surrogate escape near byte") {
							t.Errorf("%s: got %v, %+v; want a surrogate error", reader, item, failure)
						}
						return
					}
					got := item
					if d, ok := item.(*ordered); ok {
						got = d.keys[0]
					}
					if failure != nil || got != tc.want {
						t.Errorf("%s: got %q, %+v; want %q", reader, got, failure, tc.want)
					}
				}

				m := machine{}
				r := captureInput(func() any { return m.decodeJSON(token.Pos{}, []byte(input)) })
				var item any
				if r.failure == nil {
					item = r.value.(*list).item(0)
				}
				check("whole", item, r.failure)

				for name, in := range map[string]io.Reader{
					"stream": strings.NewReader(input), "byte stream": &singleByteJSONReader{r: strings.NewReader(input)},
				} {
					m = machine{input: in}
					var results []inputResult
					m.loopStdinJSONItems(jsonStdinItems{path: []jsonItemPart{{array: true}}}, func(r inputResult) bool {
						results = append(results, r)
						return true
					})
					if len(results) != 1 {
						t.Fatalf("%s: %+v", name, results)
					}
					check(name, results[0].value, results[0].failure)
				}
			})
		}
	}
}

// Ignored fields are checked too, like invalid UTF-8 in ignored fields.
func TestJSONStdinRejectsIgnoredSurrogate(t *testing.T) {
	var out bytes.Buffer
	input := strings.NewReader(`{"note":"\ud800","runs":[1]}`)
	if err := RunWithOptions(jsonItemsScript(t, "runs[]"), &out, RunOptions{Input: input}); err != nil || out.String() != "invalid_json\n" {
		t.Fatalf("got %q, %v", out.String(), err)
	}
}

func TestJSONHTTPBodyRejectsInvalidUTF8(t *testing.T) {
	const url = "https://example.com/"
	m := machine{testing: true, httpTests: HTTPTestResponses{byURL: map[string]httpTestResponse{url: {body: []byte("[\"\xff\"]")}}}}
	r := captureInput(func() any { return m.requestTestJSON(token.Pos{}, url) })
	if r.failure == nil || r.failure.code != "invalid_json" || r.failure.message != "JSON must be valid UTF-8" {
		t.Fatalf("got %+v", r)
	}
}

// Compare random strings with a reference that decodes every escape, and split
// each one at every chunk size.
func TestSurrogateScannerMatchesReference(t *testing.T) {
	pieces := []string{`\ud800`, `\uDBFF`, `\udc00`, `\uDfFf`, `\ud7ff`, `\ue000`, `\u0d8c`, `\\`, `\"`, `\n`, `u`, `d800`, `é`, ` `}
	rng := rand.New(rand.NewSource(1))
	valid := 0
	for n := 0; n < 20000; n++ {
		text := `"`
		for i := rng.Intn(6); i >= 0; i-- {
			text += pieces[rng.Intn(len(pieces))]
		}
		text += `"`
		want := referenceSurrogates(text)
		if want {
			valid++
		}
		if got := ValidJSONSurrogates([]byte(text)); got != want {
			t.Fatalf("%s: got %v, want %v", text, got, want)
		}
		whole := new(surrogateScanner).scan([]byte(text))
		for size := 1; size < len(text); size++ {
			var s surrogateScanner
			found := -1
			for at := 0; at < len(text) && found < 0; at += size {
				if i := s.scan([]byte(text[at:min(at+size, len(text))])); i >= 0 {
					found = at + i
				}
			}
			if found != whole {
				t.Fatalf("%s in chunks of %d: got %d, want %d", text, size, found, whole)
			}
		}
	}
	if valid < 1000 || valid > 19000 {
		t.Fatalf("unbalanced sample: %d valid", valid)
	}
}

func referenceSurrogates(text string) bool {
	var units []rune
	for i := 0; i < len(text); {
		if text[i] != '\\' {
			r, size := utf8.DecodeRuneInString(text[i:])
			units, i = append(units, r), i+size
		} else if text[i+1] != 'u' {
			units, i = append(units, ' '), i+2
		} else {
			var r rune
			fmt.Sscanf(text[i+2:i+6], "%x", &r)
			units, i = append(units, r), i+6
		}
	}
	for i := 0; i < len(units); i++ {
		if !utf16.IsSurrogate(units[i]) {
			continue
		}
		if i+1 == len(units) || utf16.DecodeRune(units[i], units[i+1]) == utf8.RuneError {
			return false
		}
		i++
	}
	return true
}

// Exercise every delivery size, including readers returning data with io.EOF.
// A decoder must see the same complete valid prefix and terminal error.
type surrogateChunkReader struct {
	data        string
	size        int
	eofWithData bool
}

func (r *surrogateChunkReader) Read(p []byte) (int, error) {
	n := copy(p[:min(len(p), r.size)], r.data)
	r.data = r.data[n:]
	if n == 0 || r.eofWithData && len(r.data) == 0 {
		return n, io.EOF
	}
	return n, nil
}

func TestJSONStdinSurrogatePrefix(t *testing.T) {
	root := []jsonItemPart{{array: true}}
	for _, tc := range []struct {
		name, text string
		path       []jsonItemPart
	}{
		{"high value", `[1,"\ud800"]`, root},
		{"low value", `[1,"\udfff"]`, root},
		{"high then ordinary escape", `[1,"\ud83e\u0041"]`, root},
		{"invalid key", `[1,{"\ud800":2}]`, root},
		{"ignored value", `{"runs":[1],"ignored":"\ud800"}`, []jsonItemPart{{key: "runs"}, {array: true}}},
		{"ignored key", `{"runs":[1],"\udfff":2}`, []jsonItemPart{{key: "runs"}, {array: true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var message string
			for size := 1; size <= len(tc.text); size++ {
				for _, eofWithData := range []bool{false, true} {
					reader := &surrogateChunkReader{data: tc.text, size: size, eofWithData: eofWithData}
					m := machine{input: reader}
					var results []inputResult
					m.loopStdinJSONItems(jsonStdinItems{path: tc.path}, func(r inputResult) bool {
						results = append(results, r)
						return false
					})
					if len(results) != 2 || results[0].failure != nil || results[0].value != int64(1) ||
						results[1].failure == nil || results[1].failure.code != "invalid_json" ||
						!strings.Contains(results[1].failure.message, "unpaired surrogate escape near byte") {
						t.Fatalf("chunk %d, EOF %v: got %+v, want 1 then surrogate error", size, eofWithData, results)
					}
					if message == "" {
						message = results[1].failure.message
					} else if message != results[1].failure.message {
						t.Fatalf("chunk %d, EOF %v: got %q, want %q", size, eofWithData, results[1].failure.message, message)
					}

					// Stopping after the complete first item must not surface
					// a later error merely because its bytes were read ahead.
					m = machine{input: &surrogateChunkReader{data: tc.text, size: size, eofWithData: eofWithData}}
					results = nil
					m.loopStdinJSONItems(jsonStdinItems{path: tc.path}, func(r inputResult) bool {
						results = append(results, r)
						return true
					})
					if len(results) != 1 || results[0].failure != nil || results[0].value != int64(1) {
						t.Fatalf("early stop, chunk %d, EOF %v: %+v", size, eofWithData, results)
					}
				}
			}
		})
	}
}

func TestJSONMalformedUnicodeEscapeDiagnostics(t *testing.T) {
	for _, escape := range []string{
		`\uDz00`, `\uDCz0`, `\uDC0z`, `\uD80z`, `\uD800\uDC0z`,
		`\uD800\q`, `\uDz00\udfff`, `\uD800\udc`,
	} {
		t.Run(escape, func(t *testing.T) {
			data := fmt.Sprintf(`[1,"%s"]`, escape)
			check := func(r inputResult) {
				t.Helper()
				if r.failure == nil || r.failure.code != "invalid_json" ||
					strings.Contains(r.failure.message, "unpaired surrogate") {
					t.Fatalf("got %+v, want decoder syntax error", r.failure)
				}
			}
			m := machine{}
			check(captureInput(func() any { return m.decodeJSON(token.Pos{}, []byte(data)) }))
			for size := 1; size <= len(data); size++ {
				m = machine{input: &surrogateChunkReader{data: data, size: size}}
				var results []inputResult
				m.loopStdinJSONItems(jsonStdinItems{path: []jsonItemPart{{array: true}}}, func(r inputResult) bool {
					results = append(results, r)
					return false
				})
				if len(results) != 2 || results[0].failure != nil || results[0].value != int64(1) {
					t.Fatalf("chunk %d: %+v", size, results)
				}
				check(results[1])
			}
		})
	}
}

// Preserve the existing read-error classification even when the same read
// also contains a malformed Unicode escape.
type jsonErrorWithDataReader struct {
	data string
}

func (r *jsonErrorWithDataReader) Read(p []byte) (int, error) {
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, io.ErrUnexpectedEOF
}

func TestJSONStdinReadErrorPrecedesSurrogate(t *testing.T) {
	for _, data := range []string{`[1]`, `[1,"\ud800"]`, `[1,"\udfff"]`} {
		var out bytes.Buffer
		err := RunWithOptions(jsonItemsScript(t, "[]"), &out, RunOptions{Input: &jsonErrorWithDataReader{data: data}})
		if err != nil || out.String() != "io_error\n" {
			t.Fatalf("%s: got %q, %v; want io_error", data, out.String(), err)
		}
	}
}

func TestJSONTrailingContentPrecedesSurrogate(t *testing.T) {
	for _, data := range []string{
		`0 {"x":"\ud800"}`,
		`null "\udfff"`,
		`[1] {"\udfff":2}`,
		`{"x":"\ud83e\udda6"} ["\ud800"]`,
		`"\ufffd" "\ud800"`,
	} {
		m := machine{}
		r := captureInput(func() any { return m.decodeJSON(token.Pos{}, []byte(data)) })
		if r.failure == nil || r.failure.code != "invalid_json" || r.failure.message != "unexpected content after the JSON value" {
			t.Fatalf("%s: got %+v; want trailing-content diagnostic", data, r.failure)
		}
	}
	for _, data := range []string{`"\ud800" 0`, `{"\udfff":1} 0`, `["\udfff"] {"x":"\ud800"}`} {
		m := machine{}
		r := captureInput(func() any { return m.decodeJSON(token.Pos{}, []byte(data)) })
		if r.failure == nil || r.failure.code != "invalid_json" || !strings.Contains(r.failure.message, "unpaired surrogate escape near byte") {
			t.Fatalf("%s: got %+v; want first-value surrogate diagnostic", data, r.failure)
		}
	}
}
