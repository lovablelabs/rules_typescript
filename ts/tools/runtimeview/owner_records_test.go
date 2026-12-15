package runtimeview

import (
	"reflect"
	"strings"
	"testing"
)

func libRecord() OwnerRecord {
	return OwnerRecord{
		Label: "//web/lib:lib",
		Modules: []OwnerModule{
			{Source: "web/lib/a.ts", Runtime: "bazel-out/bin/web/lib/a.js", RuntimePath: "_main/web/lib/a.js"},
			{Source: "web/lib/b.ts", Runtime: "bazel-out/bin/web/lib/b.js", RuntimePath: "_main/web/lib/b.js"},
		},
		NpmBindings:    []OwnerNpmBinding{{Name: "react", Link: "_main/web/node_modules/react", Store: "_main/store/react"}},
		NpmDirectories: map[string]int{"_main/web/lib": 0, "_main/web": 0, "_main": 1},
		NpmBindingSets: []map[string]string{{"react": "_main/store/react"}, {}},
	}
}

func scopeRecord() OwnerRecord {
	return OwnerRecord{
		Label:  "//web:package_json",
		Scopes: []OwnerScope{{Source: "web/package.json", Runtime: "web/package.json", RuntimePath: "_main/web/package.json"}},
	}
}

func resolved(t *testing.T, contexts []NpmContext, sets []map[string]string) []NpmContext {
	t.Helper()
	if err := ResolveNpmBindings(contexts, sets); err != nil {
		t.Fatal(err)
	}
	for i := range contexts {
		contexts[i].BindingsSet = nil
		if contexts[i].PackageScope != nil {
			contexts[i].PackageScope.BindingsSet = nil
		}
	}
	return contexts
}

func TestOwnerNpmContextsBindsTheNearestScopeAnotherOwnerPublishesOnlyWhereItsManifestIsAnEntry(t *testing.T) {
	records := []OwnerRecord{libRecord(), scopeRecord()}
	live := LiveFiles{Modules: []string{"bazel-out/bin/web/lib/a.js"}}
	react := map[string]string{"react": "_main/store/react"}

	contexts, sets, err := OwnerNpmContexts(records, live, "_main", func(p string) bool { return p == "_main/web/package.json" })
	if err != nil {
		t.Fatal(err)
	}
	want := []NpmContext{{
		Module: "_main/web/lib/a.js", Source: "web/lib/a.ts", Bindings: react,
		PackageScope: &NpmPackageScope{Manifest: "_main/web/package.json", Bindings: react},
	}}
	if got := resolved(t, contexts, sets); !reflect.DeepEqual(got, want) {
		t.Fatalf("contexts = %+v, want %+v", got, want)
	}

	contexts, sets, err = OwnerNpmContexts(records, live, "_main", func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if got := resolved(t, contexts, sets); len(got) != 1 || got[0].PackageScope != nil {
		t.Fatalf("a scope whose manifest is no runfiles entry still binds: %+v", got)
	}
}

func TestOwnerNpmContextsSkipsModulesTheTestDoesNotRunAndReadsModuleLinksAsTheirCanonicalFile(t *testing.T) {
	record := libRecord()
	record.Links = []OwnerLink{{Link: "bazel-out/bin/app/lib/b.js", Canonical: "bazel-out/bin/web/lib/b.js"}}
	live := LiveFiles{Modules: []string{"bazel-out/bin/app/lib/b.js"}, Data: []string{"bazel-out/bin/web/lib/a.ts"}}

	contexts, _, err := OwnerNpmContexts([]OwnerRecord{record}, live, "_main", func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if len(contexts) != 1 || contexts[0].Module != "_main/web/lib/b.js" {
		t.Fatalf("contexts = %+v, want one for the module reached through its link", contexts)
	}
}

func TestOwnerNpmContextsRejectsOneLinkBoundToTwoStores(t *testing.T) {
	other := libRecord()
	other.NpmBindings[0].Store = "_main/store/react-other"
	_, _, err := OwnerNpmContexts([]OwnerRecord{libRecord(), other}, LiveFiles{}, "_main", func(string) bool { return false })
	if err == nil || !strings.Contains(err.Error(), "conflicting store identities") {
		t.Fatalf("err = %v, want a conflicting store error", err)
	}
}

func TestOwnerNpmContextsBindsEachModuleThroughItsOwnersLookupNotAnotherOwners(t *testing.T) {
	producer := libRecord()
	consumer := OwnerRecord{
		Label:          "//app:app",
		Modules:        []OwnerModule{{Source: "app/main.ts", Runtime: "bazel-out/bin/app/main.js", RuntimePath: "_main/app/main.js"}},
		NpmBindings:    []OwnerNpmBinding{{Name: "react", Link: "_main/app/node_modules/react", Store: "_main/store/react-next"}},
		NpmDirectories: map[string]int{"_main/app": 0, "_main": 1},
		NpmBindingSets: []map[string]string{{"react": "_main/store/react-next"}, {}},
	}
	live := LiveFiles{Modules: []string{"bazel-out/bin/web/lib/a.js", "bazel-out/bin/app/main.js"}}
	contexts, sets, err := OwnerNpmContexts([]OwnerRecord{consumer, producer}, live, "_main", func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	stores := map[string]string{}
	for _, context := range resolved(t, contexts, sets) {
		stores[context.Module] = context.Bindings["react"]
	}
	if want := map[string]string{"_main/web/lib/a.js": "_main/store/react", "_main/app/main.js": "_main/store/react-next"}; !reflect.DeepEqual(stores, want) {
		t.Fatalf("react store by module = %v, want %v", stores, want)
	}
}
