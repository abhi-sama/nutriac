package compiler

type replStateFrame struct {
	value any // a list, tuple, record, or ordered collection
	next  int
}

type replStateMeter struct {
	budget int
	seen   map[any]struct{}
	stack  []replStateFrame
}

func replStateFits(locals map[string]any, imports map[string]*module) bool {
	var small [16]replStateFrame
	m := replStateMeter{
		budget: replStateLimit,
		seen:   make(map[any]struct{}),
		stack:  small[:0],
	}
	for name := range imports {
		m.budget -= 1024 + len(name)
	}
	for name, v := range locals {
		m.budget -= 32 + len(name)
		if m.budget < 0 {
			return false
		}
		m.visit(v)
		// Track one cursor per ancestor instead of copying every unvisited
		// element of a wide collection onto the pending stack.
		for len(m.stack) != 0 && m.budget >= 0 {
			i := len(m.stack) - 1
			f := &m.stack[i]
			var item any
			var length int
			switch x := f.value.(type) {
			case *list:
				// Only boxed lists enter the traversal stack. The meter
				// does not execute guest code or mutate retained values.
				length = len(x.boxed)
				item = x.boxed[f.next]
			case *tupleValue:
				length = len(x.items)
				item = x.items[f.next]
			case *recordValue:
				length = len(x.values)
				item = x.values[f.next]
			case *ordered:
				length = len(x.keys)
				key := x.keys[f.next]
				m.visit(key) // keys are scalars, so this cannot grow the stack
				if !x.set && m.budget >= 0 {
					item = x.items[key]
				}
			}
			f.next++
			if f.next == length {
				m.stack[i] = replStateFrame{}
				m.stack = m.stack[:i]
			}
			if m.budget >= 0 {
				m.visit(item)
			}
		}
		if m.budget < 0 {
			return false
		}
	}
	return m.budget >= 0
}

func (m *replStateMeter) visit(value any) {
	for {
		switch v := value.(type) {
		case string:
			m.budget -= 16 + len(v)
		case *regexPattern:
			m.budget -= 256 + v.sourceBytes + 64*v.work
		case *randomGenerator:
			m.budget -= 16
		case *timestampValue:
			m.budget -= 64 + len(v.zone)
		case durationValue:
			m.budget -= 16
		case *globPattern:
			m.budget -= 256 + v.sourceBytes + 64*v.work
		case *textReplacer:
			m.budget -= 2100 + 40*len(v.rules) + v.ruleBytes
		case textLines:
			m.budget -= 16 + len(v.path)
		case textTryLines:
			m.budget -= 64 + len(v.path)
		case *list:
			if numericStorageEnabled {
				if raw := v.rawNumbers(); raw != nil {
					// Raw Int/Float values have no guest references or
					// additional retained-state charge. Keep the exact
					// existing logical capacity charge and alias accounting.
					m.collection(v, 0, 32+24*cap(raw.bits))
					return
				}
			}
			m.collection(v, len(v.boxed), 32+24*cap(v.boxed))
		case *tupleValue:
			m.collection(v, len(v.items), 32+24*len(v.items))
		case *recordValue:
			m.collection(v, len(v.values), 48+24*len(v.values))
		case *ordered:
			m.collection(v, len(v.keys), 64+64*len(v.keys)+16*cap(v.keys))
		case inputResult:
			m.budget -= 32
			if v.failure != nil {
				m.budget -= len(v.failure.code) + len(v.failure.message)
				if typedJSONEnabled {
					typedJSONRetain(m, v.failure)
				}
			} else if m.budget >= 0 {
				value = v.value
				continue
			}
		default:
			if typedJSONEnabled {
				typedJSONRetain(m, value)
			}
			m.budget -= jpRetained(value)
		}
		return
	}
}

func (m *replStateMeter) collection(identity any, length, cost int) {
	if _, exists := m.seen[identity]; exists {
		return
	}
	m.seen[identity] = struct{}{}
	m.budget -= cost
	if m.budget >= 0 && length > 0 {
		m.stack = append(m.stack, replStateFrame{value: identity})
	}
}
