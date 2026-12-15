package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/mikn/rules_typescript/ts/tools/runtimeview"
)

// ownerNpmContexts derives a test's npm contexts from the owner records and live Files its config
// lists, resolving each list and record through r.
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
	available := map[string]bool{}
	for _, line := range lines {
		kind, file, ok := strings.Cut(line, " ")
		switch {
		case ok && kind == "m":
			live.Modules = append(live.Modules, file)
		case ok && kind == "d":
			live.Data = append(live.Data, file)
		case ok && kind == "o":
			available[runtimeview.RunfilesPath(file, workspace)] = true
		case ok && kind == "y":
			available[file] = true
		default:
			return nil, nil, fmt.Errorf("ts_launcher: live files line %q is not \"m\", \"d\", \"o\" or \"y\" and a path", line)
		}
	}
	return runtimeview.OwnerNpmContexts(records, live, workspace, func(path string) bool { return available[path] })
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
