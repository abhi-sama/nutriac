package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/compiler"
)

type replTerminalReader struct {
	r       *bufio.Reader
	echo    io.Writer
	skipLF  bool
	prompt  string
	columns func() int
	dumb    bool
}

// Decode input without silently repairing invalid source bytes.
func (t *replTerminalReader) read(buffer *[utf8.UTFMax]byte) (rune, []byte, error) {
	r, n, err := t.r.ReadRune()
	if err != nil {
		return 0, nil, err
	}
	if r == utf8.RuneError && n == 1 {
		if err := t.r.UnreadRune(); err != nil {
			return 0, nil, err
		}
		b, err := t.r.ReadByte()
		buffer[0] = b
		return r, buffer[:1], err
	}
	return r, utf8.AppendRune(buffer[:0], r), nil
}

func replEchoRune(r rune) rune {
	if r == '\t' {
		return ' '
	}
	if unicode.Is(unicode.Cf, r) {
		return utf8.RuneError
	}
	return r
}

// Read the whole bracketed frame before handing anything to the evaluator.
// Control bytes in the frame are never interpreted as keys or echoed.
func (t *replTerminalReader) paste(limit int) ([]byte, bool, error) {
	var b []byte
	var buffer [utf8.UTFMax]byte
	overflow, skipLF := false, false
	for {
		r, raw, err := t.read(&buffer)
		if err != nil {
			return nil, false, err
		}
		if r == '\x1b' {
			if end, _ := t.r.Peek(5); bytes.Equal(end, []byte("[201~")) {
				_, _ = t.r.Discard(5)
				return b, overflow, nil
			}
			continue
		}
		if skipLF && r == '\n' {
			skipLF = false
			continue
		}
		skipLF = r == '\r'
		if skipLF {
			r, raw = '\n', []byte{'\n'}
		}
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			continue
		}
		if overflow || len(b)+len(raw) > limit {
			overflow = true
			continue
		}
		b = append(b, raw...)
	}
}

// Ignore unknown escape sequences, retaining at most a small key-code buffer.
func (t *replTerminalReader) key() string {
	b, err := t.r.Peek(1)
	if err != nil || (b[0] != '[' && b[0] != 'O') {
		return ""
	}
	kind, _ := t.r.ReadByte()
	var seq [16]byte
	for i := range seq {
		b, err := t.r.Peek(1)
		if err != nil || b[0] < 32 || b[0] >= 127 {
			return ""
		}
		seq[i], _ = t.r.ReadByte()
		if seq[i] >= '@' && seq[i] <= '~' {
			if kind == 'O' && i != 0 {
				return ""
			}
			return string(seq[:i+1])
		}
	}
	// Drain an overlong CSI up to its final byte, but leave input controls.
	for {
		b, err := t.r.Peek(1)
		if err != nil || b[0] < 32 || b[0] >= 127 {
			return ""
		}
		_, _ = t.r.ReadByte()
		if b[0] >= '@' && b[0] <= '~' {
			return ""
		}
	}
}

func replCoordinates(line []byte, col, columns int) (int, int) {
	row := 0
	for len(line) > 0 {
		r, n := utf8.DecodeRune(line)
		line = line[n:]
		if r == '\n' {
			row++
			col = 0
			continue
		}
		width := cellWidth(replEchoRune(r), 0)
		if width > 0 && col+width > columns {
			row++
			col = 0
		}
		col += width
	}
	return row, col
}

func (t *replTerminalReader) line() (text string, result error) {
	out := bufio.NewWriter(t.echo)
	defer func() {
		if err := out.Flush(); err != nil {
			text, result = "", err
		}
	}()
	prompt := t.prompt
	if prompt == "" {
		prompt = "nutria> "
	}
	plainPrompt := strings.NewReplacer("\x1b[1;36m", "", "\x1b[0m", "").Replace(prompt)
	promptWidth := len(plainPrompt) // Both prompt strings are ASCII.
	var line []byte
	var buffer [utf8.UTFMax]byte
	cursor := 0
	overflow := false
	moveUp := func(n int) {
		if n > 0 {
			fmt.Fprintf(out, "\x1b[%dA", n)
		}
	}
	columns := 80
	if t.columns != nil {
		if n := t.columns(); n > 0 {
			columns = n
		}
	}
	// On an edit, rewrite from the prompt through the old draft, then park
	// the cursor. Ordinary typing still echoes only the newly entered rune.
	redraw := func(oldRow int) {
		moveUp(oldRow)
		out.WriteString("\r\x1b[J")
		out.WriteString(prompt)
		for view := line; len(view) > 0; {
			r, n := utf8.DecodeRune(view)
			out.WriteRune(replEchoRune(r))
			view = view[n:]
		}
		if cursor == len(line) {
			return // Preserve the terminal's wrap-pending state at the right edge.
		}
		endRow, _ := replCoordinates(line, promptWidth, columns)
		row, col := replCoordinates(line[:cursor], promptWidth, columns)
		moveUp(endRow - row)
		fmt.Fprintf(out, "\x1b[%dG", min(col+1, columns))
	}
	insert := func(raw []byte) {
		n := len(line)
		line = append(line, raw...)
		copy(line[cursor+len(raw):], line[cursor:n])
		copy(line[cursor:], raw)
		cursor += len(raw)
	}
	for {
		if t.r.Buffered() == 0 {
			if err := out.Flush(); err != nil {
				return "", err
			}
		}
		r, raw, err := t.read(&buffer)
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
		case 3:
			if cursor != len(line) {
				cursor = len(line)
				out.WriteString("\x1b[J")
			}
			out.WriteString("^C\n")
			return "", errREPLInputCanceled
		case 4:
			if len(line) == 0 && !overflow {
				return "", io.EOF
			}
			if cursor < len(line) && !overflow {
				row, _ := replCoordinates(line[:cursor], promptWidth, columns)
				_, n := utf8.DecodeRune(line[cursor:])
				line = append(line[:cursor], line[cursor+n:]...)
				redraw(row)
			}
			continue
		case '\r', '\n':
			t.skipLF = r == '\r'
			if cursor != len(line) {
				row, _ := replCoordinates(line[:cursor], promptWidth, columns)
				cursor = len(line)
				redraw(row)
			}
			out.WriteByte('\n')
			if overflow {
				return "", errREPLLineTooLong
			}
			return string(line), nil
		case 21:
			out.WriteString("^U\n" + prompt)
			line, cursor, overflow = line[:0], 0, false
			continue
		case 27:
			key := t.key()
			if key == "200~" {
				raw, tooLong, err := t.paste(compiler.REPLInputLimit - len(line))
				if err != nil {
					return "", err
				}
				if overflow || tooLong {
					overflow = true
					continue
				}
				row, _ := replCoordinates(line[:cursor], promptWidth, columns)
				insert(raw)
				if t.dumb {
					for len(raw) != 0 {
						char, size := utf8.DecodeRune(raw)
						out.WriteRune(replEchoRune(char))
						raw = raw[size:]
					}
				} else {
					redraw(row)
				}
				continue
			}
			if overflow || t.dumb {
				continue
			}
			row, _ := replCoordinates(line[:cursor], promptWidth, columns)
			before := cursor
			switch key {
			case "D":
				if cursor > 0 {
					_, n := utf8.DecodeLastRune(line[:cursor])
					cursor -= n
				}
			case "C":
				if cursor < len(line) {
					_, n := utf8.DecodeRune(line[cursor:])
					cursor += n
				}
			case "H", "1~", "7~":
				cursor = 0
			case "F", "4~", "8~":
				cursor = len(line)
			case "3~":
				if cursor < len(line) {
					_, n := utf8.DecodeRune(line[cursor:])
					line = append(line[:cursor], line[cursor+n:]...)
					redraw(row)
				}
			}
			if before != cursor {
				redraw(row)
			}
			continue
		case 8, 127:
			if cursor > 0 && !overflow {
				row, _ := replCoordinates(line[:cursor], promptWidth, columns)
				last, n := utf8.DecodeLastRune(line[:cursor])
				line = append(line[:cursor-n], line[cursor:]...)
				cursor -= n
				if t.dumb {
					if last == '\n' {
						out.WriteByte('\n')
						out.WriteString(prompt)
						for view := line; len(view) > 0; {
							r, n := utf8.DecodeRune(view)
							out.WriteRune(replEchoRune(r))
							view = view[n:]
						}
					} else {
						for width := cellWidth(replEchoRune(last), 0); width > 0; width-- {
							out.WriteString("\b \b")
						}
					}
				} else {
					redraw(row)
				}
			}
			continue
		}
		if unicode.IsControl(r) && r != '\t' {
			continue
		}
		if overflow || len(line)+len(raw) > compiler.REPLInputLimit {
			overflow = true
			continue
		}
		if cursor == len(line) {
			insert(raw)
			out.WriteRune(replEchoRune(r))
		} else {
			row, _ := replCoordinates(line[:cursor], promptWidth, columns)
			insert(raw)
			redraw(row)
		}
	}
}
