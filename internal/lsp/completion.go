package lsp

import (
	"encoding/json"

	"github.com/nutria-lang/nutriac/compiler"
	"github.com/nutria-lang/nutriac/token"
)

type completionItem struct {
	Label            string   `json:"label"`
	Kind             int      `json:"kind"`
	Detail           string   `json:"detail,omitempty"`
	Documentation    string   `json:"documentation,omitempty"`
	InsertTextFormat int      `json:"insertTextFormat,omitempty"`
	TextEdit         textEdit `json:"textEdit"`
}
type completionList struct {
	IsIncomplete bool             `json:"isIncomplete"`
	Items        []completionItem `json:"items"`
}

func (s *server) completion(msg request) error {
	var args struct {
		TextDocument document
		Position     *position
	}
	if err := json.Unmarshal(msg.Params, &args); err != nil || args.Position == nil || args.TextDocument.URI == "" {
		return s.rpcError(msg.ID, -32602, "invalid completion parameters")
	}
	result := completionList{Items: []completionItem{}}
	if s.ready && !s.stopped && !s.capacityExceeded {
		entry, path, doc, at, ok := s.symbolOrigin(args.TextDocument.URI, *args.Position)
		if ok {
			result = makeCompletions(compiler.Complete(entry, s.sourceOverlay(), path, at), doc.Text, s.completionSnippets)
		}
	}
	return write(s.out, map[string]any{"id": msg.ID, "result": result})
}

func makeCompletions(found compiler.Completions, src string, snippets bool) completionList {
	result := completionList{IsIncomplete: found.Incomplete, Items: make([]completionItem, 0, len(found.Items))}
	r := found.Range
	rng := span{
		utf16Position(src, token.Point{Line: r[0], Column: r[1]}),
		utf16Position(src, token.Point{Line: r[2], Column: r[3]}),
	}
	for _, candidate := range found.Items {
		item := completionItem{Label: candidate.Name, Kind: 6, Detail: candidate.Signature, Documentation: candidate.Documentation,
			TextEdit: textEdit{Range: rng, NewText: candidate.Name}}
		if candidate.Function {
			item.Kind = 3
			if !found.HasParen {
				parentheses := "()"
				if snippets && candidate.HasArguments {
					parentheses = "($0)"
					item.InsertTextFormat = 2
				}
				item.TextEdit.NewText += parentheses
			}
		}
		switch candidate.Kind {
		case compiler.CompletionField:
			item.Kind = 5
		case compiler.CompletionMethod:
			item.Kind = 2
		case compiler.CompletionEnumMember:
			item.Kind = 20
		case compiler.CompletionRecord:
			item.Kind = 22
		case compiler.CompletionEnum:
			item.Kind = 13
		}
		result.Items = append(result.Items, item)
	}
	return result
}
