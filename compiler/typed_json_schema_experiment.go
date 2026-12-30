//go:build nutria_experimental_typed_json

package compiler

import (
	"github.com/nutria-lang/nutriac/token"
)

const typedJSONSchemaVersion = "https://json-schema.org/draft/2020-12/schema"

func schemaDocumentCall(m *machine, at token.Pos, args []any) any {
	if len(args) < 1 || len(args) > 2 {
		panic(wrongArgumentCount(at, "json.Schema", 1, len(args)))
	}
	target, ok := args[0].(*typedJSONShape)
	if !ok || target == nil {
		panic(&token.Diagnostic{At: at, Code: token.InvalidJSONTarget, Message: "json.Schema requires a static Nutria type operand"})
	}
	profile := "standard"
	if len(args) == 2 {
		profile, ok = args[1].(string)
		if !ok {
			panic(typedJSONArgumentDiagnostic(m, at, 1, "json.Schema profile must be String"))
		}
	}
	if profile != "standard" && profile != "closed_record" {
		panic(&token.Diagnostic{At: at, Code: token.InvalidJSONTarget, Message: "unsupported JSON Schema profile; expected standard or closed_record"})
	}
	if profile == "closed_record" && (target.record == nil || target.nullable) {
		panic(&token.Diagnostic{At: at, Code: token.InvalidJSONTarget, Message: "closed_record JSON Schema profile requires a non-nullable record root"})
	}
	s := emitTypedJSONSchema(m, at, target, profile)
	s.put("$schema", typedJSONSchemaVersion)
	return s
}

func emitTypedJSONSchema(m *machine, at token.Pos, s *typedJSONShape, profile string) *ordered {
	m.charge(at, 2)
	if s.nullable {
		n := *s
		n.nullable = false
		out := newOrderedSized(false, 1)
		null := newOrderedSized(false, 1)
		null.put("type", "null")
		out.put("anyOf", &list{boxed: []any{emitTypedJSONSchema(m, at, &n, profile), null}})
		return out
	}
	out := newOrdered(false)
	if s.record != nil {
		r := s.record
		m.charge(at, 2*len(r.fields))
		out.put("type", "object")
		properties := newOrderedSized(false, len(r.fields))
		required := make([]any, len(r.fields))
		for i, f := range r.fields {
			properties.put(f.Name.Text, emitTypedJSONSchema(m, at, typedJSONFieldShape(r, i), profile))
			required[i] = f.Name.Text
		}
		out.put("properties", properties)
		out.put("required", &list{boxed: required})
		out.put("additionalProperties", false)
		return out
	}
	if s.enum != nil {
		m.charge(at, len(s.enum.order))
		names := make([]any, len(s.enum.order))
		for i, e := range s.enum.order {
			names[i] = e.Text
		}
		out.put("type", "string")
		out.put("enum", &list{boxed: names})
		return out
	}
	switch s.kind {
	case "String":
		out.put("type", "string")
	case "Bool":
		out.put("type", "boolean")
	case "Int":
		out.put("type", "integer")
		out.put("minimum", int64(-1<<63))
		out.put("maximum", int64(1<<63-1))
	case "Float":
		out.put("type", "number")
		out.put("$comment", "Nutria additionally requires finite Float with exact canonical decimal round-trip; JSON Schema cannot express this local check.")
	case "List":
		out.put("type", "array")
		out.put("items", emitTypedJSONSchema(m, at, s.elem, profile))
	case "Dict":
		if profile == "closed_record" {
			panic(&token.Diagnostic{At: at, Code: token.InvalidJSONTarget, Message: "closed_record JSON Schema profile cannot represent dynamic Dict keys"})
		}
		out.put("type", "object")
		out.put("additionalProperties", emitTypedJSONSchema(m, at, s.elem, profile))
	default:
		panic("unvalidated internal JSON schema")
	}
	return out
}
