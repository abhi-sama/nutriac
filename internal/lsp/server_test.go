package lsp

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUnsavedImportDiagnostics(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "report", "report.nutria")
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(root, "main.nutria")
	save := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	save(main, "pkg main\nimport report\nfun Main(){ report.Report(); Println(1 / 0) }")
	good := "pkg report\nfun Report(){ Println(\"😀\") }"
	bad := "pkg report\nfun Report(){ Println(\"😀\", typo); Println(wrong) }"
	save(path, good)
	in, send := io.Pipe()
	receive, out := io.Pipe()
	defer in.Close()
	defer send.Close()
	defer receive.Close()
	defer out.Close()
	done := make(chan error, 1)
	go func() { done <- Serve(in, out) }()
	incoming := make(chan request, 16)
	go func() {
		r := bufio.NewReader(receive)
		for {
			msg, err := read(r)
			if err != nil {
				return
			}
			incoming <- msg
		}
	}()
	call := func(method string, id int, params any) {
		t.Helper()
		v := map[string]any{"method": method, "params": params}
		if id > 0 {
			v["id"] = id
		}
		if err := write(send, v); err != nil {
			t.Fatal(err)
		}
	}
	next := func() request {
		t.Helper()
		select {
		case msg := <-incoming:
			return msg
		case <-time.After(4 * time.Second):
			t.Fatal("no LSP response")
		}
		return request{}
	}
	uri := pathURI(path)
	call("initialize", 1, map[string]any{"rootUri": pathURI(root)})
	if string(next().ID) != "1" {
		t.Fatal("no initialize response")
	}
	call("initialized", 0, map[string]any{})
	call("textDocument/didOpen", 0, map[string]any{"textDocument": document{URI: uri, Text: good, Version: 1}})
	change := func(version int, text string) {
		t.Helper()
		call("textDocument/didChange", 0, map[string]any{"textDocument": map[string]any{"uri": uri, "version": version}, "contentChanges": []map[string]string{{"text": text}}})
	}
	check := func(version, want int) []diagnostic {
		t.Helper()
		msg := next()
		var event struct {
			URI         string
			Version     int
			Diagnostics []diagnostic
		}
		if err := json.Unmarshal(msg.Params, &event); err != nil {
			t.Fatal(err)
		}
		if msg.Method != "textDocument/publishDiagnostics" || event.URI != uri || event.Version != version || len(event.Diagnostics) != want {
			t.Fatalf("unexpected notification: %s %s", msg.Method, msg.Params)
		}
		return event.Diagnostics
	}
	change(2, bad)
	diags := check(2, 2)
	prefix := strings.Split(strings.Split(bad, "\n")[1], "typo")[0]
	if diags[0].Code != "N2001" || diags[0].Range.Start != (position{1, utf16Length(prefix)}) || diags[0].Range.End.Character-diags[0].Range.Start.Character != 4 {
		t.Fatalf("incorrect UTF-16 range: %+v", diags[0])
	}
	change(3, good)
	check(3, 0)
	badRegex := "pkg report\nimport regex\nfun Report(){ Println(\"😀\", regex.Compile(\"[\")) }"
	change(4, badRegex)
	diags = check(4, 1)
	prefix = strings.Split(strings.Split(badRegex, "\n")[2], "\"[\"")[0]
	if diags[0].Code != "N3009" || diags[0].Range.Start != (position{2, utf16Length(prefix)}) || diags[0].Range.End.Character-diags[0].Range.Start.Character != 3 {
		t.Fatalf("incorrect regex literal range: %+v", diags[0])
	}
	change(5, good)
	check(5, 0)
	shadow := "pkg report\nimport regex as x\nfun Report(){ Println(\"😀\"); let x = 6 }"
	change(6, shadow)
	diags = check(6, 1)
	prefix = strings.Split(strings.Split(shadow, "\n")[2], "x =")[0]
	if diags[0].Code != "N2005" || diags[0].Range.Start != (position{2, utf16Length(prefix)}) ||
		diags[0].Range.End.Character-diags[0].Range.Start.Character != 1 {
		t.Fatalf("incorrect shadowed import range: %+v", diags[0])
	}
	change(7, strings.Replace(shadow, "let x =", "let x_ =", 1))
	check(7, 0)
	change(8, "pkg report\nimport missing\nfun Report(){ missing.Do() }")
	diags = check(8, 1)
	if diags[0].Code != "N2012" || diags[0].Range.Start != (position{1, 7}) {
		t.Fatalf("incorrect unresolved import diagnostic: %+v", diags[0])
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != good {
		t.Fatal("editor overlay changed disk")
	}
	call("shutdown", 2, nil)
	if string(next().ID) != "2" {
		t.Fatal("no shutdown response")
	}
	call("exit", 0, nil)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestURIRestrictions(t *testing.T) {
	for _, input := range []string{"https://host/x.nutria", "file://host/x.nutria", "file:///x.nutria?remote", "file:///bad%00.nutria"} {
		if _, ok := uriPath(input); ok {
			t.Errorf("accepted %s", input)
		}
	}
}
