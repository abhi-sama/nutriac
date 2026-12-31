package lsp

import (
	"encoding/json"

	"github.com/nutria-lang/nutriac/compiler"
)

type signatureParameter struct {
	Label string `json:"label"`
}

type signatureInformation struct {
	Label         string               `json:"label"`
	Documentation string               `json:"documentation,omitempty"`
	Parameters    []signatureParameter `json:"parameters"`
}

type signatureHelp struct {
	Signatures      []signatureInformation `json:"signatures"`
	ActiveSignature int                    `json:"activeSignature"`
	ActiveParameter *int                   `json:"activeParameter,omitempty"`
}

func (s *server) signatureHelp(msg request) error {
	var args struct {
		TextDocument document
		Position     *position
	}
	if err := json.Unmarshal(msg.Params, &args); err != nil || args.Position == nil || args.TextDocument.URI == "" {
		return s.rpcError(msg.ID, -32602, "invalid signature help parameters")
	}
	// Older clients default an omitted activeParameter to zero. Suppress
	// fixed-arity excess arguments rather than claiming parameter zero.
	var result *signatureHelp
	if s.ready && !s.stopped && !s.capacityExceeded {
		entry, path, _, at, ok := s.symbolOrigin(args.TextDocument.URI, *args.Position)
		if ok {
			if found := compiler.FindNativeSignatureHelp(entry, s.sourceOverlay(), path, at); found != nil && (found.ActiveParameter >= 0 || len(found.Parameters) == 0) {
				info := signatureInformation{Label: found.Signature, Documentation: found.Documentation, Parameters: make([]signatureParameter, 0, len(found.Parameters))}
				for _, p := range found.Parameters {
					info.Parameters = append(info.Parameters, signatureParameter{Label: p})
				}
				result = &signatureHelp{Signatures: []signatureInformation{info}}
				if found.ActiveParameter >= 0 {
					result.ActiveParameter = &found.ActiveParameter
				}
			}
		}
	}
	return write(s.out, map[string]any{"id": msg.ID, "result": result})
}
