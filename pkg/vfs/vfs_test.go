package vfs

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sync"
	"testing"
)

func entryNames(entries []Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Name
	}
	return out
}

func TestListDirSortedAndHonorsGitignore(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{".git/objects", "src/deep", "Zeta", "target/debug", "文档"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite := func(rel, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(".gitignore", "target/\n*.log\n/src/generated.rs\n")
	mustWrite("b.txt", "")
	mustWrite("A.txt", "")
	mustWrite("debug.log", "")
	mustWrite(".env", "")
	mustWrite("读我 说明.md", "")
	mustWrite("src/main.rs", "")
	mustWrite("src/generated.rs", "")
	mustWrite("src/trace.log", "")
	mustWrite("src/.gitignore", "deep/\n")
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(root, "b.txt"), filepath.Join(root, "link")); err != nil {
			t.Fatal(err)
		}
	}

	top, err := ListDir(root, root, false)
	if err != nil {
		t.Fatalf("ListDir top: %v", err)
	}
	wantTop := []string{"src", "Zeta", "文档", ".env", ".gitignore", "A.txt", "b.txt", "link", "读我 说明.md"}
	if runtime.GOOS == "windows" {
		wantTop = slices.DeleteFunc(wantTop, func(s string) bool { return s == "link" })
	}
	if !reflect.DeepEqual(entryNames(top), wantTop) {
		t.Fatalf("top names = %v, want %v", entryNames(top), wantTop)
	}
	for _, e := range top {
		if e.Ignored {
			t.Fatalf("unexpected ignored entry %+v", e)
		}
	}
	if top[0].Kind != EntryDir || top[0].Path != filepath.Join(root, "src") {
		t.Fatalf("top[0] mismatch: %+v", top[0])
	}

	all, err := ListDir(root, "", true)
	if err != nil {
		t.Fatalf("ListDir all: %v", err)
	}
	var ignored []string
	for _, e := range all {
		if e.Ignored {
			ignored = append(ignored, e.Name)
		}
	}
	if !reflect.DeepEqual(ignored, []string{"target", "debug.log"}) {
		t.Fatalf("ignored = %v, want [target debug.log]", ignored)
	}

	src, err := ListDir(root, "src", false)
	if err != nil {
		t.Fatalf("ListDir src: %v", err)
	}
	if !reflect.DeepEqual(entryNames(src), []string{".gitignore", "main.rs"}) {
		t.Fatalf("src names = %v", entryNames(src))
	}
	srcAll, err := ListDir(root, filepath.Join(root, "src"), true)
	if err != nil {
		t.Fatalf("ListDir srcAll: %v", err)
	}
	if !reflect.DeepEqual(entryNames(srcAll), []string{"deep", ".gitignore", "generated.rs", "main.rs", "trace.log"}) {
		t.Fatalf("srcAll names = %v", entryNames(srcAll))
	}

	targetClean, err := ListDir(root, "target", false)
	if err != nil || len(targetClean) != 0 {
		t.Fatalf("inside ignored dir should be empty, got %v err=%v", targetClean, err)
	}
	targetAll, err := ListDir(root, "target", true)
	if err != nil || len(targetAll) != 1 || !targetAll[0].Ignored || targetAll[0].Name != "debug" {
		t.Fatalf("targetAll mismatch: %+v err=%v", targetAll, err)
	}

	_, err = ListDir(root, "missing", false)
	if vfsErr, ok := errors.AsType[*Error](err); !ok || vfsErr.Kind != ErrIO {
		t.Fatalf("expected ErrIO for missing dir, got %v", err)
	}
}

func TestWalkGitignoreExclusionsAndEarlyStop(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{".git", "src/sub", "vendor/pkg", "ignored_dir"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite := func(rel string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, rel), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(".gitignore", []byte("ignored_dir/\n*.log\n"))
	mustWrite(".git/config", []byte("core"))
	mustWrite("src/main.go", []byte("package main\n"))
	mustWrite("src/sub/big.txt", make([]byte, 200))
	mustWrite("src/bin.dat", []byte("abc\x00def"))
	mustWrite("vendor/pkg/dep.go", []byte("package pkg\n"))
	mustWrite("ignored_dir/secret.txt", []byte("hidden"))
	mustWrite("app.log", []byte("log"))

	var mu sync.Mutex
	var got []string
	err := Walk(root, WalkOptions{
		MaxFileSize: 100,
		SkipBinary:  true,
		ExcludeDirs: []string{"vendor"},
	}, func(e WalkEntry) bool {
		if e.Kind == EntryFile {
			mu.Lock()
			got = append(got, e.RelPath)
			mu.Unlock()
		}
		return true
	})
	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	slices.Sort(got)
	want := []string{".gitignore", "src/main.go"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Walk files = %v, want %v", got, want)
	}

	// Early stop returns without error.
	count := 0
	if err := Walk(root, WalkOptions{Concurrency: 1}, func(WalkEntry) bool {
		count++
		return false
	}); err != nil {
		t.Fatalf("Walk early stop: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected early stop after 1 entry, got %d", count)
	}
}
