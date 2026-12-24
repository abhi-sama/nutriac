package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckLocalGraphAndOverlay(t *testing.T) {
	root := t.TempDir()
	entry := source(t, root, "main.nutria", `pkg main
import (io/text, report)
fun Main(){ text.Load("absent.txt"); report.Report(); Println(1 / 0) }
`)
	saved := `pkg report
fun Report() { Println("disk") }
`
	imported := source(t, root, "report/report.nutria", saved)
	if got := Check(entry, nil).Diagnostics; len(got) != 0 {
		t.Fatalf("check attempted runtime operations or rejected valid source: %v", got)
	}
	buffer := `pkg report
fun Report() { Println("😀", one_typo); Println(other_typo) }
`
	got := Check(entry, map[string]string{imported: buffer})
	if len(got.Diagnostics) != 2 || !strings.Contains(got.Diagnostics[0].Message, "one_typo") || !strings.Contains(got.Diagnostics[1].Message, "other_typo") {
		t.Fatalf("wanted two independent import diagnostics, got %v", got.Diagnostics)
	}
	for _, d := range got.Diagnostics {
		if filepath.Base(d.At.File) != "report.nutria" || got.Sources[d.At.File] != buffer {
			t.Fatalf("wrong source snapshot: %v", d)
		}
	}
	bytes, err := os.ReadFile(imported)
	if err != nil || string(bytes) != saved {
		t.Fatalf("check changed disk: %s, %v", bytes, err)
	}
	got = Check(entry, map[string]string{imported: "pkg report\nfun Report( { Println(unknown) }"})
	if len(got.Diagnostics) != 1 || strings.Contains(got.Diagnostics[0].Message, "unknown") {
		t.Fatalf("cascading errors: %v", got.Diagnostics)
	}
}

func TestCheckIndependentFilesAndMissingImport(t *testing.T) {
	root := t.TempDir()
	entry := source(t, root, "main.nutria", `pkg main
import missing
fun Main(){ missing.Report(); a = 5; Println(first) }
`)
	source(t, root, "broken.nutria", "pkg main\nfun Broken( { Println(another) }")
	source(t, root, "sibling.nutria", "pkg main\nfun Other() { Println(second) }")
	got := Check(entry, nil)
	if len(got.Diagnostics) != 5 {
		t.Fatalf("diagnostics %v", got.Diagnostics)
	}
	for _, d := range got.Diagnostics {
		if strings.Contains(d.Message, "does not export") || strings.Contains(d.Message, "another") {
			t.Fatalf("cascading diagnostic: %v", d)
		}
	}
}

func TestCheckImportedMemberName(t *testing.T) {
	root := t.TempDir()
	entry := source(t, root, "main.nutria", `pkg main
import io/text
fun Main() { text.DoesNotExist(); text.lower() }
`)
	got := Check(entry, nil).Diagnostics
	if len(got) != 2 || !strings.Contains(got[0].Message, "DoesNotExist") || !strings.Contains(got[1].Message, "lower") {
		t.Fatalf("want static imported member errors, got %v", got)
	}
}

func TestCheckTestsIsOptIn(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", "pkg main\nfun Main() {}\ntest \"t\" {}\n")
	overlay := map[string]string{entry: "pkg main\nfun Main() {}\ntest \"t\"(n: Int) { Println(n, typo) }\n"}
	// The language server shares Check, so its diagnostics stay the same.
	if got := Check(entry, overlay).Diagnostics; len(got) != 0 {
		t.Fatalf("Check included a test body: %v", got)
	}
	got := CheckWithOptions(entry, overlay, CheckOptions{Tests: true})
	if len(got.Diagnostics) != 1 || got.Diagnostics[0].Message != "undefined name typo" {
		t.Fatalf("wanted the test body diagnostic, got %v", got.Diagnostics)
	}
	if got := CheckWithOptions(entry, nil, CheckOptions{Tests: true}).Diagnostics; len(got) != 0 {
		t.Fatalf("unedited source: %v", got)
	}
}
