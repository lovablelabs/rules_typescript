package typescript

import (
	"context"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/bazelbuild/bazel-gazelle/config"
	"github.com/bazelbuild/bazel-gazelle/language"
	"github.com/bazelbuild/bazel-gazelle/resolve"
	"github.com/bazelbuild/bazel-gazelle/rule"
	"github.com/bazelbuild/bazel-gazelle/walk"
	"github.com/microsoft/typescript-go/shim/listing"
	"github.com/mikn/rules_typescript/gazelle/incremental"
)

const evictionLock = `lockfileVersion: '9.0'

importers:

  .: {}

  apps/a:
    dependencies:
      dep-a:
        specifier: 1.0.0
        version: 1.0.0
      dep-ab:
        specifier: 1.0.0
        version: 1.0.0

  apps/b:
    dependencies:
      dep-ab:
        specifier: 1.0.0
        version: 1.0.0

packages:

  dep-a@1.0.0:
    resolution: {integrity: sha512-a}

  dep-ab@1.0.0:
    resolution: {integrity: sha512-ab}

  dep-core@1.0.0:
    resolution: {integrity: sha512-core}

snapshots:

  dep-a@1.0.0: {}

  dep-ab@1.0.0:
    dependencies:
      dep-core: 1.0.0

  dep-core@1.0.0: {}
`

// evictionTree is two projects under apps/ that share apps/shared, a package
// only apps/a installs in the project's node_modules/.pnpm, and one both
// install from a global store outside the repository, which reaches a third.
func evictionTree(t *testing.T) (root, store string) {
	t.Helper()
	options := `{"compilerOptions":{"module":"esnext","moduleResolution":"bundler","lib":["es2022"],"types":[]},`
	root = writeTree(t, map[string]string{
		"MODULE.bazel":               "module(name = \"evict\")\n",
		"package.json":               rootManifest,
		"pnpm-lock.yaml":             evictionLock,
		"node_modules/.modules.yaml": "layoutVersion: 5\n",
		"node_modules/.pnpm/dep-a@1.0.0/node_modules/dep-a/package.json": `{"name":"dep-a","version":"1.0.0","types":"index.d.ts"}`,
		"node_modules/.pnpm/dep-a@1.0.0/node_modules/dep-a/index.d.ts":   "export declare const da: number;\n",
		"apps/a/package.json":  `{"name":"a"}`,
		"apps/a/tsconfig.json": options + `"include":["src/**/*"]}`,
		"apps/a/src/a.ts":      "import { s } from '../../shared/s';\nimport { y } from './deep/y';\nimport { da } from 'dep-a';\nimport { ab } from 'dep-ab';\nexport const a = s + y + da + ab;\n",
		"apps/a/src/deep/y.ts": "export const y = 1;\n",
		"apps/b/package.json":  `{"name":"b"}`,
		"apps/b/tsconfig.json": options + `"include":["*.ts"]}`,
		"apps/b/b.ts":          "import { s } from '../shared/s';\nimport { ab } from 'dep-ab';\nexport const b = s + ab;\n",
		"apps/shared/s.ts":     "export const s = 1;\n",
	})
	store = t.TempDir()
	writeWorkspace(t, store, map[string]string{
		"links/@/dep-ab/1.0.0/h1/node_modules/dep-ab/package.json":     `{"name":"dep-ab","version":"1.0.0","types":"index.d.ts"}`,
		"links/@/dep-ab/1.0.0/h1/node_modules/dep-ab/index.d.ts":       "import { core } from 'dep-core';\nexport declare const ab: typeof core;\n",
		"links/@/dep-core/1.0.0/h2/node_modules/dep-core/package.json": `{"name":"dep-core","version":"1.0.0","types":"index.d.ts"}`,
		"links/@/dep-core/1.0.0/h2/node_modules/dep-core/index.d.ts":   "export declare const core: number;\n",
	})
	link := func(target, at string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, at); err != nil {
			t.Fatal(err)
		}
	}
	link(filepath.Join(store, "links/@/dep-core/1.0.0/h2/node_modules/dep-core"), filepath.Join(store, "links/@/dep-ab/1.0.0/h1/node_modules/dep-core"))
	link(filepath.Join(root, "node_modules/.pnpm/dep-a@1.0.0/node_modules/dep-a"), filepath.Join(root, "apps/a/node_modules/dep-a"))
	for _, app := range []string{"apps/a", "apps/b"} {
		link(filepath.Join(store, "links/@/dep-ab/1.0.0/h1/node_modules/dep-ab"), filepath.Join(root, app, "node_modules/dep-ab"))
	}
	return root, store
}

type evictionRun struct {
	listings map[string]*program
	rules    map[string]string
	// Per directory whose parses were dropped, the files dropped, in drop order.
	drops   []string
	dropped map[string][]string
}

// evictionWalk is one cold full recursive run, with args added to its flags.
func evictionWalk(t *testing.T, root, store string, args ...string) evictionRun {
	t.Helper()
	requireTsgo(t)
	tsgo, err := newProgramStore().binary()
	if err != nil {
		t.Fatal(err)
	}
	if compiler, err := inProcessCompiler(tsgo); compiler == nil {
		t.Fatalf("the test needs in-process listings: %v", err)
	}
	run := evictionRun{listings: map[string]*program{}, rules: map[string]string{}, dropped: map[string][]string{}}
	var mu sync.Mutex
	uncachedListing = func(ctx context.Context, repoRoot, tsgo, subject string, args []string) (*program, error) {
		p, err := runListingUncached(ctx, repoRoot, tsgo, subject, args)
		// A projection's config has a fresh name in each run.
		key := []string{subject}
		for _, arg := range args {
			if isProjection(arg) {
				arg = "projection"
			}
			key = append(key, arg)
		}
		if p != nil {
			key = append(key, p.Roots...)
		}
		mu.Lock()
		run.listings[strings.Join(key, " ")] = p
		mu.Unlock()
		return p, err
	}
	name := func(file string) string {
		if rel, ok := strings.CutPrefix(file, root+"/"); ok {
			return rel
		}
		if rel, ok := strings.CutPrefix(file, store+"/"); ok {
			return "store/" + rel
		}
		return file
	}
	parsesDropped = func(rel string, files []string) {
		run.drops = append(run.drops, rel)
		for _, file := range files {
			if !strings.Contains(file, "/lib.") {
				run.dropped[rel] = append(run.dropped[rel], name(file))
			}
		}
	}
	names, stats, evict := listingNames, listingStats, evictParses
	listingNames, listingStats = newListingNames(), &incremental.StatCache{}
	sourceSpecs, loadedListings = sync.Map{}, sync.Map{}
	t.Cleanup(func() {
		listingCacheDir, uncachedListing, parsesDropped, evictParses = "", runListingUncached, nil, evict
		listingNames, listingStats = names, stats
		sourceSpecs, loadedListings = sync.Map{}, sync.Map{}
	})
	c := &config.Config{RepoRoot: root, WorkDir: root, Strict: true, Exts: map[string]any{}}
	lang := &tsLang{}
	cexts := []config.Configurer{&walk.Configurer{}, &resolve.Configurer{}, lang}
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	flags.Bool("r", true, "")
	for _, ext := range cexts {
		ext.RegisterFlags(flags, "update", c)
	}
	if err := flags.Parse(append([]string{"-ts_listing_cache=" + t.TempDir(), "-ts_run_record=off", "-ts_resolve_record=off", "-ts_fastpath=off"}, args...)); err != nil {
		t.Fatal(err)
	}
	for _, ext := range cexts {
		if err := ext.CheckFlags(flags, c); err != nil {
			t.Fatal(err)
		}
	}
	captureLog(t, func() {
		lang.Before(context.Background())
		walk.Walk(c, cexts, []string{root}, walk.VisitAllUpdateSubdirsMode, func(dir, rel string, c *config.Config, update bool, f *rule.File, subdirs, regularFiles, genFiles []string) {
			if !update {
				return
			}
			res := lang.GenerateRules(language.GenerateArgs{
				Config: c, Dir: dir, Rel: rel, File: f,
				Subdirs: subdirs, RegularFiles: regularFiles, GenFiles: genFiles,
			})
			file := rule.EmptyFile(filepath.Join(dir, "BUILD.bazel"), rel)
			for _, r := range res.Gen {
				r.Insert(file)
			}
			run.rules[rel] = string(file.Format())
		})
		lang.DoneGeneratingRules()
	})
	pendingWrites.Wait()
	for rel := range run.dropped {
		slices.Sort(run.dropped[rel])
	}
	return run
}

// The walk held every file it parsed until it ended, 3.7 GB on a large
// workspace. Under -ts_evict_parses a parse goes once the walk leaves the
// smallest directory holding the file and its readers' projects, a store
// package's once it leaves every project whose importer reaches it, and the
// listings and rules are the ones a run that keeps every parse makes.
func TestEvictParses_DropsEachParseAsTheWalkLeavesItsScope(t *testing.T) {
	root, store := evictionTree(t)
	kept := evictionWalk(t, root, store)
	evicted := evictionWalk(t, root, store, "-ts_evict_parses")

	if len(kept.drops) != 0 {
		t.Errorf("without -ts_evict_parses the walk dropped parses at %q", kept.drops)
	}
	if len(evicted.listings) == 0 {
		t.Fatal("the walk listed nothing")
	}
	for key, want := range kept.listings {
		got, ok := evicted.listings[key]
		if !ok {
			t.Errorf("under -ts_evict_parses nothing listed %s", key)
			continue
		}
		if diff := inProcessDifference(got, want); diff != "" {
			t.Errorf("under -ts_evict_parses the listing %s differs:\n%s", key, diff)
		}
	}
	if len(evicted.listings) != len(kept.listings) {
		t.Errorf("under -ts_evict_parses the walk ran %d listings, want %d", len(evicted.listings), len(kept.listings))
	}
	for rel, want := range kept.rules {
		if got := evicted.rules[rel]; got != want {
			t.Errorf("under -ts_evict_parses //%s generates\n%s\nwant\n%s", rel, got, want)
		}
	}

	want := map[string][]string{
		"apps/a": {"apps/a/src/a.ts", "apps/a/src/deep/y.ts", "node_modules/.pnpm/dep-a@1.0.0/node_modules/dep-a/index.d.ts"},
		"apps/b": {"apps/b/b.ts"},
		"apps": {"apps/shared/s.ts",
			"store/links/@/dep-ab/1.0.0/h1/node_modules/dep-ab/index.d.ts",
			"store/links/@/dep-core/1.0.0/h2/node_modules/dep-core/index.d.ts"},
	}
	for rel, files := range evicted.dropped {
		if !slices.Equal(files, want[rel]) {
			t.Errorf("leaving %q dropped %q, want %q", rel, files, want[rel])
		}
	}
	for rel, files := range want {
		if _, ok := evicted.dropped[rel]; !ok {
			t.Errorf("leaving %q dropped nothing, want %q", rel, files)
		}
	}
	seen := map[string]bool{}
	for _, rel := range evicted.drops {
		if seen[rel] {
			t.Errorf("the parses of %q were dropped twice: %q", rel, evicted.drops)
		}
		seen[rel] = true
	}
	for _, rel := range []string{"", "apps", "apps/a", "apps/a/src", "apps/a/src/deep", "apps/b", "apps/shared"} {
		if !seen[rel] {
			t.Errorf("the walk left %q and never dropped its parses; drops: %q", rel, evicted.drops)
		}
	}
}

// A prefetched listing can still run when the walk leaves its directory, and
// the parses it shares with the directory's other listings must outlive it.
func TestEvictParses_ADirectoryWaitsForItsQueuedAndRunningListings(t *testing.T) {
	var drops []string
	parsesDropped = func(rel string, _ []string) { drops = append(drops, rel) }
	t.Cleanup(func() { parsesDropped = nil })
	compiler := listing.New(t.TempDir())
	sc := &parseScopes{compiler: compiler, root: "/repo", pending: map[string]int{}, left: map[string]bool{}}
	compiler.DropOnLeave(sc.home)

	sc.start("apps/a/src")
	sc.leave("apps/a/src")
	sc.leave("apps/a")
	sc.leave("apps/b")
	if want := []string{"apps/b"}; !slices.Equal(drops, want) {
		t.Fatalf("with a listing under apps/a/src running, the walk dropped %q, want %q", drops, want)
	}
	sc.finish("apps/a/src")
	if want := []string{"apps/b", "apps/a/src", "apps/a"}; !slices.Equal(drops, want) {
		t.Errorf("once the listing ended the walk had dropped %q, want %q", drops, want)
	}
}
