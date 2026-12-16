package runtimeview

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
)

// OwnerRecord is the <name>.owner.json an owner's target writes (ts/private/owner_records.bzl).
type OwnerRecord struct {
	Label          string              `json:"label"`
	Modules        []OwnerModule       `json:"modules"`
	Scopes         []OwnerScope        `json:"scopes"`
	Links          []OwnerLink         `json:"links"`
	NpmBindings    []OwnerNpmBinding   `json:"npm_bindings"`
	NpmDirectories map[string]int      `json:"npm_directories"`
	NpmBindingSets []map[string]string `json:"npm_binding_sets"`
}

// OwnerModule is one (source, runtime) pair of an owner. Runtime is an exec path, RuntimePath a runfiles path.
type OwnerModule struct {
	Source           string `json:"source"`
	SourceRoot       string `json:"source_root"`
	SourceDirectory  bool   `json:"source_directory"`
	Runtime          string `json:"runtime"`
	RuntimePath      string `json:"runtime_path"`
	RuntimeDirectory bool   `json:"runtime_directory"`
	Asset            bool   `json:"asset"`
}

// OwnerScope is one package.json an owner publishes, by its source short path.
type OwnerScope struct {
	Source      string `json:"source"`
	SourceRoot  string `json:"source_root"`
	Runtime     string `json:"runtime"`
	RuntimePath string `json:"runtime_path"`
}

// OwnerLink is a (link, canonical File) pair of exec paths.
type OwnerLink struct {
	Link      string `json:"link"`
	Canonical string `json:"canonical"`
}

// OwnerNpmBinding is one npm binding of an owner: the package name, its link and its store, as runfiles paths.
type OwnerNpmBinding struct {
	Name  string `json:"name"`
	Link  string `json:"link"`
	Store string `json:"store"`
}

// LiveFiles are the exec paths of the runtime Files a program runs. A module File stands for the
// File its owner records link it to; a data File stands for itself.
type LiveFiles struct {
	Modules []string
	Data    []string
}

type scopeKey struct{ root, source string }

// ListedOwnerNpmContexts derives a vitest test's npm contexts from the owner records list and live files
// list its launcher config names, resolving each list and record through rlocation.
//
// The records list holds one record short path per line. A live files line is a kind and a path: "m" a
// live module and "d" live data, both runfiles paths, "o" a short path and "y" a runfiles path, both
// present files that can be a package scope's manifest.
func ListedOwnerNpmContexts(rlocation func(string) (string, error), workspace, recordsList, liveList string) ([]NpmContext, []map[string]string, error) {
	shortPaths, err := readListLines(rlocation, recordsList)
	if err != nil {
		return nil, nil, err
	}
	records := make([]OwnerRecord, 0, len(shortPaths))
	for _, shortPath := range shortPaths {
		file, err := rlocation(RunfilesPath(shortPath, workspace))
		if err != nil {
			return nil, nil, err
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, nil, err
		}
		var record OwnerRecord
		if err := json.Unmarshal(data, &record); err != nil {
			return nil, nil, fmt.Errorf("ts_launcher: owner record %s: %w", shortPath, err)
		}
		records = append(records, record)
	}
	lines, err := readListLines(rlocation, liveList)
	if err != nil {
		return nil, nil, err
	}
	var live LiveFiles
	available := map[string]bool{}
	for _, line := range lines {
		kind, file, ok := strings.Cut(line, " ")
		switch {
		case ok && kind == "m":
			live.Modules = append(live.Modules, file)
		case ok && kind == "d":
			live.Data = append(live.Data, file)
		case ok && kind == "o":
			available[RunfilesPath(file, workspace)] = true
		case ok && kind == "y":
			available[file] = true
		default:
			return nil, nil, fmt.Errorf("ts_launcher: live files line %q is not \"m\", \"d\", \"o\" or \"y\" and a path", line)
		}
	}
	return OwnerNpmContexts(records, live, workspace, func(path string) bool { return available[path] })
}

func readListLines(rlocation func(string) (string, error), list string) ([]string, error) {
	file, err := rlocation(list)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines, nil
}

// OwnerNpmContexts derives the npm lookup contexts of the live executable modules of records, as
// runtime_npm_contexts (ts/private/node_modules.bzl) does at analysis.
//
// A module's context holds the bindings its owner's lookup reaches from the module's source directory,
// and, when the manifest of its nearest package scope is present, the bindings the same lookup reaches
// from that scope's directory. A module with neither has no context. present reports whether a package
// scope's manifest is present at a runfiles path; workspace is the main repository's runfiles directory name.
func OwnerNpmContexts(records []OwnerRecord, live LiveFiles, workspace string, present func(string) bool) ([]NpmContext, []map[string]string, error) {
	canonical := map[string]string{}
	conflicting := map[string]bool{}
	for _, record := range records {
		for _, link := range record.Links {
			if previous, ok := canonical[link.Link]; ok && previous != link.Canonical {
				conflicting[link.Link] = true
			}
			canonical[link.Link] = link.Canonical
		}
	}
	liveFiles := map[string]bool{}
	for _, module := range live.Modules {
		file, err := canonicalFile(module, canonical, conflicting)
		if err != nil {
			return nil, nil, err
		}
		liveFiles[file] = true
	}
	for _, data := range live.Data {
		liveFiles[data] = true
	}
	stores := map[string]string{}
	scopes := map[scopeKey][]string{}
	seenScopes := map[scopeKey]bool{}
	for _, record := range records {
		for _, binding := range record.NpmBindings {
			if previous, ok := stores[binding.Link]; ok && previous != binding.Store {
				return nil, nil, fmt.Errorf("ts_launcher: npm link %q has conflicting store identities %q and %q. Did you mean to publish one store for that link?", binding.Link, previous, binding.Store)
			}
			stores[binding.Link] = binding.Store
		}
		for _, scope := range record.Scopes {
			key := scopeKey{scope.SourceRoot, scope.Source}
			if seenScopes[key] {
				continue
			}
			seenScopes[key] = true
			directory := scopeKey{scope.SourceRoot, parent(scope.Source)}
			scopes[directory] = append(scopes[directory], scope.Source)
		}
	}

	var sets []map[string]string
	setOf := map[string]int{}
	intern := func(bindings map[string]string) *int {
		names := slices.Sorted(maps.Keys(bindings))
		var key strings.Builder
		for _, name := range names {
			key.WriteString(name + "\x00" + bindings[name] + "\x00")
		}
		i, ok := setOf[key.String()]
		if !ok {
			i = len(sets)
			setOf[key.String()] = i
			sets = append(sets, bindings)
		}
		return &i
	}

	var contexts []NpmContext
	for _, record := range records {
		bindings := func(directory string) map[string]string {
			if i, ok := record.NpmDirectories[directory]; ok && i >= 0 && i < len(record.NpmBindingSets) {
				return record.NpmBindingSets[i]
			}
			return nil
		}
		for _, module := range record.Modules {
			if module.Asset {
				if _, aliased := canonical[module.Runtime]; aliased {
					continue
				}
			}
			if !liveFiles[module.Runtime] || module.RuntimeDirectory || !executableSource(module.Source) {
				continue
			}
			lookup := RunfilesPath(module.Source, workspace)
			if i := strings.LastIndex(lookup, "/"); !module.SourceDirectory && i >= 0 {
				// A file at the runfiles root is its own lookup directory, as _npm_source_directory has it.
				lookup = lookup[:i]
			}
			own := bindings(lookup)
			var packageScope *NpmPackageScope
			for _, destination := range scopeDestinations(scopes, module.SourceRoot, module.Source, module.RuntimePath) {
				if destination.manifest == "" || !present(destination.manifest) {
					continue
				}
				if found := bindings(parent(RunfilesPath(destination.scope, workspace))); len(found) > 0 {
					packageScope = &NpmPackageScope{Manifest: destination.manifest, BindingsSet: intern(found)}
				}
			}
			if len(own) == 0 && packageScope == nil {
				continue
			}
			contexts = append(contexts, NpmContext{
				Module:       module.RuntimePath,
				Source:       module.Source,
				BindingsSet:  intern(own),
				PackageScope: packageScope,
			})
		}
	}
	for i := range sets {
		if sets[i] == nil {
			sets[i] = map[string]string{}
		}
	}
	return contexts, sets, nil
}

// canonicalFile is canonical_runtime_file (ts/private/providers.bzl): the File a link chain ends at.
func canonicalFile(file string, links map[string]string, conflicting map[string]bool) (string, error) {
	for range len(links) + 1 {
		target, ok := links[file]
		if !ok {
			return file, nil
		}
		if conflicting[file] {
			return "", fmt.Errorf("ts_launcher: runtime alias %q has conflicting canonical Files. Did you mean to retain one producer identity?", file)
		}
		file = target
	}
	return "", fmt.Errorf("ts_launcher: runtime aliases contain a cycle at %q. Did you mean to link each publication to its producer's runtime File?", file)
}

type scopeDestination struct{ scope, manifest string }

// scopeDestinations is runtime_scope_destinations (ts/private/providers.bzl): where each nearest
// package scope of source sits relative to the module's runtime path, or "" where it cannot.
func scopeDestinations(scopes map[scopeKey][]string, root, source, runtimePath string) []scopeDestination {
	directory := parent(source)
	current := directory
	var found []string
	depth := 0
	for {
		if names := scopes[scopeKey{root, current}]; len(names) > 0 {
			found, depth = names, segments(current)
			break
		}
		if current == "" {
			return nil
		}
		current = parent(current)
	}
	distance := segments(directory) - depth
	destinations := make([]scopeDestination, 0, len(found))
	for _, scope := range found {
		if distance > strings.Count(runtimePath, "/") {
			destinations = append(destinations, scopeDestination{scope: scope})
			continue
		}
		base := runtimePath
		for range distance + 1 {
			base = parent(base)
		}
		prefix := ""
		if base != "" {
			prefix = base + "/"
		}
		destinations = append(destinations, scopeDestination{scope: scope, manifest: prefix + path.Base(scope)})
	}
	return destinations
}

// RunfilesPath is the runfiles path of a File's short path, as rlocation_path (tools/launcher/launcher.bzl) builds it.
func RunfilesPath(shortPath, workspace string) string {
	if rest, ok := strings.CutPrefix(shortPath, "../"); ok {
		return rest
	}
	if rest, ok := strings.CutPrefix(shortPath, "external/"); ok {
		return rest
	}
	return workspace + "/" + shortPath
}

func parent(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[:i]
	}
	return ""
}

func segments(directory string) int {
	if directory == "" {
		return 0
	}
	return strings.Count(directory, "/") + 1
}

var executableExtensions = map[string]bool{"js": true, "jsx": true, "mjs": true, "cjs": true, "ts": true, "tsx": true, "mts": true, "cts": true}

// executableSource is _is_executable_source (ts/private/node_modules.bzl).
func executableSource(source string) bool {
	base := path.Base(source)
	for _, suffix := range []string{".d.ts", ".d.mts", ".d.cts"} {
		if strings.HasSuffix(base, suffix) {
			return false
		}
	}
	extension := path.Ext(base)
	return extension != "" && executableExtensions[extension[1:]]
}
