package analysis_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/bazelbuild/rules_go/go/runfiles"
	"github.com/mikn/rules_typescript/ts/tools/runtimeview"
)

type expectation struct {
	Workspace     string `json:"workspace"`
	Source        string `json:"source"`
	Module        string `json:"module"`
	Store         string `json:"store"`
	ConsumerStore string `json:"consumer_store"`
	OwnerRecords  string `json:"owner_records"`
	LiveFiles     string `json:"live_files"`
}

// A vitest launcher derives a borrowed source's npm context from the records and lists its test
// writes; binding the consumer's @types/culori there resolves the wrong store when the test runs.
func TestVitestContextOfABorrowedSourceBindsItsOwnStore(t *testing.T) {
	for _, name := range []string{"source", "twin"} {
		t.Run(name, func(t *testing.T) {
			file, err := runfiles.Rlocation("_main/tests/compiler_options/analysis/npm_context_" + name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var want expectation
			if err := json.Unmarshal(data, &want); err != nil {
				t.Fatal(err)
			}
			if want.Store == want.ConsumerStore {
				t.Fatalf("the source and consumer stores are both %s; the fixture cannot tell them apart", want.Store)
			}
			contexts, sets, err := runtimeview.ListedOwnerNpmContexts(runfiles.Rlocation, want.Workspace, want.OwnerRecords, want.LiveFiles)
			if err != nil {
				t.Fatal(err)
			}
			if err := runtimeview.ResolveNpmBindings(contexts, sets); err != nil {
				t.Fatal(err)
			}
			var matched []runtimeview.NpmContext
			for _, context := range contexts {
				if context.Source == want.Source && context.Module == want.Module {
					matched = append(matched, context)
				}
			}
			if len(matched) != 1 {
				t.Fatalf("%d contexts for %s at %s, want 1", len(matched), want.Source, want.Module)
			}
			if got := matched[0].Bindings["@types/culori"]; got != want.Store {
				t.Errorf("@types/culori binds %q, want the source's store %q, not the consumer's %q", got, want.Store, want.ConsumerStore)
			}
		})
	}
}
