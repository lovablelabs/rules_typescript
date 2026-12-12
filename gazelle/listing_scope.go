package typescript

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/mikn/rules_typescript/gazelle/incremental"
	"github.com/mikn/rules_typescript/ts/tools/explainfiles"
)

// scopeFacts is what tsgo can take from a package.json that scopes an
// importing file: its name and type, and the fields that pick a file for an
// import of the package. Entries digests those fields, "" when the package has
// none. A package reached through a node_modules symlink is resolved by the
// same fields, and its listing records no read of them.
type scopeFacts struct {
	Name, Type, Entries string
}

// scopeEntryFields are the package.json fields tsgo reads to pick the file
// an import of the package resolves to.
var scopeEntryFields = []string{"exports", "imports", "main", "types", "typings", "typesVersions"}

// readScopes reads the facts of each first-party package.json that exists.
func readScopes(repoRoot string, found []string) map[string]scopeFacts {
	slices.Sort(found)
	found = slices.Compact(found)
	var mu sync.Mutex
	scopes := map[string]scopeFacts{}
	parallel(len(found), func(i int) {
		facts, ok := scopeFactsOf(filepath.Join(repoRoot, filepath.FromSlash(found[i])))
		if ok {
			mu.Lock()
			scopes[found[i]] = facts
			mu.Unlock()
		}
	})
	return scopes
}

// readScopeMemo holds each package.json's facts by its stat line: every listing
// of a package's sources finds the same few files.
var readScopeMemo sync.Map

type scopeRead struct {
	facts scopeFacts
	ok    bool
}

func scopeFactsOf(file string) (scopeFacts, bool) {
	key := file + "\x00" + listingStats.Line(file)
	if r, ok := readScopeMemo.Load(key); ok {
		return r.(scopeRead).facts, r.(scopeRead).ok
	}
	var r scopeRead
	r.facts, r.ok = readScopeFacts(file)
	// Facts read from bytes newer than the run's stat line would vouch for a listing tsgo made from older ones.
	r.ok = r.ok && incremental.EntryLine(file) == listingStats.Line(file)
	readScopeMemo.Store(key, r)
	return r.facts, r.ok
}

func readScopeFacts(file string) (scopeFacts, bool) {
	data, err := os.ReadFile(file)
	if err != nil {
		return scopeFacts{}, false
	}
	// A map, not a struct: struct fields match keys case-insensitively, and tsgo reads only the exact keys.
	var pkg map[string]json.RawMessage
	if json.Unmarshal(data, &pkg) != nil {
		return scopeFacts{}, false
	}
	facts := scopeFacts{Name: string(pkg["name"]), Type: string(pkg["type"])}
	if slices.ContainsFunc(scopeEntryFields, func(f string) bool { return len(pkg[f]) > 0 }) {
		var compact bytes.Buffer
		for _, f := range scopeEntryFields {
			if len(pkg[f]) > 0 && json.Compact(&compact, pkg[f]) != nil {
				return scopeFacts{}, false
			}
			compact.WriteByte(0)
		}
		sum := sha256.Sum256(compact.Bytes())
		facts.Entries = hex.EncodeToString(sum[:])
	}
	return facts, true
}

// scopeKept reports whether a package.json c found, rewritten since the
// listing, still resolves c's specifier as it did: its name, type and entry
// fields are unchanged. When it scopes the importer, tsgo reads it for the
// importer's module format and a self-reference. A # or paths-mapped
// specifier, or a package.json that does not scope the importer, such as a
// directory import's, is resolved again.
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
	if dir := parentDir(c.path); dir != parentDir(c.from) && !dirIsAncestorOf(dir, parentDir(c.from)) {
		return false
	}
	old, known := t.entry.Scopes[c.path]
	now, ok := scopeFactsOf(t.abs(c.path))
	return known && ok && old == now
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
