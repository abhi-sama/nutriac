package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/compiler"
	"github.com/nutria-lang/nutriac/token"
)

type wireDiagnostic struct {
	Code    string      `json:"code"`
	File    string      `json:"file,omitempty"`
	Span    *token.Span `json:"span,omitempty"`
	Message string      `json:"message"`
	Hint    string      `json:"hint,omitempty"`
	Details []string    `json:"details,omitempty"`
}

// Only native script runs support --max-steps and CLI capability grants.
func withCLIRunHint(err error, policyFile bool, maxSteps int) error {
	var d *token.Diagnostic
	if !errors.As(err, &d) || (!d.MissingGrant && d.Code != token.StepLimit) {
		return err
	}
	next := *d
	switch d.Code {
	case token.StepLimit:
		if maxSteps == compiler.MaxRunSteps {
			next.Hint = fmt.Sprintf("--max-steps is already at the maximum of %d.", compiler.MaxRunSteps)
		} else {
			next.Hint = fmt.Sprintf("Set --max-steps=N before the script path (maximum %d).", compiler.MaxRunSteps)
		}
	case token.FileReadDenied:
		next.Hint = "Pass --allow-read=PATH with the exact script-relative path shown above."
		if policyFile {
			next.Hint = "Add the exact script-relative path shown above to fs.read in the capabilities file."
		}
	case token.FileCreateDenied:
		next.Hint = "Pass --allow-create=PATH with the exact script-relative path shown above."
		if policyFile {
			next.Hint = "Add the exact script-relative path shown above to fs.create in the capabilities file."
		}
	case token.InvalidEnvLookup:
		next.Hint = "Pass --allow-env=NAME with the exact variable name shown above."
		if policyFile {
			next.Hint = "Add the exact variable name shown above to env.read in the capabilities file."
		}
	case token.ClockDenied:
		next.Hint = "Pass --allow-clock before the script path to grant wall-clock reads."
		if policyFile {
			next.Hint = "Set clock.read to true in the capabilities file."
		}
	case token.NetworkDenied:
		next.Hint = "Pass --allow-net=HOST with the exact host shown above."
		if policyFile {
			next.Hint = "Add the exact host shown above with methods [\"GET\"] to net.https in the capabilities file."
		}
	default:
		return err
	}
	return &next
}

func writeDiagnostic(w io.Writer, err error, format string, color bool) {
	value := wireDiagnostic{Code: "N0000"}
	var d *token.Diagnostic
	if errors.As(err, &d) {
		value.File = displayPath(d.At.File)
		value.Message = truncate(d.Message, 240)
		value.Hint = truncate(d.Hint, 100)
		value.Details = d.Details
		if d.Code != "" {
			value.Code = d.Code
		}
		span := d.Range
		if !span.Valid() && d.At.Line > 0 && d.At.Column > 0 {
			span = token.Between(d.At, d.At.Point())
		}
		if span.Valid() {
			value.Span = &span
		}
	} else {
		value.Message = truncate(err.Error(), 240)
	}
	if format == "json" {
		encoder := json.NewEncoder(w)
		encoder.SetEscapeHTML(false)
		_ = encoder.Encode(value)
		return
	}
	red := func(s string) string {
		if color {
			return "\x1b[1;31m" + s + "\x1b[0m"
		}
		return s
	}
	if value.File != "" {
		fmt.Fprint(w, safeText(value.File, 240))
		if value.Span != nil {
			fmt.Fprintf(w, ":%d:%d", value.Span[0], value.Span[1])
		}
		fmt.Fprint(w, ": ")
	}
	fmt.Fprintf(w, "%s: %s\n", red("error["+value.Code+"]"), safeText(value.Message, 240))
	if d != nil && value.Span != nil && d.SourceLine != "" {
		span := *value.Span
		end := int(span[3])
		if span[0] != span[2] {
			end = utf8.RuneCountInString(d.SourceLine) + 1
		}
		line, offset, width := excerpt(d.SourceLine, int(span[1]), end)
		number := strconv.Itoa(int(span[0]))
		fmt.Fprintf(w, "%s | %s\n%s | %s%s\n", number, line, strings.Repeat(" ", len(number)), strings.Repeat(" ", offset), red(strings.Repeat("^", width)))
	}
	for _, line := range value.Details {
		fmt.Fprintln(w, safeText(line, 1024))
	}
	if value.Hint != "" {
		fmt.Fprintln(w, "hint:", safeText(value.Hint, 100))
	}
}

func displayPath(path string) string {
	if path == "" || !filepath.IsAbs(path) {
		return path
	}
	cwd, err := os.Getwd()
	if err != nil {
		return path
	}
	rel, err := filepath.Rel(cwd, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	return rel
}

func useColor(w io.Writer, mode string) bool {
	if mode == "always" {
		return true
	}
	if mode == "never" || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	end := limit - len("…")
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + "…"
}

func safeText(text string, limit int) string {
	return truncate(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return '�'
		}
		return r
	}, text), limit)
}

func excerpt(source string, start, end int) (line string, offset, width int) {
	runes := []rune(source)
	first := min(len(runes), max(0, start-1))
	last := min(len(runes), max(first, end-1))
	lo := max(0, first-42)
	hi := min(len(runes), lo+96)

	var b strings.Builder
	base := 0
	for _, r := range runes[:lo] {
		base += cellWidth(r, base)
	}
	col := base
	if lo > 0 {
		b.WriteRune('…')
	}
	offset = col - base
	if lo > 0 {
		offset++
	}
	for i := lo; i < hi; i++ {
		r := runes[i]
		n := cellWidth(r, col)
		if i < first {
			offset += n
		}
		if i >= first && i < last {
			width += n
		}
		switch {
		case r == '\t':
			b.WriteString(strings.Repeat(" ", n))
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029':
			b.WriteRune('�')
		default:
			b.WriteRune(r)
		}
		col += n
	}
	if hi < len(runes) {
		b.WriteRune('…')
	}
	return b.String(), offset, max(1, width)
}

func cellWidth(r rune, col int) int {
	if r == '\t' {
		return 4 - col%4
	}
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) {
		return 0
	}
	// Core wide ranges for terminal display. JSON uses rune positions,
	// independent of the terminal's grapheme or ambiguous-width rules.
	if (r >= 0x1100 && r <= 0x115f) || (r >= 0x2e80 && r <= 0xa4cf) ||
		(r >= 0xac00 && r <= 0xd7a3) || (r >= 0xf900 && r <= 0xfaff) ||
		(r >= 0xfe10 && r <= 0xfe6f) || (r >= 0xff01 && r <= 0xff60) ||
		(r >= 0xffe0 && r <= 0xffe6) || (r >= 0x1f300 && r <= 0x1faff) ||
		(r >= 0x20000 && r <= 0x3fffd) {
		return 2
	}
	return 1
}
