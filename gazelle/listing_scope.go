package typescript

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/mikn/rules_typescript/gazelle/incremental"
	"github.com/mikn/rules_typescript/ts/tools/explainfiles"
)

// scopeFacts is what tsgo can take from a package.json a resolution found:
// its name and type, and the fields that pick a file for an import of the
// package. Entries digests those fields, "" when the package has none.
type scopeFacts struct {
	Name, Type, Entries string
}

// scopeEntryFields are the package.json fields tsgo reads to pick the file
// an import of the package resolves to.
var scopeEntryFields = []string{"exports", "imports", "main", "types", "typings", "typesVersions"}

// readScopes reads the facts of each first-party package.json the metadata
// candidates found that exists, by scopeKey.
func readScopes(repoRoot string, cands []resolutionCandidate) map[string]scopeFacts {
	type read struct{ path, subpath string }
	want := map[string]read{}
	for _, c := range cands {
		if c.metadata {
			_, sub := importedPackage(c.specifier)
			want[scopeKey(c)] = read{c.path, sub}
		}
	}
	keys := slices.Collect(maps.Keys(want))
	var mu sync.Mutex
	scopes := map[string]scopeFacts{}
	parallel(len(keys), func(i int) {
		r := want[keys[i]]
		facts, ok := scopeFactsOf(filepath.Join(repoRoot, filepath.FromSlash(r.path)), r.subpath)
		if ok {
			mu.Lock()
			scopes[keys[i]] = facts
			mu.Unlock()
		}
	})
	return scopes
}

// scopeKey is where a listing's Scopes holds the facts of the package.json c
// found: by its path, and for a bare specifier, also by the subpath it asks for.
func scopeKey(c resolutionCandidate) string {
	if _, sub := importedPackage(c.specifier); sub != "" {
		return c.path + "\x00" + sub
	}
	return c.path
}

// importedPackage splits a bare specifier into the package it names and the
// exports subpath it asks for; both are "" for a relative specifier.
func importedPackage(specifier string) (name, subpath string) {
	if relativeSpecifier(specifier) || strings.HasPrefix(specifier, "#") {
		return "", ""
	}
	segments := strings.Split(specifier, "/")
	n := 1
	if strings.HasPrefix(specifier, "@") {
		n = 2
	}
	if len(segments) <= n {
		return specifier, "."
	}
	return strings.Join(segments[:n], "/"), "./" + strings.Join(segments[n:], "/")
}

func scopesImporter(c resolutionCandidate) bool {
	dir := parentDir(c.path)
	return dir == parentDir(c.from) || dirIsAncestorOf(dir, parentDir(c.from))
}

// readScopeMemo holds each package.json's facts by its stat line: every listing
// of a package's sources finds the same few files.
var readScopeMemo sync.Map

type scopeRead struct {
	facts scopeFacts
	ok    bool
}

func scopeFactsOf(file, subpath string) (scopeFacts, bool) {
	key := file + "\x00" + subpath + "\x00" + listingStats.Line(file)
	if r, ok := readScopeMemo.Load(key); ok {
		return r.(scopeRead).facts, r.(scopeRead).ok
	}
	var r scopeRead
	pkg, _ := parsedPackage(file)
	r.facts, r.ok = scopeFactsFrom(pkg, subpath)
	// Facts read from bytes newer than the run's stat line describe a file the run's stat line does not.
	r.ok = r.ok && incremental.EntryLine(file) == listingStats.Line(file)
	readScopeMemo.Store(key, r)
	return r.facts, r.ok
}

// parsedMemo holds each package.json's top-level fields by its stat line: a
// package's sources ask one file for many subpaths.
var parsedMemo sync.Map

// parsedPackage is a package.json's top-level fields; false when it is unreadable or not an object.
func parsedPackage(file string) (map[string]json.RawMessage, bool) {
	key := file + "\x00" + listingStats.Line(file)
	if pkg, ok := parsedMemo.Load(key); ok {
		return pkg.(map[string]json.RawMessage), pkg.(map[string]json.RawMessage) != nil
	}
	pkg, ok := parsePackage(file)
	parsedMemo.Store(key, pkg)
	return pkg, ok
}

func parsePackage(file string) (map[string]json.RawMessage, bool) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, false
	}
	// A map, not a struct: struct fields match keys case-insensitively, and tsgo reads only the exact keys.
	var pkg map[string]json.RawMessage
	if json.Unmarshal(data, &pkg) != nil || pkg == nil {
		return nil, false
	}
	return pkg, true
}

// readScopeFacts reads a package.json's facts. With a subpath, Entries takes
// of exports only what tsgo matches that subpath against.
func readScopeFacts(file, subpath string) (scopeFacts, bool) {
	pkg, ok := parsePackage(file)
	if !ok {
		return scopeFacts{}, false
	}
	return scopeFactsFrom(pkg, subpath)
}

func scopeFactsFrom(pkg map[string]json.RawMessage, subpath string) (scopeFacts, bool) {
	if pkg == nil {
		return scopeFacts{}, false
	}
	facts := scopeFacts{Name: string(pkg["name"]), Type: string(pkg["type"])}
	if slices.ContainsFunc(scopeEntryFields, func(f string) bool { return len(pkg[f]) > 0 }) {
		var compact bytes.Buffer
		for _, f := range scopeEntryFields {
			switch {
			case f == "exports" && subpath != "" && len(pkg[f]) > 0:
				if !exportsFor(&compact, pkg[f], subpath) {
					return scopeFacts{}, false
				}
			case len(pkg[f]) > 0 && json.Compact(&compact, pkg[f]) != nil:
				return scopeFacts{}, false
			}
			compact.WriteByte(0)
		}
		sum := sha256.Sum256(compact.Bytes())
		facts.Entries = hex.EncodeToString(sum[:])
	}
	return facts, true
}

// exportsFor writes the part of exports tsgo matches subpath against: the
// subpath's own key when exports has it, since an exact key wins, else every
// pattern and folder key. Exports that map no subpaths count whole.
func exportsFor(w *bytes.Buffer, exports json.RawMessage, subpath string) bool {
	var m map[string]json.RawMessage
	if json.Unmarshal(exports, &m) != nil || slices.ContainsFunc(slices.Collect(maps.Keys(m)), func(k string) bool { return !strings.HasPrefix(k, ".") }) {
		w.WriteByte('w')
		return json.Compact(w, exports) == nil
	}
	if v, ok := m[subpath]; ok && !strings.Contains(subpath, "*") {
		w.WriteByte('=')
		return json.Compact(w, v) == nil
	}
	w.WriteByte('*')
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if strings.Contains(k, "*") || strings.HasSuffix(k, "/") {
			w.WriteString(k)
			w.WriteByte(0)
			if json.Compact(w, m[k]) != nil {
				return false
			}
			w.WriteByte(0)
		}
	}
	return true
}

// scopeKept reports whether a package.json c found, rewritten since the
// listing, still resolves c's specifier as it did.
//
// One that scopes the importer gives tsgo the importer's module format, and
// for an import of its own name, a self-reference: its name and type must
// match, and for that import, its entry fields too. One reached through
// node_modules gives tsgo the package an import names: every entry field must
// match. Either way, of exports only the part the import's subpath matches
// counts. A # or paths-mapped specifier, or a directory import's
// package.json, is resolved again.
func (t *patcher) scopeKept(c resolutionCandidate) bool {
	if c.kind == explainfiles.TypeReference {
		return false
	}
	// rootDirs and moduleSuffixes send a relative specifier to other directories.
	if relativeSpecifier(c.specifier) && (t.entry.Resolution.RootDirs || t.entry.Config.ModuleSuffixes) {
		return false
	}
	if strings.HasPrefix(c.specifier, "#") || strings.HasPrefix(c.specifier, "/") || t.pathsMatch(c.specifier) {
		return false
	}
	// A relative directory import reads the directory's own package.json for its entry point.
	if relativeSpecifier(c.specifier) && parentDir(c.path) == parentDir(path.Join(parentDir(c.from), c.specifier, "package.json")) {
		return false
	}
	scoped := scopesImporter(c)
	if relativeSpecifier(c.specifier) && !scoped {
		return false
	}
	pkg, sub := importedPackage(c.specifier)
	old, known := t.entry.Scopes[scopeKey(c)]
	now, ok := scopeFactsOf(t.abs(c.path), sub)
	if !known || !ok {
		return false
	}
	if !scoped {
		return old == now
	}
	if old.Name != now.Name || old.Type != now.Type {
		return false
	}
	if relativeSpecifier(c.specifier) {
		return true
	}
	var name string
	if json.Unmarshal([]byte(now.Name), &name) != nil {
		return false
	}
	if !selfReference(c.specifier, name) {
		return true
	}
	// Under another name, such as "", a self-reference asks exports for a subpath the key does not hold.
	return name == pkg && old.Entries == now.Entries
}

// selfReference reports whether tsgo resolves a bare specifier through the
// package named name, which it matches by path segments: "" matches every
// specifier and a trailing slash is dropped.
func selfReference(specifier, name string) bool {
	name = strings.TrimSuffix(name, "/")
	return name == "" || specifier == name || strings.HasPrefix(specifier, name+"/")
}

// pathsMatch reports whether a paths pattern of the program's config matches the specifier.
func (t *patcher) pathsMatch(specifier string) bool {
	for _, p := range t.entry.Config.Paths {
		prefix, suffix, star := strings.Cut(p.Key, "*")
		if !star && p.Key == specifier || star && len(specifier) >= len(prefix)+len(suffix) &&
			strings.HasPrefix(specifier, prefix) && strings.HasSuffix(specifier, suffix) {
			return true
		}
	}
	return false
}
