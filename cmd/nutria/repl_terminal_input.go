package main

import (
	"bufio"
	"io"
	"unicode"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/compiler"
)

// Read from a terminal in noncanonical mode, so the kernel's much shorter
// line limit does not drop a paste before Nutria can validate it.
type replTerminalReader struct {
	r      *bufio.Reader
	echo   io.Writer
	skipLF bool
	prompt string
}

func (t *replTerminalReader) line() (text string, result error) {
	out := bufio.NewWriter(t.echo)
	defer func() {
		if err := out.Flush(); err != nil {
			text, result = "", err
		}
	}()
	emit := func(s string) error {
		_, err := out.WriteString(s)
		return err
	}
	var line []byte
	overflow := false
	esc := 0
	for {
		if t.r.Buffered() == 0 {
			if err := out.Flush(); err != nil {
				return "", err
			}
		}
		r, size, err := t.r.ReadRune()
		if err != nil {
			return string(line), err
		}
		if t.skipLF {
			t.skipLF = false
			if r == '\n' {
				continue
			}
		}
		switch r {
		case 3: // Ctrl-C cancels the pending submission.
			if err = emit("^C\n"); err != nil {
				return "", err
			}
			return "", errREPLInputCanceled
		case 4: // Ctrl-D: EOF on an empty line, otherwise submit the line.
			if len(line) == 0 && !overflow {
				return "", io.EOF
			}
			fallthrough
		case '\r', '\n':
			t.skipLF = r == '\r'
			if err = emit("\n"); err != nil {
				return "", err
			}
			if overflow {
				return "", errREPLLineTooLong
			}
			return string(line), nil
		case 21: // Ctrl-U clears the line, including an oversized paste.
			if err = emit("^U\n" + t.prompt); err != nil {
				return "", err
			}
			line, overflow, esc = line[:0], false, 0
			continue
		}
		if r == 27 { // Ignore cursor/function-key escape sequences.
			esc = 1
			continue
		}
		if esc == 1 {
			esc = 0
			if r == '[' || r == 'O' {
				esc = 2
				continue
			}
		} else if esc > 1 {
			esc++
			if r >= '@' && r <= '~' || esc > 32 {
				esc = 0
			}
			continue
		}
		switch {
		case r == 8 || r == 127:
			if len(line) > 0 && !overflow {
				last, n := utf8.DecodeLastRune(line)
				line = line[:len(line)-n]
				width := cellWidth(last, 0)
				if last == '\t' || unicode.Is(unicode.Cf, last) {
					width = 1 // these are echoed with a single safe cell
				}
				for ; width > 0; width-- {
					if err = emit("\b \b"); err != nil {
						return "", err
					}
				}
			}
		case unicode.IsControl(r) && r != '\t':
			// Avoid sending pasted control characters back to the terminal.
		default:
			if overflow || len(line)+size > compiler.REPLInputLimit {
				overflow = true
				continue
			}
			if r == utf8.RuneError && size == 1 {
				// Keep invalid bytes for the lexer to diagnose; echo safely.
				if err = t.r.UnreadRune(); err != nil {
					return "", err
				}
				b, err := t.r.ReadByte()
				if err != nil {
					return "", err
				}
				line = append(line, b)
			} else {
				line = utf8.AppendRune(line, r)
			}
			echo := r
			switch {
			case r == '\t':
				echo = ' '
			case unicode.Is(unicode.Cf, r):
				echo = utf8.RuneError
			}
			if err = emit(string(echo)); err != nil {
				return "", err
			}
		}
	}
}
