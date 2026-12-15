package runtimeview

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The modules and nested scopes of tests/compile_layout/nested_scope:emitted.
func nestedScopePairs() []ModulePair {
	const pkg, bin = "tests/compile_layout/nested_scope/", "bin/tests/compile_layout/nested_scope/"
	return []ModulePair{
		{Source: pkg + "a/x.ts", Runtime: bin + "a/x.js"},
		{Source: pkg + "a/b/y.ts", Runtime: bin + "a/b/y.js"},
		{Source: pkg + "a/b/c/z.ts", Runtime: bin + "a/b/c/z.js"},
	}
}

func TestScopeTargetsListEveryModuleBelowANestedScopeFromWhereTheScopeIsStaged(t *testing.T) {
	const pkg, bin = "tests/compile_layout/nested_scope/", "bin/tests/compile_layout/nested_scope/"
	for _, c := range []struct {
		scope string
		want  []ScopeTarget
	}{
		{"a/package.json", []ScopeTarget{{"./x.ts", "./x.js"}, {"./b/y.ts", "./b/y.js"}, {"./b/c/z.ts", "./b/c/z.js"}}},
		{"a/b/package.json", []ScopeTarget{{"./y.ts", "./y.js"}, {"./c/z.ts", "./c/z.js"}}},
	} {
		if got := ScopeTargets(nestedScopePairs(), pkg+c.scope, "", bin+c.scope); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: targets = %v, want %v", c.scope, got, c.want)
		}
	}
	if got := ScopeTargets(nestedScopePairs(), pkg+"a/package.json", "external/other", bin+"a/package.json"); got != nil {
		t.Errorf("a scope of another repository governs %v", got)
	}
	if got := ScopeTargets(nestedScopePairs(), pkg+"a/package.json", "", bin+"moved/package.json"); got != nil {
		t.Errorf("a scope staged where no module places it governs %v", got)
	}
}

func TestReadModulePairsTakesOnlyTheDependencyPairsLiveInTheCompile(t *testing.T) {
	dir := t.TempDir()
	record := OwnerRecord{Modules: []OwnerModule{
		{Source: "dep/live.ts", Runtime: "bin/dep/live.js"},
		{Source: "dep/data.json", Runtime: "dep/data.json"},
		{Source: "dep/stale.ts", Runtime: "bin/dep/stale.js"},
		{Source: "dep/asset.js", Runtime: "bin/dep/asset.js", Asset: true},
		{Source: "dep/linked.js", Runtime: "bin/dep/linked.js", Asset: true},
	}, Links: []OwnerLink{{Link: "bin/dep/linked.js", Canonical: "bin/other/linked.js"}}}
	content, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	recordPath := filepath.Join(dir, "dep.owner.json")
	if err := os.WriteFile(recordPath, content, 0o644); err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(dir, "module_pairs.txt")
	lines := []string{
		"p app/main.ts\t\tbin/app/main.js",
		"r " + recordPath,
		"l bin/dep/live.js",
		"d dep/data.json",
		"t bin/dep/asset.js",
		"t bin/dep/linked.js",
	}
	if err := os.WriteFile(list, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pairs, err := ReadModulePairs(list)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, pair := range pairs {
		got = append(got, pair.Source)
	}
	if want := []string{"app/main.ts", "dep/live.ts", "dep/data.json", "dep/asset.js"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("pairs = %v, want %v", got, want)
	}
}
