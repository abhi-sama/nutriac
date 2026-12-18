package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/nutria-lang/nutriac/compiler"
	"github.com/nutria-lang/nutriac/token"
)

var (
	errREPLLineTooLong   = errors.New("REPL input exceeds 64 KiB")
	errREPLInputCanceled = errors.New("REPL input canceled")
)

func runREPL(stdin io.Reader, stdout, stderr io.Writer, format, color string) int {
	diagnosticColor := useColor(stderr, color)
	in, inputFile := stdin.(*os.File)
	out, outputFile := stdout.(*os.File)
	prompt := inputFile && outputFile && isREPLTerminal(in) && isREPLTerminal(out)
	promptColor := prompt && useColor(stdout, color)
	if replEditableTerminal && prompt {
		bracketed := os.Getenv("TERM") != "dumb"
		cleanup, err := startREPLTerminal(in, func() {
			if bracketed {
				_, _ = io.WriteString(out, "\x1b[?2004l")
			}
		})
		if err != nil {
			writeDiagnostic(stderr, err, format, diagnosticColor)
			return 1
		}
		defer cleanup()
		if bracketed {
			if _, err := io.WriteString(out, "\x1b[?2004h"); err != nil {
				writeDiagnostic(stderr, err, format, diagnosticColor)
				return 1
			}
		}
		r := &replTerminalReader{
			r:       bufio.NewReader(in),
			echo:    out,
			columns: func() int { return replTerminalColumns(out) },
			dumb:    !bracketed,
		}
		return runREPLLoop(".", func(prompt string) (string, error) {
			r.prompt = prompt
			return r.line()
		}, out, stderr, format, diagnosticColor, true, promptColor)
	}
	return runREPLFrom(".", stdin, stdout, stderr, format, diagnosticColor, prompt, promptColor)
}

func runREPLFrom(root string, stdin io.Reader, stdout, stderr io.Writer, format string, diagnosticColor, prompt, promptColor bool) int {
	r := bufio.NewReaderSize(stdin, compiler.REPLInputLimit+2) // room for CRLF
	return runREPLLoop(root, func(_ string) (string, error) {
		line, err := r.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			for err == bufio.ErrBufferFull {
				_, err = r.ReadSlice('\n')
			}
			if err == nil || err == io.EOF {
				return "", errREPLLineTooLong
			}
		}
		text := strings.TrimSuffix(strings.TrimSuffix(string(line), "\n"), "\r")
		if len(text) > compiler.REPLInputLimit {
			return "", errREPLLineTooLong
		}
		return text, err
	}, stdout, stderr, format, diagnosticColor, prompt, promptColor)
}

// Only the interactive presenter separates output from the prompt. Explicit
// Print and piped output keep their original bytes.
type replPromptWriter struct {
	out      io.Writer
	openLine bool
}

func (w *replPromptWriter) Write(p []byte) (int, error) {
	n, err := w.out.Write(p)
	if n > 0 {
		w.openLine = p[n-1] != '\n'
	}
	return n, err
}

func (w *replPromptWriter) finishLine() error {
	if w.openLine {
		_, err := io.WriteString(w, "\n")
		return err
	}
	return nil
}

func runREPLLoop(root string, readLine func(string) (string, error), stdout, stderr io.Writer, format string, diagnosticColor, prompt, promptColor bool) int {
	report := func(err error) { writeDiagnostic(stderr, err, format, diagnosticColor) }
	var w io.Writer = stdout
	view := &replPromptWriter{out: stdout}
	if prompt {
		w = view
	}
	session, err := compiler.NewREPL(root, w)
	if err != nil {
		report(err)
		return 1
	}
	promptText, continuationText := "nutria> ", "... "
	if promptColor {
		promptText = "\x1b[1;36mnutria>\x1b[0m "
		continuationText = "\x1b[1;36m...\x1b[0m "
	}
	var pending strings.Builder
	var unfinished error
	for {
		currentPrompt := promptText
		if pending.Len() != 0 {
			currentPrompt = continuationText
		}
		if prompt {
			if err = view.finishLine(); err == nil {
				_, err = io.WriteString(stdout, currentPrompt)
			}
			if err != nil {
				report(err)
				return 1
			}
		}
		line, readErr := readLine(currentPrompt)
		switch readErr {
		case errREPLInputCanceled:
			pending.Reset()
			unfinished = nil
			continue
		case errREPLLineTooLong:
			pending.Reset()
			unfinished = nil
			report(&token.Diagnostic{At: token.Pos{File: "<repl>", Line: 1, Column: 1}, Message: readErr.Error()})
			continue
		case nil, io.EOF:
		default:
			report(readErr)
			return 1
		}
		if pending.Len() == 0 && strings.TrimSpace(line) == ":quit" {
			return 0
		}
		if !prompt {
			if line != "" {
				err = session.Eval(line)
			}
		} else if line != "" || pending.Len() != 0 && readErr != io.EOF {
			total := pending.Len() + len(line)
			if pending.Len() != 0 {
				total++
			}
			if total > compiler.REPLInputLimit {
				pending.Reset()
				unfinished = nil
				report(&token.Diagnostic{At: token.Pos{File: "<repl>", Line: 1, Column: 1}, Message: "REPL submission exceeds 64 KiB"})
				if readErr != io.EOF {
					continue
				}
				return 0
			}
			if pending.Len() != 0 {
				pending.WriteByte('\n')
			}
			pending.WriteString(line)
			var more bool
			more, err = session.SubmitInteractive(pending.String(), "", view.finishLine)
			if more && readErr != io.EOF {
				unfinished = err
				err = nil
				continue
			}
			pending.Reset()
			unfinished = nil
		} else if readErr == io.EOF && unfinished != nil {
			err = unfinished
		}
		if err != nil {
			if prompt {
				_ = view.finishLine()
			}
			report(err)
			if errors.Is(err, compiler.ErrREPLStateLimit) {
				return 1
			}
			err = nil
		}
		if readErr == io.EOF {
			if prompt {
				fmt.Fprintln(stdout)
			}
			return 0
		}
	}
}
