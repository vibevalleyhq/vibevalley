package vfs

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"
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

	var vfsErr *Error
	if _, err := ListDir(root, "missing", false); !errors.As(err, &vfsErr) || vfsErr.Kind != ErrIO {
		t.Fatalf("expected ErrIO for missing dir, got %v", err)
	}
}

func TestFuzzyFileIndexBuildRankingAndIndices(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{".git", "src/ui", "target/debug", "文档", ".github"} {
		_ = os.MkdirAll(filepath.Join(root, dir), 0o755)
	}
	_ = os.WriteFile(filepath.Join(root, ".gitignore"), []byte("target/\n*.tmp\n"), 0o644)
	for _, f := range []string{
		".git/config",
		"src/main.rs",
		"src/ui/panel view.rs",
		"target/debug/app",
		"scratch.tmp",
		"文档/设计 说明.md",
		".github/ci.yml",
	} {
		_ = os.WriteFile(filepath.Join(root, f), nil, 0o644)
	}

	idx, err := BuildFileIndex(root)
	if err != nil {
		t.Fatalf("BuildFileIndex: %v", err)
	}
	if idx.Len() != 5 || idx.IsEmpty() {
		t.Fatalf("idx.Len() = %d, want 5", idx.Len())
	}

	ranked := FileIndexFromPaths([]string{
		"crates/domain/src/admin/index.rs",
		"crates/app/src/main.rs",
		"docs/maintainers.md",
		"crates/app/src/main_menu.rs",
		"crates/term/src/lib.rs",
		"crates/files/src/lib.rs",
		"README.md",
	})
	pathsOf := func(ms []FuzzyMatch) []string {
		out := make([]string, len(ms))
		for i, m := range ms {
			out[i] = m.Path
		}
		return out
	}

	mainHits := pathsOf(ranked.Query("main", 10))
	if len(mainHits) < 3 || mainHits[0] != "crates/app/src/main.rs" || mainHits[1] != "crates/app/src/main_menu.rs" || mainHits[len(mainHits)-1] != "crates/domain/src/admin/index.rs" {
		t.Fatalf("mainHits ranking mismatch: %v", mainHits)
	}
	if got := pathsOf(ranked.Query("files lib", 10)); !reflect.DeepEqual(got, []string{"crates/files/src/lib.rs"}) {
		t.Fatalf("multi-word query mismatch: %v", got)
	}
	if got := pathsOf(ranked.Query("term/lib", 10)); len(got) == 0 || got[0] != "crates/term/src/lib.rs" {
		t.Fatalf("slash query mismatch: %v", got)
	}
	if got := pathsOf(ranked.Query("readme", 10)); len(got) == 0 || got[0] != "README.md" {
		t.Fatalf("readme mismatch: %v", got)
	}
	if got := ranked.Query("Readme", 10); len(got) != 0 {
		t.Fatalf("smart case should reject Readme against README.md, got %+v", got)
	}

	// Rune indices including CJK and combining accents.
	uni := FileIndexFromPaths([]string{"文档/设计 说明.md", "src/ui/panel view.rs", "cafe\u0301/menu.txt"})
	hit := uni.Query("panel", 10)[0]
	if !reflect.DeepEqual(hit.Indices, []uint32{7, 8, 9, 10, 11}) {
		t.Fatalf("panel indices = %v", hit.Indices)
	}
	hit = uni.Query("说明", 10)[0]
	if hit.Path != "文档/设计 说明.md" || !reflect.DeepEqual(hit.Indices, []uint32{6, 7}) {
		t.Fatalf("cjk indices = %+v", hit)
	}
	hit = uni.Query("menu", 10)[0]
	if !reflect.DeepEqual(hit.Indices, []uint32{6, 7, 8, 9}) {
		t.Fatalf("combining accent indices = %v", hit.Indices)
	}
}

func TestSearchLiteralRegexContextAndEarlyStop(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{".git", "src", "target", "文档 目录"} {
		_ = os.MkdirAll(filepath.Join(root, dir), 0o755)
	}
	_ = os.WriteFile(filepath.Join(root, ".gitignore"), []byte("target/\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, ".git/config"), []byte("needle in git internals\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "target/out.txt"), []byte("needle in build output\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "src/main.rs"), []byte("fn main() {\n    let needle = find_needle();\n    // Needle, NEEDLE\r\n}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "src/lib.rs"), []byte("pub fn needles() {}\nfn a.b() {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "文档 目录/说明.md"), []byte("第一行\n这里有 needle 和 针\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "data.bin"), []byte("needle\x00binary"), 0o644)
	_ = os.WriteFile(filepath.Join(root, ".hidden.txt"), []byte("hidden needle\n"), 0o644)

	runSearch := func(pat string, opts SearchOptions) []SearchHit {
		t.Helper()
		var hits []SearchHit
		if err := Search(root, pat, opts, func(h SearchHit) bool {
			hits = append(hits, h)
			return true
		}); err != nil {
			t.Fatalf("Search(%q): %v", pat, err)
		}
		slices.SortFunc(hits, func(a, b SearchHit) int {
			if c := cmp.Compare(a.Path, b.Path); c != 0 {
				return c
			}
			return cmp.Compare(a.LineNo, b.LineNo)
		})
		return hits
	}

	hits := runSearch("needle", SearchOptions{ContextLines: 1})
	if len(hits) != 5 {
		t.Fatalf("expected 5 hits, got %d: %+v", len(hits), hits)
	}
	// Check main.rs line 2 ranges and context lines.
	var line2 SearchHit
	for _, h := range hits {
		if strings.HasSuffix(h.Path, "main.rs") && h.LineNo == 2 {
			line2 = h
			break
		}
	}
	if !reflect.DeepEqual(line2.Ranges, []ByteRange{{Start: 8, End: 14}, {Start: 22, End: 28}}) {
		t.Fatalf("line2 ranges = %+v", line2.Ranges)
	}
	if len(line2.Before) != 1 || line2.Before[0].Line != "fn main() {" || len(line2.After) != 1 {
		t.Fatalf("context lines mismatch: before=%+v after=%+v", line2.Before, line2.After)
	}

	// Whole word + case sensitive + regex
	if got := runSearch("NEEDLE", SearchOptions{CaseSensitive: true}); len(got) != 1 || got[0].LineNo != 3 {
		t.Fatalf("case sensitive mismatch: %+v", got)
	}
	if got := runSearch("needle", SearchOptions{WholeWord: true}); len(got) != 4 {
		t.Fatalf("whole word should skip needles, got %d", len(got))
	}
	if got := runSearch(`fn \w+\(\)`, SearchOptions{Regex: true, CaseSensitive: true}); len(got) != 2 {
		t.Fatalf("regex hits = %d, want 2", len(got))
	}
	if got := runSearch("a.b()", SearchOptions{}); len(got) != 1 {
		t.Fatalf("literal metacharacter mismatch: %+v", got)
	}

	var vfsErr *Error
	if err := Search(root, "(unclosed", SearchOptions{Regex: true}, nil); !errors.As(err, &vfsErr) || vfsErr.Kind != ErrPattern {
		t.Fatalf("expected ErrPattern, got %v", err)
	}

	// Early stop
	seen := 0
	if err := Search(root, "needle", SearchOptions{}, func(SearchHit) bool {
		seen++
		return seen < 2
	}); err != nil {
		t.Fatalf("early stop err: %v", err)
	}
	if seen != 2 {
		t.Fatalf("expected early stop at 2, got %d", seen)
	}
}

func TestLoadFileClassificationAndDecodings(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	rust := write("主 程序.rs", []byte("fn main() { println!(\"你好\"); }\n"))
	fc, err := LoadFile(rust, 1<<20)
	if err != nil || fc.Kind != ContentText || fc.Language != "rust" || !strings.Contains(fc.Text, "你好") {
		t.Fatalf("rust load mismatch: %+v err=%v", fc, err)
	}

	latin1 := write("latin1.txt", []byte("caf\xe9 au lait\n"))
	fc, err = LoadFile(latin1, 1<<20)
	if err != nil || fc.Text != "caf\uFFFD au lait\n" {
		t.Fatalf("lossy utf8 mismatch: %q err=%v", fc.Text, err)
	}

	bom := write("bom.json", []byte("\xEF\xBB\xBF{\"a\": 1}"))
	fc, err = LoadFile(bom, 1<<20)
	if err != nil || fc.Text != "{\"a\": 1}" || fc.Language != "json" {
		t.Fatalf("bom mismatch: %+v err=%v", fc, err)
	}

	units := utf16.Encode([]rune("héllo 世界\n"))
	utf16Bytes := []byte{0xFF, 0xFE}
	for _, u := range units {
		utf16Bytes = append(utf16Bytes, byte(u), byte(u>>8))
	}
	u16Path := write("utf16.txt", utf16Bytes)
	fc, err = LoadFile(u16Path, 1<<20)
	if err != nil || fc.Text != "héllo 世界\n" {
		t.Fatalf("utf16 mismatch: %q err=%v", fc.Text, err)
	}

	script := write("deploy", []byte("#!/usr/bin/env -S python3 -u\nprint(1)\n"))
	fc, err = LoadFile(script, 1<<20)
	if err != nil || fc.Language != "python" {
		t.Fatalf("shebang mismatch: %+v err=%v", fc, err)
	}

	img := write("Logo.PNG", []byte{0x89, 'P', 'N', 'G', 0, 0, 0})
	fc, err = LoadFile(img, 2)
	if err != nil || fc.Kind != ContentImage || fc.Path != img {
		t.Fatalf("image mismatch: %+v err=%v", fc, err)
	}

	bin := write("app.bin", []byte{0x7f, 'E', 'L', 'F', 0, 1, 2, 3})
	fc, err = LoadFile(bin, 2)
	if err != nil || fc.Kind != ContentBinary || fc.Size != 8 {
		t.Fatalf("binary mismatch: %+v err=%v", fc, err)
	}

	big := write("big.txt", []byte(strings.Repeat("0123456789\n", 1000)))
	fc, err = LoadFile(big, 10_999)
	if err != nil || fc.Kind != ContentTooLarge || fc.Size != 11_000 {
		t.Fatalf("too large mismatch: %+v err=%v", fc, err)
	}
}

func TestCountLOCAccuracyAndExclusions(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "main.rs"), []byte(
		"// top comment\n"+
			"\n"+
			"/* block start\n"+
			"   /* nested block */\n"+
			"   block end */\n"+
			"fn main<'a>(_s: &'a str) {\n"+
			"    let url = \"https://example.com\";\n"+
			"    let quote = '\"'; // inline comment\n"+
			"    let raw = r#\"// not a comment\"#;\n"+
			"    /* inline block */ let x = 1;\n"+
			"}\n",
	), 0o644)
	_ = os.WriteFile(filepath.Join(root, "app.py"), []byte("# header\n\nmsg = \"\"\"\n# inside multiline string\n\"\"\"\nprint(msg) # inline\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "init.lua"), []byte("-- line\n--[[\nblock\n]]\nlocal x = 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "README.md"), []byte("# Title\n\nSome prose\n```rust\nlet a = 1;\n```\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "bin.c"), []byte("int main() {\x00 return 0; }\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(root, "node_modules/pkg"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "node_modules/pkg/index.js"), []byte("export const x = 1;\n"), 0o644)

	stats, err := CountLOC(root)
	if err != nil {
		t.Fatalf("CountLOC: %v", err)
	}
	byName := make(map[string]LocStat, len(stats))
	for _, s := range stats {
		byName[s.Name] = s
	}
	wantRust := LocStat{Name: "Rust", Files: 1, Code: 6, Comments: 4, Blanks: 1}
	wantPy := LocStat{Name: "Python", Files: 1, Code: 4, Comments: 1, Blanks: 1}
	wantLua := LocStat{Name: "Lua", Files: 1, Code: 1, Comments: 4, Blanks: 0}
	wantMd := LocStat{Name: "Markdown", Files: 1, Code: 3, Comments: 2, Blanks: 1}

	if byName["Rust"] != wantRust {
		t.Fatalf("Rust = %+v, want %+v", byName["Rust"], wantRust)
	}
	if byName["Python"] != wantPy {
		t.Fatalf("Python = %+v, want %+v", byName["Python"], wantPy)
	}
	if byName["Lua"] != wantLua {
		t.Fatalf("Lua = %+v, want %+v", byName["Lua"], wantLua)
	}
	if byName["Markdown"] != wantMd {
		t.Fatalf("Markdown = %+v, want %+v", byName["Markdown"], wantMd)
	}
	if _, hasC := byName["C"]; hasC {
		t.Fatal("binary .c file should be skipped")
	}
	if _, hasJS := byName["JavaScript"]; hasJS {
		t.Fatal("node_modules JS should be excluded")
	}
}

func TestWatcherCreateModifyRemoveFilterGitStateAndClose(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "project")
	for _, dir := range []string{".git/refs/heads", ".git/objects/ab", "src", "target/debug", "node_modules/pkg"} {
		_ = os.MkdirAll(filepath.Join(root, dir), 0o755)
	}
	_ = os.WriteFile(filepath.Join(root, ".git/HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, ".gitignore"), []byte("*.log\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "target/CACHEDIR.TAG"), []byte("Signature: 8a477f597d28d172789f06886806bc55\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "doomed.txt"), []byte("x\n"), 0o644)

	// Allow FSEvents baseline to settle before creating the stream.
	time.Sleep(250 * time.Millisecond)

	var (
		mu      sync.Mutex
		cond    = sync.NewCond(&mu)
		changes []FsChange
	)
	w, err := NewWatcher(root, func(batch []FsChange) {
		mu.Lock()
		changes = append(changes, batch...)
		cond.Broadcast()
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	defer func() { _ = w.Close() }()
	time.Sleep(150 * time.Millisecond)

	waitFor := func(rel string, accept func(FsChangeKind) bool) {
		t.Helper()
		wantPath := filepath.Join(root, rel)
		deadline := time.Now().Add(8 * time.Second)
		timer := time.AfterFunc(time.Until(deadline), func() {
			mu.Lock()
			cond.Broadcast()
			mu.Unlock()
		})
		defer timer.Stop()
		mu.Lock()
		defer mu.Unlock()
		for {
			for _, change := range slices.Backward(changes) {
				if change.Path == wantPath && accept(change.Kind) {
					return
				}
			}
			if !time.Now().Before(deadline) {
				t.Fatalf("timed out waiting for %s; got %+v", rel, changes)
			}
			cond.Wait()
		}
	}

	// Noise writes must be filtered out.
	_ = os.WriteFile(filepath.Join(root, "target/debug/app.o"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "node_modules/pkg/index.js"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "build.log"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(root, ".git/objects/ab/cdef"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(root, ".git/index.lock"), []byte("x"), 0o644)

	// Real changes + git state changes must be delivered.
	_ = os.WriteFile(filepath.Join(root, "src/hello.go"), []byte("package main\n"), 0o644)
	_ = os.Remove(filepath.Join(root, "doomed.txt"))
	_ = os.Rename(filepath.Join(root, ".git/index.lock"), filepath.Join(root, ".git/index"))

	waitFor("src/hello.go", func(k FsChangeKind) bool { return k == ChangeCreated || k == ChangeModified })
	waitFor("doomed.txt", func(k FsChangeKind) bool { return k == ChangeRemoved })
	waitFor(".git/index", func(FsChangeKind) bool { return true })

	time.Sleep(watchMaxDelay + 150*time.Millisecond)
	mu.Lock()
	snapshot := slices.Clone(changes)
	mu.Unlock()
	for _, ch := range snapshot {
		rel, err := filepath.Rel(root, ch.Path)
		if err != nil {
			t.Fatalf("change outside root: %+v", ch)
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "target/") || strings.HasPrefix(rel, "node_modules/") || rel == "build.log" || strings.HasPrefix(rel, ".git/objects") {
			t.Fatalf("noise leaked through filter: %s", rel)
		}
	}

	if !IsGitStatePath(filepath.Join(root, ".git/index")) ||
		!IsGitStatePath(".git/refs/remotes/origin/main") ||
		IsGitStatePath(filepath.Join(root, ".git/objects/ab/cdef")) ||
		IsGitStatePath(filepath.Join(root, "src/index")) {
		t.Fatal("IsGitStatePath checks failed")
	}

	// Closing stops delivery.
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	mu.Lock()
	countBefore := len(changes)
	mu.Unlock()
	_ = os.WriteFile(filepath.Join(root, "after_close.txt"), []byte("x"), 0o644)
	time.Sleep(watchMaxDelay + 150*time.Millisecond)
	mu.Lock()
	countAfter := len(changes)
	mu.Unlock()
	if countAfter != countBefore {
		t.Fatalf("expected no events after Close, got %d -> %d", countBefore, countAfter)
	}

	// Missing root returns ErrIO.
	var vfsErr *Error
	if _, err := NewWatcher(filepath.Join(root, fmt.Sprintf("missing-%d", time.Now().UnixNano())), nil); !errors.As(err, &vfsErr) || vfsErr.Kind != ErrIO {
		t.Fatalf("expected ErrIO for missing root, got %v", err)
	}
}
