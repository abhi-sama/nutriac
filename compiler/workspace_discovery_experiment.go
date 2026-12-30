//go:build nutria_experimental_workspace

package compiler

import (
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/nutria-lang/nutriac/token"
)

const (
	// Independent limits: listing-only names are metadata, not readable data.
	MaxWorkspaceListingDirectories = 64
	MaxWorkspaceListingEntries     = 512
)

type workspaceInputListing struct {
	names []string
	units int
}

// WorkspaceListingDigest is the shared canonical encoding for runner preflight
// and independent snapshot sealing. It sorts a copy only when needed, never
// mutates the caller's slice, and encodes an empty listing as []. It returns
// the SHA-256 and byte length of the canonical JSON array. Validation of
// paths, uniqueness and bounds remains the responsibility of each caller.
func WorkspaceListingDigest(names []string) (string, int) {
	if names == nil {
		names = []string{}
	}
	if !sort.StringsAreSorted(names) {
		names = append([]string(nil), names...)
		sort.Strings(names)
	}
	raw, err := json.Marshal(names)
	if err != nil {
		panic(err)
	}
	return workspaceHash(string(raw)), len(raw)
}

// InputListings explicitly authorizes names, never file bytes. Each key is a
// nonempty canonical script-relative directory; values are its exact immediate
// regular-file names, relative to the script root. A present empty list is an
// authorized empty directory. The caller must not mutate maps during sealing.
func (s *WorkspaceSnapshot) sealInputListings(listings map[string][]string, expected map[string]string, pinnedFiles bool, files map[string]bool) error {
	if len(listings) > MaxWorkspaceListingDirectories || (expected != nil && len(expected) != len(listings)) || (pinnedFiles && len(listings) > 0 && expected == nil) {
		return fmt.Errorf("invalid workspace listing limits or incomplete expected listing digests")
	}
	if len(listings) == 0 {
		return nil
	}
	s.listings = make(map[string]workspaceInputListing, len(listings))
	dirs := make([]string, 0, len(listings))
	for dir := range listings {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	total := 0
	for _, dir := range dirs {
		names := listings[dir]
		if !validWorkspaceInputName(dir) || len(names) > MaxWorkspaceListingEntries-total {
			return fmt.Errorf("invalid workspace listing directory or entry limit: %q", dir)
		}
		total += len(names)
		owned := make([]string, len(names))
		units := 0
		for i, name := range names {
			if !validWorkspaceInputName(name) || path.Dir(name) != dir {
				return fmt.Errorf("workspace listing name is not an immediate file in %q: %q", dir, name)
			}
			owned[i] = strings.Clone(name)
			units += 1 + workspaceUnits(len(name))
		}
		sort.Strings(owned)
		for i, name := range owned {
			if i > 0 && name == owned[i-1] {
				return fmt.Errorf("duplicate workspace listing name %q", name)
			}
			// A listed name can coincide with an exact read grant, but it
			// cannot be a directory or an ancestor of another file.
			files[name] = true
		}
		digest, size := WorkspaceListingDigest(owned)
		if expected != nil && expected[dir] != digest {
			return fmt.Errorf("workspace listing digest mismatch for %q", dir)
		}
		dir = strings.Clone(dir)
		s.listings[dir] = workspaceInputListing{owned, units}
		s.manifest = append(s.manifest, WorkspaceInputEntry{Path: dir, Kind: "listing", Bytes: size, SHA256: digest})
	}
	for dir := range s.listings {
		if files[dir] {
			return fmt.Errorf("workspace listing directory is also a file: %q", dir)
		}
		for parent := path.Dir(dir); parent != "."; parent = path.Dir(parent) {
			if files[parent] {
				return fmt.Errorf("workspace listing ancestor is a file: %q", parent)
			}
		}
	}
	for name := range files {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if files[parent] {
				return fmt.Errorf("workspace input ancestor is a file: %q", parent)
			}
		}
	}
	return nil
}

// workspaceListInputs exposes only the already detached name metadata. It
// never calls the host or reads contents. The per-operation cost is reserved
// before allocating the returned mutable list; strings themselves are immutable.
func (m *machine) workspaceListInputs(at token.Pos, args []any) any {
	w := m.virtual
	if w == nil {
		m.fail(at, "virtual workspace is unavailable")
	}
	if len(args) != 1 {
		m.fail(at, "workspace.ListInputs expects one String directory")
	}
	dir, ok := args[0].(string)
	if !ok || !validWorkspaceInputName(dir) {
		m.fail(at, "workspace.ListInputs expects a canonical relative directory")
	}
	w.begin(m, at, len(dir))
	listing, ok := w.snapshot.listings[dir]
	if !ok {
		failEmbedded(at, token.EmbeddedDenied, "workspace input listing was not sealed: "+dir)
	}
	m.charge(at, listing.units)
	out := &list{boxed: make([]any, len(listing.names))}
	for i, name := range listing.names {
		out.boxed[i] = name
	}
	return out
}
