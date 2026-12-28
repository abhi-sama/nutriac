package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRejectDuplicateKeys(t *testing.T) {
	for _, s := range []string{
		`{"x":1,"x":2}`,
		`{"x": [{"name": null, "name": "last"}]}`,
		`{"min_args":null,"MIN_ARGS":1}`,
		`{"x":1,"\u0078":2}`,
		`{"x":1} {"y":2}`,
		`{"x":[}`,
	} {
		if err := rejectDuplicateKeys([]byte(s)); err == nil {
			t.Fatalf("accepted %s", s)
		}
	}
	for _, s := range []string{`{"a":{"x":1},"b":{"x":2}}`, `{"a":[{"x":1},{"x":2}]}`, `{"x":null,"y":true,"z":"quoted \""}`} {
		if err := rejectDuplicateKeys([]byte(s)); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	if err := rejectDuplicateKeys([]byte(strings.Repeat("[", 66) + strings.Repeat("]", 66))); err == nil {
		t.Fatal("excessive nesting accepted")
	}
}
func TestGeneratorRejectsDuplicateKey(t *testing.T) {
	raw, err := os.ReadFile("../../../compiler/native_docs.json")
	if err != nil {
		t.Fatal(err)
	}
	input := strings.Replace(string(raw), `"min_args": 1`, `"min_args": null, "min_args": 1`, 1)
	if input == string(raw) {
		t.Fatal("fixture not mutated")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "compiler")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "native_docs.json"), []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestGeneratorChild$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "NUTRIA_GENERATOR_TEST_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "duplicate JSON key") {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "doc_native_generated.go")); !os.IsNotExist(err) {
		t.Fatalf("invalid source emitted output")
	}
}
