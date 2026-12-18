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
	markerColor := prompt && useColor(stdout, color)
	if replEditableTerminal && prompt {
		cleanup, err := startREPLTerminal(in)
		if err != nil {
			writeDiagnostic(stderr, err, format, diagnosticColor)
			return 1
		}
		defer cleanup()
		r := &replTerminalReader{r: bufio.NewReader(in), echo: out}
		return runREPLLoop(".", r.line, out, stderr, format, diagnosticColor, true, markerColor)
	}
	return runREPLFrom(".", stdin, stdout, stderr, format, diagnosticColor, prompt, markerColor)
}

func runREPLFrom(root string, stdin io.Reader, stdout, stderr io.Writer, format string, diagnosticColor, prompt, markerColor bool) int {
	r := bufio.NewReaderSize(stdin, compiler.REPLInputLimit+2) // room for CRLF
	return runREPLLoop(root, func() (string, error) {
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
	}, stdout, stderr, format, diagnosticColor, prompt, markerColor)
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

func runREPLLoop(root string, readLine func() (string, error), stdout, stderr io.Writer, format string, diagnosticColor, prompt, markerColor bool) int {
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
	eval := session.Eval
	promptText := "nutria> "
	if prompt {
		marker := "=> "
		if markerColor {
			promptText = "\x1b[1;36mnutria>\x1b[0m "
			marker = "\x1b[36m=>\x1b[0m "
		}
		eval = func(line string) error { return session.EvalInteractive(line, marker, view.finishLine) }
	}
	for {
		if prompt {
			if err = view.finishLine(); err == nil {
				_, err = io.WriteString(stdout, promptText)
			}
			if err != nil {
				report(err)
				return 1
			}
		}
		line, readErr := readLine()
		switch readErr {
		case errREPLInputCanceled:
			continue
		case errREPLLineTooLong:
			report(&token.Diagnostic{At: token.Pos{File: "<repl>", Line: 1, Column: 1}, Message: readErr.Error()})
			continue
		case nil, io.EOF:
		default:
			report(readErr)
			return 1
		}
		if strings.TrimSpace(line) == ":quit" {
			return 0
		}
		if line != "" {
			if err = eval(line); err != nil {
				if prompt {
					_ = view.finishLine()
				}
				report(err)
				if errors.Is(err, compiler.ErrREPLStateLimit) {
					return 1
				}
			}
		}
		if readErr == io.EOF {
			if prompt {
				fmt.Fprintln(stdout)
			}
			return 0
		}
	}
}
