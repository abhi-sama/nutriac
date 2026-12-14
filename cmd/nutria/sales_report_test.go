package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSalesReportCommandLineContract(t *testing.T) {
	src := filepath.Join("..", "..", "examples", "sales_report")
	root := t.TempDir()
	for _, file := range []string{"main.nutria", "summary.nutria", "report/total.nutria", "orders.json", "january.json"} {
		data, err := os.ReadFile(filepath.Join(src, file))
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	settings := filepath.Join(root, "settings.json")
	entry := filepath.Join(root, "main.nutria")
	for name, content := range map[string]string{
		"bad.json": "[{", "wrong.json": "{}", "odd name.json": `[{"cents":99}]`,
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name     string
		args     []string
		settings string
		want     string
		code     string
		message  string
	}{
		{name: "default", want: "{\"orders\":3,\"total_cents\":1999}\n"},
		{name: "alternate", args: []string{"january.json"}, want: "{\"orders\":2,\"total_cents\":4600}\n"},
		{name: "spaces preserved", args: []string{"odd name.json"}, want: "{\"orders\":1,\"total_cents\":99}\n"},
		{name: "adjustment", args: []string{"january.json"}, settings: `{"adjustment_cents":-100}`, want: "{\"orders\":2,\"total_cents\":4500}\n"},
		{name: "missing input", args: []string{"missing.json"}, code: "N4001", message: "missing.json: not_found"},
		{name: "malformed input", args: []string{"bad.json"}, code: "N4001", message: "bad.json: invalid_json"},
		{name: "invalid shape", args: []string{"wrong.json"}, code: "N3001", message: "orders expects List"},
		{name: "malformed settings", settings: "{", code: "N4001", message: "settings.json: invalid_json"},
		{name: "invalid settings type", settings: `{"adjustment_cents":"100"}`, code: "N3001", message: "adjustment expects Int"},
		{name: "extra args", args: []string{"january.json", "orders.json"}, code: "N4001", message: "usage:"},
		{name: "existing path limits", args: []string{"../orders.json"}, code: "N0000", message: "must not contain"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.settings == "" {
				if err := os.Remove(settings); err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(settings, []byte(tc.settings), 0600); err != nil {
				t.Fatal(err)
			}
			var out, stderr bytes.Buffer
			flags := []string{"--diagnostic-format=json", "--allow-read=settings.json", "--allow-read=orders.json"}
			if len(tc.args) == 1 && tc.args[0] != "../orders.json" {
				flags = append(flags, "--allow-read="+tc.args[0])
			}
			rc := runCLI(append(append(flags, entry), tc.args...), &out, &stderr)
			if tc.code == "" {
				if rc != 0 || out.String() != tc.want || stderr.Len() != 0 {
					t.Fatalf("success: code %d, stdout %q, stderr %q", rc, out.String(), stderr.String())
				}
				return
			}
			var d wireDiagnostic
			if rc != 1 || out.Len() != 0 || json.Unmarshal(stderr.Bytes(), &d) != nil ||
				d.Code != tc.code || !strings.Contains(d.Message, tc.message) {
				t.Fatalf("failure: code %d, stdout %q, stderr %q", rc, out.String(), stderr.String())
			}
		})
	}
}

func TestCLIForwardsLiteralArgsAndKeepsCheckSeparate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "main.nutria")
	src := "pkg main\nimport (enc/json, os/cli)\nfun Main() { Println(json.Dumps(cli.Args())) }\n"
	if err := os.WriteFile(p, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errout bytes.Buffer
	if rc := runCLI([]string{p, "--help", "a b", "", "café"}, &out, &errout); rc != 0 ||
		out.String() != "[\"--help\",\"a b\",\"\",\"café\"]\n" || errout.Len() != 0 {
		t.Fatalf("forwarding: code %d, stdout %q, stderr %q", rc, out.String(), errout.String())
	}
	out.Reset()
	if rc := runCLI([]string{"--check", p, "extra"}, &out, &errout); rc != 2 || out.Len() != 0 ||
		!strings.Contains(errout.String(), "usage:") {
		t.Fatalf("check: code %d, stdout %q, stderr %q", rc, out.String(), errout.String())
	}
}
