package catalogue

import (
	"strings"
	"testing"
)

func TestPackageKindsAndAliasesAreConsistent(t *testing.T) {
	for pkg, aliases := range packageAliases {
		kindSet := make(map[string]bool, len(packageKinds[pkg]))
		for _, k := range packageKinds[pkg] {
			kindSet[strings.ToLower(k)] = true
		}
		for _, a := range aliases {
			if kindSet[strings.ToLower(a.name)] {
				t.Errorf("%s: alias %q duplicates an entry in packageKinds", pkg, a.name)
			}
			if a.kind != "" && !kindSet[strings.ToLower(a.kind)] {
				t.Errorf("%s: alias %q references target kind %q which is not in packageKinds[%q]", pkg, a.name, a.kind, pkg)
			}
		}
	}
}

func TestSearchRejectsInvalidType(t *testing.T) {
	entries, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, invalid := range []string{"bogus", "providers", "functions", "invalid"} {
		results := Search(entries, "", invalid)
		if len(results) != 0 {
			t.Errorf("Search(entries, %q, %q) returned %d results, want 0", "", invalid, len(results))
		}
	}
}

func TestSearchValidTypes(t *testing.T) {
	entries, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	all := Search(entries, "", "")
	if len(all) != len(entries) {
		t.Errorf("Search(entries, \"\", \"\") = %d, want %d", len(all), len(entries))
	}
	providers := Search(entries, "", "provider")
	if len(providers) == 0 || len(providers) >= len(entries) {
		t.Errorf("Search(entries, \"\", \"provider\") returned unexpected count: %d", len(providers))
	}
	functions := Search(entries, "", "function")
	if len(functions) == 0 || len(functions) >= len(entries) {
		t.Errorf("Search(entries, \"\", \"function\") returned unexpected count: %d", len(functions))
	}
	if len(providers)+len(functions) != len(entries) {
		t.Errorf("providers (%d) + functions (%d) != total (%d)", len(providers), len(functions), len(entries))
	}
}
