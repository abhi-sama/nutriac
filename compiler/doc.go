package compiler

import (
	"sort"
	"strconv"
	"strings"

	"github.com/nutria-lang/nutriac/token"
)

// Documentation is a versioned reference to the standard library. One shape
// serves every query: all packages without their exports, one package, or one
// export.
type Documentation struct {
	SchemaVersion int `json:"schema_version"`
	// Example is a complete program that introduces the language.
	Example  string        `json:"example,omitempty"`
	Packages []*PackageDoc `json:"packages"`
}

// PackageDoc describes one import path. Name qualifies its exports and is
// empty for builtin, which is not imported.
type PackageDoc struct {
	Path    string       `json:"path"`
	Name    string       `json:"name"`
	Summary string       `json:"summary"`
	Exports []*ExportDoc `json:"exports,omitempty"`
}

type ExportDoc struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"` // "function" or "type"
	Signature string `json:"signature"`
	Summary   string `json:"summary"`
	// Effects uses the categories of EffectReport.
	Effects []string `json:"effects"`
	// Grant is the CLI option that a script run needs, if any.
	Grant string `json:"grant,omitempty"`
	// CLI is false if only a Go host can grant what the call needs.
	CLI bool `json:"cli"`
}

// Document describes the standard library, or the one package or export that
// query names, as in "io/text", "text", "text.Split" or "Len".
func Document(query string) (Documentation, *token.Diagnostic) {
	doc := Documentation{SchemaVersion: 1, Packages: documentedPackages()}
	if query == "" {
		doc.Example = languageExample
		for _, pkg := range doc.Packages {
			pkg.Exports = nil
		}
		return doc, nil
	}
	near := nearName{wrong: query}
	owner, member := "", query
	if dot := strings.LastIndexByte(query, '.'); dot > 0 {
		owner, member = query[:dot], query[dot+1:]
		near.wrong = owner
	}
	unknown := &token.Diagnostic{Code: token.UnresolvedImport,
		Message: "no standard package or builtin is named " + strconv.Quote(query)}
	for _, pkg := range doc.Packages {
		if query == pkg.Path || query == pkg.Name {
			doc.Packages = []*PackageDoc{pkg}
			return doc, nil
		}
		near.offer(pkg.Path)
		near.offer(pkg.Name)
	}
	for _, pkg := range doc.Packages {
		if owner != pkg.Name && owner != pkg.Path {
			continue
		}
		if owner != "" {
			near = nearName{wrong: member}
			unknown.Code = token.UndefinedName
			unknown.Message = "package " + pkg.Path + " does not export " + strconv.Quote(member)
		}
		for _, export := range pkg.Exports {
			if member == export.Name {
				pkg.Exports = []*ExportDoc{export}
				doc.Packages = []*PackageDoc{pkg}
				return doc, nil
			}
			near.offer(export.Name)
		}
	}
	unknown.Hint = near.hint()
	if unknown.Code == token.UnresolvedImport {
		for _, path := range []string{owner, query} {
			if hint := foreignImportHint(path); hint != "" {
				unknown.Hint = hint
			}
		}
	}
	return Documentation{}, unknown
}

func documentedPackages() []*PackageDoc {
	out := []*PackageDoc{documentPackage("builtin", &module{native: core})}
	for _, standard := range standardPackages {
		out = append(out, documentPackage(standard.path, standard.build()))
	}
	return out
}

// documentPackage lists what the package really exports in this build, as
// completion does, and looks up the text for each. The search runs on into later
// packages, but finds the package's own line first. Tests require that line.
func documentPackage(path string, mod *module) *PackageDoc {
	_, section, _ := strings.Cut(standardDocs, "\n"+path+" // ")
	pkg := &PackageDoc{Path: path, Name: mod.name}
	pkg.Summary, _, _ = strings.Cut(section, "\n")
	section += jpDocs
	prefix, effectPrefix := mod.name+".", mod.name+"."
	if mod.name == "" {
		prefix, effectPrefix = "", "core."
	}
	add := func(name, kind, next string, effects effectSet) {
		export := &ExportDoc{Name: name, Kind: kind, Effects: effects.labels(), CLI: effects&effectCreate == 0}
		for _, e := range effectLabels {
			if effects&e.bit != 0 && e.grant != "" {
				export.Grant = e.grant
			}
		}
		_, line, _ := strings.Cut(section, "\n\t"+name+next)
		line, _, _ = strings.Cut(line, "\n")
		line, export.Summary, _ = strings.Cut(next+line, " // ")
		export.Signature = prefix + name + line
		pkg.Exports = append(pkg.Exports, export)
	}
	for name := range mod.native {
		effects, _ := nativeEffect(effectPrefix + name)
		add(name, "function", "(", effects)
	}
	if mod.datetime {
		add("Timestamp", "type", " ", 0)
	}
	sort.Slice(pkg.Exports, func(i, j int) bool { return pkg.Exports[i].Name < pkg.Exports[j].Name })
	return pkg
}
