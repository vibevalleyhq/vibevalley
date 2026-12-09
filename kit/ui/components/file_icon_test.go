package components_test

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func TestFileIconsCompileResolveAndDraw(t *testing.T) {
	kinds := components.AllFileIconKinds()
	if len(kinds) < 20 {
		t.Fatalf("expected >= 20 semantic file icon kinds, got %d", len(kinds))
	}
	for _, k := range kinds {
		compiled, err := components.CompileFileIcon(k)
		if err != nil {
			t.Fatalf("CompileFileIcon(%q) failed: %v", k, err)
		}
		if compiled == nil || len(compiled.Shapes) == 0 {
			t.Fatalf("CompileFileIcon(%q) returned empty shapes", k)
		}
	}

	cases := []struct {
		path     string
		isDir    bool
		expanded bool
		want     components.FileIconKind
	}{
		{path: "internal/server", isDir: true, expanded: false, want: components.FileKindFolder},
		{path: "internal/server", isDir: true, expanded: true, want: components.FileKindFolderOpen},
		{path: "cmd/vibevalley/main.go", want: components.FileKindGo},
		{path: "cmd/vibevalley/main.go:42", want: components.FileKindGo},
		{path: "go.mod", want: components.FileKindGo},
		{path: "go.sum", want: components.FileKindLock},
		{path: "gui/sidebar_test.go", want: components.FileKindTest},
		{path: "ui/Sidebar.test.tsx", want: components.FileKindTest},
		{path: "ui/Sidebar.tsx", want: components.FileKindReact},
		{path: "packages/protocol/index.ts", want: components.FileKindTypeScript},
		{path: "tsconfig.base.json", want: components.FileKindTypeScript},
		{path: "scripts/build.mjs", want: components.FileKindJavaScript},
		{path: "crates/core/lib.rs", want: components.FileKindRust},
		{path: "Cargo.toml", want: components.FileKindRust},
		{path: "Cargo.lock", want: components.FileKindLock},
		{path: "agent/runner.py", want: components.FileKindPython},
		{path: "apps/island/App.swift", want: components.FileKindSwift},
		{path: "index.html", want: components.FileKindMarkup},
		{path: "theme.css", want: components.FileKindStyle},
		{path: "justfile", want: components.FileKindShell},
		{path: "Dockerfile.prod", want: components.FileKindDocker},
		{path: "AGENTS.md", want: components.FileKindMarkdown},
		{path: "package.json", want: components.FileKindConfig},
		{path: "schema.sql", want: components.FileKindDatabase},
		{path: ".gitignore", want: components.FileKindGit},
		{path: ".env.local", want: components.FileKindLock},
		{path: "preview.png", want: components.FileKindImage},
		{path: "demo.mp4", want: components.FileKindVideo},
		{path: "voice.wav", want: components.FileKindAudio},
		{path: "spec.pdf", want: components.FileKindPDF},
		{path: "bundle.tar.gz", want: components.FileKindArchive},
		{path: "notes.unknown", want: components.FileKindFile},
	}

	for _, tc := range cases {
		got, colLight := components.ResolveFileIcon(tc.path, tc.isDir, tc.expanded, components.LightPalette)
		if got != tc.want {
			t.Fatalf("ResolveFileIcon(%q, dir=%v, exp=%v) = %q, want %q", tc.path, tc.isDir, tc.expanded, got, tc.want)
		}
		if colLight.A == 0 {
			t.Fatalf("ResolveFileIcon(%q) returned transparent light color", tc.path)
		}
		_, colDark := components.ResolveFileIcon(tc.path, tc.isDir, tc.expanded, components.DarkPalette)
		if colDark.A == 0 {
			t.Fatalf("ResolveFileIcon(%q) returned transparent dark color", tc.path)
		}
	}

	// Render every FileIconKind through MyGo's GPU Painter in both Light and Dark themes.
	for _, pal := range []components.Palette{components.LightPalette, components.DarkPalette} {
		p := pal
		tester := myui.NewTester(func() {
			components.ApplyTheme(p)
			myui.Row().Style(style.Padding(6), style.Gap(4), style.Wrap(true)).Children(func() {
				for _, tc := range cases {
					components.FileIcon(tc.path, tc.isDir, tc.expanded, 14, p)
				}
			})
		}, 420, 64)
		tester.Frame()
		if img := tester.Image(); img == nil {
			t.Fatalf("expected rendered image for FileIcon gallery (dark=%v)", p.Dark)
		}
		tester.Close()
	}
}
