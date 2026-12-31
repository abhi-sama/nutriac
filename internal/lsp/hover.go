package lsp

import (
	"encoding/json"

	"github.com/nutria-lang/nutriac/compiler"
	"github.com/nutria-lang/nutriac/token"
)

type hoverInfo struct {
	Contents markupContent `json:"contents"`
	Range    span          `json:"range"`
}
type markupContent struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

func (s *server) hover(msg request) error {
	var args struct {
		TextDocument document  `json:"textDocument"`
		Position     *position `json:"position"`
	}
	if err := json.Unmarshal(msg.Params, &args); err != nil || args.Position == nil || args.TextDocument.URI == "" {
		return s.rpcError(msg.ID, -32602, "invalid hover parameters")
	}
	var result *hoverInfo
	if s.ready && !s.stopped && !s.capacityExceeded {
		entry, path, doc, at, ok := s.symbolOrigin(args.TextDocument.URI, *args.Position)
		if ok {
			if found := compiler.FindFunctionHover(entry, s.sourceOverlay(), path, at); found != nil {
				r := found.Range
				content := found.Signature
				if found.Documentation != "" {
					content += "\n\n" + found.Documentation
				}
				result = &hoverInfo{
					Contents: markupContent{"plaintext", content},
					Range: span{
						utf16Position(doc.Text, token.Point{Line: r[0], Column: r[1]}),
						utf16Position(doc.Text, token.Point{Line: r[2], Column: r[3]}),
					},
				}
			}
		}
	}
	return write(s.out, map[string]any{"id": msg.ID, "result": result})
}
