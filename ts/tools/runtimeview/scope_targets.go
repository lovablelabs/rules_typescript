package runtimeview

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"strings"
)

// ModulePair is a module a compile's package scopes govern: its source by short path and repository
// root, and its runtime File by exec path.
type ModulePair struct {
	Source     string
	SourceRoot string
	Runtime    string
}

// ScopeTarget is a module's source and runtime path, relative to a package scope and to the place
// that scope is staged.
type ScopeTarget struct {
	Source  string `json:"source"`
	Runtime string `json:"runtime"`
}

// ReadModulePairs reads the module pairs list a compile writes (_module_pairs_list in
// ts/private/rules/ts_compile.bzl) and returns the module pairs its package scopes govern: its own,
// and those of its dependencies' owner records that are live in it, as compile_program selects them.
//
// A line is "p SOURCE\tROOT\tRUNTIME" for an own pair, "r PATH" for a dependency's owner record,
// "l PATH" for a dependency runtime File, "d PATH" for dependency data, "t PATH" for data the
// compile retains from its dependencies, "s PATH" for data it stages itself and "a PATH" for a
// link it creates.
func ReadModulePairs(list string) ([]ModulePair, error) {
	file, err := os.Open(list)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var pairs []ModulePair
	var records []OwnerRecord
	runtime, data, assetData, aliases := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1<<16), 1<<24)
	for scanner.Scan() {
		kind, value, ok := strings.Cut(scanner.Text(), " ")
		if !ok {
			return nil, fmt.Errorf("module pairs %s: line %q has no kind", list, scanner.Text())
		}
		switch kind {
		case "p":
			fields := strings.Split(value, "\t")
			if len(fields) != 3 {
				return nil, fmt.Errorf("module pairs %s: own pair %q is not SOURCE\\tROOT\\tRUNTIME", list, value)
			}
			pairs = append(pairs, ModulePair{Source: fields[0], SourceRoot: fields[1], Runtime: fields[2]})
		case "r":
			content, err := os.ReadFile(value)
			if err != nil {
				return nil, err
			}
			var record OwnerRecord
			if err := json.Unmarshal(content, &record); err != nil {
				return nil, fmt.Errorf("owner record %s: %w", value, err)
			}
			records = append(records, record)
		case "l":
			runtime[value] = true
		case "d":
			data[value] = true
			assetData[value] = true
		case "t", "s":
			assetData[value] = true
		case "a":
			aliases[value] = true
		default:
			return nil, fmt.Errorf("module pairs %s: unknown line kind %q", list, kind)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	seen := map[ModulePair]bool{}
	for _, pair := range pairs {
		seen[pair] = true
	}
	for _, record := range records {
		for _, link := range record.Links {
			aliases[link.Link] = true
		}
	}
	for _, record := range records {
		for _, module := range record.Modules {
			if !module.Asset && (runtime[module.Runtime] || data[module.Runtime]) {
				pair := ModulePair{Source: module.Source, SourceRoot: module.SourceRoot, Runtime: module.Runtime}
				pairs = append(pairs, pair)
				seen[pair] = true
			}
		}
	}
	// runtime_mappings over the live data adds the JavaScript the dependency pairs leave out.
	for _, record := range records {
		for _, module := range record.Modules {
			if module.Asset && aliases[module.Runtime] || !assetData[module.Runtime] || !javaScriptRuntime(module) {
				continue
			}
			pair := ModulePair{Source: module.Source, SourceRoot: module.SourceRoot, Runtime: module.Runtime}
			if !seen[pair] {
				pairs = append(pairs, pair)
				seen[pair] = true
			}
		}
	}
	return pairs, nil
}

func javaScriptRuntime(module OwnerModule) bool {
	switch path.Ext(module.Runtime) {
	case ".js", ".mjs", ".cjs":
		return !module.RuntimeDirectory
	}
	return false
}

// ScopeTargets returns the targets of the pairs that a package scope staged at destination governs:
// each pair whose source sits at or below the scope's directory and whose runtime File places the
// scope at destination, with the source relative to the scope and the runtime File to destination.
func ScopeTargets(pairs []ModulePair, scope, scopeRoot, destination string) []ScopeTarget {
	scopeDirectory := parent(scope)
	base := path.Base(scope)
	depth := segments(scopeDirectory)
	sourcePrefix := len(scope) - len(base)
	runtimePrefix := len(destination) - len(base)
	var targets []ScopeTarget
	for _, pair := range pairs {
		if pair.SourceRoot != scopeRoot {
			continue
		}
		directory := parent(pair.Source)
		if scopeDirectory != "" && directory != scopeDirectory && !strings.HasPrefix(directory, scopeDirectory+"/") {
			continue
		}
		distance := segments(directory) - depth
		runtimeDirectory := strings.Split(pair.Runtime, "/")
		runtimeDirectory = runtimeDirectory[:len(runtimeDirectory)-1]
		if distance > len(runtimeDirectory) {
			continue
		}
		placed := strings.Join(append(runtimeDirectory[:len(runtimeDirectory)-distance:len(runtimeDirectory)-distance], base), "/")
		if placed != destination {
			continue
		}
		targets = append(targets, ScopeTarget{Source: "./" + pair.Source[sourcePrefix:], Runtime: "./" + pair.Runtime[runtimePrefix:]})
	}
	return targets
}
