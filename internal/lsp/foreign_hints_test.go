package lsp

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/compiler"
)

func TestForeignHintsReachEditorDiagnostics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.nutria")
	for source, hint := range map[string]string{
		"pkg main\nfun Main() { if true {} else if false {} }\n": `Use "elseif" instead of "else if".`,
		"pkg main\nimport re\nfun Main() {}\n":                   `No standard package "re" exists. The closest is "regex".`,
		"pkg main\nimport math\nfun Main() { math.Sqr(4) }\n":    `Did you mean "Sqrt"?`,
	} {
		result := compiler.Check(path, map[string]string{path: source})
		if len(result.Diagnostics) != 1 {
			t.Fatalf("%q: %v", source, result.Diagnostics)
		}
		got := makeDiagnostic(result.Diagnostics[0], source).Message
		if !strings.HasSuffix(got, "\n"+hint) {
			t.Fatalf("%q: %q", source, got)
		}
	}
}
