package typescript

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/bazelbuild/bazel-gazelle/config"
	"github.com/bazelbuild/bazel-gazelle/resolve"
	"github.com/bazelbuild/bazel-gazelle/rule"
	"github.com/bazelbuild/bazel-gazelle/walk"
	"github.com/bazelbuild/rules_go/go/runfiles"

	"github.com/microsoft/typescript-go/shim/listing"
	"github.com/mikn/rules_typescript/gazelle/incremental"
	"github.com/mikn/rules_typescript/ts/tools/explainfiles"
	"github.com/mikn/rules_typescript/ts/tools/tsconfig"
)

// Linked in from gazelle/BUILD.bazel's x_defs; empty under a plain go build.
var tsgoRlocationpath string

// One tsconfig.json as tsgo lists it from the repository root, first-party
// paths relative to it and the compiler's libs under ../ or bundled:///.
type program struct {
	explainfiles.Listing
	candidates []resolutionCandidate
	resolution resolutionFacts
	// modules are the node_modules entries tsgo looked at; typeRoots says its trace named the type roots.
	modules     []string
	typeRoots   bool
	config      string
	dir         string
	refused     string
	manifest    bool
	bySource    *edgeIndex
	byImporter  *candidateIndex
	byDir       *dirIndex
	sourceDirIx *sourceDirIndex
	// key names the cached listing the program was read from; "" when none was.
	key string
	// candidateEdge's index of Edges; built on first use, so Edges must not change after.
	moduleEdges map[[3]string]explainfiles.EdgeKind
}

// One run's listings, one store every directory's config shares: the packages
// and their first-party files, each walked directory's files, the chains.
type programStore struct {
	repoConfig        *config.Config
	emission          *emissionGraph
	inputs            map[string]programInput
	completePrograms  map[string]func(cx *programCompletion)
	index             *resolve.RuleIndex
	tsgoFlag          string
	verbose           bool
	tsgo              string
	skipped           bool
	programs          map[string]*program
	configs           map[string]string
	packages          map[string]map[string]bool
	generatedPackages map[string]bool
	visited           map[string][]string
	files             map[string][]string
	walked            map[string]bool
	bases             map[string][]string
	extended          map[string]bool
	// Per walked directory, the package.json that makes it a foreign project.
	foreign          map[string]string
	foreignSaid      map[string]bool
	vitestPrograms   map[string]*program
	compilerPrograms map[string]*program
	wranglerConfigs  map[string]string
	installChecked   bool
	regularFiles     map[string]bool
	memo             *resolutionMemo
	protoIndex       *protoIndex
	holdingIndex     *holdingIndex
	prefetch         *listingPrefetch
	fullWalk         bool
	manifests        map[string]*manifest
	noLockSaid       bool
	resolution       *resolveRecorder
	importFacts      *importFactsRecorder
	buildFacts       *buildFactsRecorder
	early            *earlyFinish
	frozen           *frozenView
	prerefreshed     map[refreshKey][]*refreshJob
	// Parsed owner BUILD files, filled and read only during the walk, which writes no BUILD file.
	ownerBuildFiles map[string]*rule.File
}

// Every observed package retains configuration, even without a compiler program;
// compiler observations survive selection until native providers finish indexing.
type programInput struct {
	config       *config.Config
	program      *program
	discoveryErr error
	refresh      *programRefresh
}

func newProgramStore() *programStore {
	return &programStore{
		inputs:            map[string]programInput{},
		completePrograms:  map[string]func(cx *programCompletion){},
		programs:          map[string]*program{},
		configs:           map[string]string{},
		packages:          map[string]map[string]bool{},
		generatedPackages: map[string]bool{},
		visited:           map[string][]string{},
		files:             map[string][]string{},
		walked:            map[string]bool{},
		bases:             map[string][]string{},
		extended:          map[string]bool{},
		foreign:           map[string]string{},
		foreignSaid:       map[string]bool{},
		wranglerConfigs:   map[string]string{},
		ownerBuildFiles:   map[string]*rule.File{},
	}
}

func (s *programStore) say(format string, a ...any) {
	if s.verbose {
		log.Printf("typescript: "+format, a...)
	}
}

var errNoTsgo = errors.New("no tsgo binary: run the gazelle_typescript binary, pass -ts_tsgo=<path>, or set TSGO")

func (s *programStore) binary() (string, error) {
	if s.tsgo != "" {
		return s.tsgo, nil
	}
	abs, how, err := s.locateBinary()
	if err != nil {
		return "", err
	}
	s.tsgo = abs
	s.say("listing programs with %s (%s), %s", abs, how, listingHow(abs))
	if _, err := inProcessCompiler(abs); err != nil && listingInProcessMode == "verify" && !s.verbose {
		log.Printf("typescript: -ts_listing_inproc=verify: nothing to verify, listing through tsgo: %v", err)
	}
	return abs, nil
}

// findBinary is binary without its one report.
func (s *programStore) findBinary() (string, error) {
	if s.tsgo != "" {
		return s.tsgo, nil
	}
	abs, _, err := s.locateBinary()
	return abs, err
}

func (s *programStore) locateBinary() (string, string, error) {
	var found, how string
	switch {
	case s.tsgoFlag != "":
		found, how = s.tsgoFlag, "-ts_tsgo"
	case os.Getenv("TSGO") != "":
		found, how = os.Getenv("TSGO"), "TSGO"
	case tsgoRlocationpath != "":
		p, err := runfiles.Rlocation(tsgoRlocationpath)
		if err != nil {
			return "", "", fmt.Errorf("the toolchain's tsgo is not in the runfiles (%v); pass -ts_tsgo=<path>", err)
		}
		found, how = p, "runfiles"
	default:
		return "", "", errNoTsgo
	}
	abs, err := filepath.Abs(found)
	if err != nil {
		return "", "", err
	}
	incremental.NoteTool(abs)
	if _, err := statInput(abs); err != nil {
		return "", "", fmt.Errorf("tsgo from %s: %w", how, err)
	}
	return abs, how, nil
}

var tsSourceExtensions = []string{".ts", ".tsx", ".mts", ".cts"}

func (s *programStore) visit(rel string, files []string) {
	byDir := map[string][]string{rel: nil}
	for _, name := range files {
		file := path.Join(rel, name)
		dir := parentDir(file)
		byDir[dir] = append(byDir[dir], path.Base(file))
	}
	for dir, names := range byDir {
		s.files[dir] = names
		s.visited[dir] = nil
		if s.foreign[rel] != "" || s.foreign[dir] != "" {
			continue
		}
		for _, name := range names {
			if slices.Contains(tsSourceExtensions, path.Ext(name)) {
				s.visited[dir] = append(s.visited[dir], path.Join(dir, name))
			}
		}
	}
}

// Listed from Configure, before any directory generates: every package and
// every base an extends names is known when a rule asks about an ancestor.
func listTsConfigProgram(c *config.Config, rel string, tc *tsConfig, dirInfo func(string) (walk.DirInfo, error)) error {
	store := tc.programs
	cfg := store.configPath(rel)
	if m := tc.foreignManifest; m != "" {
		refused := foreignReason(m)
		store.record(&program{dir: rel, refused: refused})
		store.say("%s: not listed: %s", cfg, refused)
		store.sayForeign(m)
		return nil
	}
	resolved, configErr := store.resolveCompilerConfig(c, cfg, dirInfo)
	if errors.Is(configErr, tsconfig.ErrAdmission) {
		return configErr
	}
	if configErr != nil {
		log.Printf("typescript: %v", configErr)
	}
	store.readBases(c, rel, resolved)
	var refused string
	switch {
	case resolved == nil:
		refused = "the file could not be read"
	case !resolved.Inputs() && rel == "":
		refused = "neither include nor files in its extends chain, so tsgo would enumerate the whole repository"
	}
	if refused != "" {
		store.record(&program{dir: rel, refused: refused})
		store.say("%s: not listed: %s", cfg, refused)
		return nil
	}
	tsgo, err := store.binary()
	if errors.Is(err, errNoTsgo) {
		// Nothing reads the listing yet, so a run without the binary goes on.
		if !store.skipped {
			store.skipped = true
			log.Printf("typescript: programs are not listed: %v", err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("typescript: %s: %w", cfg, err)
	}
	p, err := store.discoverCompilerProgram(c, cfg, tsgo, dirInfo)
	if err != nil {
		return err
	}
	p.dir = rel
	store.record(p)
	if p.refused != "" {
		store.say("%s: not listed: %s", cfg, p.refused)
		return nil
	}
	// tsgo's diagnostics stay on the program and print under -ts_verbose only: a
	// types entry naming a generated file draws one on every run over a clean checkout.
	for _, d := range p.Diagnostics {
		store.say("%s: %s", cfg, d)
	}
	if store.packages[rel] == nil {
		store.say("%s: not a package: its listing names no first-party file", cfg)
		return nil
	}
	store.say("%s: %d files listed, %d roots, %d edges, %d type entries",
		cfg, len(p.Files), len(p.Roots), len(p.Edges), len(p.Types))
	return nil
}

func (s *programStore) requireAuthoredScope(c *config.Config, from, file string) {
	if err := s.authoredScopeError(c, from, file); err != nil {
		fatal(err)
	}
}

func (s *programStore) authoredScopeError(c *config.Config, from, file string) error {
	scope := s.packageScope(c, parentDir(file))
	if scope == "" {
		return nil
	}
	switch s.metadataIdentity(c, scope) {
	case unknownInput:
		return s.incompleteOutput(scope)
	case generatedInput:
		return fmt.Errorf("typescript: %s imports %s with generated package scope %s: the authored module is checked at its source path, but the generated manifest is only available at its output path. Did you mean to keep package.json authored, or generate the module and manifest together in the same output layout?", from, file, scope)
	}
	return nil
}

// The visited .ts/.tsx/.mts/.cts files no listing names, once every directory
// has generated: one line per directory and a total.
func (s *programStore) reportUnlisted() {
	if !s.verbose || s.skipped {
		return
	}
	listed := map[string]bool{}
	for _, p := range s.programs {
		for _, f := range p.Files {
			listed[f] = true
		}
	}
	total, dirs := 0, 0
	for _, rel := range slices.Sorted(maps.Keys(s.visited)) {
		n := 0
		for _, f := range s.visited[rel] {
			if !listed[f] {
				n++
			}
		}
		if n == 0 {
			continue
		}
		total += n
		dirs++
		log.Printf("typescript: %s: %d file%s in no program", path.Join(".", rel), n, plural(n, "s"))
	}
	log.Printf("typescript: %d .ts/.tsx/.mts/.cts file%s in no program across %d director%s",
		total, plural(total, "s"), dirs, plural(dirs, "ies", "y"))
}

// Fails the run on a .tsx beside a same-named .ts, in a directory this run
// generates, that one tsconfig program compiles with it: both compile to the
// same outputs. When the program's include matches both, tsgo keeps one file per
// path without its extension, .ts over .tsx, and the .tsx silently drops out.
func (s *programStore) reportStemCollisions() {
	if s.skipped {
		return
	}
	listedBy := map[string][]*program{}
	for _, dir := range slices.Sorted(maps.Keys(s.programs)) {
		if p := s.programs[dir]; !p.manifest {
			for _, f := range p.Files {
				listedBy[f] = append(listedBy[f], p)
			}
		}
	}
	n := 0
	for _, dir := range slices.Sorted(maps.Keys(s.visited)) {
		if walked, _ := s.dirWalked(dir); !walked || s.foreign[dir] != "" {
			continue
		}
		for _, tsx := range slices.Sorted(slices.Values(s.visited[dir])) {
			stem, ok := strings.CutSuffix(tsx, ".tsx")
			if !ok {
				continue
			}
			ts := stem + ".ts"
			for _, p := range listedBy[ts] {
				var why string
				switch {
				case slices.Contains(p.Files, tsx):
					why = fmt.Sprintf("%s compiles it and %s, which write the same %s outputs; "+
						"take one out of its files or imports", p.config, ts, path.Base(stem))
				case len(listedBy[tsx]) == 0 && s.included(p, ts) && s.included(p, tsx):
					why = fmt.Sprintf("in no program: %s includes it and %s, which write the same %s outputs, "+
						"and tsgo's include expansion keeps only the .ts; # gazelle:exclude it to leave it out",
						p.config, ts, path.Base(stem))
				default:
					continue
				}
				n++
				log.Printf("typescript: %s: %s", tsx, why)
				break
			}
		}
	}
	if n > 0 {
		fatalf("typescript: %d .tsx file%s collide%s with a same-named .ts; rename one file of each pair",
			n, plural(n, "s"), plural(n, "", "s"))
	}
}

// included reports whether p's tsconfig include matches file and its exclude
// does not: whether tsgo's wildcard expansion would list it.
func (s *programStore) included(p *program, file string) bool {
	root := s.repoConfig.RepoRoot
	r, err := tsconfig.Resolve(filepath.Join(root, filepath.FromSlash(p.config)))
	if err != nil {
		return false
	}
	rel := func(dir string) string {
		d, err := filepath.Rel(root, dir)
		if err != nil || d == "." {
			return ""
		}
		return filepath.ToSlash(d)
	}
	// A spec is relative to the config that set it; ${configDir} is the leaf's.
	rebase := func(dir, spec string) string {
		spec = strings.ReplaceAll(spec, "${configDir}", filepath.Join(root, filepath.FromSlash(parentDir(p.config))))
		if filepath.IsAbs(spec) {
			return rel(spec)
		}
		return path.Join(rel(dir), spec)
	}
	includes, includeDir := []string{"**/*"}, filepath.Join(root, filepath.FromSlash(parentDir(p.config)))
	switch {
	case r.Include != nil:
		includes, includeDir = *r.Include, r.IncludeDir
	case r.Files != nil:
		return false
	}
	matched := false
	for _, spec := range includes {
		spec = rebase(includeDir, spec)
		last := path.Base(spec)
		if last == "**" {
			continue
		}
		if !strings.ContainsAny(last, ".*?") {
			spec += "/**/*"
		}
		if tsWildcard(spec, false).MatchString(file) {
			matched = true
			break
		}
	}
	if !matched || r.Exclude == nil {
		return matched
	}
	for _, spec := range *r.Exclude {
		if tsWildcard(rebase(r.ExcludeDir, spec), true).MatchString(file) {
			return false
		}
	}
	return true
}

// tsWildcard is a tsconfig include or exclude spec over repository paths: **
// spans directories, * and ? stay within one; an include's wildcards never
// match a segment's leading dot, and an exclude covers what a matched directory
// holds.
func tsWildcard(spec string, exclude bool) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	segments := strings.Split(spec, "/")
	for i, segment := range segments {
		switch {
		case segment == "**" && i == len(segments)-1:
			b.WriteString(".*")
			continue
		case segment == "**" && exclude:
			b.WriteString("(?:[^/]+/)*")
			continue
		case segment == "**":
			b.WriteString("(?:[^./][^/]*/)*")
			continue
		}
		for j, r := range segment {
			switch {
			case r == '*' && j == 0 && !exclude:
				b.WriteString("(?:[^./][^/]*)?")
			case r == '*':
				b.WriteString("[^/]*")
			case r == '?' && j == 0 && !exclude:
				b.WriteString("[^./]")
			case r == '?':
				b.WriteString("[^/]")
			default:
				b.WriteString(regexp.QuoteMeta(string(r)))
			}
		}
		if i < len(segments)-1 {
			b.WriteString("/")
		}
	}
	if exclude {
		b.WriteString("(?:/.*)?")
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

func plural(n int, many string, one ...string) string {
	if n == 1 {
		return strings.Join(one, "")
	}
	return many
}

// readBases records the tsconfig.json files rel's own extends names, the
// ts_config deps; a base of another name has no ts_config and is said.
func (s *programStore) readBases(c *config.Config, rel string, resolved *tsconfig.Resolved) {
	if resolved == nil {
		return
	}
	repoRoot := c.RepoRoot
	dir := filepath.Dir(filepath.Join(repoRoot, filepath.FromSlash(s.configPath(rel))))
	for _, spec := range resolved.Extends {
		basePath, ok := tsconfig.ResolveExtends(dir, spec)
		if !ok {
			continue
		}
		if st, err := statInput(basePath); err != nil || st.IsDir() {
			continue
		}
		baseRel, err := filepath.Rel(repoRoot, basePath)
		if err != nil || strings.HasPrefix(baseRel, "..") {
			continue
		}
		baseRel = filepath.ToSlash(baseRel)
		baseDir, ok := s.configOwner(c, baseRel)
		if !ok {
			log.Printf("typescript: %s extends %q, which no selected ts_config owns; declare an explicit ts_config for the base in its existing BUILD package and add it to //%s:%s's deps under # keep", s.configPath(rel), spec, rel, tsConfigTargetName)
			continue
		}
		if !slices.Contains(s.bases[rel], baseDir) {
			s.bases[rel] = append(s.bases[rel], baseDir)
		}
		s.extended[baseDir] = true
	}
}

func (s *programStore) configOwner(c *config.Config, file string) (string, bool) {
	// An explicit selection owns the file within its BUILD package, even when
	// its basename would otherwise make the directory a program of its own.
	fileDir := parentDir(file)
	for dir := fileDir; ; dir = parentDir(dir) {
		packageBoundary := s.readSelectedConfig(c, dir)
		if file == s.configs[dir] {
			return dir, true
		}
		// A new child BUILD would cut the ancestor's selected source label.
		if dir != fileDir && strings.HasPrefix(s.configs[dir], fileDir+"/") {
			return "", false
		}
		if packageBoundary || dir == "" {
			break
		}
	}
	if file == s.configPath(fileDir) {
		return fileDir, true
	}
	return "", false
}

func foreignReason(manifest string) string {
	return manifest + " is no importer in " + pnpmLockfileName
}

// Once per manifest, whatever the run finds under it.
func (s *programStore) sayForeign(manifest string) {
	if s.foreignSaid[manifest] {
		return
	}
	s.foreignSaid[manifest] = true
	log.Printf("typescript: %s, so pnpm installs nothing for it; nothing is "+
		"written under %s", foreignReason(manifest),
		orRepoRoot(parentDir(manifest)))
}

func listProgram(repoRoot, cfg, tsgo string) (*program, error) {
	return listCompilerProgram(repoRoot, cfg, tsgo, nil)
}

func (s *programStore) discoverCompilerProgram(c *config.Config, cfg, tsgo string, dirInfo func(string) (walk.DirInfo, error)) (*program, error) {
	p, err := s.compilerListing(c.RepoRoot, cfg, tsgo)
	if err != nil {
		return p, err
	}
	return s.reconcileCompilerProgram(c, p, dirInfo)
}

func (s *programStore) reconcileCompilerProgram(c *config.Config, p *program, dirInfo func(string) (walk.DirInfo, error)) (*program, error) {
	if p.manifest || p.refused != "" || p.config == "" {
		return p, nil
	}
	owners := map[string]bool{}
	var outputs []string
	// One crawl from every root's directory loads what a crawl per root would; per root it was quadratic.
	dirs := firstPartyDirs(slices.Values(p.Roots))
	if dirInfo != nil {
		s.observeBuilds(dirs, dirInfo)
	} else {
		s.observeBuilds(dirs)
	}
	for _, root := range p.Roots {
		if !firstParty(root) {
			continue
		}
		if s.generatedProgramFile(c, s.index, root, true) {
			outputs = append(outputs, root)
		}
		for dir := parentDir(root); ; dir = parentDir(dir) {
			owners[dir] = true
			if dir == "" {
				break
			}
		}
	}
	if len(outputs) == 0 {
		return p, nil
	}
	cfg := p.config
	dir := filepath.Join(c.RepoRoot, filepath.FromSlash(parentDir(cfg)))
	for _, pkg := range slices.Sorted(maps.Keys(owners)) {
		if file := s.emission.files[pkg]; file != nil {
			for _, stored := range file.Rules {
				r := s.semanticRule(emissionLabel(c.RepoName, pkg, ":"+stored.Name()))
				declared := ruleOutputs(r, c.RepoName, pkg)
				var files []string
				for _, output := range declared.files {
					info, err := statInput(filepath.Join(c.RepoRoot, filepath.FromSlash(path.Join(pkg, output))))
					if os.IsNotExist(err) {
						continue
					}
					if err != nil {
						return nil, fmt.Errorf("%s: compiler discovery output %s: %w", cfg, path.Join(pkg, output), err)
					}
					if info.Mode().IsRegular() {
						files = append(files, output)
					}
				}
				if declared.tree != "" {
					files = append(files, declared.tree)
				}
				for _, output := range files {
					outputs = append(outputs, path.Join(pkg, output))
				}
			}
		}
	}
	for i, output := range outputs {
		file := filepath.Join(c.RepoRoot, filepath.FromSlash(output))
		rel, err := filepath.Rel(dir, file)
		if err != nil {
			return nil, err
		}
		if strings.ContainsAny(rel, "*?") {
			return nil, fmt.Errorf("%s: generated output %s cannot be excluded literally from compiler discovery; rename the output to remove wildcard characters", cfg, output)
		}
		outputs[i] = filepath.ToSlash(rel)
	}
	tsgo, err := s.binary()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(tsgo, "-p", cfg, "--showConfig", "--pretty", "false", "--locale", "en")
	cmd.Dir = c.RepoRoot
	raw, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%s: compiler discovery exclusions: %w\n%s", cfg, err, raw)
	}
	var effective struct {
		CompilerOptions json.RawMessage `json:"compilerOptions"`
		Exclude         []string        `json:"exclude"`
	}
	if err := json.Unmarshal(raw, &effective); err != nil {
		return nil, fmt.Errorf("%s: compiler discovery exclusions: %w", cfg, err)
	}
	if len(effective.CompilerOptions) == 0 {
		return nil, fmt.Errorf("%s: --showConfig did not return compilerOptions; select a compiler supporting effective discovery configuration", cfg)
	}
	slices.Sort(outputs)
	return listCompilerProgram(c.RepoRoot, cfg, tsgo, append(effective.Exclude, slices.Compact(outputs)...))
}

// relativeFiles are repository-relative files as a config in dir names them.
func relativeFiles(repoRoot, dir string, files []string) ([]string, error) {
	out := make([]string, 0, len(files))
	for _, file := range files {
		rel, err := filepath.Rel(dir, filepath.Join(repoRoot, filepath.FromSlash(file)))
		if err != nil {
			return nil, err
		}
		out = append(out, filepath.ToSlash(rel))
	}
	return out, nil
}

// writeProjection writes a projection config under a fresh name in dir, its
// contents made from that name, and returns the path.
func writeProjection(dir string, contents func(name string) map[string]any) (string, error) {
	file, err := os.CreateTemp(dir, ".gazelle-tsconfig-*.json")
	if err != nil {
		return "", err
	}
	err = json.NewEncoder(file).Encode(contents(file.Name()))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}

func listCompilerProgram(repoRoot, cfg, tsgo string, exclude []string, roots ...string) (*program, error) {
	return listCompilerProgramContext(context.Background(), repoRoot, cfg, tsgo, exclude, roots...)
}

// A listing whose include names .json files could root another listing's
// projection config, so it holds this exclusively; a projection shares it.
var projectionConfigs sync.RWMutex

func holdProjections(repoRoot, cfg string, projection bool) (release func()) {
	switch {
	case includesJSON(repoRoot, cfg):
		projectionConfigs.Lock()
		return projectionConfigs.Unlock
	case projection:
		projectionConfigs.RLock()
		return projectionConfigs.RUnlock
	}
	return func() {}
}

// includesJSON is whether an include spec of cfg matches .json files, which
// tsgo's include expansion does only for a spec ending in .json.
func includesJSON(repoRoot, cfg string) bool {
	r, err := tsconfig.Resolve(filepath.Join(repoRoot, filepath.FromSlash(cfg)))
	if err != nil {
		return true
	}
	return r.Include != nil && slices.ContainsFunc(*r.Include, func(spec string) bool {
		return strings.HasSuffix(strings.ToLower(spec), ".json")
	})
}

func listCompilerProgramContext(ctx context.Context, repoRoot, cfg, tsgo string, exclude []string, roots ...string) (*program, error) {
	project := cfg
	projection := len(roots) > 0 || len(exclude) > 0
	defer holdProjections(repoRoot, cfg, projection)()
	if projection {
		dir := filepath.Join(repoRoot, filepath.FromSlash(parentDir(cfg)))
		files, err := relativeFiles(repoRoot, dir, roots)
		if err != nil {
			return nil, err
		}
		// The compiler rejects source arguments with -p; an adjacent config preserves path defaults.
		name, err := writeProjection(dir, func(name string) map[string]any {
			projection := map[string]any{"extends": "./" + path.Base(cfg)}
			if len(roots) > 0 {
				projection["files"], projection["include"] = files, []string{}
			}
			if len(exclude) > 0 {
				projection["exclude"] = append(slices.Clone(exclude), path.Base(name))
			}
			return projection
		})
		if err != nil {
			return nil, err
		}
		defer os.Remove(name)
		project = name
	}
	// --pretty false: a FORCE_COLOR in the environment would otherwise colour the diagnostics.
	p, err := runListingContext(ctx, repoRoot, tsgo, cfg, []string{"-p", project, "--noEmit", "--listFilesOnly", "--explainFiles",
		"--pretty", "false"})
	if err != nil {
		return nil, err
	}
	p.dir = parentDir(cfg)
	return p, nil
}

func (s *programStore) withKeptSources(c *config.Config, p *program, pkg string, dirInfo ...func(string) (walk.DirInfo, error)) *program {
	return s.withSources(c, p, s.keptProgramSources(c, pkg, dirInfo...), pkg, false)
}

// withSources is p rooting every source it does not list; with withSrcs the
// sources include package srcsOf's srcs beside its kept ones.
func (s *programStore) withSources(c *config.Config, p *program, sources []string, srcsOf string, withSrcs bool) *program {
	if p.refused != "" {
		return p
	}
	roots, added := s.rootsWith(c, p, sources)
	if !added {
		return p
	}
	tsgo, err := s.binary()
	if err != nil {
		fatalf("typescript: %s: %v", p.config, err)
	}
	listed, err := s.listRoots(c.RepoRoot, p, tsgo, roots)
	if err != nil {
		fatalf("typescript: %v", err)
	}
	s.importFacts.rooted(listed, p, srcsOf, withSrcs)
	return listed
}

func (s *programStore) listRoots(repoRoot string, p *program, tsgo string, roots []string) (*program, error) {
	if p.manifest {
		return listManifestRoots(repoRoot, p.config, tsgo, roots)
	}
	listed, taken, err := s.takeSpeculation(repoRoot, p.config, tsgo, roots)
	if !taken {
		listed, err = listCompilerProgram(repoRoot, p.config, tsgo, nil, roots...)
	}
	s.listingPool().keep(listed)
	return listed, err
}

// rootsWith is p's roots with every source p does not list, and whether there was one.
func (s *programStore) rootsWith(c *config.Config, p *program, sources []string) ([]string, bool) {
	listedFiles := make(map[string]bool, len(p.Files))
	for _, file := range p.Files {
		listedFiles[file] = true
	}
	var missing []string
	for _, file := range sources {
		if programCandidate(file) && !listedFiles[file] && !s.generatedProgramFile(c, s.index, file, true) {
			missing = append(missing, file)
			listedFiles[file] = true
		}
	}
	if len(missing) == 0 {
		return nil, false
	}
	roots := append(slices.Clone(p.Roots), missing...)
	slices.Sort(roots)
	return slices.Compact(roots), true
}

// speculateSources starts the listing GenerateRules will ask of pkg's program
// alongside the one Configure lists next, its kept sources': srcs adds a listed
// declaration's JavaScript twin, which only that listing roots.
func (s *programStore) speculateSources(c *config.Config, p *program, pkg string, kept []string) {
	if !s.fullWalk || p.refused != "" || p.manifest || p.config == "" {
		return
	}
	tsgo, err := s.findBinary()
	if err != nil {
		return
	}
	sources := slices.Clone(kept)
	for _, file := range p.Files {
		twin := javaScriptTwin(file)
		if twin == "" || !firstParty(twin) || parentDir(twin) != pkg && !dirIsAncestorOf(pkg, parentDir(twin)) {
			continue
		}
		// Only a prediction: the listing is taken only for the roots srcs gives.
		if info, err := os.Lstat(filepath.Join(c.RepoRoot, filepath.FromSlash(twin))); err == nil && info.Mode().IsRegular() {
			sources = append(sources, twin)
		}
	}
	roots, added := s.rootsWith(c, p, sources)
	if keptRoots, _ := s.rootsWith(c, p, kept); !added || slices.Equal(roots, keptRoots) {
		return
	}
	s.speculate(c.RepoRoot, p.config, tsgo, roots)
}

// A non-nil set must be s.srcs(pkg, getConfig(c)); nil computes it after the early returns, since srcs records lookups.
func (s *programStore) compilerProgram(c *config.Config, selectedConfig, pkg string, set *srcSet,
	dirInfo ...func(string) (walk.DirInfo, error)) *program {
	cfg := compilerConfigSource(c, selectedConfig, pkg, dirInfo...)
	if cfg == "" || s.generatedFile(cfg, true) {
		return nil
	}
	var observe func(string) (walk.DirInfo, error)
	if len(dirInfo) > 0 {
		observe = dirInfo[0]
	}
	if _, err := s.resolveCompilerConfig(c, cfg, observe); errors.Is(err, tsconfig.ErrAdmission) {
		fatal(err)
	}
	if set == nil {
		set = new(s.srcs(pkg, getConfig(c)))
	}
	sources := s.keptProgramSources(c, pkg, dirInfo...)
	for _, files := range [][]string{set.library, set.test, set.declaration} {
		sources = append(sources, files...)
	}
	if cfg == tsconfigIn(parentDir(cfg)) {
		p := s.inputs[parentDir(cfg)].program
		if p == nil {
			p = s.programs[parentDir(cfg)]
		}
		if p != nil {
			if p.manifest || p.refused != "" {
				return nil
			}
			return s.withSources(c, p, sources, pkg, true)
		}
	}
	p := s.compilerPrograms[cfg]
	if p == nil {
		if _, err := statInput(filepath.Join(c.RepoRoot, filepath.FromSlash(cfg))); os.IsNotExist(err) {
			return nil
		}
		tsgo, err := s.binary()
		if err != nil {
			fatalf("typescript: %s: %v", cfg, err)
		}
		p, err = s.discoverCompilerProgram(c, cfg, tsgo, observe)
		if err != nil {
			fatalf("typescript: %v", err)
		}
		if s.compilerPrograms == nil {
			s.compilerPrograms = map[string]*program{}
		}
		s.compilerPrograms[cfg] = p
	}
	return s.withSources(c, p, sources, pkg, true)
}

func compilerClosureError(p *program, consumer, selected string) error {
	if p != nil && p.refused == "" {
		return nil
	}
	reason := "no observed compiler program"
	if p != nil {
		reason = p.refused
	}
	return fmt.Errorf("typescript: %s cannot discover its compiler closure: selected tsconfig %q: %s. Did you mean to select an authored, readable compiler configuration, or keep the whole rule or ignore its package and maintain sources and deps manually?", consumer, selected, reason)
}

// A vitest config's listing: no tsconfig.json is its program (--ignoreConfig,
// else TS5112), a .mjs is a root (--allowJs), and the runner's resolution.
var vitestConfigFlags = []string{"--noEmit", "--listFilesOnly",
	"--explainFiles", "--ignoreConfig", "--allowJs", "--module", "esnext",
	"--moduleResolution", "bundler", "--skipLibCheck", "--pretty", "false"}

func listVitestConfig(repoRoot, tsgo, cfg string,
) (*program, error) {
	args := append(slices.Clone(vitestConfigFlags), cfg)
	return runListing(repoRoot, tsgo, cfg, args)
}

func (s *programStore) configProgram(repoRoot, cfg string) *program {
	if s.generatedFile(cfg, true) {
		return nil
	}
	s.requireAuthoredScope(s.repoConfig, cfg, cfg)
	if p := s.vitestPrograms[cfg]; p != nil {
		return p
	}
	if s.vitestPrograms == nil {
		s.vitestPrograms = map[string]*program{}
	}
	tsgo, err := s.binary()
	if err != nil {
		fatalf("typescript: %s: %v", cfg, err)
	}
	p, err := listVitestConfig(repoRoot, tsgo, cfg)
	if err != nil {
		fatalf("typescript: %v", err)
	}
	s.vitestPrograms[cfg] = p
	return p
}

// installMissing says why the listing cannot be trusted: a root lockfile with
// no node_modules from pnpm; tsgo prints no line for an unresolved import.
func installMissing(repoRoot string) string {
	if _, err := statInput(filepath.Join(repoRoot, pnpmLockfileName)); err != nil {
		return ""
	}
	marker := filepath.Join(repoRoot, "node_modules", ".modules.yaml")
	if _, err := statInput(marker); err == nil {
		return ""
	}
	return pnpmLockfileName + " is at the root and node_modules/.modules.yaml " +
		"is not: tsgo lists no edge into a package that is not installed, so " +
		"run pnpm install and rerun"
}

func (s *programStore) requireInstall(repoRoot string) {
	if s.installChecked {
		return
	}
	s.installChecked = true
	if why := installMissing(repoRoot); why != "" {
		fatalf("typescript: %s", why)
	}
}

func (p *program) typeEdges() []explainfiles.Edge {
	cfg := p.config
	if cfg == "" {
		cfg = tsconfigIn(p.dir)
	}
	var out []explainfiles.Edge
	for _, entries := range [][]explainfiles.TypeEntry{p.Types, p.Implicit} {
		for _, te := range entries {
			out = append(out, explainfiles.Edge{Kind: explainfiles.TypeReference,
				From: cfg, To: te.File, Specifier: te.Entry})
		}
	}
	for _, edge := range p.Edges {
		if edge.From == cfg && edge.Kind == explainfiles.TypeReference {
			out = append(out, edge)
		}
	}
	return out
}

func (p *program) candidateEdge(candidate resolutionCandidate) explainfiles.Edge {
	selected := explainfiles.Edge{From: candidate.from, To: candidate.path, Specifier: candidate.specifier, Kind: candidate.kind}
	if !selected.Kind.ModuleSpecifier() {
		return selected
	}
	if p.moduleEdges == nil {
		// An Import wins; otherwise the last module-specifier edge does, as a scan in order would pick.
		p.moduleEdges = map[[3]string]explainfiles.EdgeKind{}
		for _, edge := range p.Edges {
			key := [3]string{edge.From, edge.Specifier, edge.To}
			if kind, seen := p.moduleEdges[key]; edge.Kind.ModuleSpecifier() && (!seen || kind != explainfiles.Import) {
				p.moduleEdges[key] = edge.Kind
			}
		}
	}
	if kind, ok := p.moduleEdges[[3]string{candidate.from, candidate.specifier, candidate.resolved}]; ok {
		selected.Kind = kind
	}
	return selected
}

// tsgo exits non-zero on any diagnostic and still lists what it could, so the
// listing is kept whatever the exit; TS18003 alone is a program with no inputs.
func runListing(repoRoot, tsgo, subject string, args []string,
) (*program, error) {
	return runListingContext(context.Background(), repoRoot, tsgo, subject, args)
}

func runListingContext(ctx context.Context, repoRoot, tsgo, subject string, args []string,
) (*program, error) {
	if listingCacheDir == "" {
		return uncachedListing(ctx, repoRoot, tsgo, subject, args)
	}
	id := listingKey(repoRoot, tsgo, subject, args)
	if p, patched := loadListing(id, subject); p != nil {
		if patched && listingPatchVerify {
			if err := verifyListing(ctx, repoRoot, tsgo, subject, args, p, "patched"); err != nil {
				return nil, err
			}
		}
		return p, nil
	}
	run := args
	narrowed, remove, ok := narrowFilesList(id, repoRoot, tsgo, subject, args)
	if ok {
		run = narrowed
	}
	p, err := uncachedListing(ctx, repoRoot, tsgo, subject, run)
	if ok {
		remove()
		if err == nil && listingPatchVerify {
			err = verifyListing(ctx, repoRoot, tsgo, subject, args, p, "narrowed")
		}
	}
	if err == nil {
		saveListing(id, repoRoot, subject, args, p)
		if _, kept := loadedListings.Load(id.key); kept {
			p.key = id.key
		} else {
			noteIncomplete(subject + " was listed without a read set")
		}
	}
	return p, err
}

var uncachedListing = runListingUncached

func runListingUncached(ctx context.Context, repoRoot, tsgo, subject string, args []string,
) (*program, error) {
	args = slices.Concat(args, []string{"--traceResolution", "--locale", "en"})
	if compiler, _ := inProcessCompiler(tsgo); compiler != nil {
		p, err := listInProcess(ctx, compiler, repoRoot, subject, args)
		if !errors.Is(err, listing.ErrUnsupported) {
			if err == nil && listingInProcessMode == "verify" {
				err = verifyInProcess(ctx, repoRoot, tsgo, subject, args, p)
			}
			return p, err
		}
		if listingVerbose {
			log.Printf("typescript: %s: listing through tsgo: %v", subject, err)
		}
	}
	return listThroughTsgo(ctx, repoRoot, tsgo, subject, args)
}

func listThroughTsgo(ctx context.Context, repoRoot, tsgo, subject string, args []string) (*program, error) {
	cmd := exec.CommandContext(ctx, tsgo, args...)
	if ctx.Done() != nil {
		dieWithParent(cmd)
	}
	cmd.Dir = repoRoot
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", subject, err)
	}
	var facts resolutionFacts
	split := newTraceSplitter(repoRoot, &facts)
	runErr := startTsgo(cmd)
	if runErr == nil {
		if err := eachLine(stdout, split.line); err != nil {
			// Nothing reads the pipe tsgo still writes to, so it would never exit.
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return nil, fmt.Errorf("%s: %w", subject, err)
		}
		runErr = cmd.Wait()
	}
	if ctx.Err() != nil {
		// A cancelled listing stopped part way, so it is not one to keep.
		return nil, fmt.Errorf("%s: %w", subject, context.Cause(ctx))
	}
	return programOfOutput(split, subject, args, runErr, stderr.String())
}

// programOfOutput is the program in what split took from tsgo's output.
func programOfOutput(split *traceSplitter, subject string, args []string, runErr error, stderr string) (*program, error) {
	text, candidates, err := split.finish()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", subject, err)
	}
	l, err := explainfiles.Parse(text)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", subject, err)
	}
	p := &program{Listing: *l, candidates: candidates, resolution: *split.facts, config: subject,
		modules: slices.Sorted(maps.Keys(split.modules)), typeRoots: split.typeRoots}
	internProgram(p)
	for i := range p.candidates {
		candidate := &p.candidates[i]
		if candidate.kind == explainfiles.TypeReference && (candidate.from == "" || path.Base(candidate.from) == "__inferred type names__.ts") {
			candidate.from = subject
		}
	}
	switch {
	case runErr == nil:
		return p, nil
	case len(p.Diagnostics) == 0:
		return nil, fmt.Errorf("%s: tsgo %s failed (%v) with no diagnostic:\n%s%s",
			subject, strings.Join(args, " "), runErr, text,
			stderr)
	case len(p.Files) > 0, noInputs(p):
		return p, nil
	}
	p.refused = fmt.Sprintf("tsgo %v: %s", runErr,
		strings.Join(p.Diagnostics, "\n"))
	return p, nil
}

// eachLine hands fn each line r yields, newline kept, as tsgo writes them: r is
// read in chunks each copied into one string, which the lines are substrings of.
func eachLine(r io.Reader, fn func(line string) error) error {
	buf := make([]byte, 0, 1<<20)
	for {
		read := len(buf)
		n, readErr := r.Read(buf[read:cap(buf)])
		buf = buf[:read+n]
		// What came before this read holds no newline: it was the end of the last.
		if end := bytes.LastIndexByte(buf[read:], '\n') + 1; end > 0 {
			end += read
			for chunk := string(buf[:end]); chunk != ""; {
				line := chunk[:strings.IndexByte(chunk, '\n')+1]
				chunk = chunk[len(line):]
				if err := fn(line); err != nil {
					return err
				}
			}
			buf = buf[:copy(buf, buf[end:])]
		} else if len(buf) == cap(buf) {
			buf = slices.Grow(buf, cap(buf))
		}
		switch {
		case errors.Is(readErr, io.EOF) && len(buf) > 0:
			return fn(string(buf))
		case errors.Is(readErr, io.EOF):
			return nil
		case readErr != nil:
			return readErr
		}
	}
}

func noInputs(p *program) bool {
	for _, d := range p.Diagnostics {
		if !strings.Contains(d, "error TS18003:") {
			return false
		}
	}
	return len(p.Diagnostics) > 0
}

func listManifestProgram(c *config.Config, rel string, tc *tsConfig) {
	if tc.foreignManifest != "" || tc.programs.metadataIdentity(c, path.Join(rel, "package.json")) != authoredInput {
		return
	}
	repoRoot := c.RepoRoot
	roots, err := manifestProgramRoots(repoRoot, rel)
	if err != nil {
		log.Printf("typescript: %v; no manifest-owned program generated", err)
		return
	}
	if len(roots) == 0 {
		return
	}
	tsgo, err := tc.programs.binary()
	if errors.Is(err, errNoTsgo) {
		tc.programs.skipped = true
		return
	}
	if err != nil {
		fatalf("typescript: %v", err)
	}
	p, err := listManifestRoots(repoRoot, path.Join(rel, "package.json"), tsgo, roots)
	if err != nil {
		fatalf("typescript: %v", err)
	}
	tc.programs.record(p)
}

func (s *programStore) configPath(dir string) string {
	if config := s.configs[dir]; config != "" {
		return config
	}
	return tsconfigIn(dir)
}

func listManifestRoots(repoRoot, manifest, tsgo string, roots []string) (*program, error) {
	args := []string{"--noEmit", "--listFilesOnly", "--explainFiles", "--ignoreConfig", "--allowJs", "--module", "preserve", "--types", "*", "--skipLibCheck", "--pretty", "false"}
	p, err := runListing(repoRoot, tsgo, manifest, append(args, roots...))
	if err != nil {
		return nil, err
	}
	p.dir = parentDir(manifest)
	p.manifest = true
	return p, nil
}
