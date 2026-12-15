package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mikn/rules_typescript/ts/tools/runtimeview"
)

// ownerNpmContexts derives a test's npm contexts from the owner records and live Files its config
// lists, resolving every path through r, the staged runfiles tree.
func ownerNpmContexts(r *Resolver, workspace, recordsList, liveList string) ([]NpmContext, []map[string]string, error) {
	shortPaths, err := readListLines(r, recordsList)
	if err != nil {
		return nil, nil, err
	}
	records := make([]runtimeview.OwnerRecord, 0, len(shortPaths))
	for _, shortPath := range shortPaths {
		file, err := r.Path(runtimeview.RunfilesPath(shortPath, workspace))
		if err != nil {
			return nil, nil, err
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, nil, err
		}
		var record runtimeview.OwnerRecord
		if err := json.Unmarshal(data, &record); err != nil {
			return nil, nil, fmt.Errorf("ts_launcher: owner record %s: %w", shortPath, err)
		}
		records = append(records, record)
	}
	lines, err := readListLines(r, liveList)
	if err != nil {
		return nil, nil, err
	}
	var live runtimeview.LiveFiles
	for _, line := range lines {
		kind, file, ok := strings.Cut(line, " ")
		switch {
		case ok && kind == "m":
			live.Modules = append(live.Modules, file)
		case ok && kind == "d":
			live.Data = append(live.Data, file)
		default:
			return nil, nil, fmt.Errorf("ts_launcher: live files line %q is neither \"m <path>\" nor \"d <path>\"", line)
		}
	}
	return runtimeview.OwnerNpmContexts(records, live, workspace, stagedEntry(r.Dir()))
}

func readListLines(r *Resolver, rlocation string) ([]string, error) {
	file, err := r.Path(rlocation)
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

// stagedEntry reports whether a runfiles path is an entry of the tree Resolver.Stage wrote at root:
// it exists, and no directory above it is a link, which a path inside a directory entry passes through.
func stagedEntry(root string) func(string) bool {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return func(string) bool { return false }
	}
	plain := map[string]bool{}
	return func(rlocation string) bool {
		if !localRunfilesPath(rlocation) {
			return false
		}
		if _, err := os.Lstat(filepath.Join(realRoot, filepath.FromSlash(rlocation))); err != nil {
			return false
		}
		directory := filepath.Dir(filepath.FromSlash(rlocation))
		known, ok := plain[directory]
		if !ok {
			resolved, err := filepath.EvalSymlinks(filepath.Join(realRoot, directory))
			known = err == nil && resolved == filepath.Join(realRoot, directory)
			plain[directory] = known
		}
		return known
	}
}
