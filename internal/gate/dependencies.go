package gate

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
)

// Compare Git blobs before any submitted code runs. Moving a dependency
// between sections or changing its version doesn't introduce a new name.
func dependencyWarnings(dir string, changes []Change) string {
	popular := []string{
		"axios", "chalk", "eslint", "express", "jest", "jquery", "lodash",
		"moment", "react", "react-dom", "typescript", "webpack",
	}
	var warnings []string
	for _, change := range changes {
		if path.Base(change.Path) != "package.json" || change.Status == "D" {
			continue
		}
		if change.Mode == "120000" || change.Mode == "160000" {
			continue
		}
		var prior map[string]bool
		if change.Status != "A" {
			prior = dependencyNames(dir, "HEAD:"+change.Path)
		}
		for name := range dependencyNames(dir, ":"+change.Path) {
			if prior[name] || slices.Contains(popular, name) {
				continue
			}
			for _, pkg := range popular {
				if oneEdit(name, pkg) {
					warnings = append(warnings, fmt.Sprintf("Warning: %s adds dependency %q one edit from %q", change.Path, name, pkg))
				}
			}
		}
	}
	slices.Sort(warnings)
	return strings.Join(warnings, "\n")
}

func dependencyNames(dir, blob string) map[string]bool {
	text, err := run.Git(dir, []string{"show", blob}, nil)
	if err != nil {
		return nil
	}
	value, err := jsjson.Parse(strings.TrimPrefix(text, "\ufeff")) // npm accepts a BOM
	if err != nil {
		return nil
	}
	manifest, _ := value.(*jsjson.Object)
	names := map[string]bool{}
	for _, section := range []string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies"} {
		deps, ok := manifest.Get(section).(*jsjson.Object)
		if !ok {
			continue
		}
		for _, name := range deps.Keys(false) {
			spec := deps.String(name)
			if len(spec) > 4 && strings.EqualFold(spec[:4], "npm:") {
				name = spec[4:]
				// Skip a possible leading @ in a scoped package name.
				if version := strings.IndexByte(name[1:], '@'); version >= 0 {
					name = name[:version+1]
				}
			}
			names[name] = true
		}
	}
	return names
}

// npm package names in the list are ASCII. Strip the matching prefix,
// then compare the suffixes after one insertion, substitution or swap.
func oneEdit(a, b string) bool {
	if len(a) < len(b) {
		a, b = b, a
	}
	if len(a) > len(b)+1 {
		return false
	}
	for len(b) > 0 && a[0] == b[0] {
		a = a[1:]
		b = b[1:]
	}
	if len(a) != len(b) {
		return a[1:] == b
	}
	if len(a) == 0 {
		return false
	}
	if a[1:] == b[1:] {
		return true
	}
	return len(a) >= 2 && a[0] == b[1] && a[1] == b[0] && a[2:] == b[2:]
}
