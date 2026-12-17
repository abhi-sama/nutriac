package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/nutria-lang/nutriac/internal/formatter"
	"github.com/nutria-lang/nutriac/token"
)

func runFormat(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("nutria fmt", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	write := flags.Bool("write", false, "replace the original files")
	recursive := flags.Bool("recursive", false, "format .nutria files in the given directory tree")
	format := flags.String("diagnostic-format", "text", "text or json")
	color := flags.String("color", "auto", "auto, always, or never")
	usage := func(out io.Writer) {
		fmt.Fprintln(out, "usage: nutria fmt [--write] [--diagnostic-format=text|json] [--color=auto|always|never] <file.nutria>")
		fmt.Fprintln(out, "       nutria fmt --recursive [--write] [--diagnostic-format=text|json] [--color=auto|always|never] <directory>")
		fmt.Fprintln(out, "recursive preview lists changed .nutria paths; --write applies the changes")
	}
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			usage(stdout)
			return 0
		}
		fmt.Fprintln(stderr, safeText(err.Error(), 240))
		usage(stderr)
		return 2
	}
	if flags.NArg() != 1 || (*format != "text" && *format != "json") ||
		(*color != "auto" && *color != "always" && *color != "never") {
		usage(stderr)
		return 2
	}
	path := flags.Arg(0)
	var err error
	if *recursive {
		err = formatTree(path, *write, stdout)
	} else {
		err = formatFile(path, *write, stdout)
	}
	if err != nil {
		writeDiagnostic(stderr, formatDiagnostic(path, err), *format, useColor(stderr, *color))
		return 1
	}
	return 0
}

func formatDiagnostic(path string, err error) error {
	var d *token.Diagnostic
	if errors.As(err, &d) {
		return err
	}
	return &token.Diagnostic{At: token.Pos{File: path}, Message: err.Error()}
}

func formatFile(path string, write bool, stdout io.Writer) error {
	src, info, err := readFormatFile(path)
	if err != nil {
		return err
	}
	result, err := formatter.Format(path, string(src))
	if err != nil {
		return err
	}
	if !write {
		_, err = io.WriteString(stdout, result)
		return err
	}
	if string(src) == result {
		return nil
	}
	return replaceFormatFile(path, src, info, result)
}

func readFormatFile(path string) ([]byte, os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errors.New("formatting requires a regular file, not a directory, symlink, or device")
	}
	if info.Size() > formatter.MaxSourceBytes {
		return nil, nil, fmt.Errorf("source exceeds %d byte limit", formatter.MaxSourceBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !os.SameFile(info, opened) {
		return nil, nil, errors.New("file changed while opening; retry")
	}
	data, err := io.ReadAll(io.LimitReader(f, formatter.MaxSourceBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > formatter.MaxSourceBytes {
		return nil, nil, fmt.Errorf("source exceeds %d byte limit", formatter.MaxSourceBytes)
	}
	return data, opened, nil
}

func replaceFormatFile(path string, original []byte, info os.FileInfo, result string) error {
	if info.Mode().Perm()&0222 == 0 {
		return errors.New("file is read-only; no changes written")
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".nutria-fmt-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err := tmp.WriteString(result); err != nil {
		return err
	}
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	current, currentInfo, err := readFormatFile(path)
	if err != nil {
		return err
	}
	if !os.SameFile(info, currentInfo) || info.Mode() != currentInfo.Mode() ||
		!info.ModTime().Equal(currentInfo.ModTime()) || !bytes.Equal(original, current) {
		return errors.New("file changed during formatting; no changes written")
	}
	return os.Rename(tmp.Name(), path)
}
