package typescript

import (
	"context"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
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

const parseDropLock = `lockfileVersion: '9.0'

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

// parseDropTree is two projects under apps/ that share apps/shared, a package
// only apps/a installs in the project's node_modules/.pnpm, and one both
// install from a global store outside the repository, which reaches a third.
// A third project, apps/c, reads a file of apps/a after the walk has left
// apps/a: its exclude directive keeps the walk from prefetching its listing.
func parseDropTree(t *testing.T) (root, store string) {
	t.Helper()
	options := `{"compilerOptions":{"module":"esnext","moduleResolution":"bundler","lib":["es2022"],"types":[]},`
	root = writeTree(t, map[string]string{
		"MODULE.bazel":               "module(name = \"drop\")\n",
		"package.json":               rootManifest,
		"pnpm-lock.yaml":             parseDropLock,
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
		"apps/c/BUILD.bazel":   "# gazelle:exclude none.ts\n",
		"apps/c/tsconfig.json": options + `"include":["*.ts"]}`,
		"apps/c/c.ts":          "import { y } from '../a/src/deep/y';\nexport const c = y;\n",
	})
	store = t.TempDir()
	writeWorkspace(t, store, map[string]string{
		"v10/links/@/dep-ab/1.0.0/h1/node_modules/dep-ab/package.json":     `{"name":"dep-ab","version":"1.0.0","types":"index.d.ts"}`,
		"v10/links/@/dep-ab/1.0.0/h1/node_modules/dep-ab/index.d.ts":       "import { core } from 'dep-core';\nexport declare const ab: typeof core;\n",
		"v10/links/@/dep-core/1.0.0/h2/node_modules/dep-core/package.json": `{"name":"dep-core","version":"1.0.0","types":"index.d.ts"}`,
		"v10/links/@/dep-core/1.0.0/h2/node_modules/dep-core/index.d.ts":   "export declare const core: number;\n",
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
	link(filepath.Join(store, "v10/links/@/dep-core/1.0.0/h2/node_modules/dep-core"), filepath.Join(store, "v10/links/@/dep-ab/1.0.0/h1/node_modules/dep-core"))
	link(filepath.Join(root, "node_modules/.pnpm/dep-a@1.0.0/node_modules/dep-a"), filepath.Join(root, "apps/a/node_modules/dep-a"))
	for _, app := range []string{"apps/a", "apps/b"} {
		link(filepath.Join(store, "v10/links/@/dep-ab/1.0.0/h1/node_modules/dep-ab"), filepath.Join(root, app, "node_modules/dep-ab"))
	}
	return root, store
}

type parseDropRun struct {
	listings map[string]*program
	rules    map[string]string
	// Per directory whose parses were dropped, the files dropped, in drop order.
	drops   []string
	dropped map[string][]string
}

// parseDropWalk is one cold full recursive run, with args added to its flags.
func parseDropWalk(t *testing.T, root, store string, args ...string) parseDropRun {
	t.Helper()
	requireTsgo(t)
	tsgo, err := newProgramStore().binary()
	if err != nil {
		t.Fatal(err)
	}
	if compiler, err := inProcessCompiler(tsgo); compiler == nil {
		t.Fatalf("the test needs in-process listings: %v", err)
	}
	run := parseDropRun{listings: map[string]*program{}, rules: map[string]string{}, dropped: map[string][]string{}}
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
	names, stats, drop := listingNames, listingStats, dropParsesOnLeave
	listingNames, listingStats = newListingNames(), &incremental.StatCache{}
	sourceSpecs, loadedListings = sync.Map{}, sync.Map{}
	t.Cleanup(func() {
		listingCacheDir, uncachedListing, parsesDropped, dropParsesOnLeave = "", runListingUncached, nil, drop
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

// The walk held every file it parsed until it ended, 2.9 GB on a large
// workspace. Under -ts_drop_parses a parse goes once the walk leaves the
// smallest directory holding the file and its readers' projects, a store
// package's once it leaves every project whose importer reaches it, and the
// listings and rules are the ones a run that keeps every parse makes.
func TestDropParses_DropsEachParseAsTheWalkLeavesItsScope(t *testing.T) {
	root, store := parseDropTree(t)
	kept := parseDropWalk(t, root, store)
	dropping := parseDropWalk(t, root, store, "-ts_drop_parses")

	if len(kept.drops) != 0 {
		t.Errorf("without -ts_drop_parses the walk dropped parses at %q", kept.drops)
	}
	if len(dropping.listings) == 0 {
		t.Fatal("the walk listed nothing")
	}
	for key, want := range kept.listings {
		got, ok := dropping.listings[key]
		if !ok {
			t.Errorf("under -ts_drop_parses nothing listed %s", key)
			continue
		}
		if diff := inProcessDifference(got, want); diff != "" {
			t.Errorf("under -ts_drop_parses the listing %s differs:\n%s", key, diff)
		}
	}
	if len(dropping.listings) != len(kept.listings) {
		t.Errorf("under -ts_drop_parses the walk ran %d listings, want %d", len(dropping.listings), len(kept.listings))
	}
	for rel, want := range kept.rules {
		if got := dropping.rules[rel]; got != want {
			t.Errorf("under -ts_drop_parses //%s generates\n%s\nwant\n%s", rel, got, want)
		}
	}

	want := map[string][]string{
		"apps/a": {"apps/a/src/a.ts", "apps/a/src/deep/y.ts", "node_modules/.pnpm/dep-a@1.0.0/node_modules/dep-a/index.d.ts"},
		"apps/b": {"apps/b/b.ts"},
		"apps/c": {"apps/c/c.ts"},
		// apps/c parsed y.ts again after leaving apps/a had dropped it.
		"apps": {"apps/a/src/deep/y.ts", "apps/shared/s.ts",
			"store/v10/links/@/dep-ab/1.0.0/h1/node_modules/dep-ab/index.d.ts",
			"store/v10/links/@/dep-core/1.0.0/h2/node_modules/dep-core/index.d.ts"},
	}
	for rel, files := range dropping.dropped {
		if !slices.Equal(files, want[rel]) {
			t.Errorf("leaving %q dropped %q, want %q", rel, files, want[rel])
		}
	}
	for rel, files := range want {
		if _, ok := dropping.dropped[rel]; !ok {
			t.Errorf("leaving %q dropped nothing, want %q", rel, files)
		}
	}
	seen := map[string]bool{}
	for _, rel := range dropping.drops {
		if seen[rel] {
			t.Errorf("the parses of %q were dropped twice: %q", rel, dropping.drops)
		}
		seen[rel] = true
	}
	for _, rel := range []string{"", "apps", "apps/a", "apps/a/src", "apps/a/src/deep", "apps/b", "apps/c", "apps/shared"} {
		if !seen[rel] {
			t.Errorf("the walk left %q and never dropped its parses; drops: %q", rel, dropping.drops)
		}
	}
}

// A prefetched listing can still run when the walk leaves its directory, and
// the parses it shares with the directory's other listings must outlive it.
func TestDropParses_ADirectoryWaitsForItsQueuedAndRunningListings(t *testing.T) {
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

// scopedStore is a store whose parse scopes record each directory dropped.
func scopedStore(t *testing.T) (*programStore, func() []string) {
	var mu sync.Mutex
	var drops []string
	parsesDropped = func(rel string, _ []string) {
		mu.Lock()
		drops = append(drops, rel)
		mu.Unlock()
	}
	t.Cleanup(func() { parsesDropped = nil })
	compiler := listing.New(t.TempDir())
	sc := &parseScopes{compiler: compiler, root: "/repo", pending: map[string]int{}, left: map[string]bool{}}
	compiler.DropOnLeave(sc.home)
	s := newProgramStore()
	s.parseScopes = sc
	return s, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Sorted(slices.Values(drops))
	}
}

// A prefetched or speculated listing that waits for a worker must hold its
// project's directory, or the walk drops parses that listing reads.
func TestDropParses_AQueuedPrefetchOrSpeculationHoldsItsDirectory(t *testing.T) {
	busy, release := make(chan struct{}), make(chan struct{})
	fakeListings(t, 1, func(_ context.Context, cfg string) {
		if cfg == "busy/tsconfig.json" {
			close(busy)
			<-release
		}
	})
	s, drops := scopedStore(t)
	s.prefetchListing("/repo", "busy/tsconfig.json", "/tsgo")
	<-busy
	roots := []string{"apps/a/x.ts"}
	s.speculate("/repo", "apps/a/tsconfig.json", "/tsgo", roots)
	s.prefetchListing("/repo", "apps/b/tsconfig.json", "/tsgo")
	s.parseScopes.leave("apps/a")
	s.parseScopes.leave("apps/b")
	if got := drops(); len(got) != 0 {
		t.Fatalf("with listings of apps/a and apps/b queued, the walk dropped %q", got)
	}
	close(release)
	if _, ok, err := s.takeSpeculation("/repo", "apps/a/tsconfig.json", "/tsgo", roots); !ok || err != nil {
		t.Fatalf("taking the speculation: taken %v, err %v", ok, err)
	}
	if _, err := s.compilerListing("/repo", "apps/b/tsconfig.json", "/tsgo"); err != nil {
		t.Fatal(err)
	}
	if got, want := drops(), []string{"apps/a", "apps/b"}; !slices.Equal(got, want) {
		t.Errorf("once both listings ended the walk had dropped %q, want %q", got, want)
	}
	s.stopPrefetch()
}

// A prefetched listing for another tsgo is listed again, not taken, and must
// not hold its directory until the walk ends.
func TestDropParses_AnUntakenPrefetchForAnotherTsgoReleasesItsDirectory(t *testing.T) {
	busy, release := make(chan struct{}), make(chan struct{})
	fakeListings(t, 1, func(_ context.Context, cfg string) {
		if cfg == "busy/tsconfig.json" {
			close(busy)
			<-release
		}
	})
	s, drops := scopedStore(t)
	s.prefetchListing("/repo", "busy/tsconfig.json", "/tsgo")
	<-busy
	s.prefetchListing("/repo", "apps/a/tsconfig.json", "/old-tsgo")
	if _, err := s.compilerListing("/repo", "apps/a/tsconfig.json", "/tsgo"); err != nil {
		t.Fatal(err)
	}
	s.parseScopes.leave("apps/a")
	if got, want := drops(), []string{"apps/a"}; !slices.Equal(got, want) {
		t.Errorf("after the walk left apps/a it had dropped %q, want %q", got, want)
	}
	close(release)
	s.stopPrefetch()
}

// A prefetch for another tsgo that a worker ran or is running must release
// its directory once, when its listing ends, and not stall the listing that skips it.
func TestDropParses_AbandoningAPrefetchAWorkerRanOrRunsReleasesItsDirectoryOnce(t *testing.T) {
	for _, running := range []bool{false, true} {
		t.Run(fmt.Sprintf("running=%v", running), func(t *testing.T) {
			busy, release := make(chan struct{}), make(chan struct{})
			// Only the walk's own listing has no cancellable context.
			fakeListings(t, 1, func(ctx context.Context, cfg string) {
				if ctx.Done() != nil && (cfg == "busy/tsconfig.json" || running) {
					busy <- struct{}{}
					<-release
				}
			})
			s, drops := scopedStore(t)
			s.prefetchListing("/repo", "apps/a/tsconfig.json", "/old-tsgo")
			if !running {
				s.prefetchListing("/repo", "busy/tsconfig.json", "/tsgo")
			}
			<-busy
			if _, err := s.compilerListing("/repo", "apps/a/tsconfig.json", "/tsgo"); err != nil {
				t.Fatal(err)
			}
			s.parseScopes.leave("apps/a")
			if got := drops(); running && len(got) != 0 {
				t.Fatalf("with a listing of apps/a running, the walk dropped %q", got)
			}
			close(release)
			s.stopPrefetch()
			if got, want := drops(), []string{"apps/a"}; !slices.Equal(got, want) {
				t.Errorf("once the listing ended the walk had dropped %q, want %q", got, want)
			}
			s.parseScopes.mu.Lock()
			defer s.parseScopes.mu.Unlock()
			if len(s.parseScopes.pending) != 0 {
				t.Errorf("with no listing left, pending = %v", s.parseScopes.pending)
			}
		})
	}
}

// A worker can pass a job's live check just before abandon claims it, and the
// run it then starts must neither list the job nor release its directory again.
func TestDropParses_ARunAfterAbandonListsNothingAndReleasesNothing(t *testing.T) {
	calls := fakeListings(t, 1, nil)
	s, drops := scopedStore(t)
	sc := s.parseScopes
	job := &listingJob{ctx: context.Background(), repoRoot: "/repo", cfg: "apps/a/tsconfig.json", tsgo: "/old-tsgo", scopes: sc}
	sc.start(parentDir(job.cfg))
	sc.leave("apps/a")
	job.abandon()
	job.run()
	if got := calls(); len(got) != 0 {
		t.Errorf("a run after abandon listed %v", got)
	}
	if got, want := drops(), []string{"apps/a"}; !slices.Equal(got, want) {
		t.Errorf("after abandon and run the walk had dropped %q, want %q", got, want)
	}
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if len(sc.pending) != 0 {
		t.Errorf("with no listing left, pending = %v", sc.pending)
	}
}

// A listing can read a file whose scope the walk has already left, and that
// parse must go with the closest directory above that is still open, not
// stay until the walk ends.
func TestDropParses_AParseInALeftDirectoryGoesWithTheDirectoryAbove(t *testing.T) {
	requireTsgo(t)
	tsgo, err := newProgramStore().binary()
	if err != nil {
		t.Fatal(err)
	}
	compiler, err := releaseCompiler(tsgo)
	if err != nil {
		t.Skipf("the test needs in-process listings: %v", err)
	}
	root := writeTree(t, map[string]string{
		"a/p/tsconfig.json": `{"compilerOptions":{"lib":["es2022"],"types":[]},"include":["*.ts"]}`,
		"a/p/x.ts":          "export const x = 1;\n",
	})
	file := path.Join(filepath.ToSlash(root), "a/p/x.ts")
	compiler.DropOnLeave(func(f string) (string, bool) { return path.Dir(f), true })
	compiler.LeaveDir(path.Dir(file))
	if _, err := compiler.Run(t.Context(), filepath.Join(root, "a/p"), []string{"-p", filepath.Join(root, "a/p/tsconfig.json"), "--noEmit", "--listFilesOnly"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(compiler.Parsed(), file) {
		t.Fatalf("the listing parsed %q, not %s", compiler.Parsed(), file)
	}
	compiler.LeaveDir(path.Join(filepath.ToSlash(root), "a"))
	if slices.Contains(compiler.Parsed(), file) {
		t.Errorf("leaving a kept %s, which a/p's listing read after the walk had left a/p", file)
	}
}

// A vitest config's listing names no project, and the parses it reads must
// go once the walk leaves the config's directory, not stay until the walk
// leaves the repository root at its end.
func TestDropParses_AVitestConfigListingsParseGoesWithItsDirectory(t *testing.T) {
	requireTsgo(t)
	tsgo, err := newProgramStore().binary()
	if err != nil {
		t.Fatal(err)
	}
	compiler, err := releaseCompiler(tsgo)
	if err != nil {
		t.Skipf("the test needs in-process listings: %v", err)
	}
	root := writeTree(t, map[string]string{
		"a/p/vitest.config.ts": "import { x } from './x';\nexport default { x };\n",
		"a/p/x.ts":             "export const x = 1;\n",
	})
	file := path.Join(filepath.ToSlash(root), "a/p/x.ts")
	compiler.DropOnLeave(func(f string) (string, bool) { return path.Dir(f), true })
	args := append(slices.Clone(vitestConfigFlags), "a/p/vitest.config.ts")
	if _, err := compiler.Run(t.Context(), root, args, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(compiler.Parsed(), file) {
		t.Fatalf("the listing parsed %q, not %s", compiler.Parsed(), file)
	}
	compiler.LeaveDir(path.Dir(file))
	if slices.Contains(compiler.Parsed(), file) {
		t.Errorf("leaving a/p kept %s, which only a/p's vitest config listing read", file)
	}
}

// A listing with no project, as a manifest's export roots run, that lists
// files in two directories shares its parses until the walk leaves the
// directory that holds them all, not the directory of its first or last file.
func TestDropParses_AFileListingInTwoDirectoriesHoldsItsParsesInTheirParent(t *testing.T) {
	requireTsgo(t)
	tsgo, err := newProgramStore().binary()
	if err != nil {
		t.Fatal(err)
	}
	compiler, err := releaseCompiler(tsgo)
	if err != nil {
		t.Skipf("the test needs in-process listings: %v", err)
	}
	root := writeTree(t, map[string]string{
		"a/p/x.ts": "export const x = 1;\n",
		"a/q/y.ts": "export const y = 1;\n",
	})
	file := path.Join(filepath.ToSlash(root), "a/p/x.ts")
	other := path.Join(filepath.ToSlash(root), "a/q/y.ts")
	compiler.DropOnLeave(func(f string) (string, bool) { return path.Dir(f), true })
	args := append(slices.Clone(vitestConfigFlags), "a/p/x.ts", "a/q/y.ts")
	if _, err := compiler.Run(t.Context(), root, args, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{file, other} {
		if !slices.Contains(compiler.Parsed(), f) {
			t.Fatalf("the listing parsed %q, not %s", compiler.Parsed(), f)
		}
	}
	compiler.LeaveDir(path.Dir(file))
	if !slices.Contains(compiler.Parsed(), file) {
		t.Fatalf("leaving a/p dropped %s, which a listing of a/p and a/q read", file)
	}
	compiler.LeaveDir(path.Dir(other))
	if !slices.Contains(compiler.Parsed(), other) {
		t.Fatalf("leaving a/q dropped %s, which a listing of a/p and a/q read", other)
	}
	compiler.LeaveDir(path.Dir(path.Dir(file)))
	for _, f := range []string{file, other} {
		if slices.Contains(compiler.Parsed(), f) {
			t.Errorf("leaving a kept %s, which only a listing of a/p and a/q read", f)
		}
	}
}

// An importer that links another importer installs that importer's
// packages too, and a scoped or peer-resolved package is still the
// name@version its files are found under, so their parses must outlive the
// walk of every importer that reaches them. The packages and snapshots are
// pnpm 11's for these dependencies.
func TestPnpmPackageScopes_AnImporterReachesLinkedScopedAndPeerPackages(t *testing.T) {
	lines := strings.Split(`lockfileVersion: '9.0'

importers:

  apps/a:
    dependencies:
      l:
        specifier: workspace:*
        version: link:../l

  apps/b:
    dependencies:
      react:
        specifier: 19.2.5
        version: 19.2.5
      react-dom:
        specifier: 19.2.5
        version: 19.2.5(react@19.2.5)

  apps/l:
    dependencies:
      '@tanstack/react-query':
        specifier: 5.100.1
        version: 5.100.1(react@19.2.5)
      react:
        specifier: 19.2.5
        version: 19.2.5

packages:

  '@tanstack/query-core@5.100.1':
    resolution: {integrity: sha512-awvQhOO/2TrSCHE5LKKsXcvvj6WSBncwEcMFCB/ez0Qs0b17iyyivoGArNV3HFfXryZwCpnb/olsaBBKrIbtSw==}

  '@tanstack/react-query@5.100.1':
    resolution: {integrity: sha512-UgWRLhQKprC37SsO6y1zRabOqDmM2gsdTNPbqTT35yl7kOOhwXU4nyfOiGHXPwoEFJV1IpSk85hjIFjNFWVpzw==}
    peerDependencies:
      react: ^18 || ^19

  react-dom@19.2.5:
    resolution: {integrity: sha512-J5bAZz+DXMMwW/wV3xzKke59Af6CHY7G4uYLN1OvBcKEsWOs4pQExj86BBKamxl/Ik5bx9whOrvBlSDfWzgSag==}
    peerDependencies:
      react: ^19.2.5

  react@19.2.5:
    resolution: {integrity: sha512-llUJLzz1zTUBrskt2pwZgLq59AemifIftw4aB7JxOqf1HY2FDaGDxgwpAPVzHU1kdWabH7FauP4i1oEeer2WCA==}
    engines: {node: '>=0.10.0'}

  scheduler@0.27.0:
    resolution: {integrity: sha512-eNv+WrVbKu1f3vbYJT/xtiF5syA5HPIMtf9IgY/nKg0sWqzAUEvqY/xm7OcZc/qafLx/iO9FgOmeSAp4v5ti/Q==}

snapshots:

  '@tanstack/query-core@5.100.1': {}

  '@tanstack/react-query@5.100.1(react@19.2.5)':
    dependencies:
      '@tanstack/query-core': 5.100.1
      react: 19.2.5

  react-dom@19.2.5(react@19.2.5):
    dependencies:
      react: 19.2.5
      scheduler: 0.27.0

  react@19.2.5: {}

  scheduler@0.27.0: {}
`, "\n")
	got := pnpmPackageScopes(lines, parsePnpmImporters(lines))
	want := map[string]string{
		"@tanstack/react-query@5.100.1": "apps",
		"@tanstack/query-core@5.100.1":  "apps",
		"react@19.2.5":                  "apps",
		"react-dom@19.2.5":              "apps/b",
		"scheduler@0.27.0":              "apps/b",
	}
	if !maps.Equal(got, want) {
		t.Errorf("package scopes %v, want %v", got, want)
	}
}

// A store file read as another package's, or a repository file read as a
// store package's, would keep its parse until the walk ends. The store paths
// are pnpm 11's, from its global virtual store and from a project installed
// with enableGlobalVirtualStore off.
func TestStorePackage_NamesThePackageOfEachStoreFile(t *testing.T) {
	for _, tc := range []struct{ file, want string }{
		{"/home/lovable/.local/share/pnpm/store/v11/links/@/react-dom/19.2.5/7e2594a81816bec07a0859d2ddd21f4f8fad326e0226e2689876c1457b50955e/node_modules/react-dom/index.js", "react-dom@19.2.5"},
		{"/home/lovable/.local/share/pnpm/store/v11/links/@tanstack/react-query/5.100.1/4111e721e83f00e94e5ae67eb49de5debb338e3fdfe40aedd472c63168a92a47/node_modules/@tanstack/react-query/build/modern/index.d.ts", "@tanstack/react-query@5.100.1"},
		{"/work/app/node_modules/.pnpm/react@19.2.5/node_modules/react/index.js", "react@19.2.5"},
		{"/work/app/node_modules/.pnpm/react-dom@19.2.5_react@19.2.5/node_modules/react-dom/index.js", "react-dom@19.2.5"},
		{"/work/app/node_modules/.pnpm/@tanstack+query-core@5.100.1/node_modules/@tanstack/query-core/build/modern/index.d.ts", "@tanstack/query-core@5.100.1"},
		{"/work/app/node_modules/.pnpm/@tanstack+react-query@5.100.1_react@19.2.5/node_modules/@tanstack/react-query/build/modern/index.d.ts", "@tanstack/react-query@5.100.1"},
		// A store or a repository under a links directory.
		{"/srv/links/pnpm/store/v11/links/@/react/19.2.5/7e2594a81816bec07a0859d2ddd21f4f8fad326e0226e2689876c1457b50955e/node_modules/react/index.js", "react@19.2.5"},
		{"/srv/v/links/@/react/19.2.5/h/node_modules/react/index.js", ""},
		{"/srv/vendor/links/@/react/19.2.5/h/node_modules/react/index.js", ""},
		{"/home/u/links/app/node_modules/.pnpm/react-dom@19.2.5_react@19.2.5/node_modules/react-dom/index.js", "react-dom@19.2.5"},
		{"/srv/links/repo/apps/web/src/node_modules/ui/index.ts", ""},
		{"/work/app/apps/web/src/main.ts", ""},
	} {
		got, ok := storePackage(tc.file)
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("storePackage(%q) = %q, %v, want %q", tc.file, got, ok, tc.want)
		}
	}
}
