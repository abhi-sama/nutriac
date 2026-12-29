package compiler

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

const maxCreateAttempts = 128

type nativeCreateGrants struct {
	names    map[string]struct{}
	attempts int
}

// ValidateCreateGrants validates names without creating or opening any file.
func ValidateCreateGrants(names []string) error {
	for _, name := range names {
		if !validReadGrant(name) || !utf8.ValidString(name) {
			return fmt.Errorf("expected an exact relative file path for --allow-create, got %q", name)
		}
	}
	return nil
}

func (m *machine) chargeCreate(at token.Pos, contents string, attempts *int) {
	if len(contents) > sourceLimit {
		m.fail(at, "text.TryCreate contents exceed 1 MiB")
	}
	if !utf8.ValidString(contents) {
		m.fail(at, "text.TryCreate contents must be valid UTF-8")
	}
	if *attempts >= maxCreateAttempts {
		m.fail(at, "text.TryCreate: create attempt limit exceeded")
	}
	m.charge(at, 1+(len(contents)+15)/16)
	(*attempts)++
}

func createResult(path string, err error) any {
	switch {
	case err == nil:
		return true
	case errors.Is(err, fs.ErrExist):
		failInput("already_exists", "destination already exists: %q", path)
	default:
		failFile("cannot create", path, err)
	}
	return nil
}

func createDenied(at token.Pos, name string, missing bool) {
	message := "unsafe or inaccessible filesystem create path %q"
	if missing {
		message = "runner did not grant filesystem create access for %q"
	}
	message = fmt.Sprintf(message, name)
	panic(&token.Diagnostic{At: at, Code: token.FileCreateDenied, Message: message, MissingGrant: missing})
}

func (m *machine) tryCreateNative(at token.Pos, path, contents string) any {
	if !validReadGrant(path) || !utf8.ValidString(path) {
		createDenied(at, path, false)
	}
	if m.createGrants == nil {
		createDenied(at, path, true)
	}
	if _, ok := m.createGrants.names[path]; !ok {
		createDenied(at, path, true)
	}
	m.chargeCreate(at, contents, &m.createGrants.attempts)
	return captureInput(func() any {
		return createResult(path, m.createGrantedFile(at, path, strings.Split(path, "/"), contents))
	})
}
