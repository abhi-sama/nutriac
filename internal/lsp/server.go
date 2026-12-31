package lsp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/compiler"
	"github.com/nutria-lang/nutriac/token"
)

const (
	maxDocuments    = 128
	maxOverlayBytes = 8 << 20
	editDelay       = 125 * time.Millisecond
)

type document struct {
	URI       string
	Text      string
	Version   int
	overLimit bool
}
type position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}
type span struct {
	Start position `json:"start"`
	End   position `json:"end"`
}
type server struct {
	out                io.Writer
	docs               map[string]document
	roots              []string
	published          map[string]string
	ready, stopped     bool
	capacityExceeded   bool
	completionSnippets bool
}

func Serve(in io.Reader, out io.Writer) error {
	type incoming struct {
		req request
		err error
	}
	msgs := make(chan incoming, 8)
	done := make(chan struct{})
	defer close(done)
	go func() {
		reader := bufio.NewReader(in)
		for {
			msg, err := read(reader)
			select {
			case msgs <- incoming{msg, err}:
			case <-done:
				return
			}
			if err != nil {
				return
			}
		}
	}()
	s := server{out: out, docs: make(map[string]document), published: make(map[string]string)}
	var clock *time.Timer
	var tick <-chan time.Time
	defer func() {
		if clock != nil {
			clock.Stop()
		}
	}()
	for {
		select {
		case incoming := <-msgs:
			if incoming.err != nil {
				if errors.Is(incoming.err, io.EOF) {
					return nil
				}
				return incoming.err
			}
			if incoming.req.Method == "exit" {
				if s.stopped {
					return nil
				}
				return fmt.Errorf("LSP exited without shutdown")
			}
			changed, err := s.handle(incoming.req)
			if err != nil {
				return err
			}
			if changed {
				if clock != nil {
					clock.Stop()
				}
				clock = time.NewTimer(editDelay)
				tick = clock.C
			}
		case <-tick:
			tick = nil
			if !s.stopped {
				if err := s.publish(); err != nil {
					return err
				}
			}
		}
	}
}

func (s *server) handle(msg request) (bool, error) {
	if len(msg.ID) != 0 {
		switch msg.Method {
		case "initialize":
			var args struct {
				RootURI      string                 `json:"rootUri"`
				Folders      []struct{ URI string } `json:"workspaceFolders"`
				Capabilities struct {
					TextDocument struct {
						Completion struct {
							CompletionItem struct{ SnippetSupport bool }
						}
					}
				}
			}
			if err := json.Unmarshal(msg.Params, &args); err != nil {
				return false, s.rpcError(msg.ID, -32602, "invalid initialize parameters")
			}
			for _, f := range args.Folders {
				s.addRoot(f.URI)
			}
			if len(s.roots) == 0 {
				s.addRoot(args.RootURI)
			}
			s.ready = true
			s.completionSnippets = args.Capabilities.TextDocument.Completion.CompletionItem.SnippetSupport
			return false, write(s.out, map[string]any{"id": msg.ID, "result": map[string]any{
				"capabilities": map[string]any{"positionEncoding": "utf-16", "definitionProvider": true, "hoverProvider": true, "signatureHelpProvider": map[string]any{"triggerCharacters": []string{"(", ","}, "retriggerCharacters": []string{","}}, "completionProvider": map[string]any{"triggerCharacters": []string{"."}}, "documentFormattingProvider": true, "textDocumentSync": map[string]any{"openClose": true, "change": 1, "save": true}},
				"serverInfo":   map[string]any{"name": "nutria"},
			}})
		case "textDocument/definition":
			return false, s.definition(msg)
		case "textDocument/hover":
			return false, s.hover(msg)
		case "textDocument/signatureHelp":
			return false, s.signatureHelp(msg)
		case "textDocument/completion":
			return false, s.completion(msg)
		case "textDocument/formatting":
			return false, s.formatting(msg)
		case "shutdown":
			s.stopped = true
			return false, write(s.out, map[string]any{"id": msg.ID, "result": nil})
		default:
			return false, s.rpcError(msg.ID, -32601, "method not supported")
		}
	}
	if !s.ready || s.stopped {
		return false, nil
	}
	var args struct {
		TextDocument document `json:"textDocument"`
		Changes      []struct {
			Text  string
			Range *span
		} `json:"contentChanges"`
	}
	switch msg.Method {
	case "textDocument/didOpen", "textDocument/didChange", "textDocument/didSave", "textDocument/didClose":
		if err := json.Unmarshal(msg.Params, &args); err != nil {
			return false, nil
		}
	default:
		return false, nil
	}
	path, ok := uriPath(args.TextDocument.URI)
	if !ok || !s.allowed(path) || !nutriaSource(path) {
		return false, nil
	}
	old, wasOpen := s.docs[path]
	switch msg.Method {
	case "textDocument/didOpen":
		if !wasOpen && len(s.docs) >= maxDocuments {
			// We cannot track this buffer's contents. Do not return definition
			// locations based on a saved version of a now untracked buffer.
			s.capacityExceeded = true
			return false, nil
		}
		if !s.fits(path, args.TextDocument.Text) {
			args.TextDocument.Text = "" // Invalid overlay, never fall back to saved text.
			args.TextDocument.overLimit = true
			s.docs[path] = args.TextDocument
			return true, s.tooLarge(args.TextDocument)
		}
		s.docs[path] = args.TextDocument
	case "textDocument/didChange":
		if !wasOpen || args.TextDocument.Version <= old.Version || len(args.Changes) != 1 || args.Changes[0].Range != nil {
			return false, nil
		}
		args.TextDocument.Text = args.Changes[0].Text
		if !s.fits(path, args.TextDocument.Text) {
			args.TextDocument.Text = "" // Leave an invalid overlay until the next edit or close.
			args.TextDocument.overLimit = true
			s.docs[path] = args.TextDocument
			return true, s.tooLarge(args.TextDocument)
		}
		s.docs[path] = args.TextDocument
	case "textDocument/didClose":
		delete(s.docs, path)
	case "textDocument/didSave":
	}
	return true, nil
}

func (s *server) rpcError(id json.RawMessage, code int, message string) error {
	return write(s.out, map[string]any{"id": id, "error": map[string]any{"code": code, "message": message}})
}

func (s *server) fits(path, text string) bool {
	size := len(text)
	for k, d := range s.docs {
		if k != path {
			size += len(d.Text)
		}
	}
	return size <= maxOverlayBytes
}
func (s *server) tooLarge(doc document) error {
	return write(s.out, map[string]any{"method": "window/showMessage", "params": map[string]any{"type": 2, "message": "Nutria diagnostics paused for " + doc.URI + ": open source buffers exceed 8 MiB; reopen after reducing them."}})
}

func (s *server) addRoot(uri string) {
	if path, ok := uriPath(uri); ok {
		if dir, err := filepath.EvalSymlinks(path); err == nil {
			s.roots = append(s.roots, dir)
		}
	}
}

func uriPath(uri string) (string, bool) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" || u.Opaque != "" || u.User != nil || (u.Host != "" && u.Host != "localhost") ||
		u.RawQuery != "" || u.Fragment != "" || !filepath.IsAbs(u.Path) || strings.ContainsRune(u.Path, 0) {
		return "", false
	}
	path := filepath.Clean(u.Path)
	if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		path = filepath.Join(dir, filepath.Base(path))
	}
	return path, true
}
func pathURI(path string) string { return (&url.URL{Scheme: "file", Path: path}).String() }
func inside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
func (s *server) allowed(path string) bool {
	for _, root := range s.roots {
		if inside(root, path) {
			return true
		}
	}
	return false
}
func nutriaSource(path string) bool {
	ext := filepath.Ext(path)
	return ext == ".nutria" || ext == ".nu"
}

func (s *server) entry(path string) string {
	ext := filepath.Ext(path)
	for dir := filepath.Dir(path); s.allowed(dir); dir = filepath.Dir(dir) {
		main := filepath.Join(dir, "main"+ext)
		_, inMemory := s.docs[main]
		info, err := os.Lstat(main)
		if inMemory || (err == nil && info.Mode().IsRegular()) {
			return main
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	return ""
}

type diagnostic struct {
	Range    span   `json:"range"`
	Severity int    `json:"severity"`
	Source   string `json:"source"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

func (s *server) sourceOverlay() map[string]string {
	overlay := make(map[string]string, len(s.docs))
	for path, doc := range s.docs {
		overlay[path] = doc.Text
	}
	return overlay
}

func (s *server) publish() error {
	overlay := s.sourceOverlay()
	entrySet := make(map[string]bool)
	for path := range s.docs {
		if entry := s.entry(path); entry != "" {
			entrySet[entry] = true
		}
	}
	var entries []string
	for entry := range entrySet {
		entries = append(entries, entry)
	}
	sort.Strings(entries)
	group := make(map[string][]diagnostic)
	seen := make(map[string]map[diagnostic]bool)
	if len(entries) > 8 {
		entries = entries[:8]
	}
	for _, entry := range entries {
		result := compiler.Check(entry, overlay)
		for _, d := range result.Diagnostics {
			path := d.At.File
			if !s.allowed(path) {
				continue
			}
			item := makeDiagnostic(d, result.Sources[path])
			if seen[path] == nil {
				seen[path] = make(map[diagnostic]bool)
			}
			if seen[path][item] {
				continue
			}
			seen[path][item] = true
			group[path] = append(group[path], item)
		}
	}
	for path := range s.published {
		if _, ok := group[path]; !ok {
			group[path] = []diagnostic{}
		}
	}
	next := make(map[string]string)
	for path, ds := range group {
		params := map[string]any{"uri": pathURI(path), "diagnostics": ds}
		if doc, ok := s.docs[path]; ok {
			params["uri"] = doc.URI
			params["version"] = doc.Version
		}
		fingerprint, _ := json.Marshal(params)
		if len(ds) > 0 {
			next[path] = string(fingerprint)
		}
		if s.published[path] == string(fingerprint) {
			continue
		}
		if err := write(s.out, map[string]any{"method": "textDocument/publishDiagnostics", "params": params}); err != nil {
			return err
		}
	}
	s.published = next
	return nil
}

func makeDiagnostic(d *token.Diagnostic, source string) diagnostic {
	a := d.At.Point()
	b := token.Point{Line: a.Line, Column: a.Column + 1}
	if d.Range.Valid() {
		a = token.Point{Line: d.Range[0], Column: d.Range[1]}
		b = token.Point{Line: d.Range[2], Column: d.Range[3]}
	}
	code := d.Code
	if code == "" {
		code = "N0000"
	}
	message := d.Message
	if d.Hint != "" {
		message += "\n" + d.Hint
	}
	return diagnostic{span{utf16Position(source, a), utf16Position(source, b)}, 1, "nutria", code, message}
}
func utf16Position(source string, p token.Point) position {
	if p.Line < 1 {
		return position{}
	}
	source = strings.ReplaceAll(strings.ReplaceAll(source, "\r\n", "\n"), "\r", "\n")
	for i := int32(1); i < p.Line; i++ {
		_, rest, ok := strings.Cut(source, "\n")
		if !ok {
			return position{int(i - 1), utf16Length(source)}
		}
		source = rest
	}
	line, _, _ := strings.Cut(source, "\n")
	col := 0
	if p.Line == 1 && strings.HasPrefix(line, "\ufeff") {
		line = strings.TrimPrefix(line, "\ufeff")
		col++
	}
	for i := int32(1); i < p.Column && len(line) > 0; i++ {
		r, size := utf8.DecodeRuneInString(line)
		if r > 0xffff {
			col += 2
		} else {
			col++
		}
		line = line[size:]
	}
	return position{int(p.Line - 1), col}
}

func utf16Length(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r > 0xffff {
			n++
		}
	}
	return n
}
