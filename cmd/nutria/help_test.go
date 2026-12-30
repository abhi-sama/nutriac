package main

import (
	"bytes"
	"io"
	"regexp"
	"strings"
	"testing"
)

func TestCLIHelpScreens(t *testing.T) {
	for _, tc := range []struct {
		args   []string
		want   string
		labels []string
	}{
		{[]string{"--help"}, rootHelp, []string{"Commands:", "check ", "Capabilities:", "--caps=FILE", "--version", "--tests", "except test bodies"}},
		{[]string{"-h"}, rootHelp, nil},
		{[]string{"check", "--help"}, checkHelp, []string{"--tests", "--capabilities=FILE", "--caps=FILE", "--diagnostic-format=FMT", "Legacy: nutria --check"}},
		{[]string{"test", "--help"}, testHelp, []string{"--match NAME", "--seed N", "--replay VALUES"}},
		{[]string{"fmt", "--help"}, fmtHelp, []string{"--write", "--recursive", "--color=WHEN"}},
		{[]string{"inspect", "--help"}, inspectHelp, []string{"--format=FMT"}},
		{[]string{"doc", "--help"}, docHelp, []string{"--format=FMT", "nutria doc text.Split", "nutria doc Println"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var out, errout bytes.Buffer
			if code := runCLI(tc.args, &out, &errout); code != 0 || errout.Len() != 0 || out.String() != tc.want {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, out.String(), errout.String())
			}
			if strings.Contains(out.String(), "\x1b") || strings.Contains(out.String(), "--test-fixture") {
				t.Fatal("plain help includes ANSI or an internal flag")
			}
			for _, label := range tc.labels {
				if !strings.Contains(out.String(), label) {
					t.Errorf("missing %q", label)
				}
			}
			for _, line := range strings.Split(out.String(), "\n") {
				if len(line) > 80 {
					t.Errorf("line exceeds 80 columns: %q", line)
				}
			}
		})
	}
	var out, errout bytes.Buffer
	// Preserve the existing no-argument exit status and stderr stream.
	if code := runCLI(nil, &out, &errout); code != 2 || out.Len() != 0 || errout.String() != rootHelp {
		t.Fatalf("no args: exit %d, stdout %q, stderr %q", code, out.String(), errout.String())
	}
}

func TestCLIHelpColors(t *testing.T) {
	ansi := regexp.MustCompile(`\x1b\[[0-9;]+m`)
	for _, args := range [][]string{{"--color=always", "--help"}, {"fmt", "--color=always", "--help"}, {"check", "--color=always", "--help"}} {
		var colored, plain, errout bytes.Buffer
		if code := runCLI(args, &colored, &errout); code != 0 || errout.Len() != 0 {
			t.Fatalf("exit %d: %s", code, errout.String())
		}
		if !strings.Contains(colored.String(), "\x1b[1;32m") || !strings.Contains(colored.String(), "\x1b[1;36m") {
			t.Fatal("missing heading or option colors")
		}
		plainArgs := append([]string(nil), args...)
		plainArgs[len(plainArgs)-2] = "--color=never"
		if code := runCLI(plainArgs, &plain, &errout); code != 0 || errout.Len() != 0 || ansi.ReplaceAllString(colored.String(), "") != plain.String() {
			t.Fatal("color policy changes help text")
		}
	}
	t.Setenv("NO_COLOR", "1")
	var out bytes.Buffer
	printHelp(&out, "auto", rootHelp)
	if out.String() != rootHelp {
		t.Fatal("NO_COLOR was ignored")
	}
}

func TestCLIVersion(t *testing.T) {
	old := releaseVersion
	t.Cleanup(func() { releaseVersion = old })
	for _, value := range []string{"v1.2.3", "devel"} {
		releaseVersion = value
		want := "nutria " + value + "\n"

		for _, flag := range []string{"--version", "-V"} {
			var out, errout bytes.Buffer
			if rc := runCLI([]string{flag}, &out, &errout); rc != 0 || out.String() != want || errout.Len() != 0 {
				t.Fatalf("exit %d, stdout %q, stderr %q", rc, out.String(), errout.String())
			}
		}
	}
	entry := writeFixture(t, "pkg main\nimport os/cli\nfun Main() { Println(cli.Args()[0]) }\n")
	var out, errout bytes.Buffer
	if rc := runCLI([]string{entry, "--version"}, &out, &errout); rc != 0 || out.String() != "--version\n" || errout.Len() != 0 {
		t.Fatalf("script args: exit %d, stdout %q, stderr %q", rc, out.String(), errout.String())
	}
	out.Reset()
	errout.Reset()
	if rc := runCLI([]string{"--version", entry}, &out, &errout); rc != 2 || out.Len() != 0 || errout.Len() == 0 {
		t.Fatalf("version+script: exit %d, stdout %q, stderr %q", rc, out.String(), errout.String())
	}
}

type shortHelpWriter struct{}

func (shortHelpWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestCLIHelpWriteFailures(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"--color=always", "--help"}, {"fmt", "--help"}, {"fmt", "--color=always", "--help"}, {"check", "--help"}, {"check", "--color=always", "--help"}, {"test", "--help"}, {"inspect", "--help"}, {"doc", "--help"}} {
		for _, out := range []io.Writer{failingDocWriter{}, shortHelpWriter{}} {
			var stderr bytes.Buffer
			if code := runCLI(args, out, &stderr); code != 1 || stderr.String() != "unable to write help\n" {
				t.Fatalf("%v: exit %d, stderr %q", args, code, stderr.String())
			}
		}
	}
	var stderr bytes.Buffer
	if code := runCLI([]string{"doc", "strconv.FormatInt"}, shortHelpWriter{}, &stderr); code != 1 || stderr.String() != "unable to write documentation\n" {
		t.Fatalf("short doc write: %d, %q", code, stderr.String())
	}
}
