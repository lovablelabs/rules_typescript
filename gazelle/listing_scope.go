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
)

// scopeFacts is what tsgo takes from a package.json that scopes an importing
// file: its type, for the importer's module format, and for a bare specifier
// under the package's own name, its name, exports and typesVersions. Exports
// digests the last two, "" when the package has neither.
type scopeFacts struct {
	Name, Type, Exports string
}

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
	readScopeMemo.Store(key, r)
	return r.facts, r.ok
}

func readScopeFacts(file string) (scopeFacts, bool) {
	data, err := os.ReadFile(file)
	if err != nil {
		return scopeFacts{}, false
	}
	var pkg struct {
		Name          json.RawMessage `json:"name"`
		Type          json.RawMessage `json:"type"`
		Exports       json.RawMessage `json:"exports"`
		TypesVersions json.RawMessage `json:"typesVersions"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return scopeFacts{}, false
	}
	facts := scopeFacts{Name: string(pkg.Name), Type: string(pkg.Type)}
	if len(pkg.Exports) > 0 || len(pkg.TypesVersions) > 0 {
		var compact bytes.Buffer
		for _, field := range []json.RawMessage{pkg.Exports, pkg.TypesVersions} {
			if len(field) > 0 && json.Compact(&compact, field) != nil {
				return scopeFacts{}, false
			}
			compact.WriteByte(0)
		}
		sum := sha256.Sum256(compact.Bytes())
		facts.Exports = hex.EncodeToString(sum[:])
	}
	return facts, true
}

// scopeKept reports whether a package.json c found, rewritten since the
// listing, still resolves c's specifier as it did. When it scopes the importer,
// tsgo reads it for the importer's module format and, for a bare specifier, a
// self-reference: only the type, the name and, for a specifier under the name,
// the exports matter. A # or paths-mapped specifier, or a package.json that
// does not scope the importer, such as a directory import's, is resolved again.
func (t *patcher) scopeKept(c resolutionCandidate) bool {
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
	if !known || !ok || old.Name != now.Name || old.Type != now.Type {
		return false
	}
	if old.Exports == now.Exports {
		return true
	}
	if relativeSpecifier(c.specifier) {
		return true
	}
	var name string
	if json.Unmarshal([]byte(now.Name), &name) != nil {
		return false
	}
	return name == "" || c.specifier != name && !strings.HasPrefix(c.specifier, name+"/")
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
