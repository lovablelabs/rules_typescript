// The tsgo step runs tsgo from a program root under the target's output
// directory: the action's sources at their paths, the chain's node_modules in.

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/mikn/rules_typescript/ts/tools/explainfiles"
	"github.com/mikn/rules_typescript/ts/tools/tsconfig"
)

// runTsgo lays the program root out, runs the command from it (checked against
// -check when given) and removes it: the node_modules walk needs a root.
func runTsgo(args []string) error {
	flags := flag.NewFlagSet("tsgo", flag.ExitOnError)
	root := flags.String("root", "", "the program root to lay out, under the target's output directory")
	absoluteCopyArgs := flags.Bool("absolute-copy-args", false, "pass copied file arguments as absolute paths")
	verifyCopies := flags.Bool("verify-copies", false, "fail if the tool changes a copied input")
	discoverConfig := flags.String("discover-tsconfig", "", "generated program config exposed to tools that discover tsconfig.json beside sources")
	var sources, copies, importers, inherited, runtimeLinks, overlays, manifests, toolEnv, runtimeScopes stringList
	var editor actionConfig
	flags.StringVar(&editor.out, "editor-config", "", "compiler project to project for the editor")
	flags.StringVar(&editor.baseline, "editor-baseline", "", "compiler baseline options")
	flags.StringVar(&editor.binDir, "editor-bin-dir", "", "compiler output tree")
	flags.Var(&editor.generatedDirectories, "editor-generated-directory", "workspace-relative generated directory (repeatable)")
	flags.Var(&editor.generatedFiles, "editor-generated-file", "workspace-relative generated file (repeatable)")
	flags.Var(&editor.generatedMembers, "editor-generated-member", "package name of a linked workspace member with generated sources (repeatable)")
	editorOut := flags.String("editor-out", "", "compiler-resolved editor project output")
	flags.StringVar(&editor.editorPath, "editor-path", "", "editor project workspace destination")
	flags.Var(&sources, "source",
		"a declared compiler input linked at its logical source path (repeatable)")
	flags.Var(&toolEnv, "tool-env", "NAME=executable input path, made absolute before entering the program root (repeatable)")
	flags.Var(&copies, "copy", "a source input copied at its workspace path for realpath-based module resolution (repeatable)")
	flags.Var(&importers, "node_modules",
		"an importer's node_modules directory, nearest first (repeatable); "+
			"the last is the lockfile's root importer")
	flags.Var(&inherited, "inherit_node_modules",
		"a dependency's or source's importer node_modules directory outside the chain, "+
			"resolving its own links before the chain's (repeatable)")
	flags.Var(&runtimeLinks, "runtime_link",
		"an importer link a tool loads at run time, laid at its path relative to bin "+
			"over the importers' entry of its name, so a program on type views still "+
			"runs the tool's JavaScript from the tree (repeatable)")
	flags.Var(&overlays, "overlay",
		"a generated compiler input or dependency output directory, laid at "+
			"its path relative to bin; JavaScript and original source package scopes "+
			"are not replaced (repeatable)")
	flags.Var(&manifests, "manifest",
		"the as-built package.json of a direct dependency at or above this "+
			"package, laid at its package's package.json unless an original source scope is present (repeatable)")
	flags.Var(&runtimeScopes, "runtime_scope", "a package scope, its placed copy and the scope's short path and repository as JSON (repeatable)")
	modulePairs := flags.String("module_pairs", "", "the module pairs list the runtime scopes are checked against")
	check := flags.String("check", "",
		"the ownership manifest the --explainFiles listing is checked against; "+
			"without it the run's output is relayed and nothing is parsed")
	project := flags.String("tsconfig", "",
		"the target's tsconfig.json; with -check, an own src the listing "+
			"lacks that its chain's exclude names fails the step")
	stamp := flags.String("stamp", "", "file to create when tsgo exits 0")
	if err := flags.Parse(args); err != nil {
		return err
	}
	cmdline := flags.Args()
	if *root == "" || len(cmdline) == 0 {
		return errors.New("tsgo needs -root=DIR and a command after --")
	}
	if err := validateRuntimeScopes(runtimeScopes, *modulePairs); err != nil {
		return err
	}
	var own *ownership
	var chain *tsconfig.Resolved
	if *check != "" {
		var err error
		if own, err = readOwnership(*check); err != nil {
			return err
		}
		if *project != "" {
			if chain, err = tsconfig.Resolve(*project); err != nil {
				return err
			}
		}
	}
	err := editor.layOutProgramRoot(*root, sources, importers, inherited, overlays, manifests)
	if err != nil {
		return err
	}
	defer removeUndeclared(*root, sources)
	for _, link := range runtimeLinks {
		if err := placeRuntimeLink(*root, link, importers); err != nil {
			return err
		}
	}

	// Copy config imports and linted sources into the program root so tools
	// that follow symlinks resolve imports inside the program root.
	for _, file := range copies {
		logical := compilerPath(file)
		if !fs.ValidPath(logical) || logical == "." || logical == outputTree || strings.HasPrefix(logical, outputTree+"/") {
			return fmt.Errorf("-copy=%s has no copy path outside %s", file, outputTree)
		}
		at := filepath.Join(*root, filepath.FromSlash(logical))
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			return err
		}
		if err := os.Remove(at); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := copyFile(file, at); err != nil {
			return err
		}
	}
	var discoveredShims map[string]bool
	if *discoverConfig != "" {
		var err error
		discoveredShims, err = discoverProgramConfig(*root, *discoverConfig, sources)
		if err != nil {
			return err
		}
	}

	tool, err := filepath.Abs(cmdline[0])
	if err != nil {
		return err
	}
	cmdline = append([]string{tool}, cmdline[1:]...)
	projected := make(map[string]string, len(sources))
	for _, source := range sources {
		projected[source] = compilerPath(source)
	}
	for i := 1; i < len(cmdline); i++ {
		if logical, ok := projected[cmdline[i]]; ok {
			cmdline[i] = logical
		}
	}
	if *absoluteCopyArgs {
		paths := make(map[string]string, len(copies))
		for _, file := range copies {
			logical := compilerPath(file)
			absolute, err := filepath.Abs(filepath.Join(*root, filepath.FromSlash(logical)))
			if err != nil {
				return err
			}
			paths[logical] = absolute
		}
		for i := 1; i < len(cmdline); i++ {
			if absolute, ok := paths[cmdline[i]]; ok {
				cmdline[i] = absolute
			}
		}
	}

	env := make([]string, 0, len(toolEnv))
	for _, binding := range toolEnv {
		name, path, ok := strings.Cut(binding, "=")
		if !ok || name == "" || path == "" {
			return fmt.Errorf("-tool-env needs NAME=executable, got %q", binding)
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		env = append(env, name+"="+absolute)
	}
	if editor.out != "" {
		editor.project = *project
		err = editorRun(*root, cmdline, editor, *editorOut, env...)
	} else if own == nil {
		err = runToolIn(*root, os.Stdout, cmdline, env...)
	} else {
		err = checkedRun(*root, cmdline, own, chain, *project, env...)
	}
	if err != nil {
		return err
	}
	if *verifyCopies {
		for _, file := range copies {
			logical := compilerPath(file)
			if discoveredShims[filepath.FromSlash(logical)] {
				continue
			}
			original, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			staged, err := os.ReadFile(filepath.Join(*root, filepath.FromSlash(logical)))
			if err != nil {
				return err
			}
			if !bytes.Equal(original, staged) {
				return fmt.Errorf("validation changed input %s; configure the tool in check-only mode", file)
			}
		}
	}
	if *stamp == "" {
		return nil
	}
	return os.WriteFile(*stamp, nil, 0o644)
}

func discoverProgramConfig(root, configArtifact string, sources []string) (map[string]bool, error) {
	if err := materializeOutputFile(root, configArtifact); err != nil {
		return nil, err
	}
	dir := filepath.Dir(binRelative(configArtifact))
	configs := map[string]bool{filepath.Join(dir, "tsconfig.json"): true}
	for _, source := range sources {
		source = filepath.FromSlash(compilerPath(source))
		if filepath.Base(source) == "tsconfig.json" && (dir == "." || strings.HasPrefix(source, dir+string(filepath.Separator))) {
			configs[source] = true
		}
	}
	for config := range configs {
		at := filepath.Join(root, config)
		data, err := json.Marshal(struct {
			Extends         string          `json:"extends"`
			CompilerOptions map[string]bool `json:"compilerOptions"`
		}{
			Extends:         fileRelative(filepath.ToSlash(filepath.Dir(config)), filepath.ToSlash(configArtifact)),
			CompilerOptions: map[string]bool{"noEmit": true},
		})
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			return nil, err
		}
		if err := os.Remove(at); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if err := os.WriteFile(at, append(data, '\n'), 0o644); err != nil {
			return nil, err
		}
	}
	return configs, nil
}

func isStrictAncestor(dir, target string) bool {
	return strings.HasPrefix(target, dir+string(filepath.Separator))
}

func rootBoundaries(root string) (string, string, error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	rootCanon, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		rootCanon = rootAbs
	}
	return rootAbs, rootCanon, nil
}

// linkWithoutRoot symlinks target at at, except when target is root (skipped)
// or a strict ancestor of root (expanded into real directories of links so
// siblings stay reachable without creating a symlink cycle back to root).
func linkWithoutRoot(at, target, rootAbs, rootCanon string) error {
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	targetCanon, err := filepath.EvalSymlinks(targetAbs)
	if err != nil {
		targetCanon = targetAbs
	}
	if targetAbs == rootAbs || targetCanon == rootCanon {
		return nil
	}
	if !isStrictAncestor(targetAbs, rootAbs) && !isStrictAncestor(targetCanon, rootCanon) {
		return linkTo(at, targetAbs)
	}
	entries, err := os.ReadDir(targetAbs)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(at, 0o755); err != nil {
		return err
	}
	for _, entry := range entries {
		if err := linkWithoutRoot(filepath.Join(at, entry.Name()), filepath.Join(targetAbs, entry.Name()), rootAbs, rootCanon); err != nil {
			return err
		}
	}
	return nil
}

// materializeOutputFile copies an output-tree file into root under real
// directories so resolvers that canonicalize `extends` targets keep relative
// `paths` inside root instead of escaping into the exec root.
func materializeOutputFile(root, rel string) error {
	clean := filepath.ToSlash(filepath.Clean(rel))
	if filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" || !fs.ValidPath(clean) || clean == "." {
		return fmt.Errorf("-discover-tsconfig=%s is not a valid relative path", rel)
	}
	rootAbs, rootCanon, err := rootBoundaries(root)
	if err != nil {
		return err
	}
	at := root
	parts := strings.Split(clean, "/")
	for _, part := range parts[:len(parts)-1] {
		at = filepath.Join(at, part)
		info, err := os.Lstat(at)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if err := os.Mkdir(at, 0o755); err != nil {
				return err
			}
		case err != nil:
			return err
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := filepath.EvalSymlinks(at)
			if err != nil {
				return err
			}
			target, err = filepath.Abs(target)
			if err != nil {
				return err
			}
			entries, err := os.ReadDir(target)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			if err := os.Remove(at); err != nil {
				return err
			}
			if err := os.Mkdir(at, 0o755); err != nil {
				return err
			}
			for _, entry := range entries {
				if err := linkWithoutRoot(filepath.Join(at, entry.Name()), filepath.Join(target, entry.Name()), rootAbs, rootCanon); err != nil {
					return err
				}
			}
		case !info.IsDir():
			return fmt.Errorf("expected directory at %s while materializing %s", at, rel)
		}
	}
	dest := filepath.Join(at, parts[len(parts)-1])
	if err := os.Remove(dest); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return copyFile(filepath.FromSlash(clean), dest)
}

// checkedRun keeps the listing off stdout: a failing tsgo relays its
// diagnostics, or all it printed when none parse; a passing one is checked.
func checkedRun(dir string, cmdline []string, own *ownership,
	chain *tsconfig.Resolved, project string, env ...string) error {
	var out bytes.Buffer
	runErr := runToolIn(dir, &out, cmdline, env...)
	listing, parseErr := explainfiles.Parse(out.String())
	if runErr != nil {
		if parseErr != nil || len(listing.Diagnostics) == 0 {
			os.Stdout.Write(out.Bytes())
		} else {
			fmt.Println(strings.Join(listing.Diagnostics, "\n"))
		}
		return runErr
	}
	if parseErr != nil {
		return parseErr
	}
	execroot, err := os.Getwd()
	if err != nil {
		return err
	}
	canonicalExecroot, err := filepath.EvalSymlinks(execroot)
	if err != nil {
		return err
	}
	paths := newRootPaths(filepath.Join(execroot, dir), execroot, canonicalExecroot)
	if chain != nil && chain.Exclude != nil {
		logicalOwn := make(map[string]bool, len(own.own))
		originals := make(map[string]string, len(own.own))
		for file := range own.own {
			logical := compilerPath(file)
			logicalOwn[logical], originals[logical] = true, file
		}
		logicalFiles := make([]string, len(listing.Files))
		for i, file := range listing.Files {
			logicalFiles[i] = compilerPath(paths.through(file))
		}
		logicalChain := *chain
		logicalChain.ExcludeDir = compilerPath(chain.ExcludeDir)
		hits := excludedSrcs(logicalOwn, logicalFiles, &logicalChain, execroot)
		for i := range hits {
			hits[i].file = originals[hits[i].file]
		}
		if len(hits) > 0 {
			return errors.New(own.reportExcluded(project, hits))
		}
	}
	if err := resolveEdges(listing, own, paths); err != nil {
		return err
	}
	findings, err := own.check(listing)
	if err != nil {
		return err
	}
	if len(findings) > 0 {
		return &undeclaredDeps{own.report(findings)}
	}
	return nil
}

// resolveEdges rewrites each own file's edge to the declared input it reaches.
func resolveEdges(listing *explainfiles.Listing, own *ownership, paths *rootPaths) error {
	var npmInputs []npmInput
	target := func(listed string) (string, error) {
		at := filepath.FromSlash(listed)
		if !filepath.IsAbs(at) {
			at = filepath.Join(paths.rootAbs, at)
		}
		for _, base := range []string{paths.execroot, paths.canonicalExecroot} {
			if rel, ok := below(base, at); ok {
				if _, held := own.files[npmPackageRoot(rel)]; held {
					return rel, nil
				}
			}
		}
		to := paths.through(listed)
		if !filepath.IsAbs(to) {
			return to, nil
		}
		if npmInputs == nil {
			var err error
			if npmInputs, err = declaredNpmInputs(paths.execroot, own.files); err != nil {
				return "", err
			}
		}
		return throughNpmInputs(npmInputs, to)
	}
	targets := map[string]string{}
	for i, e := range listing.Edges {
		from := paths.through(e.From)
		listing.Edges[i].From = from
		if !own.own[from] {
			continue
		}
		to, ok := targets[e.To]
		if !ok {
			var err error
			if to, err = target(e.To); err != nil {
				return err
			}
			targets[e.To] = to
		}
		listing.Edges[i].To = to
	}
	return nil
}

type npmInput struct {
	file, physical string
}

func declaredNpmInputs(execroot string, files map[string][]fileOwner) ([]npmInput, error) {
	inputs := make([]npmInput, 0)
	for input := range files {
		if !strings.Contains(input, "/.pnpm/") || npmPackageRoot(input) != input {
			continue
		}
		physical, err := filepath.EvalSymlinks(filepath.Join(execroot, filepath.FromSlash(input)))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("resolve npm input %s: %w", input, err)
		}
		inputs = append(inputs, npmInput{file: input, physical: physical})
	}
	return inputs, nil
}

func throughNpmInputs(inputs []npmInput, listed string) (string, error) {
	at := filepath.Clean(filepath.FromSlash(listed))
	packageRoot := npmPackageRoot(filepath.ToSlash(at))
	listedFile, listedErr := os.Stat(at)
	var matched string
	for _, input := range inputs {
		member, ok := below(input.physical, at)
		if !ok {
			if packageRoot == "" {
				continue
			}
			member = strings.TrimPrefix(filepath.ToSlash(at)[len(packageRoot):], "/")
		}
		file := filepath.Join(input.physical, filepath.FromSlash(member))
		// One stat rules out a missing or another file; EvalSymlinks walks every component.
		if listedErr == nil {
			info, err := os.Stat(file)
			if errors.Is(err, fs.ErrNotExist) || err == nil && !os.SameFile(info, listedFile) {
				continue
			}
		}
		physical, err := filepath.EvalSymlinks(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("resolve npm input %s: %w", path.Join(input.file, member), err)
		}
		if physical != at {
			continue
		}
		candidate := path.Join(input.file, member)
		if matched != "" && matched != candidate {
			return "", fmt.Errorf("%s matches multiple declared npm store inputs", listed)
		}
		matched = candidate
	}
	if matched == "" {
		return listed, nil
	}
	return matched, nil
}

// rootPaths resolves the paths a finished tsgo listed, each path and symlink
// once: an app's listing names the same files across thousands of edges.
type rootPaths struct {
	rootAbs, execroot, canonicalExecroot string
	listed                               map[string]string
	symlinks                             map[string]resolvedPath
}

type resolvedPath struct {
	path string
	err  error
}

func newRootPaths(rootAbs, execroot, canonicalExecroot string) *rootPaths {
	return &rootPaths{
		rootAbs:           rootAbs,
		execroot:          execroot,
		canonicalExecroot: canonicalExecroot,
		listed:            map[string]string{},
		symlinks:          map[string]resolvedPath{},
	}
}

func (r *rootPaths) evalSymlinks(p string) (string, error) {
	resolved, ok := r.symlinks[p]
	if !ok {
		resolved.path, resolved.err = filepath.EvalSymlinks(p)
		r.symlinks[p] = resolved
	}
	return resolved.path, resolved.err
}

// through is the exec-root path of a listed file the root links, or the
// store path of a file under a chain link, which tsgo lists at the link.
func (r *rootPaths) through(listed string) string {
	through, ok := r.listed[listed]
	if !ok {
		through = r.throughRoot(listed)
		r.listed[listed] = through
	}
	return through
}

func (r *rootPaths) throughRoot(listed string) string {
	at := filepath.FromSlash(listed)
	if !filepath.IsAbs(at) {
		at = filepath.Join(r.rootAbs, at)
	}
	// Type-package resolution can realpath a source link before listing it.
	if _, staged := r.belowLinkedRoot(r.rootAbs, at); !staged {
		if rel, ok := r.belowLinkedRoot(r.execroot, at); ok {
			listed = rel
		}
	}
	if root := npmPackageRoot(filepath.ToSlash(at)); root != "" {
		parent, err := r.evalSymlinks(filepath.Dir(root))
		if err != nil {
			return listed
		}
		packagePath := filepath.Join(parent, filepath.Base(root))
		// Declared npm links are relative; absolute sandbox tree links retain their File coordinate.
		if target, err := os.Readlink(packagePath); err == nil && !filepath.IsAbs(target) {
			packagePath = filepath.Join(parent, target)
		}
		member := strings.TrimPrefix(filepath.ToSlash(at)[len(root):], "/")
		target := filepath.Join(packagePath, filepath.FromSlash(member))
		if rel, ok := below(r.canonicalExecroot, target); ok {
			return rel
		}
		return filepath.ToSlash(target)
	}
	target, err := os.Readlink(at)
	if err != nil {
		return listed
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(at), target)
	}
	if rel, ok := r.belowLinkedRoot(r.execroot, target); ok {
		return rel
	}
	return listed
}

// Compiler paths can bypass a symlinked checkout while source links retain it.
func (r *rootPaths) belowLinkedRoot(root, target string) (string, bool) {
	if relative, ok := below(root, target); ok {
		return relative, true
	}
	canonical, err := r.evalSymlinks(root)
	if err != nil {
		return "", false
	}
	return below(canonical, target)
}

func npmPackageRoot(p string) string {
	const marker = "node_modules/"
	i := strings.LastIndex(p, marker)
	if i < 0 || (i > 0 && p[i-1] != '/') {
		return ""
	}
	start := i + len(marker)
	name, _, _ := strings.Cut(p[start:], "/")
	if name == "" {
		return ""
	}
	end := start + len(name)
	if strings.HasPrefix(name, "@") {
		if end == len(p) {
			return ""
		}
		member, _, _ := strings.Cut(p[end+1:], "/")
		if member == "" {
			return ""
		}
		end += 1 + len(member)
	}
	return p[:end]
}

// below is target relative to dir when target is under it.
func below(dir, target string) (string, bool) {
	rel, err := filepath.Rel(dir, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

func underNodeModules(p string) bool {
	return strings.HasPrefix(p, "node_modules/") ||
		strings.Contains(p, "/node_modules/")
}

// Bazel's output tree, the top-level entry every action output is under.
const outputTree = "bazel-out"

func compilerPath(file string) string {
	if strings.HasPrefix(file, outputTree+"/") {
		return binRelative(file)
	}
	return file
}

// removeUndeclared removes a tree laid out beside the outputs only in Bazel's
// own exec root, where it outlives the action and an enclosing package's overlay
// walk would enter it. That exec root links each top-level source directory into
// the workspace; a sandbox or remote executor makes real ones and discards them.
func removeUndeclared(dir string, sources []string) {
	for _, source := range sources {
		top, rest, nested := strings.Cut(source, "/")
		if top == "external" {
			repo, member, ok := strings.Cut(rest, "/")
			top, nested = top+"/"+repo, ok && member != ""
		}
		if !nested || top == outputTree || top == ".." {
			continue
		}
		if info, err := os.Lstat(top); err == nil && info.IsDir() {
			return
		}
		break
	}
	os.RemoveAll(dir)
}

// Generated roots need the original package scope beside their logical compiler path.
func layOutProgramRoot(
	root string, sources, importers, inherited, overlays, manifests []string,
) error {
	return (&actionConfig{}).layOutProgramRoot(root, sources, importers, inherited, overlays, manifests)
}

func (a *actionConfig) layOutProgramRoot(
	root string, sources, importers, inherited, overlays, manifests []string,
) error {
	execroot, err := os.Getwd()
	if err != nil {
		return err
	}
	a.srcs = sources
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	var editor *editorProjection
	if a.out != "" {
		editor = &editorProjection{actionConfig: a, root: rootAbs, workspace: execroot}
		raw, err := os.ReadFile(a.out)
		if err != nil {
			return err
		}
		var config tsconfigFile
		if err := json.Unmarshal(raw, &config); err != nil {
			return err
		}
		editor.compilerOptions = config.CompilerOptions
		for _, key := range []string{"outDir", "declarationDir"} {
			if value, ok := config.CompilerOptions[key].(string); ok && value != "" {
				editor.outputContext = true
			}
		}
	}
	if err := os.RemoveAll(root); err != nil {
		return err
	}
	if err := linkOutputTree(root, execroot, typeViewHoles(append(append([]string{}, importers...), inherited...))); err != nil {
		return err
	}
	sourceFiles := map[string]string{}
	for _, file := range sources {
		logical := compilerPath(file)
		if !fs.ValidPath(logical) || logical == "." || logical == outputTree || strings.HasPrefix(logical, outputTree+"/") {
			return fmt.Errorf("-source=%s has no compiler source coordinate outside %s", file, outputTree)
		}
		if previous, ok := sourceFiles[logical]; ok {
			if previous != file {
				return fmt.Errorf("compiler inputs %q and %q occupy %q; declare one source per compiler path", previous, file, logical)
			}
			continue
		}
		sourceFiles[logical] = file
		if editor != nil && filepath.Base(file) == "package.json" {
			if err := editor.checkPackageContext(file, file, file); err != nil {
				return err
			}
		}
		at := filepath.Join(root, filepath.FromSlash(logical))
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			return err
		}
		if err := os.Symlink(filepath.Join(execroot, filepath.FromSlash(file)), at); err != nil {
			return err
		}
	}
	// Empty parents let the compiler probe scalar identities without staging
	// their bytes or guessing which extensions its resolver will try.
	for _, file := range a.generatedFiles {
		if editor != nil && filepath.Base(file) == "package.json" {
			source := filepath.Join(a.binDir, file)
			if err := editor.checkPackageContext(source, source, source); err != nil {
				return err
			}
		}
		if err := os.MkdirAll(filepath.Join(root, filepath.Dir(filepath.FromSlash(file))), 0o755); err != nil {
			return err
		}
	}
	for _, binDir := range inherited {
		dir := importerDir(binDir)
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			return err
		}
		link := filepath.Join(root, dir, "node_modules")
		if err := os.RemoveAll(link); err != nil {
			return err
		}
		if len(importers) > 1 {
			// The root importer stays reachable by the ancestor walk.
			if err := mergeImporters(link, execroot, append([]string{binDir}, importers[:len(importers)-1]...)); err != nil {
				return err
			}
			continue
		}
		if err := os.Symlink(filepath.Join(execroot, binDir), link); err != nil {
			return err
		}
	}
	for i, binDir := range importers {
		at := "node_modules"
		if i < len(importers)-1 {
			dir := importerDir(binDir)
			if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
				return err
			}
			at = filepath.Join(dir, "node_modules")
		}
		link := filepath.Join(root, at)
		if err := os.RemoveAll(link); err != nil {
			return err
		}
		// On the full layout a source outside every importer's package walks up
		// past the program root, which sits in the output tree under the
		// target's package, into the chain's node_modules there; on views the
		// root importer's twin holds the chain behind its own names.
		if i == len(importers)-1 && i > 0 && len(typeViewHoles(importers)) > 0 {
			if err := mergeImporters(link, execroot, append([]string{binDir}, importers[:i]...)); err != nil {
				return err
			}
			continue
		}
		if i == 0 && len(importers) > 2 && skipsAncestors(importers) {
			if err := mergeImporters(link, execroot, importers[:len(importers)-1]); err != nil {
				return err
			}
			continue
		}
		if err := os.Symlink(filepath.Join(execroot, binDir), link); err != nil {
			return err
		}
	}
	if editor != nil {
		for _, directory := range a.generatedDirectories {
			if err := editor.checkGeneratedPackageContexts(directory); err != nil {
				return err
			}
		}
	}
	for _, encoded := range overlays {
		var pair []string
		if err := json.Unmarshal([]byte(encoded), &pair); err != nil || len(pair) != 2 || pair[0] == "" || (pair[1] != "" && !fs.ValidPath(pair[1])) {
			return fmt.Errorf("invalid compiler overlay pair %q", encoded)
		}
		file, logical := pair[0], pair[1]
		from := filepath.Join(execroot, filepath.FromSlash(file))
		rel := filepath.FromSlash(logical)
		st, err := os.Stat(from)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := overlayPath(root, rootAbs, from, rel, st, sourceFiles, false, editor); err != nil {
			return err
		}
	}
	for _, file := range manifests {
		from := filepath.Join(execroot, filepath.FromSlash(file))
		st, err := os.Stat(from)
		if err != nil {
			return err
		}
		rel := filepath.Join(filepath.FromSlash(binRelative(path.Dir(file))), "package.json")
		if err := overlayPath(root, rootAbs, from, rel, st, sourceFiles, true, editor); err != nil {
			return err
		}
	}
	return nil
}

// binRelative is the path under bazel-out/<cfg>/bin/, "" for the bin directory.
func binRelative(binPath string) string {
	if strings.HasSuffix(binPath, "/bin") {
		return ""
	}
	if i := strings.Index(binPath, "/bin/"); i >= 0 {
		return binPath[i+len("/bin/"):]
	}
	return binPath
}

// skipsAncestors reports an intermediate chain importer outside the nearest
// importer's ancestors, which a node_modules walk from its sources never reaches.
func skipsAncestors(importers []string) bool {
	nearest := filepath.ToSlash(importerDir(importers[0]))
	for _, binDir := range importers[1 : len(importers)-1] {
		dir := filepath.ToSlash(importerDir(binDir))
		if dir != "" && nearest != dir && !strings.HasPrefix(nearest, dir+"/") {
			return true
		}
	}
	return false
}

// mergeImporters lays a node_modules directory whose entries follow the
// importers' order: the first importer linking a name wins.
func mergeImporters(at, execroot string, importers []string) error {
	for _, binDir := range importers {
		if err := mergeEntries(at, filepath.Join(execroot, binDir), true); err != nil {
			return err
		}
	}
	return nil
}

func mergeEntries(at, from string, scopes bool) error {
	entries, err := os.ReadDir(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(at, 0o755); err != nil {
		return err
	}
	for _, entry := range entries {
		name, source := entry.Name(), filepath.Join(from, entry.Name())
		if scopes && strings.HasPrefix(name, "@") && entry.IsDir() {
			if info, err := os.Lstat(filepath.Join(at, name)); err == nil && !info.IsDir() {
				continue
			}
			if err := mergeEntries(filepath.Join(at, name), source, false); err != nil {
				return err
			}
			continue
		}
		if _, err := os.Lstat(filepath.Join(at, name)); err == nil {
			continue
		}
		if err := os.Symlink(source, filepath.Join(at, name)); err != nil {
			return err
		}
	}
	return nil
}

// importerDir is the importer's directory in the exec root, read off its
// node_modules' bin-dir path bazel-out/<cfg>/bin/<dir>/node_modules, or its
// type views' twin bazel-out/<cfg>/bin/<dir>/node_modules.types/node_modules.
func importerDir(binDir string) string {
	rel := filepath.ToSlash(binRelative(binDir))
	if rel == typeViewImporter {
		return ""
	}
	if at, ok := strings.CutSuffix(rel, "/"+typeViewImporter); ok {
		return filepath.FromSlash(at)
	}
	dir := filepath.Dir(filepath.FromSlash(rel))
	if dir == "." {
		return ""
	}
	return dir
}

// typeViewImporter is an importer's twin node_modules in the type views' layout.
const typeViewImporter = "node_modules.types/node_modules"

// An explicit compiler root must keep the File named by its ownership record.
func overlayPath(root, rootAbs, from, rel string, st os.FileInfo, sourceFiles map[string]string, replaceManifest bool, editor *editorProjection) error {
	if editor != nil && editor.authored(rel) {
		return nil
	}
	if !st.IsDir() {
		if isJavaScript(filepath.Base(from)) || sourceFiles[filepath.ToSlash(rel)] != "" {
			return nil
		}
		if editor != nil && filepath.Base(rel) == "package.json" {
			if err := editor.checkPackageNamespace(from, rel); err != nil {
				return err
			}
		}
		at := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			return err
		}
		if !replaceManifest && (strings.HasSuffix(rel, ".d.ts") || strings.HasSuffix(rel, ".d.mts") || strings.HasSuffix(rel, ".d.cts") || strings.HasSuffix(rel, ".json")) {
			if _, err := os.Lstat(at); err == nil {
				previous, err := filepath.EvalSymlinks(at)
				if err != nil {
					return fmt.Errorf("resolve existing compiler input %s: %w", at, err)
				}
				canonical, err := filepath.EvalSymlinks(from)
				if err != nil {
					return fmt.Errorf("resolve compiler input %s: %w", from, err)
				}
				if previous != canonical {
					return fmt.Errorf("compiler input coordinate %q has distinct publications %q and %q. Did you mean to publish the shared module once and depend on it, or keep the emitted closures in separate consumer programs?", filepath.ToSlash(rel), previous, canonical)
				}
				return nil
			} else if !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("inspect compiler input destination %s: %w", at, err)
			}
		}
		if err := os.RemoveAll(at); err != nil {
			return err
		}
		return os.Symlink(from, at)
	}
	entries, err := os.ReadDir(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(root, rel), 0o755); err != nil {
		return err
	}
	for _, entry := range entries {
		source := filepath.Join(from, entry.Name())
		if entry.Name() == "node_modules" || rootAbs == source ||
			strings.HasPrefix(rootAbs, source+string(filepath.Separator)) {
			continue
		}
		st, err := os.Stat(source)
		if err != nil {
			return err
		}
		if err := overlayPath(root, rootAbs, source,
			filepath.Join(rel, entry.Name()), st, sourceFiles, replaceManifest, editor); err != nil {
			return err
		}
	}
	return nil
}

// typeViewHoles maps the node_modules path of each importer named by its type
// views' twin to that twin.
func typeViewHoles(importers []string) map[string]string {
	holes := map[string]string{}
	for _, binDir := range importers {
		if full, ok := strings.CutSuffix(filepath.ToSlash(binDir), ".types/node_modules"); ok && strings.HasSuffix(full, "/node_modules") {
			holes[full] = binDir
		}
	}
	return holes
}

// linkOutputTree links the output tree into the program root whole, or, with
// holes, as real directories down to each hole, every other entry linked, and
// each hole linked to its twin. The written tsconfig sits in the output tree:
// TypeScript resolves its types entries walking up from there, and so meets
// the importers' type views where it meets their trees on the full layout.
func linkOutputTree(root, execroot string, holes map[string]string) error {
	if len(holes) == 0 {
		return linkAt(root, execroot, outputTree)
	}
	rootAbs, rootCanon, err := rootBoundaries(root)
	if err != nil {
		return err
	}
	return splitLink(root, execroot, outputTree, holes, rootAbs, rootCanon)
}

func splitLink(root, execroot, rel string, holes map[string]string, rootAbs, rootCanon string) error {
	if twin, ok := holes[rel]; ok {
		return linkTo(filepath.Join(root, rel), filepath.Join(execroot, twin))
	}
	var below []string
	for hole := range holes {
		if strings.HasPrefix(hole, rel+"/") {
			below = append(below, hole)
		}
	}
	if len(below) == 0 {
		src := filepath.Join(execroot, filepath.FromSlash(rel))
		if src == rootAbs || src == rootCanon {
			return nil
		}
		if srcCanon, err := filepath.EvalSymlinks(src); err == nil && (srcCanon == rootAbs || srcCanon == rootCanon) {
			return nil
		}
		return linkAt(root, execroot, rel)
	}
	if err := os.MkdirAll(filepath.Join(root, rel), 0o755); err != nil {
		return err
	}
	children := map[string]bool{}
	entries, err := os.ReadDir(filepath.Join(execroot, rel))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, entry := range entries {
		children[entry.Name()] = true
	}
	for _, hole := range below {
		next, _, _ := strings.Cut(hole[len(rel)+1:], "/")
		children[next] = true
	}
	for child := range children {
		if err := splitLink(root, execroot, rel+"/"+child, holes, rootAbs, rootCanon); err != nil {
			return err
		}
	}
	return nil
}

func linkTo(at, target string) error {
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		return err
	}
	return os.Symlink(target, at)
}

// linkAt links the exec root's rel into root at rel, its directories real.
func linkAt(root, execroot, rel string) error {
	at := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		return err
	}
	return os.Symlink(filepath.Join(execroot, rel), at)
}

// placeRuntimeLink lays link, an importer link in the output tree, where the
// program root holds its importer: the root importer's at the root's
// node_modules, any other at its bin-relative path. It replaces what the
// importers laid there. Each directory above it that is a link becomes a real
// directory of links to its entries, so nothing is written through into the
// exec root.
func placeRuntimeLink(root, link string, importers []string) error {
	execroot, err := os.Getwd()
	if err != nil {
		return err
	}
	rel := binRelative(filepath.ToSlash(link))
	if rel == "" || rel == link || !strings.HasPrefix(rel, "node_modules/") && !strings.Contains(rel, "/node_modules/") {
		return fmt.Errorf("-runtime_link=%s is not an importer link in the output tree", link)
	}
	dir, name := "", strings.TrimPrefix(rel, "node_modules/")
	if i := strings.Index(rel, "/node_modules/"); !strings.HasPrefix(rel, "node_modules/") && i >= 0 {
		dir, name = rel[:i], rel[i+len("/node_modules/"):]
	}
	if len(importers) > 0 && filepath.ToSlash(importerDir(importers[len(importers)-1])) == dir {
		rel = "node_modules/" + name
	}
	at := root
	parts := strings.Split(rel, "/")
	for _, part := range parts[:len(parts)-1] {
		at = filepath.Join(at, part)
		info, err := os.Lstat(at)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if err := os.Mkdir(at, 0o755); err != nil {
				return err
			}
		case err != nil:
			return err
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := filepath.EvalSymlinks(at)
			if err != nil {
				return err
			}
			if err := os.Remove(at); err != nil {
				return err
			}
			if err := mergeEntries(at, target, false); err != nil {
				return err
			}
		}
	}
	at = filepath.Join(at, parts[len(parts)-1])
	if err := os.RemoveAll(at); err != nil {
		return err
	}
	return os.Symlink(filepath.Join(execroot, filepath.FromSlash(link)), at)
}
