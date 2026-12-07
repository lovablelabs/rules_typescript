package typescript

import (
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/microsoft/typescript-go/shim/listing"
)

// dropParsesOnLeave is -ts_drop_parses.
var dropParsesOnLeave bool

// parsesDropped, when a test sets it, hears each directory whose parses are
// dropped and the files dropped with it.
var parsesDropped func(rel string, dropped []string)

// parseScopes drops the walk's in-process parses directory by directory: a
// directory's once the walk has left it and no listing of a project under it
// is queued or running.
type parseScopes struct {
	compiler *listing.Compiler
	// The repository root as tsgo spells the paths of the files it reads.
	root string
	// Per directory of the lockfile's packages, as pnpmPackageScopes has it.
	packages map[string]string
	mu       sync.Mutex
	// Per directory, the listings of projects under it that are queued or running.
	pending map[string]int
	// The directories the walk has left whose drop waits on pending.
	left map[string]bool
}

// startParseScopes turns -ts_drop_parses on for the run's in-process
// listings; packages is the lockfile's [npmLock.packageScopes], nil for none.
func (s *programStore) startParseScopes(repoRoot string, packages map[string]string) {
	tsgo, err := s.findBinary()
	if err != nil {
		return
	}
	compiler, _ := inProcessCompiler(tsgo)
	if compiler == nil {
		return
	}
	sc := &parseScopes{
		compiler: compiler,
		root:     filepath.ToSlash(filepath.Clean(repoRoot)),
		pending:  map[string]int{},
		left:     map[string]bool{},
		packages: packages,
	}
	compiler.DropOnLeave(sc.home)
	s.parseScopes = sc
}

// home is the directory a parse of file is scoped from: a store package's
// directory, else the file's own in the repository; ok is false for a file
// no walk directory holds.
func (sc *parseScopes) home(file string) (string, bool) {
	if pkg, ok := storePackage(file); ok {
		dir, ok := sc.packages[pkg]
		return path.Join(sc.root, dir), ok
	}
	if strings.HasPrefix(file, sc.root+"/") {
		return path.Dir(file), true
	}
	return "", false
}

// start counts a listing of a project in dir as queued or running.
func (sc *parseScopes) start(dir string) {
	if sc == nil {
		return
	}
	sc.mu.Lock()
	defer sc.mu.Unlock()
	for d := dir; ; d = parentDir(d) {
		sc.pending[d]++
		if d == "" {
			return
		}
	}
}

// finish is the end of a listing start counted, and drops each directory
// above it that the walk has left and nothing else holds.
func (sc *parseScopes) finish(dir string) {
	if sc == nil {
		return
	}
	sc.mu.Lock()
	defer sc.mu.Unlock()
	for d := dir; ; d = parentDir(d) {
		if sc.pending[d]--; sc.pending[d] == 0 {
			delete(sc.pending, d)
			if sc.left[d] {
				delete(sc.left, d)
				sc.drop(d)
			}
		}
		if d == "" {
			return
		}
	}
}

// leave is the walk leaving rel: its GenerateRules has returned.
func (sc *parseScopes) leave(rel string) {
	if sc == nil {
		return
	}
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if sc.pending[rel] > 0 {
		sc.left[rel] = true
		return
	}
	sc.drop(rel)
}

// drop runs with sc.mu held.
func (sc *parseScopes) drop(rel string) {
	dir := path.Join(sc.root, rel)
	if parsesDropped == nil {
		sc.compiler.LeaveDir(dir)
		return
	}
	before := sc.compiler.Parsed()
	sc.compiler.LeaveDir(dir)
	after := map[string]bool{}
	for _, file := range sc.compiler.Parsed() {
		after[file] = true
	}
	var dropped []string
	for _, file := range before {
		if !after[file] {
			dropped = append(dropped, file)
		}
	}
	parsesDropped(rel, dropped)
}

// storePackage is the package, as name@version, of a file in a pnpm store:
// the global virtual store's <store>/v<N>/links/<scope>/<name>/<version>/<hash>/node_modules/,
// where an unscoped name's scope is @, or a project's node_modules/.pnpm/<id>/node_modules/.
func storePackage(file string) (string, bool) {
	if rest, ok := globalStoreFile(file); ok {
		if parts := strings.SplitN(rest, "/", 6); len(parts) == 6 && parts[4] == "node_modules" {
			name := parts[0] + "/" + parts[1]
			if parts[0] == "@" {
				name = parts[1]
			}
			return name + "@" + parts[2], true
		}
	}
	if i := strings.LastIndex(file, "/node_modules/.pnpm/"); i >= 0 {
		id, rest, ok := strings.Cut(file[i+len("/node_modules/.pnpm/"):], "/")
		if !ok || !strings.HasPrefix(rest, "node_modules/") {
			return "", false
		}
		if strings.HasPrefix(id, "@") {
			id = strings.Replace(id, "+", "/", 1)
		}
		// A name holds no @ but a scope's first; a version ends at its peers.
		at := strings.Index(id[min(1, len(id)):], "@") + 1
		if at <= 0 {
			return "", false
		}
		name, version := id[:at], id[at+1:]
		version, _, _ = strings.Cut(version, "_")
		if version == "" {
			return "", false
		}
		return name + "@" + version, true
	}
	return "", false
}

// globalStoreFile is the rest of file's path after the links directory of
// pnpm's global virtual store, <store>/v<N>/links/.
func globalStoreFile(file string) (string, bool) {
	for rest := file; ; {
		before, after, ok := strings.Cut(rest, "/links/")
		if !ok {
			return "", false
		}
		if v, ok := strings.CutPrefix(before[strings.LastIndex(before, "/")+1:], "v"); ok && v != "" && strings.Trim(v, "0123456789") == "" {
			return after, true
		}
		rest = after
	}
}
