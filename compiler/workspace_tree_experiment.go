//go:build nutria_experimental_workspace

package compiler

import (
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

// WorkspaceLimits bound retained state and cumulative work independently.
// Zero selects the prototype hard ceiling; nonzero values may only lower it.
type WorkspaceLimits struct {
	MaxBytes        int `json:"retained_bytes"`
	MaxFileBytes    int `json:"file_bytes"`
	MaxFiles        int `json:"files"`
	MaxDirectories  int `json:"directories"`
	MaxDepth        int `json:"depth"`
	MaxPathBytes    int `json:"path_bytes"`
	MaxOperations   int `json:"operations"`
	MaxWrittenBytes int `json:"cumulative_write_bytes"`
}

func workspaceLimits(l WorkspaceLimits) (WorkspaceLimits, error) {
	fields := []struct {
		value *int
		max   int
		name  string
	}{
		{&l.MaxBytes, 16 << 20, "retained bytes"}, {&l.MaxFileBytes, sourceLimit, "file bytes"}, {&l.MaxFiles, 512, "files"}, {&l.MaxDirectories, 128, "directories"}, {&l.MaxDepth, 16, "depth"}, {&l.MaxPathBytes, 1024, "path bytes"}, {&l.MaxOperations, 4096, "operations"}, {&l.MaxWrittenBytes, 64 << 20, "cumulative write bytes"},
	}
	for _, f := range fields {
		if *f.value == 0 {
			*f.value = f.max
		}
		if *f.value < 1 || *f.value > f.max {
			return WorkspaceLimits{}, fmt.Errorf("workspace %s limit must be between 1 and %d", f.name, f.max)
		}
	}
	return l, nil
}

type workspaceNode struct {
	dir  bool
	text string
}
type workspaceRun struct {
	snapshot                                   *WorkspaceSnapshot
	limits                                     WorkspaceLimits
	nodes                                      map[string]workspaceNode
	aliases                                    map[string]string
	files, dirs, retained, operations, written int
}

func workspacePathValid(name string, l WorkspaceLimits) bool {
	if name == "" || len(name) > l.MaxPathBytes || strings.Count(name, "/") >= l.MaxDepth {
		return false
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == "" || len(segment) > 255 || segment == "." || segment == ".." || strings.HasSuffix(segment, ".") {
			return false
		}
		for _, c := range []byte(segment) {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_') {
				return false
			}
		}
		// Reject common device aliases as well as case-insensitive collisions.
		stem, _, _ := strings.Cut(strings.ToUpper(segment), ".")
		switch stem {
		case "CON", "PRN", "AUX", "NUL":
			return false
		}
		if len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && stem[3] >= '1' && stem[3] <= '9' {
			return false
		}
	}
	return true
}

func (w *workspaceRun) requirePath(m *machine, at token.Pos, name string) {
	if !workspacePathValid(name, w.limits) {
		m.fail(at, "invalid portable workspace path")
	}
}
func workspaceUnits(n int) int { return (n + 15) / 16 }
func (w *workspaceRun) begin(m *machine, at token.Pos, n int) {
	if w.operations >= w.limits.MaxOperations {
		m.fail(at, "workspace operation limit exceeded")
	}
	m.charge(at, 1+workspaceUnits(n))
	w.operations++
}

// The flat map must inspect all path headers; reserve the deterministic full
// scan cost, including byte comparisons, before scanning or allocating results.
// Charge the whole scan even if a conflict short-circuits, since map order is
// not deterministic. Path lengths and node count are independently bounded.
func (w *workspaceRun) chargePathScan(m *machine, at token.Pos) {
	m.charge(at, len(w.nodes))
	units := 0
	for name := range w.nodes {
		units += workspaceUnits(len(name))
	}
	m.charge(at, units)
}
func (w *workspaceRun) parent(name string) (string, bool) {
	p := path.Dir(name)
	if p == "." {
		return "", true
	}
	n, ok := w.nodes[p]
	if !ok {
		return "not_found", false
	}
	if !n.dir {
		return "not_directory", false
	}
	return "", true
}
func workspaceConflict(code, name string) any {
	failInput(code, "workspace %s: %q", code, name)
	return nil
}
func (w *workspaceRun) requireParent(name string) {
	if code, ok := w.parent(name); !ok {
		workspaceConflict(code, name)
	}
}
func (w *workspaceRun) occupied(name string) bool {
	_, ok := w.aliases[strings.ToLower(name)]
	return ok
}
func (w *workspaceRun) add(name string, node workspaceNode) {
	name = strings.Clone(name)
	w.nodes[name] = node
	w.aliases[strings.ToLower(name)] = name
}
func (w *workspaceRun) remove(name string) {
	delete(w.nodes, name)
	delete(w.aliases, strings.ToLower(name))
}

func (m *machine) workspaceOperation(at token.Pos, op string, args []any) any {
	w := m.virtual
	if w == nil {
		m.fail(at, "virtual workspace is unavailable")
	}
	count := 1
	if op == "TryCreate" || op == "TryWrite" || op == "TryRename" {
		count = 2
	}
	if len(args) != count {
		m.fail(at, "workspace.%s expects %d String arguments", op, count)
	}
	name, ok := args[0].(string)
	if !ok {
		m.fail(at, "workspace.%s expects a String path", op)
	}
	if !(op == "TryList" && name == "") {
		w.requirePath(m, at, name)
	}
	var second string
	if count == 2 {
		second, ok = args[1].(string)
		if !ok {
			m.fail(at, "workspace.%s expects String arguments", op)
		}
	}
	if op == "TryRename" {
		w.requirePath(m, at, second)
	}
	if op == "TryWrite" || op == "TryCreate" {
		if len(second) > w.limits.MaxFileBytes {
			m.fail(at, "workspace file exceeds limit or is not valid UTF-8")
		}
		if len(second) > w.limits.MaxWrittenBytes-w.written {
			m.fail(at, "workspace cumulative write limit exceeded")
		}
	}
	w.begin(m, at, len(name)+len(second))
	if op == "TryCreate" || op == "TryWrite" {
		// Reserve cumulative write admission and execution steps before
		// scanning the payload. Fatal validation does not mutate the tree.
		if !utf8.ValidString(second) {
			m.fail(at, "workspace file exceeds limit or is not valid UTF-8")
		}
		w.written += len(second)
	}
	return captureInput(func() any {
		n, exists := w.nodes[name]
		switch op {
		case "TryMkdir", "TryCreate":
			w.requireParent(name)
			if w.occupied(name) {
				return workspaceConflict("already_exists", name)
			}
			if op == "TryMkdir" {
				if w.dirs >= w.limits.MaxDirectories {
					m.fail(at, "workspace directory limit exceeded")
				}
				w.add(name, workspaceNode{dir: true})
				w.dirs++
			} else {
				if w.files >= w.limits.MaxFiles || len(second) > w.limits.MaxBytes-w.retained {
					m.fail(at, "workspace retained file or byte limit exceeded")
				}
				w.add(name, workspaceNode{text: strings.Clone(second)})
				w.files++
				w.retained += len(second)
			}
			return true
		case "TryWrite":
			if !exists {
				return workspaceConflict("not_found", name)
			}
			if n.dir {
				return workspaceConflict("not_file", name)
			}
			if len(second) > w.limits.MaxBytes-w.retained+len(n.text) {
				m.fail(at, "workspace retained byte limit exceeded")
			}
			// Go may replace the map key header on assignment. Reuse the
			// tree-owned canonical path rather than a guest substring.
			ownedName := w.aliases[strings.ToLower(name)]
			w.nodes[ownedName] = workspaceNode{text: strings.Clone(second)}
			w.retained += len(second) - len(n.text)
			return true
		case "TryRead":
			if !exists {
				return workspaceConflict("not_found", name)
			}
			if n.dir {
				return workspaceConflict("not_file", name)
			}
			m.charge(at, workspaceUnits(len(n.text)))
			return n.text
		case "TryList":
			if name != "" {
				if !exists {
					return workspaceConflict("not_found", name)
				}
				if !n.dir {
					return workspaceConflict("not_directory", name)
				}
			}
			w.chargePathScan(m, at)
			dir := name
			if dir == "" {
				dir = "."
			}
			names := make([]string, 0)
			for p := range w.nodes {
				if path.Dir(p) == dir {
					names = append(names, p)
				}
			}
			sort.Strings(names)
			out := &list{}
			for _, p := range names {
				pair := newTupleValue(2)
				pair.items[0] = path.Base(p)
				pair.items[1] = w.nodes[p].dir
				out.appendItem(pair)
			}
			return out
		case "TryRemove":
			if !exists {
				return workspaceConflict("not_found", name)
			}
			if n.dir {
				w.chargePathScan(m, at)
				prefix := name + "/"
				for p := range w.nodes {
					if strings.HasPrefix(p, prefix) {
						return workspaceConflict("not_empty", name)
					}
				}
				w.dirs--
			} else {
				w.files--
				w.retained -= len(n.text)
			}
			w.remove(name)
			return true
		case "TryRename":
			return w.rename(m, at, name, second)
		default:
			panic("unknown workspace operation")
		}
	})
}

// Rename validates the entire subtree before mutation. The flat map is bounded;
// reserve step budget before traversal and each replacement name allocation.
func (w *workspaceRun) rename(m *machine, at token.Pos, old, next string) any {
	node, ok := w.nodes[old]
	if !ok {
		return workspaceConflict("not_found", old)
	}
	if w.occupied(next) {
		return workspaceConflict("already_exists", next)
	}
	w.requireParent(next)
	if node.dir && strings.HasPrefix(next, old+"/") {
		return workspaceConflict("invalid_move", next)
	}
	w.chargePathScan(m, at)
	moving := make([]string, 0, 1)
	prefix := old + "/"
	for name := range w.nodes {
		if name == old || strings.HasPrefix(name, prefix) {
			moving = append(moving, name)
		}
	}
	sort.Strings(moving)
	replacements := make([]string, len(moving))
	for i, name := range moving {
		size := len(next) + len(name) - len(old)
		if size > w.limits.MaxPathBytes {
			m.fail(at, "workspace rename path limit exceeded")
		}
		m.charge(at, 1+workspaceUnits(size))
		dest := next + name[len(old):]
		w.requirePath(m, at, dest)
		if w.occupied(dest) {
			return workspaceConflict("already_exists", dest)
		}
		// Keep the validated path only until commit. add owns the final key,
		// including root replacements that may alias the guest string.
		replacements[i] = dest
	}
	// No more fallible guest operations after this point.
	for i, name := range moving {
		n := w.nodes[name]
		w.remove(name)
		w.add(replacements[i], n)
	}
	return true
}

func workspaceModule() *module {
	functions := map[string]builtin{}
	for _, operation := range []string{"TryCreate", "TryWrite", "TryRead", "TryMkdir", "TryList", "TryRename", "TryRemove"} {
		op := operation
		functions[op] = func(m *machine, at token.Pos, args []any) any { return m.workspaceOperation(at, op, args) }
	}
	functions["ListInputs"] = func(m *machine, at token.Pos, args []any) any { return m.workspaceListInputs(at, args) }
	return &module{name: "workspace", native: functions}
}
