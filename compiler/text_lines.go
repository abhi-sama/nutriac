package compiler

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strconv"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

const (
	textLineLimit   = 64 << 10
	textStreamLimit = 8 << 20
)

// File streams are replayable paths. A stdin stream is a handle to the one
// forward-only reader owned by the current interpreter, not a new reader.
type textLines struct {
	path  string
	at    token.Pos
	stdin bool
}

// Separate from textLines so consumers expecting Strings, such as WordCounts,
// cannot accidentally treat a terminal error as EOF.
type textTryLines struct {
	path string
	at   token.Pos
}

type textLineReader struct {
	reader *bufio.Reader
	total  int
	line   int
	eof    bool
}

func newTextLineReader(r io.Reader) *textLineReader {
	// Include room for CRLF and read at most one byte beyond the total
	// limit, so a stream that ends exactly at the limit is still valid.
	return &textLineReader{reader: bufio.NewReaderSize(io.LimitReader(r, textStreamLimit+1), textLineLimit+2)}
}

// Keep error construction out of successful native call sites.
//
//go:noinline
func stdinError(at token.Pos, operation, message string) {
	panic(&token.Diagnostic{At: at, Code: token.InvalidStdin, Message: "text." + operation + ": " + message})
}

func (m *machine) requireStdin(at token.Pos, operation string) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" || m.input == nil || m.testing || m.testFixture {
		stdinError(at, operation, "stdin is available only in a native script run, not in tests, the REPL, or the playground")
	}
	if m.stdinJSONUsed {
		stdinError(at, operation, "stdin is already owned by json.TryStdinItems")
	}
	if m.stdinActive {
		stdinError(at, operation, "another stdin reader is active")
	}
}

func (m *machine) walkStdin(at token.Pos, operation string, each func(string) bool) {
	m.requireStdin(at, operation)
	if m.stdin == nil {
		m.stdin = newTextLineReader(m.input)
	}
	m.stdinActive = true
	defer func() { m.stdinActive = false }()
	m.stdin.walk("stdin", func(_ string, format string, args ...any) {
		stdinError(at, operation, fmt.Sprintf(format, args...))
	}, each)
}

func (m *machine) readStdinLine(at token.Pos, args []any) any {
	const operation = "ReadLine"
	if len(args) != 0 {
		stdinError(at, operation, "expected no arguments; use Print for a prompt")
	}
	var line string
	found := false
	m.walkStdin(at, operation, func(value string) bool {
		line, found = value, true
		return true
	})
	if !found {
		stdinError(at, operation, "end of input; expected one line")
	}
	return line
}

func (m *machine) loopTextLines(at token.Pos, lines textLines, each func(string) bool) {
	if lines.stdin {
		m.walkStdin(at, "StdinLines", each)
		return
	}
	f := captureInput(func() any {
		openAt := at
		if m.readGrants != nil && lines.at != (token.Pos{}) {
			openAt = lines.at
		}
		return m.openInputFile(openAt, lines.path, 0)
	}).requireValue(m, at).(io.ReadCloser)
	m.readTextLines(at, lines.path, f, each)
}

func (m *machine) readTextLines(at token.Pos, path string, f io.ReadCloser, each func(string) bool) {
	defer f.Close()
	newTextLineReader(f).walk(strconv.Quote(path), func(_ string, format string, args ...any) {
		m.fail(at, "text.Lines: %s", fmt.Sprintf(format, args...))
	}, each)
}

func (m *machine) loopTryTextLines(lines textTryLines, each func(inputResult) bool) {
	opened := captureInput(func() any {
		return m.openInputFile(lines.at, lines.path, 0)
	})
	if opened.failure != nil {
		each(opened)
		return
	}
	m.readTryTextLines(lines, opened.value.(io.ReadCloser), each)
}

func (m *machine) readTryTextLines(lines textTryLines, f io.ReadCloser, each func(inputResult) bool) {
	defer f.Close()
	newTextLineReader(f).walk(strconv.Quote(lines.path), func(code, format string, args ...any) {
		message := fmt.Sprintf(format, args...)
		if code == "" {
			m.fail(lines.at, "text.TryLines: %s", message)
		}
		each(inputResult{failure: &inputFailure{code: code, message: message}})
	}, func(line string) bool { return each(inputResult{value: line}) })
}

// A blank error code marks a fatal runtime limit rather than a recoverable
// input error. Either kind ends traversal, even if the callback returns.
func (r *textLineReader) walk(subject string, fail func(string, string, ...any), each func(string) bool) {
	for !r.eof {
		raw, err := r.reader.ReadSlice('\n')
		r.total += len(raw)
		n := r.line + 1
		if r.total > textStreamLimit {
			fail("", "%s exceeds %d byte traversal limit at line %d", subject, textStreamLimit, n)
			return
		}
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			fail("", "%s line %d exceeds %d byte line limit", subject, n, textLineLimit)
			return
		case errors.Is(err, io.EOF):
			r.eof = true
			if len(raw) == 0 {
				return
			}
		case err != nil:
			fail("io_error", "cannot read %s at line %d", subject, n)
			return
		}
		line := raw
		if len(line) > 0 && line[len(line)-1] == '\n' {
			line = line[:len(line)-1]
			if len(line) > 0 && line[len(line)-1] == '\r' {
				line = line[:len(line)-1]
			}
		}
		if len(line) > textLineLimit {
			fail("", "%s line %d exceeds %d byte line limit", subject, n, textLineLimit)
			return
		}
		if !utf8.Valid(line) {
			fail("invalid_utf8", "%s line %d is not valid UTF-8", subject, n)
			return
		}
		r.line = n
		if each(string(line)) {
			return
		}
	}
}
