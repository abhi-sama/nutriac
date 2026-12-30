//go:build nutria_experimental_typed_json

package compiler

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

const typedJSONEnabled = true

// Opt-in native proof metadata: mark code pointers conservatively so aliases
// cannot escape worker denial. The ordinary allow/deny proof still wins.
type typedJSONSerialProofs struct {
	serialNatives map[uintptr]bool
}

func (p *typedJSONSerialProofs) markTypedJSONSerial(id uintptr) {
	if p.serialNatives == nil {
		p.serialNatives = make(map[uintptr]bool)
	}
	p.serialNatives[id] = true
}
func (p *typedJSONSerialProofs) typedJSONSerial(id uintptr) bool {
	return p.serialNatives[id]
}

const maxDocumentTokens = 262144
const maxDocumentDepth = 128
const maxDocumentPath = 1024

type inputFailure struct {
	code, message    string
	details          *documentDiagnostic
	moreDetails      []documentDiagnostic
	detailsTruncated bool
}

type documentDiagnostic struct {
	code, path, message, expected, actual string
	start, end                            int
	pathTruncated                         bool
}

type documentKind uint8

const (
	documentNull documentKind = iota
	documentBool
	documentNumber
	documentString
	documentArray
	documentObject
	documentKey
)

// Prefix-ordered index; next skips the entire subtree. All spans are half-open
// byte offsets into the immutable, detached source. Numbers remain lexemes.
type documentToken struct {
	start, end, next uint32
	kind             documentKind
}

// Grow in bounded pages instead of repeatedly copying a large index. The
// short prefix keeps tiny documents cheap; subsequent pages provide O(1)
// indexed access and at most one page of slack.
const documentPrefix = 32
const documentPage = 256

type documentIndex struct {
	first []documentToken
	pages [][]documentToken
	count int
}

func (x *documentIndex) at(i int) *documentToken {
	if i < 0 || i >= x.count {
		panic("invalid internal JSON document token index")
	}
	if i < documentPrefix {
		return &x.first[i]
	}
	i -= documentPrefix
	return &x.pages[i/documentPage][i%documentPage]
}
func (x *documentIndex) capacity() int {
	n := cap(x.first)
	if len(x.pages) > 0 {
		n += (len(x.pages)-1)*documentPage + len(x.pages[len(x.pages)-1])
	}
	return n
}
func (x *documentIndex) retainedBytes() int {
	return 16*x.capacity() + 24*cap(x.pages)
}
func (x *documentIndex) append(p *documentParser, t documentToken) int {
	i := x.count
	if i < documentPrefix {
		if i == cap(x.first) {
			n := cap(x.first) * 2
			if n == 0 {
				n = 8
			}
			p.m.charge(p.at, 1+(n+i)/16)
			next := make([]documentToken, i, n)
			copy(next, x.first)
			x.first = next
		}
		x.first = append(x.first, t)
	} else {
		offset := i - documentPrefix
		pos := offset % documentPage
		if pos == 0 {
			n := documentPage
			if remaining := maxDocumentTokens - i; remaining < n {
				n = remaining
			}
			// Prepay the page and bounded slice growth before allocating.
			growth := 0
			if len(x.pages) == cap(x.pages) {
				growth = 1 + len(x.pages)/16
			}
			p.m.charge(p.at, 1+n/16+growth)
			x.pages = append(x.pages, make([]documentToken, n))
		}
		x.pages[offset/documentPage][pos] = t
	}
	x.count++
	return i
}

type jsonDocument struct {
	source string
	tokens documentIndex
}

func (*jsonDocument) String() string { return "<JSON Document>" }

func typedJSONType(v any) string {
	if _, ok := v.(*jsonDocument); ok {
		return "json.Document"
	}
	return ""
}
func typedJSONFailureHasDetails(f *inputFailure) bool { return f != nil && f.details != nil }
func typedJSONRetain(m *replStateMeter, value any) {
	switch v := value.(type) {
	case *jsonDocument:
		m.collection(v, 0, 96+len(v.source)+v.tokens.retainedBytes())
	case *inputFailure:
		if d := v.details; d != nil {
			size := 128 + len(d.code) + len(d.path) + len(d.message) + len(d.expected) + len(d.actual)
			size += 128 * cap(v.moreDetails)
			for _, e := range v.moreDetails {
				size += len(e.code) + len(e.path) + len(e.message) + len(e.expected) + len(e.actual)
			}
			m.collection(d, 0, size)
		}
	}
}
func typedJSONNative(name string) bool {
	return name == "json.Parse" || name == "json.TryParse" || name == "result.Details" || name == "json.Decode" || name == "json.TryDecode" || name == "json.Schema" || name == "json.Encode" || name == "json.TryEncode"
}
func registerTypedJSON(mod *module) *module {
	if mod.callModes == nil {
		mod.callModes = make(map[string]nativeCallMode)
	}
	mod.callModes["Parse"] = nativeSpan
	mod.callModes["TryParse"] = nativeSpan
	mod.native["Parse"] = parseDocumentCall(false)
	mod.native["TryParse"] = parseDocumentCall(true)
	registerTypedJSONDecode(mod)
	return mod
}
func registerTypedJSONResult(mod *module) *module {
	if mod.callModes == nil {
		mod.callModes = make(map[string]nativeCallMode)
	}
	mod.callModes["Details"] = nativeSpan
	mod.native["Details"] = func(m *machine, at token.Pos, args []any) any {
		if len(args) != 1 {
			panic(wrongArgumentCount(at, "result.Details", 1, len(args)))
		}
		r, ok := args[0].(inputResult)
		if !ok {
			typedJSONArgumentError(m, at, "result.Details expects Result")
		}
		m.step(at)
		if !typedJSONFailureHasDetails(r.failure) {
			return nil
		}
		d := r.failure.details
		render := func(d *documentDiagnostic) *ordered {
			m.charge(at, 10+len(d.path)/16)
			e := newOrderedSized(false, 8)
			e.put("code", d.code)
			e.put("path", d.path)
			e.put("path_truncated", d.pathTruncated)
			e.put("start", int64(d.start))
			e.put("end", int64(d.end))
			e.put("expected", d.expected)
			e.put("actual", d.actual)
			e.put("message", d.message)
			return e
		}
		more := r.failure.moreDetails
		// The parse-only path retains the original one-detail billing.
		if len(more) > 0 {
			m.charge(at, len(more))
		}
		errors := make([]any, 1+len(more))
		errors[0] = render(d)
		for i := range more {
			errors[i+1] = render(&more[i])
		}
		out := newOrderedSized(false, 2)
		out.put("errors", &list{boxed: errors})
		out.put("truncated", r.failure.detailsTruncated)
		return out
	}
	return mod
}
func typedJSONArgumentError(m *machine, at token.Pos, message string) {
	var span token.Span
	if e := m.nativeCall; e != nil && e.At == at && len(e.Args) == 2 {
		at, span = e.Args[1].At, e.Args[1].Range
	}
	panic(&token.Diagnostic{At: at, Range: span, Code: token.InvalidValueType, Message: message})
}
func parseDocumentCall(try bool) builtin {
	name := "json.Parse"
	if try {
		name = "json.TryParse"
	}
	return func(m *machine, at token.Pos, args []any) any {
		if len(args) != 1 {
			panic(wrongArgumentCount(at, name, 1, len(args)))
		}
		s, ok := args[0].(string)
		if !ok {
			typedJSONArgumentError(m, at, name+" expects String")
		}
		r := captureInput(func() any { return parseDocument(m, at, s) })
		if try {
			return r
		}
		if r.failure != nil {
			panic(&token.Diagnostic{At: at, Code: token.InvalidJSONDocument, Message: r.failure.message})
		}
		return r.value
	}
}

type documentPathPart struct {
	key   string
	index int
	array bool
}

type documentParser struct {
	m      *machine
	at     token.Pos
	s      string
	i      int
	tokens documentIndex
	path   []documentPathPart
}

func parseDocument(m *machine, at token.Pos, s string) *jsonDocument {
	p := documentParser{m: m, at: at, s: s}
	m.charge(at, 0)
	if len(s) > sourceLimit {
		p.limit("JSON document exceeds byte limit")
	}
	// Charge validated scanning, lexical scanning and source ownership before
	// work. Periodic cancellation checks also cover long scalar lexemes.
	m.charge(at, 1+(len(s)+15)/16)
	for i, nextCheck := 0, 0; i < len(s); {
		if i >= nextCheck {
			m.charge(at, 0)
			nextCheck = i + 4096
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			p.bad("invalid_utf8", i, i+1, "valid UTF-8", "invalid byte", "invalid UTF-8")
		}
		i += n
	}
	m.charge(at, 1+(len(s)+15)/16)
	p.space()
	p.value(0)
	p.space()
	if p.i != len(s) {
		p.unexpected("end of document", "trailing content")
	}
	m.charge(at, 1+(len(s)+15)/16)
	doc := &jsonDocument{source: strings.Clone(s), tokens: p.tokens}
	m.charge(at, 0)
	return doc
}
func (p *documentParser) limit(msg string) {
	p.m.charge(p.at, 0)
	panic(&token.Diagnostic{At: p.at, Code: token.JSONDocumentLimit, Message: msg})
}
func (p *documentParser) bad(code string, start, end int, expected, actual, msg string) {
	p.m.charge(p.at, 0)
	path, truncated := boundedJSONPointer(p.path)
	message := fmt.Sprintf("%s at JSON Pointer %q, bytes [%d,%d)", msg, path, start, end)
	if truncated {
		message += " (path truncated)"
	}
	d := &documentDiagnostic{code: code, path: path, pathTruncated: truncated, message: msg, expected: expected, actual: actual, start: start, end: end}
	panic(&inputFailure{code: "invalid_json", message: message, details: d})
}
func (p *documentParser) unexpected(expected, msg string) {
	end := p.i
	actual := "end of input"
	if end < len(p.s) {
		_, n := utf8.DecodeRuneInString(p.s[end:])
		end += n
		actual = "unexpected character"
	}
	p.bad("invalid_syntax", p.i, end, expected, actual, msg)
}
func (p *documentParser) advance() {
	p.i++
	if p.i&4095 == 0 {
		p.m.charge(p.at, 0)
	}
}
func (p *documentParser) space() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\r', '\n':
			p.advance()
		default:
			return
		}
	}
}
func (p *documentParser) take(c byte) bool {
	if p.i < len(p.s) && p.s[p.i] == c {
		p.advance()
		return true
	}
	return false
}
func (p *documentParser) begin(kind documentKind) int {
	if p.tokens.count == maxDocumentTokens {
		p.limit("JSON document exceeds token limit")
	}
	p.m.step(p.at)
	return p.tokens.append(p, documentToken{start: uint32(p.i), kind: kind})
}
func (p *documentParser) end(i int) {
	tok := p.tokens.at(i)
	tok.end = uint32(p.i)
	tok.next = uint32(p.tokens.count)
}
func (p *documentParser) value(depth int) {
	if depth > maxDocumentDepth {
		p.limit("JSON document exceeds nesting limit")
	}
	p.space()
	if p.i == len(p.s) {
		p.unexpected("JSON value", "missing value")
	}
	var kind documentKind
	switch p.s[p.i] {
	case '[':
		kind = documentArray
	case '{':
		kind = documentObject
	case '"':
		kind = documentString
	case 't', 'f':
		kind = documentBool
	case 'n':
		kind = documentNull
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		kind = documentNumber
	default:
		p.unexpected("JSON value", "invalid value")
	}
	i := p.begin(kind)
	switch kind {
	case documentArray:
		p.array(depth)
	case documentObject:
		p.object(depth)
	case documentString:
		p.scanString()
	case documentBool:
		if p.s[p.i] == 't' {
			p.literal("true")
		} else {
			p.literal("false")
		}
	case documentNull:
		p.literal("null")
	case documentNumber:
		p.number()
	}
	p.end(i)
}
func (p *documentParser) literal(s string) {
	for i := 0; i < len(s); i++ {
		if !p.take(s[i]) {
			p.unexpected(s, "invalid literal")
		}
	}
}
func digit(c byte) bool { return c >= '0' && c <= '9' }
func (p *documentParser) digits() {
	if p.i == len(p.s) || !digit(p.s[p.i]) {
		p.unexpected("digit", "expected digit")
	}
	for p.i < len(p.s) && digit(p.s[p.i]) {
		p.advance()
	}
}
func (p *documentParser) number() {
	p.take('-')
	if p.take('0') {
		if p.i < len(p.s) && digit(p.s[p.i]) {
			p.unexpected("number delimiter", "leading zero")
		}
	} else {
		p.digits()
	}
	if p.take('.') {
		p.digits()
	}
	if p.take('e') || p.take('E') {
		if !p.take('+') {
			p.take('-')
		}
		p.digits()
	}
}
func (p *documentParser) hexUnit() uint16 {
	var n uint16
	for j := 0; j < 4; j++ {
		if p.i == len(p.s) {
			p.unexpected("four hex digits", "incomplete Unicode escape")
		}
		c := p.s[p.i]
		var d byte
		switch {
		case c >= '0' && c <= '9':
			d = c - '0'
		case c >= 'a' && c <= 'f':
			d = c - 'a' + 10
		case c >= 'A' && c <= 'F':
			d = c - 'A' + 10
		default:
			p.unexpected("hex digit", "invalid Unicode escape")
		}
		n = n*16 + uint16(d)
		p.advance()
	}
	return n
}
func (p *documentParser) scanString() {
	p.advance()
	for p.i < len(p.s) {
		c := p.s[p.i]
		if p.take('"') {
			return
		}
		if c < 0x20 {
			p.unexpected("escaped control character", "unescaped control character")
		}
		if c != '\\' {
			p.advance()
			continue
		}
		start := p.i
		p.advance()
		if p.i == len(p.s) {
			p.unexpected("escape", "incomplete escape")
		}
		switch p.s[p.i] {
		case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
			p.advance()
		case 'u':
			p.advance()
			n := p.hexUnit()
			if n >= 0xd800 && n <= 0xdbff {
				if len(p.s)-p.i < 2 || p.s[p.i] != '\\' || p.s[p.i+1] != 'u' {
					p.bad("invalid_surrogate", start, p.i, "low surrogate", "missing low surrogate", "unpaired high surrogate")
				}
				p.advance()
				p.advance()
				low := p.hexUnit()
				if low < 0xdc00 || low > 0xdfff {
					p.bad("invalid_surrogate", start, p.i, "low surrogate", "different code unit", "unpaired high surrogate")
				}
			} else if n >= 0xdc00 && n <= 0xdfff {
				p.bad("invalid_surrogate", start, p.i, "Unicode scalar", "low surrogate", "unpaired low surrogate")
			}
		default:
			p.unexpected("JSON escape", "invalid escape")
		}
	}
	p.unexpected("closing quote", "unterminated string")
}
func (p *documentParser) array(depth int) {
	p.advance()
	p.space()
	if p.take(']') {
		return
	}
	for j := 0; ; j++ {
		p.path = append(p.path, documentPathPart{index: j, array: true})
		p.value(depth + 1)
		p.path = p.path[:len(p.path)-1]
		p.space()
		if p.take(']') {
			return
		}
		if !p.take(',') {
			p.unexpected("comma or ]", "invalid array separator")
		}
		p.space()
	}
}
func (p *documentParser) object(depth int) {
	p.advance()
	p.space()
	if p.take('}') {
		return
	}
	seen := map[string]struct{}{}
	for {
		if p.i == len(p.s) || p.s[p.i] != '"' {
			p.unexpected("object key", "expected quoted object key")
		}
		i := p.begin(documentKey)
		start := p.i
		p.scanString()
		p.end(i)
		raw := p.s[start:p.i]
		p.m.charge(p.at, 1+(len(raw)+15)/16)
		key := raw[1 : len(raw)-1]
		if strings.ContainsRune(key, '\\') {
			// Only escaped keys need an addressable decode target. Keep the
			// direct source substring allocation-free for common plain keys.
			var decoded string
			if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
				p.bad("invalid_syntax", start, p.i, "valid object key", "invalid escape", "invalid object key")
			}
			key = decoded
		}
		p.path = append(p.path, documentPathPart{key: key})
		if _, ok := seen[key]; ok {
			p.bad("duplicate_key", start, p.i, "unique object key", "duplicate key", "duplicate object key")
		}
		seen[key] = struct{}{}
		p.space()
		if !p.take(':') {
			p.unexpected(":", "missing object colon")
		}
		p.value(depth + 1)
		p.path = p.path[:len(p.path)-1]
		p.space()
		if p.take('}') {
			return
		}
		if !p.take(',') {
			p.unexpected("comma or }", "invalid object separator")
		}
		p.space()
	}
}
