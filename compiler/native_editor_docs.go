package compiler

import (
	"strings"

	"github.com/nutria-lang/nutriac/token"
)

// nativeExample reads a bounded, curated example from the generated catalog.
func nativeExample(path, name string) string {
	_, tail, ok := strings.Cut(nativeExamples, "\n"+path+"."+name+"\t")
	if !ok {
		return ""
	}
	example, _, _ := strings.Cut(tail, "\n")
	return example
}

// editorNativeDoc is a small projection of the canonical native descriptor.
// Completion does not need to decode detailed contract/argument metadata.
type editorNativeDoc struct {
	signature     string
	documentation string
	hasArguments  bool
}

// nativeEditorDoc uses actual linked runtime exports to establish availability.
// Standard package names are unique; the package's local alias is display-only.
func nativeEditorDoc(mod *module, alias, name string) (doc editorNativeDoc, ok bool) {
	path, effectPrefix, prefix := "builtin", "core.", ""
	if mod == nil {
		if core[name] == nil {
			return doc, false
		}
	} else {
		if mod.partial || mod.ambiguous[name] || mod.hostCalls != nil || mod.native[name] == nil || mod.funcs[name] != nil {
			return doc, false
		}
		path = ""
		for _, standard := range standardPackages {
			if docPackageName(standard.path) == mod.name {
				path = standard.path
				break
			}
		}
		if path == "" {
			return doc, false
		}
		effectPrefix, prefix = mod.name+".", alias+"."
	}
	_, entries := docSection(standardDocs, path)
	signature, summary, _, _, ok := docExportLine(entries, path, name, "(")
	if !ok {
		return doc, false
	}
	doc.signature = prefix + name + signature
	doc.hasArguments = !strings.HasPrefix(signature, "()")
	example := nativeExample(path, name)
	// Examples use the default qualifier. Only rewrite the initial call,
	// never string literals or arbitrary text.
	if mod != nil && alias != mod.name && strings.HasPrefix(example, mod.name+".") {
		example = alias + example[len(mod.name):]
	}
	effects, _ := nativeEffect(effectPrefix + name)
	doc.documentation = editorDocumentation(summary, effects, example)
	return doc, true
}

func (q *definitionQuery) linkNative(use token.Pos, name string, mod *module, alias string) {
	if q.completion != nil || use.File != q.file || int32(use.Line) != q.at.Line {
		return
	}
	word := token.WordSpan(use, name)
	if q.at.Column >= word[1] && q.at.Column < word[3] {
		if doc, ok := nativeEditorDoc(mod, alias, name); ok {
			q.native, q.useRange = &doc, word
		}
	}
}

func nativeCompletion(mod *module, alias, name string) Completion {
	item := Completion{Name: name, Signature: "standard library function", Function: true, HasArguments: true}
	if doc, ok := nativeEditorDoc(mod, alias, name); ok {
		item.Signature, item.Documentation, item.HasArguments = doc.signature, doc.documentation, doc.hasArguments
	}
	return item
}

func editorDocumentation(summary string, effects effectSet, example string) string {
	var text strings.Builder
	text.WriteString(summary)
	if labels := effects.labels(); len(labels) > 0 {
		text.WriteString("\nEffects: ")
		text.WriteString(strings.Join(labels, ", "))
	}
	if grant := docGrant(effects); grant != "" {
		text.WriteString("\nNeeds: ")
		text.WriteString(grant)
	}
	if example != "" {
		text.WriteString("\n\nExample:\n")
		text.WriteString(example)
	}
	return text.String()
}
