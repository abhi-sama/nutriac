package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/nutria-lang/nutriac/internal/formatter"
)

const (
	maxFormatTreeFiles = 4096
	maxFormatTreeBytes = 64 << 20
)

type formatEdit struct {
	path     string
	original []byte
	info     os.FileInfo
	result   string
}

func formatTree(root string, write bool, stdout io.Writer) error {
	root = filepath.Clean(root)
	info, err := os.Lstat(root)
	if err != nil {
		return formatDiagnostic(root, err)
	}
	if !info.IsDir() {
		return formatDiagnostic(root, errors.New("--recursive requires a directory, not a file or symlink"))
	}

	var edits []formatEdit
	files, inputBytes, outputBytes := 0, 0, 0
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return formatDiagnostic(path, walkErr)
		}
		if path != root && strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || filepath.Ext(entry.Name()) != ".nutria" {
			return nil
		}
		files++
		if files > maxFormatTreeFiles {
			return formatDiagnostic(path, fmt.Errorf("recursive formatting exceeds %d source files", maxFormatTreeFiles))
		}
		src, info, err := readFormatFile(path)
		if err != nil {
			return formatDiagnostic(path, err)
		}
		inputBytes += len(src)
		if inputBytes > maxFormatTreeBytes {
			return formatDiagnostic(path, errors.New("recursive formatting exceeds 64 MiB of source input"))
		}
		result, err := formatter.Format(path, string(src))
		if err != nil {
			return formatDiagnostic(path, err)
		}
		if string(src) == result {
			return nil
		}
		if !write {
			edits = append(edits, formatEdit{path: path})
			return nil
		}
		if info.Mode().Perm()&0222 == 0 {
			return formatDiagnostic(path, errors.New("file is read-only; no changes written"))
		}
		outputBytes += len(result)
		if outputBytes > maxFormatTreeBytes {
			return formatDiagnostic(path, errors.New("recursive formatting exceeds 64 MiB of changed output"))
		}
		edits = append(edits, formatEdit{path: path, original: src, info: info, result: result})
		return nil
	})
	if err != nil {
		return err
	}

	// Validate the entire plan before previewing or writing. Replacements
	// reuse the single-file race checks and are atomic per file, not per tree.
	for _, edit := range edits {
		if write {
			err = replaceFormatFile(edit.path, edit.original, edit.info, edit.result)
		} else {
			var rel string
			rel, err = filepath.Rel(root, edit.path)
			if err == nil {
				// Quote control characters and whitespace in file names.
				_, err = fmt.Fprintf(stdout, "%q\n", filepath.ToSlash(rel))
			}
		}
		if err != nil {
			return formatDiagnostic(edit.path, err)
		}
	}
	return nil
}
