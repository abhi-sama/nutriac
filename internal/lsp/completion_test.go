package lsp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompletionProtocol(t *testing.T) {
	root := t.TempDir()
	depPath := filepath.Join(root, "reports", "report.nutria")
	mainPath := filepath.Join(root, "main.nutria")
	if err := os.Mkdir(filepath.Dir(depPath), 0700); err != nil {
		t.Fatal(err)
	}
	const saved = "pkg reports\nfun Old() {}\n"
	const mainSaved = "pkg main\nfun Main() {}\n"
	for p, s := range map[string]string{depPath: saved, mainPath: mainSaved} {
		if err := os.WriteFile(p, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var in, out bytes.Buffer
	send := func(id, method string, params any) {
		t.Helper()
		msg := map[string]any{"method": method, "params": params}
		if id != "" {
			msg["id"] = id
		}
		if err := write(&in, msg); err != nil {
			t.Fatal(err)
		}
	}
	open := func(path, text string) {
		send("", "textDocument/didOpen", map[string]any{"textDocument": document{URI: pathURI(path), Text: text, Version: 1}})
	}
	edit := func(path, text string, version int) {
		send("", "textDocument/didChange", map[string]any{"textDocument": document{URI: pathURI(path), Version: version},
			"contentChanges": []map[string]string{{"text": text}}})
	}
	ask := func(id string, character int) {
		send(id, "textDocument/completion", map[string]any{"textDocument": document{URI: pathURI(mainPath)},
			"position": position{2, character}})
	}
	capabilities := json.RawMessage(`{"textDocument":{"completion":{"completionItem":{"snippetSupport":true}}}}`)
	send("init", "initialize", map[string]any{"rootUri": pathURI(root), "capabilities": capabilities})
	const lead = "fun Main() { Println(\"😀\", reports."
	const header = "\ufeffpkg main\r\nimport reports\r\n"
	start := utf16Length(lead)
	open(mainPath, header+lead+") }\r\n")
	open(depPath, saved)
	ask("saved", start)
	edit(depPath, "pkg reports\nfun Total(amount: Int) {}\nfun Tiny() {}\n", 2)
	ask("dirty", start)
	edit(mainPath, header+lead+"ToZed(1)) }\r\n", 2)
	ask("replace", start+2)
	ask("halfSurrogate", utf16Length("fun Main() { Println(\"")+1)
	edit(depPath, "pkg reports\nfun Total(", 3)
	ask("invalid", start+2)
	send("shutdown", "shutdown", nil)
	send("", "exit", nil)
	if err := Serve(&in, &out); err != nil {
		t.Fatal(err)
	}
	res := formattingResponses(t, &out)
	if !bytes.Contains(res["init"].Result, []byte(`"completionProvider":{"triggerCharacters":["."]}`)) {
		t.Fatalf("missing dot trigger: %s", res["init"].Result)
	}
	get := func(id string) []completionItem {
		t.Helper()
		var list completionList
		if err := json.Unmarshal(res[id].Result, &list); err != nil || list.IsIncomplete {
			t.Fatalf("%s completion list: %+v, %v", id, list, err)
		}
		return list.Items
	}
	emptyRange := span{position{2, start}, position{2, start}}
	if items := get("saved"); len(items) != 1 || items[0].TextEdit != (textEdit{emptyRange, "Old()"}) || items[0].InsertTextFormat != 0 {
		t.Fatalf("saved: %+v", items)
	}
	if items := get("dirty"); len(items) != 2 || items[1] != (completionItem{Label: "Total", Kind: 3, Detail: "fun Total(amount: Int)", InsertTextFormat: 2, TextEdit: textEdit{emptyRange, "Total($0)"}}) {
		t.Fatalf("dirty: %+v", items)
	}
	replaceRange := span{position{2, start}, position{2, start + len("ToZed")}}
	if items := get("replace"); len(items) != 1 || items[0].TextEdit != (textEdit{replaceRange, "Total"}) || items[0].InsertTextFormat != 0 {
		t.Fatalf("replace: %+v", items)
	}
	for _, id := range []string{"invalid", "halfSurrogate"} {
		if items := get(id); len(items) != 0 {
			t.Errorf("%s: %+v", id, items)
		}
	}
	for p, s := range map[string]string{depPath: saved, mainPath: mainSaved} {
		if got, err := os.ReadFile(p); err != nil || strings.Compare(string(got), s) != 0 {
			t.Errorf("completion changed disk: %q %v", got, err)
		}
	}
}

func TestNominalCompletionProtocol(t *testing.T) {
	root := t.TempDir()
	entry := filepath.Join(root, "main.nutria")
	dep := filepath.Join(root, "models", "models.nutria")
	if err := os.Mkdir(filepath.Dir(dep), 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{entry, dep} {
		if err := os.WriteFile(path, []byte("pkg main"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var in, out bytes.Buffer
	send := func(id, method string, params any) {
		t.Helper()
		msg := map[string]any{"method": method, "params": params}
		if id != "" {
			msg["id"] = id
		}
		if err := write(&in, msg); err != nil {
			t.Fatal(err)
		}
	}
	open := func(path, src string) {
		send("", "textDocument/didOpen", map[string]any{"textDocument": document{URI: pathURI(path), Text: src, Version: 1}})
	}
	edit := func(path, src string, version int) {
		send("", "textDocument/didChange", map[string]any{"textDocument": document{URI: pathURI(path), Version: version}, "contentChanges": []map[string]string{{"text": src}}})
	}
	const head = "pkg main\nimport (models as m, datetime as dt, io/text)\n"
	const lead = "fun Main() { let job = m.New(); Println(\"😀\", "
	const model = "pkg models\nrecord Job { count: Int }\nfun Job::Get(self) Int { ret self.count }\nfun Job::Add(self, n: Int) Int { ret n }\nenum Phase { Idle, Running }\nfun New() Job { ret Job { count: 0 } }"
	capabilities := json.RawMessage(`{"textDocument":{"completion":{"completionItem":{"snippetSupport":true}}}}`)
	send("init", "initialize", map[string]any{"rootUri": pathURI(root), "capabilities": capabilities})
	open(dep, model)
	open(entry, head+lead+"job.) }")
	ask := func(id, method, expr string) {
		send(id, "textDocument/"+method, map[string]any{"textDocument": document{URI: pathURI(entry)}, "position": position{2, utf16Length(lead + expr)}})
	}
	ask("members", "completion", "job.")
	edit(entry, head+lead+"job.Get()) }", 2)
	ask("goto", "definition", "job.G")
	ask("hover", "hover", "job.G")
	edit(dep, strings.ReplaceAll("\n"+model, "count", "total"), 2)
	edit(entry, head+lead+"job.) }", 3)
	ask("unsaved", "completion", "job.")
	edit(entry, head+lead+"m.Phase.) }", 4)
	ask("variants", "completion", "m.Phase.")
	edit(entry, head+lead+"dt.N) }", 5)
	ask("native", "completion", "dt.N")
	edit(entry, head+lead+"dt.N()) }", 6)
	ask("nativeParen", "completion", "dt.N")
	edit(entry, head+lead+"text.For) }", 7)
	ask("nativeVariadic", "completion", "text.For")
	send("shutdown", "shutdown", nil)
	send("", "exit", nil)
	if err := Serve(&in, &out); err != nil {
		t.Fatal(err)
	}
	res := formattingResponses(t, &out)
	items := func(id string) []completionItem {
		t.Helper()
		var list completionList
		if err := json.Unmarshal(res[id].Result, &list); err != nil {
			t.Fatal(err)
		}
		return list.Items
	}
	got := items("members")
	if len(got) != 3 || got[0].Label != "count" || got[0].Kind != 5 || got[0].TextEdit.NewText != "count" ||
		got[1].Label != "Add" || got[1].Kind != 2 || got[1].TextEdit.NewText != "Add($0)" || got[2].TextEdit.NewText != "Get()" {
		t.Fatalf("record completions: %+v", got)
	}
	if got := items("unsaved"); len(got) != 3 || got[0].Label != "total" {
		t.Fatalf("unsaved fields: %+v", got)
	}
	if got := items("variants"); len(got) != 2 || got[0].Kind != 20 || got[0].TextEdit.NewText != "Idle" || got[1].Label != "Running" {
		t.Fatalf("enum variants: %+v", got)
	}
	for id, text := range map[string]string{"native": "Now()", "nativeParen": "Now", "nativeVariadic": "Format($0)"} {
		if got := items(id); len(got) != 1 || got[0].Kind != 3 || got[0].TextEdit.NewText != text {
			t.Fatalf("%s: %+v", id, got)
		}
	}
	var definition location
	if err := json.Unmarshal(res["goto"].Result, &definition); err != nil || definition.URI != pathURI(dep) || definition.Range.Start.Line != 2 {
		t.Fatalf("definition: %+v (%v)", definition, err)
	}
	var hover hoverInfo
	if err := json.Unmarshal(res["hover"].Result, &hover); err != nil || hover.Contents.Value != "fun Job::Get(self) Int" {
		t.Fatalf("hover: %+v (%v)", hover, err)
	}
}
