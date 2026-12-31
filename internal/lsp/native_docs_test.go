package lsp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeDocumentationProtocol(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "main.nutria")
	const header = "pkg main\nimport io/text as txt\n"
	const saved = header + "fun Main() {}\n"
	if err := os.WriteFile(path, []byte(saved), 0600); err != nil {
		t.Fatal(err)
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
	uri := pathURI(path)
	send("init", "initialize", map[string]any{"rootUri": pathURI(root)})
	open := func(text string) {
		send("", "textDocument/didOpen", map[string]any{"textDocument": document{URI: uri, Text: text, Version: 1}})
	}
	change := func(text string, version int) {
		send("", "textDocument/didChange", map[string]any{"textDocument": document{URI: uri, Version: version}, "contentChanges": []map[string]string{{"text": text}}})
	}
	ask := func(id, method, line string, ch int) {
		send(id, method, map[string]any{"textDocument": document{URI: uri}, "position": position{2, ch}})
	}
	const lead = "fun Main() { Println(\"🙂\", txt."
	open(header + lead + ") }\n")
	ask("completion", "textDocument/completion", lead, utf16Length(lead))
	const call = lead + "ByteLen(\"é\")) }"
	change(header+call+"\n", 2)
	ask("hover", "textDocument/hover", call, utf16Length(lead)+2)
	const sig = lead + "Contains(\"a,b\", "
	change(header+sig+") ) }\n", 3)
	ask("signature", "textDocument/signatureHelp", sig, utf16Length(sig))
	change(header+"fun Main() { let txt = {}\n    txt.Contains()\n}\n", 4)
	send("shadow", "textDocument/signatureHelp", map[string]any{"textDocument": document{URI: uri}, "position": position{3, len("    txt.Contains(")}})
	const nested = lead + "Contains("
	change(header+nested+") }\n", 5)
	ask("nested", "textDocument/signatureHelp", nested, utf16Length(nested))
	const excess = lead + "Contains(\"a\", \"b\", "
	change(header+excess+"\"extra\")) }\n", 6)
	ask("excess", "textDocument/signatureHelp", excess, utf16Length(excess))
	const zero = lead + "StdinLines("
	change(header+zero+")) }\n", 7)
	ask("zero", "textDocument/signatureHelp", zero, utf16Length(zero))
	const variadic = "fun Main() { Println(1, 2, "
	change(header+variadic+"3) }\n", 8)
	ask("variadic", "textDocument/signatureHelp", variadic, utf16Length(variadic))
	const listCall = "fun Main() { Println([txt.Contains(\"a\", "
	change(header+listCall+"]) }\n", 9)
	ask("list", "textDocument/signatureHelp", listCall, utf16Length(listCall))
	send("shutdown", "shutdown", nil)
	send("", "exit", nil)
	if err := Serve(&in, &out); err != nil {
		t.Fatal(err)
	}
	res := formattingResponses(t, &out)
	if !bytes.Contains(res["init"].Result, []byte(`"signatureHelpProvider"`)) {
		t.Fatal("missing signatureHelp capability")
	}
	var list completionList
	if err := json.Unmarshal(res["completion"].Result, &list); err != nil {
		t.Fatal(err)
	}
	var seen bool
	for _, item := range list.Items {
		if item.Label == "ByteLen" {
			seen = true
			if item.Detail != "txt.ByteLen(s: String) Int" || !strings.Contains(item.Documentation, "txt.ByteLen(\"é\") // 2") {
				t.Fatalf("completion %+v", item)
			}
		}
	}
	if !seen {
		t.Fatal("missing ByteLen")
	}
	var hover hoverInfo
	if err := json.Unmarshal(res["hover"].Result, &hover); err != nil || !strings.Contains(hover.Contents.Value, "txt.ByteLen(s: String) Int") ||
		hover.Range.Start.Character != utf16Length(lead) {
		t.Fatalf("hover %+v %v", hover, err)
	}
	var help signatureHelp
	if err := json.Unmarshal(res["signature"].Result, &help); err != nil || len(help.Signatures) != 1 ||
		help.Signatures[0].Label != "txt.Contains(s: String, part: String) Bool" ||
		len(help.Signatures[0].Parameters) != 2 || help.ActiveParameter == nil || *help.ActiveParameter != 1 {
		t.Fatalf("signature help %+v %v", help, err)
	}
	var listHelp signatureHelp
	if err := json.Unmarshal(res["list"].Result, &listHelp); err != nil || len(listHelp.Signatures) != 1 ||
		listHelp.Signatures[0].Label != "txt.Contains(s: String, part: String) Bool" ||
		listHelp.ActiveParameter == nil || *listHelp.ActiveParameter != 1 {
		t.Fatalf("list signature help %+v %v", listHelp, err)
	}
	for _, id := range []string{"nested", "variadic", "zero"} {
		var got signatureHelp
		if err := json.Unmarshal(res[id].Result, &got); err != nil || len(got.Signatures) != 1 {
			t.Fatalf("%s: %s", id, res[id].Result)
		}
		if id == "zero" {
			if got.ActiveParameter != nil || len(got.Signatures[0].Parameters) != 0 {
				t.Fatalf("zero-argument signature: %+v", got)
			}
		} else if got.ActiveParameter == nil || *got.ActiveParameter != 0 {
			t.Fatalf("%s: expected explicit parameter zero: %+v", id, got)
		}
	}
	if string(res["excess"].Result) != "null" {
		t.Fatalf("fixed-arity excess argument: %s", res["excess"].Result)
	}
	if string(res["shadow"].Result) != "null" {
		t.Fatalf("shadowed alias: %s", res["shadow"].Result)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != saved {
		t.Fatal("editor request changed disk")
	}
}
