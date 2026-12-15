package nested_scope_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/mikn/rules_typescript/tests/verify"
	"github.com/mikn/rules_typescript/ts/tools/runtimeview"
)

const pkg = "tests/compile_layout/nested_scope/"

// A staged scope's targets come from the module pairs list at execution; a pair the list loses keeps
// the scope's .ts target where the module was emitted as .js.
func TestEmittedScopesRewriteTheTargetOfEveryModuleTheyGovern(t *testing.T) {
	tree := verify.New(t)
	outer := tree.File(pkg + "a/package.json")
	outer.Contains(`"./x.js"`, `"./b/y.js"`)
	outer.Excludes(".ts")
	inner := tree.File(pkg + "a/b/package.json")
	inner.Contains(`"./y.js"`, `"./c/z.js"`)
	inner.Excludes(".ts")
}

// The record a compile writes is what the launcher and the scope actions read; a field the reader
// does not find drops the module's context or its scope target.
func TestEmittedOwnerRecordYieldsItsModulesContextsAndScopeTargets(t *testing.T) {
	var record runtimeview.OwnerRecord
	verify.New(t).File(pkg + "emitted.owner.json").JSON(&record)

	var live runtimeview.LiveFiles
	var pairs []runtimeview.ModulePair
	for _, module := range record.Modules {
		live.Modules = append(live.Modules, module.Runtime)
		pairs = append(pairs, runtimeview.ModulePair{Source: module.Source, SourceRoot: module.SourceRoot, Runtime: module.Runtime})
	}
	contexts, sets, err := runtimeview.OwnerNpmContexts([]runtimeview.OwnerRecord{record}, live, "_main", func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if err := runtimeview.ResolveNpmBindings(contexts, sets); err != nil {
		t.Fatal(err)
	}
	const zod = "_main/tests/npm/node_modules/.pnpm/zod@3.24.2/node_modules/zod"
	scopes := map[string]string{}
	for _, context := range contexts {
		if context.Bindings["zod"] != zod || context.PackageScope == nil || context.PackageScope.Bindings["zod"] != zod {
			t.Errorf("context %s binds %v, scope %+v; want zod at %s for both", context.Module, context.Bindings, context.PackageScope, zod)
			continue
		}
		scopes[context.Module] = context.PackageScope.Manifest
	}
	want := map[string]string{
		"_main/" + pkg + "a/x.js":     "_main/" + pkg + "a/package.json",
		"_main/" + pkg + "a/b/y.js":   "_main/" + pkg + "a/b/package.json",
		"_main/" + pkg + "a/b/c/z.js": "_main/" + pkg + "a/b/package.json",
	}
	if !reflect.DeepEqual(scopes, want) {
		t.Errorf("package scope by module = %v, want %v", scopes, want)
	}

	for _, scope := range record.Scopes {
		if !strings.HasSuffix(scope.Source, "a/package.json") || strings.HasSuffix(scope.Source, "b/package.json") {
			continue
		}
		got := runtimeview.ScopeTargets(pairs, scope.Source, scope.SourceRoot, scope.Runtime)
		want := []runtimeview.ScopeTarget{{Source: "./x.ts", Runtime: "./x.js"}, {Source: "./b/y.ts", Runtime: "./b/y.js"}, {Source: "./b/c/z.ts", Runtime: "./b/c/z.js"}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("targets of %s at %s = %v, want %v", scope.Source, scope.Runtime, got, want)
		}
		return
	}
	t.Errorf("the record publishes no a/package.json scope: %+v", record.Scopes)
}
