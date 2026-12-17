package compiler

import "github.com/nutria-lang/nutriac/token"

func (m *machine) assignmentDict(at token.Pos, container any) *ordered {
	d, ok := container.(*ordered)
	if !ok || d.set {
		m.fail(at, "indexed assignment requires a list or dictionary, got %s", typeName(container))
	}
	return d
}

func (m *machine) assignIndex(at token.Pos, container, rawKey, value any) {
	d := m.assignmentDict(at, container)
	key := m.key(at, rawKey)
	if _, exists := d.items[key]; !exists && d.iterating != 0 {
		m.fail(at, "cannot insert a new dictionary key during iteration")
	}
	m.requireStorable(at, value)
	d.put(key, value)
}

func dictModule() *module {
	return &module{name: "dict", native: map[string]builtin{
		"Get": func(m *machine, at token.Pos, args []any) any {
			if len(args) != 3 {
				m.fail(at, "dict.Get expects a dictionary, key, and fallback")
			}
			d, ok := args[0].(*ordered)
			if !ok || d.set {
				m.fail(at, "dict.Get expects a dictionary, got %s", typeName(args[0]))
			}
			if value, exists := d.items[m.key(at, args[1])]; exists {
				return value
			}
			return args[2]
		},
	}}
}
