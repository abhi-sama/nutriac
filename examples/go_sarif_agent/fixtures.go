package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed fixtures/*.sarif fixtures/*.json scripts/*.nutria
var embeddedFixtures embed.FS

type finding struct {
	RuleID        string
	Level         string
	BaselineState string
	Fingerprints  map[string]string
	Locations     []struct {
		PhysicalLocation struct {
			ArtifactLocation struct{ URI string }
		}
	}
}

func (f finding) path() string {
	return f.Locations[0].PhysicalLocation.ArtifactLocation.URI
}

type fixtureSet struct {
	inputs        fs.FS
	before, after []finding
	changed       map[string]bool
}

func loadFixtures() (fixtureSet, error) {
	inputs, err := fs.Sub(embeddedFixtures, "fixtures")
	if err != nil {
		return fixtureSet{}, err
	}
	before, err := readFindings(inputs, "before.sarif")
	if err != nil {
		return fixtureSet{}, err
	}
	after, err := readFindings(inputs, "after.sarif")
	if err != nil {
		return fixtureSet{}, err
	}
	changed, err := fs.ReadFile(inputs, "changed.json")
	if err != nil {
		return fixtureSet{}, err
	}
	var paths []string
	if err := json.Unmarshal(changed, &paths); err != nil {
		return fixtureSet{}, err
	}
	f := fixtureSet{inputs: inputs, before: before, after: after, changed: map[string]bool{}}
	for _, path := range paths {
		f.changed[path] = true
	}
	return f, nil
}

func readFindings(inputs fs.FS, filename string) ([]finding, error) {
	data, err := fs.ReadFile(inputs, filename)
	if err != nil {
		return nil, err
	}
	var doc struct{ Runs []struct{ Results []finding } }
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	var result []finding
	for _, run := range doc.Runs {
		for _, f := range run.Results {
			if len(f.Locations) != 1 || !strings.Contains(f.path(), "/") || f.Fingerprints["fixtureId"] == "" {
				return nil, fmt.Errorf("invalid synthetic fixture %s", filename)
			}
			result = append(result, f)
		}
	}
	return result, nil
}

type trial struct {
	name, question, script string
	directories            bool
}

var trials = []trial{
	{"rules", "Count new high-severity findings in changed files, grouped by ruleId. New means baselineState is new, high severity means level is error, and changed.json contains exact file paths.", "rules.nutria", false},
	{"directories", "Compare both scans by fingerprints.fixtureId. Count findings absent in the old scan by top-level directory in the current scan. Include all severities and paths.", "directories.nutria", true},
}

func (t trial) key(f finding) string {
	if t.directories {
		dir, _, _ := strings.Cut(f.path(), "/")
		return dir
	}
	return f.RuleID
}

// This fixed Go reporter is the independent reference, not a tool exposed to
// the agent. A new question changes its code, not the Nutria host adapter.
func (t trial) baseline(f fixtureSet) map[string]int {
	out := map[string]int{}
	seen := map[string]bool{}
	for _, old := range f.before {
		seen[old.Fingerprints["fixtureId"]] = true
	}
	for _, current := range f.after {
		match := !seen[current.Fingerprints["fixtureId"]]
		if !t.directories {
			match = current.BaselineState == "new" && current.Level == "error" && f.changed[current.path()]
		}
		if match {
			out[t.key(current)]++
		}
	}
	return out
}

func (f fixtureSet) tool() *reportTool {
	keys := map[string]bool{}
	for _, finding := range f.after {
		keys[finding.RuleID] = true
		dir, _, _ := strings.Cut(finding.path(), "/")
		keys[dir] = true
	}
	return &reportTool{inputs: f.inputs, allowedKeys: keys}
}
