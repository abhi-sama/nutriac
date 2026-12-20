package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/compiler"
)

type forbiddenInspectInput struct{}

func (forbiddenInspectInput) Read([]byte) (int, error) { panic("inspection consumed stdin") }

func TestInspectEffectsCLI(t *testing.T) {
	path := writeFixture(t, `pkg main
import (io/text, datetime, net/http)
fun Main() {
    Println("do not execute")
    let _ = text.TryCreate("untouched.txt", "no")
    let _ = text.TryLoad("absent.txt")
    let _ = text.ReadLine()
    let _ = http.TryGetJSON("https://invalid.example/")
    let now = datetime.Now()
}
`)
	for _, format := range []string{"text", "json"} {
		var out, errOut bytes.Buffer
		rc := runCLIWithInput([]string{"inspect", "--format=" + format, path}, forbiddenInspectInput{}, &out, &errOut)
		if rc != 0 || errOut.Len() != 0 || strings.Contains(out.String(), "do not execute") || !strings.Contains(out.String(), "stdout.write") || strings.Contains(out.String(), "console.write") {
			t.Fatalf("rc=%d stdout=%s stderr=%s", rc, out.String(), errOut.String())
		}
		if format == "json" {
			var r compiler.EffectReport
			if e := json.Unmarshal(out.Bytes(), &r); e != nil || r.SchemaVersion != 2 || len(r.Entry.Effects) != 6 {
				t.Fatalf("report=%+v err=%v", r, e)
			}
		} else if !strings.Contains(out.String(), "fs.create") || !strings.Contains(out.String(), "stdin.read") {
			t.Fatal(out.String())
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "untouched.txt")); !os.IsNotExist(err) {
		t.Fatalf("unexpected write: %v", err)
	}
}

func TestInspectEffectsCLIInvalid(t *testing.T) {
	path := writeFixture(t, "pkg main\nfun Main(){ missing() }")
	var out, errOut bytes.Buffer
	if rc := runCLI([]string{"inspect", "--format=json", path}, &out, &errOut); rc != 1 || out.Len() != 0 || !strings.Contains(errOut.String(), "N2001") {
		t.Fatalf("rc=%d out=%s err=%s", rc, out.String(), errOut.String())
	}
}

func TestInspectCLIUsage(t *testing.T) {
	path := writeFixture(t, "pkg main\nfun Main() {}")
	for _, args := range [][]string{{"inspect"}, {"inspect", "effects", path}, {"inspect", "--allow-read=secret", path}, {"inspect", "--format=xml", path}} {
		var out, errOut bytes.Buffer
		if rc := runCLI(args, &out, &errOut); rc != 2 || out.Len() != 0 || !strings.Contains(errOut.String(), "usage: nutria inspect [") {
			t.Fatalf("%v: rc=%d out=%q err=%q", args, rc, out.String(), errOut.String())
		}
	}
	var out, errOut bytes.Buffer
	if rc := runCLI([]string{"inspect", "--help"}, &out, &errOut); rc != 0 || errOut.Len() != 0 || !strings.Contains(out.String(), "usage: nutria inspect [") {
		t.Fatalf("help: rc=%d out=%q err=%q", rc, out.String(), errOut.String())
	}
}

func TestInspectResourcesCLI(t *testing.T) {
	path := writeFixture(t, `pkg main
import (collections/list,io/text)
fun Main() {
    let xs = [1,2]
    list.Append(xs,3)
    let _ = text.TryCreate("untouched.txt", "never write")
    Println("never execute")
}
`)
	for _, format := range []string{"text", "json"} {
		var out, errOut bytes.Buffer
		rc := runCLIWithInput([]string{"inspect", "--resources", "--format=" + format, path}, forbiddenInspectInput{}, &out, &errOut)
		if rc != 0 || errOut.Len() != 0 || strings.Contains(out.String(), "never execute") {
			t.Fatalf("rc=%d out=%s err=%s", rc, &out, &errOut)
		}
		if format == "text" {
			if !strings.Contains(out.String(), "list_elements <= 3") {
				t.Fatal(&out)
			}
		} else {
			var report compiler.EffectReport
			if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.SchemaVersion != 3 || report.Entry.Resources == nil ||
				report.Entry.Resources.ListElements == nil || *report.Entry.Resources.ListElements != "3" {
				t.Fatalf("%s %v", &out, err)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "untouched.txt")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	invalid := writeFixture(t, "pkg main\nfun Main() { missing() }")
	if rc := runCLI([]string{"inspect", "--resources", "--format=json", invalid}, &out, &errOut); rc != 1 || out.Len() != 0 {
		t.Fatalf("invalid resource inspection rc=%d out=%q err=%q", rc, &out, &errOut)
	}
}
