package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestTypeViewKeepsWhatResolutionReads(t *testing.T) {
	in := t.TempDir()
	for _, rel := range []string{
		"package.json",
		"index.js", "index.d.ts", "index.js.map",
		"esm/index.mjs", "esm/index.d.mts",
		"cjs/index.cjs", "cjs/index.d.ts",
		"cts/index.cjs", "cts/index.d.cts",
		"untyped.js", "untyped.mjs", "untyped.cjs",
		"src/a.ts", "src/b.tsx",
		"data/locale.json",
		"styles.css", "README.md",
		"assets/logo.png",
	} {
		at := filepath.Join(in, rel)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(rel), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("src", filepath.Join(in, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("index.d.ts", filepath.Join(in, "alias.d.ts")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("index.js.map", filepath.Join(in, "alias.js.map")); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "view")
	if err := typeView([]string{"-in=" + in, "-out=" + out}); err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := filepath.Walk(out, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(out, p)
		if info.Mode()&os.ModeSymlink != 0 {
			target, _ := os.Readlink(p)
			rel += " -> " + target
		}
		got = append(got, filepath.ToSlash(rel))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	want := []string{
		"alias.d.ts",
		"cjs/index.cjs",
		"cjs/index.d.ts",
		"cts/index.d.cts",
		"data/locale.json",
		"esm/index.d.mts",
		"index.d.ts",
		"linked -> src",
		"package.json",
		"src/a.ts",
		"src/b.tsx",
		"untyped.cjs",
		"untyped.js",
		"untyped.mjs",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("view holds\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestRuntimeLinkReplacesTheViewWithoutWritingIntoTheExecRoot(t *testing.T) {
	execroot := t.TempDir()
	t.Chdir(execroot)
	mkdir := func(rel string) {
		if err := os.MkdirAll(filepath.Join(execroot, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mkdir(binDir + "/node_modules.types/node_modules/@scope/view")
	mkdir(binDir + "/node_modules.types/node_modules/zod")
	mkdir(binDir + "/node_modules/.pnpm/tree")
	if err := os.Symlink(".pnpm/tree", filepath.Join(execroot, binDir, "node_modules/@scope")); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(execroot, "program")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(execroot, binDir, "node_modules.types/node_modules"), filepath.Join(root, "node_modules")); err != nil {
		t.Fatal(err)
	}
	if err := placeRuntimeLink(root, binDir+"/node_modules/@scope"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(filepath.Join(root, "node_modules")); err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("the root importer's link is still a link: %v", err)
	}
	if target, err := os.Readlink(filepath.Join(root, "node_modules/@scope")); err != nil || target != filepath.Join(execroot, binDir, "node_modules/@scope") {
		t.Errorf("@scope links to %q (%v), want the tree's link", target, err)
	}
	if _, err := os.Stat(filepath.Join(root, "node_modules/zod")); err != nil {
		t.Errorf("the importer's other entries are gone: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(execroot, binDir, "node_modules.types/node_modules/@scope/view")); err != nil {
		t.Errorf("the exec root's view was changed: %v", err)
	}
}
