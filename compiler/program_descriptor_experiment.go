//go:build nutria_experimental_prepared_program

package compiler

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
)

type ProgramBuildIdentity struct {
	Module            string   `json:"module"`
	Version           string   `json:"version"`
	ModuleSum         string   `json:"module_sum"`
	ReplacementModule string   `json:"replacement_module,omitempty"`
	Revision          string   `json:"revision"`
	Modified          bool     `json:"modified"`
	GoVersion         string   `json:"go_version"`
	GOOS              string   `json:"goos"`
	GOARCH            string   `json:"goarch"`
	BuildTags         string   `json:"build_tags"`
	Features          []string `json:"features"`
}
type ProgramParameter struct {
	Name string `json:"name"`
	Type string `json:"type"`
}
type ProgramEntrypoint struct {
	Name       string             `json:"name"`
	Parameters []ProgramParameter `json:"parameters"`
	Return     string             `json:"return"`
	Procedure  bool               `json:"procedure"`
	Effects    EffectSummary      `json:"effects"`
}
type ProgramRecordSchema struct {
	Type   string             `json:"type"`
	Fields []ProgramParameter `json:"fields"`
}
type ProgramEnumSchema struct {
	Type     string   `json:"type"`
	Variants []string `json:"variants"`
}
type ProgramDescriptor struct {
	SchemaVersion  int                   `json:"schema_version"`
	SourceSHA256   string                `json:"source_sha256"`
	ProgramSHA256  string                `json:"program_sha256"`
	Build          ProgramBuildIdentity  `json:"build"`
	Entrypoints    []ProgramEntrypoint   `json:"entrypoints"`
	Records        []ProgramRecordSchema `json:"records"`
	Enums          []ProgramEnumSchema   `json:"enums"`
	HostModules    []ProgramHostModule   `json:"host_modules"`
	AllowedEffects []string              `json:"allowed_effects"`
}

func programBuildIdentity() ProgramBuildIdentity {
	const mod = "github.com/nutria-lang/nutriac"
	b := ProgramBuildIdentity{Module: mod, Version: "unknown", ModuleSum: "unknown", Revision: "unknown", GoVersion: runtime.Version(),
		GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, BuildTags: "unknown", Features: []string{"nutria_experimental_prepared_program"}}
	for _, f := range []struct {
		tag     string
		enabled bool
	}{
		{"nutria_experimental_vm", ExperimentalVMAvailable}, {"nutria_experimental_typed_loop", typedLoopExperimentEnabled},
		{"nutria_experimental_parallel", parallelExperimentEnabled}, {"nutria_experimental_numeric_storage", numericStorageEnabled},
		{"nutria_experimental_jsonpath", effectNoParallel != 0}, {"nutria_experimental_tail", tailEnabled},
		{"nutria_experimental_typed_json", typedJSONEnabled},
	} {
		if f.enabled {
			b.Features = append(b.Features, f.tag)
		}
	}
	sort.Strings(b.Features)
	if info, ok := debug.ReadBuildInfo(); ok {
		applyProgramModuleIdentity(&b, info)
	}
	return b
}

func applyProgramModuleIdentity(b *ProgramBuildIdentity, info *debug.BuildInfo) {
	mod := b.Module
	for _, s := range info.Settings {
		if s.Key == "-tags" {
			b.BuildTags = s.Value
		}
	}
	// A host application's VCS revision is not the compiler module's.
	if info.Main.Path == mod {
		if info.Main.Version != "" {
			b.Version = info.Main.Version
		}
		if info.Main.Sum != "" {
			b.ModuleSum = info.Main.Sum
		}
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				b.Revision = s.Value
			case "vcs.modified":
				b.Modified = s.Value == "true"
			}
		}
	} else {
		for _, dep := range info.Deps {
			if dep.Path != mod {
				continue
			}
			if dep.Replace != nil {
				b.ReplacementModule = dep.Replace.Path
				dep = dep.Replace
			}
			if dep.Version != "" {
				b.Version = dep.Version
			}
			if dep.Sum != "" {
				b.ModuleSum = dep.Sum
			}
			break
		}
	}
}

func programTypeLabel(record *recordType, enum *enumType, raw string, timestamp bool) string {
	if record != nil {
		return record.updateLabel()
	}
	if enum != nil {
		return enum.label()
	}
	if timestamp {
		return timestampContractLabel
	}
	if raw == "" {
		return "unknown"
	}
	return raw
}
func programHostTypeLabel(t *hostType) string {
	if t.record != nil {
		return t.record.updateLabel()
	}
	if t.listOf != nil {
		return "List<" + programHostTypeLabel(t.listOf) + ">"
	}
	return t.name
}
func (p *Program) finalizeDescriptor(source string, allowed []string, effects map[string]EffectSummary) {
	sourceDigest := sha256.Sum256([]byte(source))
	d := ProgramDescriptor{SchemaVersion: 1, SourceSHA256: hex.EncodeToString(sourceDigest[:]), Build: programBuildIdentity(),
		Entrypoints: make([]ProgramEntrypoint, 0, len(p.entries)), Records: make([]ProgramRecordSchema, 0, len(p.recordTypes)),
		Enums: make([]ProgramEnumSchema, 0, len(p.enumTypes)), HostModules: cloneProgramSchema(p.schema), AllowedEffects: slices.Clone(allowed)}
	sort.Strings(d.AllowedEffects)
	for name, fn := range p.entries {
		entry := ProgramEntrypoint{Name: name, Procedure: name == "Main", Parameters: make([]ProgramParameter, len(fn.decl.Params)), Effects: effects[name]}
		for _, c := range fn.contracts {
			entry.Parameters[c.slot] = ProgramParameter{Name: fn.decl.Params[c.slot].Text, Type: c.typedShapeLabel(programTypeLabel(c.record, c.enum, c.kind, c.timestamp))}
		}
		if !entry.Procedure {
			entry.Return = fn.typedReturn.typedShapeLabel(programTypeLabel(fn.returnRecord, fn.returnEnum, fn.decl.Return.Type.Text, fn.returnTimestamp))
		}
		d.Entrypoints = append(d.Entrypoints, entry)
	}
	sort.Slice(d.Entrypoints, func(i, j int) bool { return d.Entrypoints[i].Name < d.Entrypoints[j].Name })
	for name, kind := range p.recordTypes {
		r := ProgramRecordSchema{Type: name, Fields: make([]ProgramParameter, len(kind.fields))}
		for i, f := range kind.fields {
			typ := kind.typedFieldLabel(i, programTypeLabel(kind.fieldRecords[i], kind.fieldEnums[i], f.Contract.Text, kind.fieldTimestamps[i]))
			if host := p.hostRecords[kind]; host != nil {
				typ = programHostTypeLabel(host.fields[i])
			}
			r.Fields[i] = ProgramParameter{Name: f.Name.Text, Type: typ}
		}
		d.Records = append(d.Records, r)
	}
	sort.Slice(d.Records, func(i, j int) bool { return d.Records[i].Type < d.Records[j].Type })
	for name, kind := range p.enumTypes {
		e := ProgramEnumSchema{Type: name, Variants: make([]string, len(kind.order))}
		for i, v := range kind.order {
			e.Variants[i] = v.Text
		}
		d.Enums = append(d.Enums, e)
	}
	sort.Slice(d.Enums, func(i, j int) bool { return d.Enums[i].Type < d.Enums[j].Type })
	sort.Slice(d.HostModules, func(i, j int) bool { return d.HostModules[i].Path < d.HostModules[j].Path })
	for i := range d.HostModules {
		mod := &d.HostModules[i]
		sort.Slice(mod.Records, func(i, j int) bool { return mod.Records[i].Name < mod.Records[j].Name })
		sort.Slice(mod.Functions, func(i, j int) bool { return mod.Functions[i].Name < mod.Functions[j].Name })
		for i := range mod.Functions {
			sort.Strings(mod.Functions[i].Effects)
		}
	}
	// Struct-only JSON, canonical slice order. Digest includes the exact
	// source, entry set, signatures, allowlist, and reported build identity.
	// It is not a proof of provenance or a capability-bearing receipt.
	raw, err := json.Marshal(d)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(raw)
	d.ProgramSHA256 = hex.EncodeToString(sum[:])
	p.descriptor = d
}

func cloneProgramSchema(schema []ProgramHostModule) []ProgramHostModule {
	out := slices.Clone(schema)
	for i := range out {
		out[i].Records = slices.Clone(out[i].Records)
		for j := range out[i].Records {
			out[i].Records[j].Fields = slices.Clone(out[i].Records[j].Fields)
		}
		out[i].Functions = slices.Clone(out[i].Functions)
		for j := range out[i].Functions {
			f := &out[i].Functions[j]
			f.Params = slices.Clone(f.Params)
			f.Effects = slices.Clone(f.Effects)
		}
	}
	return out
}

// Descriptor returns a detached copy; callers cannot change checked
// metadata through it. Build fields are explicit "unknown" when the Go
// build did not include compiler-module provenance.
func (p *Program) Descriptor() ProgramDescriptor {
	if p == nil {
		return ProgramDescriptor{}
	}
	d := p.descriptor
	d.Build.Features = slices.Clone(d.Build.Features)
	d.Entrypoints = slices.Clone(d.Entrypoints)
	for i := range d.Entrypoints {
		d.Entrypoints[i].Parameters = slices.Clone(d.Entrypoints[i].Parameters)
		d.Entrypoints[i].Effects.Effects = slices.Clone(d.Entrypoints[i].Effects.Effects)
	}
	d.Records = slices.Clone(d.Records)
	for i := range d.Records {
		d.Records[i].Fields = slices.Clone(d.Records[i].Fields)
	}
	d.Enums = slices.Clone(d.Enums)
	for i := range d.Enums {
		d.Enums[i].Variants = slices.Clone(d.Enums[i].Variants)
	}
	d.HostModules = cloneProgramSchema(d.HostModules)
	d.AllowedEffects = slices.Clone(d.AllowedEffects)
	return d
}
