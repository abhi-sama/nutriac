package main

import (
	"bufio"
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/compiler"
)

func TestREPLTerminalReader(t *testing.T) {
	long := `Len("` + strings.Repeat("x", 1500) + `")`
	big := strings.Repeat("x", compiler.REPLInputLimit+1)
	in := "part\x03let\tcafé = 7\r\n" + long + "\n" + big +
		"\n" + "café\x7fe\x1b[A\n" + "bad\x15" + "2\x04\x04"
	var console bytes.Buffer
	term := &replTerminalReader{r: bufio.NewReader(strings.NewReader(in)), echo: &console, prompt: "nutria> "}
	check := func(value string, err error) {
		t.Helper()
		if line, actual := term.line(); line != value || actual != err {
			t.Fatalf("line %q error %v; want %q %v", line, actual, value, err)
		}
	}
	check("", errREPLInputCanceled)
	check("let\tcafé = 7", nil)
	check(long, nil)
	check("", errREPLLineTooLong)
	check("cafe", nil)
	check("2", nil)
	check("", io.EOF)
	if !strings.Contains(console.String(), "^C\nlet café = 7") ||
		!strings.Contains(console.String(), "^U\nnutria> ") || strings.Contains(console.String(), "\x1b") {
		t.Fatal("expected visible editing without echoed control sequences")
	}
}

func TestREPLTerminalReaderDoesNotRewriteInvalidUTF8(t *testing.T) {
	var console bytes.Buffer
	term := &replTerminalReader{r: bufio.NewReader(strings.NewReader("\xff\n")), echo: &console, prompt: "nutria> "}
	if line, err := term.line(); line != "\xff" || err != nil || console.String() != "�\n" {
		t.Fatalf("line %q echo %q error %v", line, console.String(), err)
	}
}
