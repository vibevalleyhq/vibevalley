package design_test

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

func TestFileIconsCompileResolveAndDraw(t *testing.T) {
	kinds := design.AllFileIconKinds()
	if len(kinds) < 20 {
		t.Fatalf("expected >= 20 semantic file icon kinds, got %d", len(kinds))
	}
	for _, k := range kinds {
		compiled, err := design.CompileFileIcon(k)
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
		want     design.FileIconKind
	}{
		{path: "internal/server", isDir: true, expanded: false, want: design.FileKindFolder},
		{path: "internal/server", isDir: true, expanded: true, want: design.FileKindFolderOpen},
		{path: "cmd/vibevalley/main.go", want: design.FileKindGo},
		{path: "cmd/vibevalley/main.go:42", want: design.FileKindGo},
		{path: "go.mod", want: design.FileKindGo},
		{path: "go.sum", want: design.FileKindLock},
		{path: "gui/sidebar_test.go", want: design.FileKindTest},
		{path: "ui/Sidebar.test.tsx", want: design.FileKindTest},
		{path: "ui/Sidebar.tsx", want: design.FileKindReact},
		{path: "packages/protocol/index.ts", want: design.FileKindTypeScript},
		{path: "tsconfig.base.json", want: design.FileKindTypeScript},
		{path: "scripts/build.mjs", want: design.FileKindJavaScript},
		{path: "crates/core/lib.rs", want: design.FileKindRust},
		{path: "Cargo.toml", want: design.FileKindRust},
		{path: "Cargo.lock", want: design.FileKindLock},
		{path: "agent/runner.py", want: design.FileKindPython},
		{path: "apps/island/App.swift", want: design.FileKindSwift},
		{path: "index.html", want: design.FileKindMarkup},
		{path: "theme.css", want: design.FileKindStyle},
		{path: "justfile", want: design.FileKindShell},
		{path: "Dockerfile.prod", want: design.FileKindDocker},
		{path: "AGENTS.md", want: design.FileKindMarkdown},
		{path: "package.json", want: design.FileKindConfig},
		{path: "schema.sql", want: design.FileKindDatabase},
		{path: ".gitignore", want: design.FileKindGit},
		{path: ".env.local", want: design.FileKindLock},
		{path: "preview.png", want: design.FileKindImage},
		{path: "demo.mp4", want: design.FileKindVideo},
		{path: "voice.wav", want: design.FileKindAudio},
		{path: "spec.pdf", want: design.FileKindPDF},
		{path: "bundle.tar.gz", want: design.FileKindArchive},
		{path: "notes.unknown", want: design.FileKindFile},
	}

	for _, tc := range cases {
		got, colLight := design.ResolveFileIcon(tc.path, tc.isDir, tc.expanded, design.LightPalette)
		if got != tc.want {
			t.Fatalf("ResolveFileIcon(%q, dir=%v, exp=%v) = %q, want %q", tc.path, tc.isDir, tc.expanded, got, tc.want)
		}
		if colLight.A == 0 {
			t.Fatalf("ResolveFileIcon(%q) returned transparent light color", tc.path)
		}
		_, colDark := design.ResolveFileIcon(tc.path, tc.isDir, tc.expanded, design.DarkPalette)
		if colDark.A == 0 {
			t.Fatalf("ResolveFileIcon(%q) returned transparent dark color", tc.path)
		}
	}

	// Render every FileIconKind through MyGo's GPU Painter in both Light and Dark themes.
	for _, pal := range []design.Palette{design.LightPalette, design.DarkPalette} {
		p := pal
		tester := myui.NewTester(func() {
			design.ApplyTheme(p)
			myui.Row().Style(style.Padding(6), style.Gap(4), style.Wrap(true)).Children(func() {
				for _, tc := range cases {
					design.FileIcon(tc.path, tc.isDir, tc.expanded, 14, p)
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
