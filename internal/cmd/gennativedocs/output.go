package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

type generatedOutput struct {
	path string
	data []byte
}
type stagedOutput struct{ path, candidate, backup string }

// Stage candidate files and backups in the destination directories before
// replacing any destination. Each rename is atomic on supported filesystems;
// rollback covers ordinary publication failures, not concurrent writers or
// process/power loss. The independent -check detects stale mixed artifacts.
func publishOutputs(outputs []generatedOutput, check bool, rename func(string, string) error) error {
	if check {
		for _, out := range outputs {
			info, err := os.Lstat(out.path)
			if err != nil {
				return fmt.Errorf("stale generated file: %s; run go generate ./compiler", out.path)
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("generated destination is not a regular file: %s", out.path)
			}
			old, err := os.ReadFile(out.path)
			if err != nil || !bytes.Equal(old, out.data) {
				return fmt.Errorf("stale generated file: %s; run go generate ./compiler", out.path)
			}
		}
		return nil
	}
	staged := make([]stagedOutput, 0, len(outputs))
	defer func() {
		for _, s := range staged {
			if s.candidate != "" {
				_ = os.Remove(s.candidate)
			}
			if s.backup != "" {
				_ = os.Remove(s.backup)
			}
		}
	}()
	for _, out := range outputs {
		parent := filepath.Dir(out.path)
		if err := os.MkdirAll(parent, 0755); err != nil {
			return err
		}
		info, err := os.Lstat(out.path)
		exists := err == nil
		if !exists && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if exists && !info.Mode().IsRegular() {
			return fmt.Errorf("generated destination is not a regular file: %s", out.path)
		}
		s := stagedOutput{path: out.path}
		mode := fs.FileMode(0644)
		if exists {
			mode = info.Mode().Perm()
			old, err := os.ReadFile(out.path)
			if err != nil {
				return err
			}
			// Avoid replacing unchanged files, retaining timestamps and mode.
			if bytes.Equal(old, out.data) {
				continue
			}
			s.backup, err = stageFile(parent, old, mode)
			if err != nil {
				return err
			}
		}
		staged = append(staged, s)
		i := len(staged) - 1
		staged[i].candidate, err = stageFile(parent, out.data, mode)
		if err != nil {
			return err
		}
	}
	for i := range staged {
		s := &staged[i]
		if err := rename(s.candidate, s.path); err != nil {
			result := fmt.Errorf("publish %s: %w", s.path, err)
			for j := i - 1; j >= 0; j-- {
				old := &staged[j]
				var rollbackErr error
				if old.backup != "" {
					rollbackErr = rename(old.backup, old.path)
					if rollbackErr != nil {
						// Preserve the staged old bytes if rollback fails.
						result = errors.Join(result, fmt.Errorf("restore %s from %s: %w", old.path, old.backup, rollbackErr))
					}
					old.backup = ""
				} else if rollbackErr = os.Remove(old.path); rollbackErr != nil {
					result = errors.Join(result, fmt.Errorf("remove newly published %s: %w", old.path, rollbackErr))
				}
			}
			return result
		}
		s.candidate = ""
	}
	return nil
}

func stageFile(dir string, data []byte, mode fs.FileMode) (string, error) {
	f, err := os.CreateTemp(dir, ".gennativedocs-*")
	if err != nil {
		return "", err
	}
	name := f.Name()
	if err = f.Chmod(mode); err == nil {
		_, err = f.Write(data)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(name)
		return "", err
	}
	return name, nil
}
