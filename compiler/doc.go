package compiler

import (
	"encoding/json"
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
	Example   string `json:"example,omitempty"`
	// Effects uses the categories of EffectReport.
	Effects []string `json:"effects"`
	// Grant is the CLI option that a script run needs, if any.
	Grant string `json:"grant,omitempty"`
	// CLI describes the native Linux/macOS CLI, not browser/WASI authority.
	CLI bool `json:"cli"`
	// Arguments is absent for a type or an unavailable descriptor.
	Arguments *ArgumentRules `json:"arguments,omitempty"`
	// Contract is generated JSON for the audited descriptor pilot. Absent means not enriched.
	Contract json.RawMessage `json:"contract,omitempty"`
}

// Document describes the standard library, or the one package or export that
// query names, as in "io/text", "text", "text.Split" or "Len".
func Document(query string) (Documentation, *token.Diagnostic) {
	doc := Documentation{SchemaVersion: 1}
	if query == "" {
		doc.Example = languageExample
		builtin, _ := docPackageHeader("builtin", "")
		doc.Packages = append(doc.Packages, builtin)
		for _, standard := range standardPackages {
			pkg, _ := docPackageHeader(standard.path, docPackageName(standard.path))
			doc.Packages = append(doc.Packages, pkg)
		}
		for _, pkg := range doc.Packages {
			if pkg.Summary == "" {
				return Documentation{}, missingDoc(pkg.Path)
			}
		}
		return doc, nil
	}
	finish := func(pkg *PackageDoc, err *token.Diagnostic) (Documentation, *token.Diagnostic) {
		if err != nil {
			return Documentation{}, err
		}
		doc.Packages = []*PackageDoc{pkg}
		return doc, nil
	}
	if query == "builtin" {
		return finish(documentPackage("builtin", &module{native: core}, "", false))
	}
	near := nearName{wrong: query}
	owner, member := "", query
	if dot := strings.LastIndexByte(query, '.'); dot > 0 {
		owner, member = query[:dot], query[dot+1:]
		near.wrong = owner
	}
	unknown := &token.Diagnostic{Code: token.UnresolvedImport,
		Message: "no standard package or builtin is named " + strconv.Quote(query)}
	near.offer("builtin")
	near.offer("")
	var targetPath string
	var build func() *module
	for _, standard := range standardPackages {
		alias := docPackageName(standard.path)
		if query == standard.path || query == alias {
			return finish(documentPackage(standard.path, standard.build(), "", false))
		}
		near.offer(standard.path)
		near.offer(alias)
		if owner == standard.path || owner == alias {
			targetPath, build = standard.path, standard.build
		}
	}
	var mod *module
	if owner == "" || owner == "builtin" {
		targetPath, mod = "builtin", &module{native: core}
	} else if build != nil {
		mod = build()
	}
	if mod != nil {
		if owner != "" {
			near = nearName{wrong: member}
			unknown.Code = token.UndefinedName
			unknown.Message = "package " + targetPath + " does not export " + strconv.Quote(member)
		}
		if _, ok := mod.native[member]; ok || mod.datetime && member == "Timestamp" {
			return finish(documentPackage(targetPath, mod, member, true))
		}
		for name := range mod.native {
			near.offer(name)
		}
		if mod.datetime {
			near.offer("Timestamp")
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

func docPackageName(path string) string {
	return path[strings.LastIndexByte(path, '/')+1:]
}

// Limit every lookup to the selected header and its immediately following
// tab-indented lines. A missing line must not match another package's export.
func docSection(docs, path string) (summary, entries string) {
	_, section, ok := strings.Cut(docs, "\n"+path+" // ")
	if !ok {
		return "", ""
	}
	summary, _, _ = strings.Cut(section, "\n")
	lines := section[len(summary):]
	end := 0
	for strings.HasPrefix(lines[end:], "\n\t") {
		n := strings.IndexByte(lines[end+1:], '\n')
		if n < 0 {
			end = len(lines)
			break
		}
		end += 1 + n
	}
	return summary, lines[:end]
}

//go:noinline
func docPackageHeader(path, name string) (*PackageDoc, string) {
	summary, entries := docSection(standardDocs, path)
	return &PackageDoc{Path: path, Name: name, Summary: summary}, entries
}

func missingDoc(name string) *token.Diagnostic {
	return &token.Diagnostic{Code: token.ProgramFailure, Message: "missing standard documentation for " + strconv.Quote(name)}
}

func docExportLine(entries, path, name, next string) (signature, summary, rule, contract string, ok bool) {
	_, line, found := strings.Cut(entries, "\n\t"+name+next)
	if !found && path == "enc/json" {
		_, line, found = strings.Cut(jpDocs, "\n\t"+name+next)
	}
	if !found && typedJSONEnabled {
		switch path {
		case "enc/json":
			_, line, found = strings.Cut(typedJSONDocs, "\n\t"+name+next)
		case "core/result":
			_, line, found = strings.Cut(typedResultDocs, "\n\t"+name+next)
		}
	}
	if !found {
		return "", "", "", "", false
	}
	line, _, _ = strings.Cut(line, "\n")
	signature, summary, ok = strings.Cut(next+line, " // ")
	summary, rule, _ = strings.Cut(summary, " | ")
	rule, contract, _ = strings.Cut(rule, " | ")
	return signature, summary, rule, contract, ok && summary != ""
}

// Construct only the selected package/export, using runtime exports as
// the availability authority and the package-scoped text as documentation.
func documentPackage(path string, mod *module, member string, single bool) (*PackageDoc, *token.Diagnostic) {
	pkg, section := docPackageHeader(path, mod.name)
	if pkg.Summary == "" {
		return nil, missingDoc(path)
	}
	prefix, effectPrefix := mod.name+".", mod.name+"."
	if mod.name == "" {
		prefix, effectPrefix = "", "core."
	}
	add := func(name, kind, next string, effects effectSet) *token.Diagnostic {
		signature, summary, rule, contract, ok := docExportLine(section, path, name, next)
		if !ok {
			return missingDoc(path + "." + name)
		}
		export := &ExportDoc{Name: name, Kind: kind, Signature: prefix + name + signature, Summary: summary, Example: nativeExample(path, name), Effects: effects.labels(), CLI: true}
		if kind == "function" {
			export.Arguments = docArgumentRules(rule)
			if contract != "" {
				export.Contract = json.RawMessage(contract)
			}
		}
		export.Grant = docGrant(effects)
		pkg.Exports = append(pkg.Exports, export)
		return nil
	}
	if single {
		if mod.datetime && member == "Timestamp" {
			return pkg, add(member, "type", " ", 0)
		}
		effects, _ := nativeEffect(effectPrefix + member)
		return pkg, add(member, "function", "(", effects)
	}
	for name := range mod.native {
		effects, _ := nativeEffect(effectPrefix + name)
		if err := add(name, "function", "(", effects); err != nil {
			return nil, err
		}
	}
	if mod.datetime {
		if err := add("Timestamp", "type", " ", 0); err != nil {
			return nil, err
		}
	}
	sort.Slice(pkg.Exports, func(i, j int) bool { return pkg.Exports[i].Name < pkg.Exports[j].Name })
	return pkg, nil
}

// docGrant is also used by the editor projection. It describes the CLI
// requirement, not the authority of an executing program.
func docGrant(effects effectSet) (grant string) {
	for _, e := range effectLabels {
		if effects&e.bit != 0 && e.grant != "" {
			grant = e.grant
		}
	}
	return
}
