package workspace

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

func TestResolveTerminalFileLink(t *testing.T) {
	repo := t.TempDir()
	pkgDir := filepath.Join(repo, "pkg")
	subDir := filepath.Join(repo, "sub")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	appFile := filepath.Join(pkgDir, "app.go")
	if err := os.WriteFile(appFile, []byte("package pkg\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	spaceFile := filepath.Join(repo, "my file.go")
	if err := os.WriteFile(spaceFile, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Relative path with :line:col resolved from repo root even when shell cwd is a subdir.
	res, ok := ResolveTerminalFileLink("pkg/app.go:42:7", subDir, repo)
	if !ok || res.AbsPath != appFile || res.RelPath != "pkg/app.go" || res.Line != 42 || res.Col != 7 || res.IsDir {
		t.Fatalf("relative :line:col = (%+v, %v)", res, ok)
	}
	if got := res.TargetWithLine(); got != "pkg/app.go:42" {
		t.Fatalf("TargetWithLine = %q, want pkg/app.go:42", got)
	}

	// 2. Git diff b/ prefix and (line,col) syntax.
	res, ok = ResolveTerminalFileLink("b/pkg/app.go(18,3)", repo)
	if !ok || res.AbsPath != appFile || res.Line != 18 || res.Col != 3 {
		t.Fatalf("git diff b/ (line,col) = (%+v, %v)", res, ok)
	}

	// 3. GitHub #LlineCcol suffix.
	res, ok = ResolveTerminalFileLink("pkg/app.go#L9C2", repo)
	if !ok || res.AbsPath != appFile || res.Line != 9 || res.Col != 2 {
		t.Fatalf("#LlineCcol = (%+v, %v)", res, ok)
	}

	// 4. OSC 8 file:// URL with percent-encoded space and fragment line.
	fileURL := (&url.URL{Scheme: "file", Path: filepath.ToSlash(spaceFile), Fragment: "L15"}).String()
	res, ok = ResolveTerminalFileLink(fileURL, repo)
	if !ok || res.AbsPath != spaceFile || res.RelPath != "my file.go" || res.Line != 15 {
		t.Fatalf("file:// URL %q = (%+v, %v)", fileURL, res, ok)
	}

	// 5. Directory link detected as IsDir.
	res, ok = ResolveTerminalFileLink("pkg", repo)
	if !ok || !res.IsDir || res.AbsPath != pkgDir {
		t.Fatalf("dir link = (%+v, %v)", res, ok)
	}

	// 6. External URLs and non-existent dotted tokens must NOT be hijacked.
	for _, raw := range []string{
		"https://example.com/docs",
		"http://127.0.0.1:8790",
		"mailto:dev@example.com",
		"v1.2.3",
		"missing/file.go:10",
	} {
		if got, ok := ResolveTerminalFileLink(raw, repo); ok {
			t.Fatalf("expected %q to return ok=false, got %+v", raw, got)
		}
	}
}

func TestRenderTerminalHoverPill(t *testing.T) {
	var opened string
	h := &PTYHandle{
		hoveredLink: myui.NewSignal(TerminalHoverLink{}),
	}
	h.SetOpenLink(func(link string) bool {
		opened = link
		return true
	})
	tester := myui.NewTester(func() {
		myui.Box().Style(
			style.Position(style.Relative),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
		).Children(func() {
			RenderTerminalHoverPill(design.LightPalette, h)
		})
	}, 420, 120)
	defer tester.Close()
	tester.Frame()

	if _, ok := tester.Find("terminal-hover-link-pill"); ok {
		t.Fatalf("expected hover pill hidden when link is empty")
	}

	h.HoveredLink().Set(TerminalHoverLink{Link: "pkg/app.go:42", Path: true})
	tester.Frame()
	if _, ok := tester.Find("terminal-hover-link-pill"); !ok {
		t.Fatalf("expected hover pill visible when link is set")
	}
	if !tester.HasText("pkg/app.go:42") {
		t.Fatalf("expected hover pill text pkg/app.go:42, got %v", tester.Texts())
	}
	if err := tester.Click("terminal-hover-link-pill"); err != nil {
		t.Fatalf("click terminal-hover-link-pill: %v", err)
	}
	if opened != "pkg/app.go:42" {
		t.Fatalf("expected clicking hover pill to open pkg/app.go:42, got %q", opened)
	}

	h.HoveredLink().Set(TerminalHoverLink{})
	tester.Frame()
	if _, ok := tester.Find("terminal-hover-link-pill"); ok {
		t.Fatalf("expected hover pill hidden again after clear")
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestTerminalThemeHidesCursorWhenUnfocused(t *testing.T) {
	pal := design.LightPalette.Terminal
	focused := papertrailsTerminalTheme(pal, true)
	if focused.Cursor != pal.Cursor {
		t.Fatalf("focused cursor = %+v, want %+v", focused.Cursor, pal.Cursor)
	}
	unfocused := papertrailsTerminalTheme(pal, false)
	if unfocused.Cursor.A != 1 {
		t.Fatalf("unfocused cursor alpha = %d, want 1 (hidden without foreground fallback)", unfocused.Cursor.A)
	}
	if unfocused.Cursor.R != pal.Background.R || unfocused.Cursor.G != pal.Background.G || unfocused.Cursor.B != pal.Background.B {
		t.Fatalf("unfocused cursor RGB = (%d,%d,%d), want background (%d,%d,%d)",
			unfocused.Cursor.R, unfocused.Cursor.G, unfocused.Cursor.B,
			pal.Background.R, pal.Background.G, pal.Background.B)
	}
}

func TestExtractTerminalImageLinks(t *testing.T) {
	repo := t.TempDir()
	extDir := t.TempDir()
	relDir := filepath.Join(repo, "shots")
	if err := os.MkdirAll(relDir, 0o755); err != nil {
		t.Fatal(err)
	}
	relImg := filepath.Join(relDir, "hero.png")
	extImg := filepath.Join(extDir, "out.webp")
	spaceImg := filepath.Join(extDir, "my capture.png")
	for _, p := range []string{relImg, extImg, spaceImg} {
		if err := os.WriteFile(p, []byte("img"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	termOut := "Rendered shots/hero.png\n" +
		"Saved file://" + filepath.ToSlash(extImg) + "\n" +
		`Screenshot: "` + spaceImg + `"` + "\n" +
		"Missing: /tmp/does-not-exist-xyz-999.png\n"

	got := ExtractTerminalImageLinks(termOut, 4, repo)
	if len(got) != 3 {
		t.Fatalf("expected 3 existing terminal images, got %d: %+v", len(got), got)
	}
	if got[0].AbsPath != spaceImg || got[1].AbsPath != extImg || got[2].AbsPath != relImg {
		t.Fatalf("unexpected order/paths: %+v", got)
	}
}
