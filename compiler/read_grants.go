package compiler

import (
	"fmt"
	"path"
	"strings"

	"github.com/nutria-lang/nutriac/token"
)

// ValidateReadGrants checks names without touching the filesystem. In
// particular a grant may name an input that does not exist yet.
func ValidateReadGrants(names []string) error {
	for _, name := range names {
		if !validReadGrant(name) {
			return fmt.Errorf("expected an exact relative file path for --allow-read, got %q", name)
		}
	}
	return nil
}

func validReadGrant(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.HasPrefix(name, "../") &&
		!strings.HasPrefix(name, "/") && !strings.ContainsAny(name, "\\:\x00") &&
		path.Clean(name) == name
}

func (m *machine) requireReadGrant(at token.Pos, name string) {
	if m.readGrants == nil {
		return
	}
	if _, ok := m.readGrants[name]; !ok {
		panic(&token.Diagnostic{
			At: at, Code: token.FileReadDenied, MissingGrant: true,
			Message: fmt.Sprintf("runtime file read denied for %q", name),
		})
	}
}

func readDenied(at token.Pos, format string, args ...any) {
	panic(&token.Diagnostic{At: at, Code: token.FileReadDenied, Message: fmt.Sprintf(format, args...)})
}
