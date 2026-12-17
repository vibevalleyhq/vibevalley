package design

import (
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// FileIconKind identifies a semantic file or folder glyph in VibeValley's warm-paper icon set.
type FileIconKind string

const (
	FileKindFolder     FileIconKind = "folder"
	FileKindFolderOpen FileIconKind = "folder-open"
	FileKindGo         FileIconKind = "go"
	FileKindTypeScript FileIconKind = "ts"
	FileKindReact      FileIconKind = "react"
	FileKindJavaScript FileIconKind = "js"
	FileKindRust       FileIconKind = "rust"
	FileKindPython     FileIconKind = "python"
	FileKindSwift      FileIconKind = "swift"
	FileKindCode       FileIconKind = "code"
	FileKindMarkup     FileIconKind = "markup"
	FileKindStyle      FileIconKind = "style"
	FileKindShell      FileIconKind = "shell"
	FileKindDocker     FileIconKind = "docker"
	FileKindTest       FileIconKind = "test"
	FileKindMarkdown   FileIconKind = "markdown"
	FileKindConfig     FileIconKind = "config"
	FileKindDatabase   FileIconKind = "database"
	FileKindGit        FileIconKind = "git"
	FileKindLock       FileIconKind = "lock"
	FileKindImage      FileIconKind = "image"
	FileKindVideo      FileIconKind = "video"
	FileKindAudio      FileIconKind = "audio"
	FileKindPDF        FileIconKind = "pdf"
	FileKindArchive    FileIconKind = "archive"
	FileKindFile       FileIconKind = "file"
)

var allFileIconKinds = []FileIconKind{
	FileKindFolder,
	FileKindFolderOpen,
	FileKindGo,
	FileKindTypeScript,
	FileKindReact,
	FileKindJavaScript,
	FileKindRust,
	FileKindPython,
	FileKindSwift,
	FileKindCode,
	FileKindMarkup,
	FileKindStyle,
	FileKindShell,
	FileKindDocker,
	FileKindTest,
	FileKindMarkdown,
	FileKindConfig,
	FileKindDatabase,
	FileKindGit,
	FileKindLock,
	FileKindImage,
	FileKindVideo,
	FileKindAudio,
	FileKindPDF,
	FileKindArchive,
	FileKindFile,
}

// AllFileIconKinds returns a copy of all registered semantic FileIconKind values.
func AllFileIconKinds() []FileIconKind {
	out := make([]FileIconKind, len(allFileIconKinds))
	copy(out, allFileIconKinds)
	return out
}

// Custom 24x24 vector silhouettes designed specifically for 11px-16px legibility.
// Folders use a balanced 1:1 square proportion (16x16 in the 24x24 grid) rather than a flat landscape box.
// Kinds omitted here delegate directly to their matching workbench icon ("image", "archive", etc.).
var customFileIconShapes = map[FileIconKind][]IconShape{
	FileKindFolder: {
		{D: "M4 6.4C4 5.07 5.07 4 6.4 4H9.35C10.05 4 10.7 4.34 11.1 4.92L12.02 6.26C12.28 6.64 12.71 6.86 13.17 6.86H17.6C18.93 6.86 20 7.93 20 9.26V17.6C20 18.93 18.93 20 17.6 20H6.4C5.07 20 4 18.93 4 17.6V6.4Z", Fill: true, Opacity: 0.16},
		strokedRoundIcon("M4 6.4C4 5.07 5.07 4 6.4 4H9.35C10.05 4 10.7 4.34 11.1 4.92L12.02 6.26C12.28 6.64 12.71 6.86 13.17 6.86H17.6C18.93 6.86 20 7.93 20 9.26V17.6C20 18.93 18.93 20 17.6 20H6.4C5.07 20 4 18.93 4 17.6V6.4Z", 1.55),
		{D: "M4.5 9.8H19.5", Stroke: 1.25, Cap: LineCapRound, Join: LineJoinRound, Opacity: 0.42},
	},
	FileKindFolderOpen: {
		{D: "M4.3 18.2L5.85 11.35C6.12 10.18 7.16 9.35 8.36 9.35H18.85C20.16 9.35 21.1 10.6 20.76 11.86L19.35 18.12C19.08 19.22 18.08 20 16.95 20H6.05C4.88 20 4.04 19.34 4.3 18.2Z", Fill: true, Opacity: 0.22},
		strokedRoundIcon("M4 17.5V6.4C4 5.07 5.07 4 6.4 4H9.35C10.05 4 10.7 4.34 11.1 4.92L12.02 6.26C12.28 6.64 12.71 6.86 13.17 6.86H17.6C18.93 6.86 20 7.93 20 9.26V9.4", 1.55),
		strokedRoundIcon("M4.3 18.2L5.85 11.35C6.12 10.18 7.16 9.35 8.36 9.35H18.85C20.16 9.35 21.1 10.6 20.76 11.86L19.35 18.12C19.08 19.22 18.08 20 16.95 20H6.05C4.88 20 4.04 19.34 4.3 18.2Z", 1.55),
	},
	FileKindGo: {
		strokedRoundIcon("M2.2 9.5H5.8", 1.65),
		strokedRoundIcon("M1.6 12.5H4.8", 1.65),
		strokedRoundIcon("M2.8 15.5H5.4", 1.65),
		strokedRoundIcon("M19.5 9.1C18.3 7.55 16.4 6.75 14.2 6.75C10.5 6.75 7.75 9.1 7.75 12C7.75 14.9 10.5 17.25 14.2 17.25C17.6 17.25 20.25 15.1 20.25 12.2H14.5", 1.75),
	},
	FileKindTypeScript: {
		strokedRoundIcon("M3.75 6.5C3.75 4.98 4.98 3.75 6.5 3.75H17.5C19.02 3.75 20.25 4.98 20.25 6.5V17.5C20.25 19.02 19.02 20.25 17.5 20.25H6.5C4.98 20.25 3.75 19.02 3.75 17.5V6.5Z", 1.45),
		strokedRoundIcon("M6.8 9.8H11.6", 1.65),
		strokedRoundIcon("M9.2 9.8V16.6", 1.65),
		strokedRoundIcon("M17.2 10.4C16.6 9.85 15.5 9.65 14.65 10.05C13.75 10.5 13.8 11.8 14.85 12.35L16.05 12.95C17.25 13.55 17.25 15.2 16.1 16C15.2 16.6 13.95 16.4 13.35 15.8", 1.6),
	},
	FileKindJavaScript: {
		strokedRoundIcon("M3.75 6.5C3.75 4.98 4.98 3.75 6.5 3.75H17.5C19.02 3.75 20.25 4.98 20.25 6.5V17.5C20.25 19.02 19.02 20.25 17.5 20.25H6.5C4.98 20.25 3.75 19.02 3.75 17.5V6.5Z", 1.45),
		strokedRoundIcon("M10.4 9.8V14.6C10.4 15.8 9.55 16.45 8.45 16.45C7.65 16.45 7.05 16.05 6.75 15.45", 1.65),
		strokedRoundIcon("M17.2 10.4C16.6 9.85 15.5 9.65 14.65 10.05C13.75 10.5 13.8 11.8 14.85 12.35L16.05 12.95C17.25 13.55 17.25 15.2 16.1 16C15.2 16.6 13.95 16.4 13.35 15.8", 1.6),
	},
	FileKindReact: {
		filledIcon("M12 10.3C11.06 10.3 10.3 11.06 10.3 12C10.3 12.94 11.06 13.7 12 13.7C12.94 13.7 13.7 12.94 13.7 12C13.7 11.06 12.94 10.3 12 10.3Z"),
		strokedRoundIcon("M2.5 12A9.5 3.8 0 1 0 21.5 12A9.5 3.8 0 1 0 2.5 12Z", 1.4),
		strokedRoundIcon("M7.25 3.77A9.5 3.8 60 1 0 16.75 20.23A9.5 3.8 60 1 0 7.25 3.77Z", 1.4),
		strokedRoundIcon("M16.75 3.77A9.5 3.8 120 1 0 7.25 20.23A9.5 3.8 120 1 0 16.75 3.77Z", 1.4),
	},
	FileKindRust: {
		strokedRoundIcon("M5.5 12A6.5 6.5 0 1 0 18.5 12A6.5 6.5 0 1 0 5.5 12Z", 1.65),
		strokedRoundIcon("M12 2.5V5.2", 1.75),
		strokedRoundIcon("M12 18.8V21.5", 1.75),
		strokedRoundIcon("M2.5 12H5.2", 1.75),
		strokedRoundIcon("M18.8 12H21.5", 1.75),
		strokedRoundIcon("M5.3 5.3L7.2 7.2", 1.75),
		strokedRoundIcon("M16.8 16.8L18.7 18.7", 1.75),
		strokedRoundIcon("M18.7 5.3L16.8 7.2", 1.75),
		strokedRoundIcon("M7.2 16.8L5.3 18.7", 1.75),
		strokedRoundIcon("M9.8 14.8V9.4H12.6C13.7 9.4 14.4 10.05 14.4 11C14.4 11.95 13.7 12.55 12.6 12.55H9.8", 1.45),
		strokedRoundIcon("M12.5 12.6L14.5 14.8", 1.45),
	},
	FileKindPython: {
		strokedRoundIcon("M8.5 6.5V5.5C8.5 4.12 9.62 3 11 3H13C14.38 3 15.5 4.12 15.5 5.5V9.5C15.5 10.88 14.38 12 13 12H11C9.62 12 8.5 13.12 8.5 14.5V18.5C8.5 19.88 9.62 21 11 21H13C14.38 21 15.5 19.88 15.5 18.5V17.5", 1.55),
		strokedRoundIcon("M11 8.5H5.5C4.12 8.5 3 9.62 3 11V13C3 14.38 4.12 15.5 5.5 15.5H8.5", 1.55),
		strokedRoundIcon("M15.5 8.5H18.5C19.88 8.5 21 9.62 21 11V13C21 14.38 19.88 15.5 18.5 15.5H13", 1.55),
	},
	FileKindSwift: {
		strokedRoundIcon("M20.2 16.2C18.9 18.1 16.6 19.4 13.8 19.4C9.6 19.4 6.1 17 3.8 13.4C6.2 14.8 8.9 15.3 11.3 14.7C8.2 12.5 6 9.5 4.8 6.5C7.4 8.8 10.3 10.6 13 11.5C11.3 9.2 10.2 6.8 9.8 4.6C13.4 7.4 16.4 10.6 17.7 13.2C18.3 11.8 18.5 10.2 18.2 8.6C19.8 10.8 20.5 13.7 19.6 15.6L21.3 17", 1.55),
	},
	FileKindCode: {
		strokedRoundIcon("M8.5 8L4 12L8.5 16", 1.7),
		strokedRoundIcon("M15.5 8L20 12L15.5 16", 1.7),
	},
	FileKindMarkup: {
		strokedRoundIcon("M8 8.5L3.5 12L8 15.5", 1.65),
		strokedRoundIcon("M16 8.5L20.5 12L16 15.5", 1.65),
		strokedRoundIcon("M13.5 6.5L10.5 17.5", 1.55),
	},
	FileKindStyle: {
		strokedRoundIcon("M9.8 4.5L7.8 19.5", 1.65),
		strokedRoundIcon("M16.2 4.5L14.2 19.5", 1.65),
		strokedRoundIcon("M4.5 9.5H20", 1.65),
		strokedRoundIcon("M4 14.5H19.5", 1.65),
	},
	FileKindDocker: {
		strokedRoundIcon("M3.5 13.5H20.5C19.9 17.6 16.7 19.8 12 19.8C7.4 19.8 4.1 17.4 3.5 13.5Z", 1.55),
		strokedRoundIcon("M6.5 9.8H15.5V13.5H6.5Z", 1.45),
		strokedRoundIcon("M9.5 9.8V13.5", 1.45),
		strokedRoundIcon("M12.5 9.8V13.5", 1.45),
		strokedRoundIcon("M9.5 6.5H12.5V9.8H9.5Z", 1.45),
	},
	FileKindTest: {
		strokedRoundIcon("M9.2 3.5H14.8", 1.6),
		strokedRoundIcon("M10.4 3.5V8.4L5.3 17.1C4.55 18.38 5.47 20 6.96 20H17.04C18.53 20 19.45 18.38 18.7 17.1L13.6 8.4V3.5", 1.6),
		strokedRoundIcon("M7.2 15.2H16.8", 1.5),
	},
	FileKindMarkdown: {
		strokedRoundIcon("M3 6.5C3 5.4 3.9 4.5 5 4.5H19C20.1 4.5 21 5.4 21 6.5V17.5C21 18.6 20.1 19.5 19 19.5H5C3.9 19.5 3 18.6 3 17.5V6.5Z", 1.5),
		strokedRoundIcon("M6.5 15V9L9.2 12.2L11.9 9V15", 1.6),
		strokedRoundIcon("M16.5 9V15", 1.6),
		strokedRoundIcon("M14.3 12.8L16.5 15L18.7 12.8", 1.6),
	},
	FileKindConfig: {
		strokedRoundIcon("M9.5 4.8C7.7 4.8 6.8 5.75 6.8 7.4V10.1C6.8 11.15 5.95 12 4.6 12C5.95 12 6.8 12.85 6.8 13.9V16.6C6.8 18.25 7.7 19.2 9.5 19.2", 1.65),
		strokedRoundIcon("M14.5 4.8C16.3 4.8 17.2 5.75 17.2 7.4V10.1C17.2 11.15 18.05 12 19.4 12C18.05 12 17.2 12.85 17.2 13.9V16.6C17.2 18.25 16.3 19.2 14.5 19.2", 1.65),
	},
	FileKindDatabase: {
		strokedRoundIcon("M4.5 6.5A7.5 2.8 0 1 0 19.5 6.5A7.5 2.8 0 1 0 4.5 6.5Z", 1.55),
		strokedRoundIcon("M4.5 6.5V17.5C4.5 19.05 7.86 20.3 12 20.3C16.14 20.3 19.5 19.05 19.5 17.5V6.5", 1.55),
		strokedRoundIcon("M4.5 12C4.5 13.55 7.86 14.8 12 14.8C16.14 14.8 19.5 13.55 19.5 12", 1.55),
	},
}

// fallbackWorkbenchIcon maps non-custom FileIconKind values to their canonical 114-icon name.
func fallbackWorkbenchIcon(kind FileIconKind) string {
	switch kind {
	case FileKindFolder:
		return "folder"
	case FileKindFolderOpen:
		return "folderOpen"
	case FileKindShell:
		return "terminal"
	case FileKindGit:
		return "branch"
	case FileKindLock:
		return "lock"
	case FileKindImage:
		return "image"
	case FileKindVideo:
		return "video"
	case FileKindAudio:
		return "audio"
	case FileKindPDF:
		return "pdf"
	case FileKindArchive:
		return "archive"
	default:
		return "file"
	}
}

type fileIconSlot struct {
	once     sync.Once
	compiled CompiledIcon
	err      error
}

var (
	fileIconOnce  sync.Once
	fileIconSlots map[FileIconKind]*fileIconSlot
)

func initFileIconSlots() {
	fileIconOnce.Do(func() {
		fileIconSlots = make(map[FileIconKind]*fileIconSlot, len(customFileIconShapes))
		for k := range customFileIconShapes {
			fileIconSlots[k] = &fileIconSlot{}
		}
	})
}

// CompileFileIcon compiles (or fetches from cache) the custom vector shapes for kind.
// Generic file kinds (folder, file, image, etc.) return (nil, nil) and render via Kubai Line DrawIcon.
func CompileFileIcon(kind FileIconKind) (*CompiledIcon, error) {
	initFileIconSlots()
	slot, ok := fileIconSlots[kind]
	if !ok {
		return nil, nil
	}
	slot.once.Do(func() {
		raw := customFileIconShapes[kind]
		compiled := make([]CompiledIconShape, 0, len(raw))
		for _, sh := range raw {
			pt, err := myui.ParsePath(sh.D)
			if err != nil {
				slot.err = err
				return
			}
			if sh.EvenOdd {
				pt.FillRule(myui.EvenOdd)
			} else {
				pt.FillRule(myui.NonZero)
			}
			switch sh.Cap {
			case LineCapRound:
				pt.Cap(myui.RoundCap)
			case LineCapSquare:
				pt.Cap(myui.SquareCap)
			default:
				pt.Cap(myui.ButtCap)
			}
			switch sh.Join {
			case LineJoinRound:
				pt.Join(myui.RoundJoin)
			case LineJoinBevel:
				pt.Join(myui.BevelJoin)
			default:
				pt.Join(myui.MiterJoin)
			}
			compiled = append(compiled, CompiledIconShape{
				Path:    pt,
				Fill:    sh.Fill,
				Stroke:  sh.Stroke,
				Opacity: sh.Opacity,
			})
		}
		slot.compiled = CompiledIcon{Name: string(kind), Shapes: compiled}
	})
	if slot.err != nil {
		return nil, slot.err
	}
	return &slot.compiled, nil
}

// DrawFileIcon paints a semantic file/folder vector icon directly onto a mygo/ui Painter inside rect r.
func DrawFileIcon(pt *myui.Painter, kind FileIconKind, r myui.Rect, color style.Color) bool {
	if r.W <= 0 || r.H <= 0 {
		return false
	}
	compiled, err := CompileFileIcon(kind)
	if err != nil {
		return false
	}
	if compiled == nil {
		return DrawIcon(pt, fallbackWorkbenchIcon(kind), r, color)
	}
	scaleX := r.W / IconViewBox
	scaleY := r.H / IconViewBox
	scale := min(scaleX, scaleY)
	offsetX := r.X + (r.W-IconViewBox*scale)*0.5
	offsetY := r.Y + (r.H-IconViewBox*scale)*0.5

	xf := myui.Scaling(scale, scale).Then(myui.Translation(offsetX, offsetY))
	pt.Transform(xf, func() {
		for _, sh := range compiled.Shapes {
			c := color
			if sh.Opacity > 0 && sh.Opacity < 1 {
				c = c.Alpha(sh.Opacity)
			}
			if sh.Fill {
				pt.FillPath(sh.Path, c)
			}
			if sh.Stroke > 0 {
				pt.StrokePath(sh.Path, effectiveIconStroke(sh.Stroke, scale, minIconScreenStroke), c)
			}
		}
	})
	return true
}

// ResolveFileIcon classifies a file or directory path/name into its semantic FileIconKind and
// warm-paper low-saturation color token (adapting automatically between light and dark palettes).
func ResolveFileIcon(nameOrPath string, isDir, expanded bool, p Palette) (FileIconKind, style.Color) {
	if isDir {
		if expanded {
			return FileKindFolderOpen, fileKindColor(FileKindFolderOpen, p)
		}
		return FileKindFolder, fileKindColor(FileKindFolder, p)
	}
	clean := strings.TrimSpace(nameOrPath)
	// Strip optional `:line` suffix (e.g. "internal/app.go:42" from tool file links).
	if idx := strings.LastIndexByte(clean, ':'); idx > 1 {
		tail := clean[idx+1:]
		allDigits := len(tail) > 0
		for i := 0; i < len(tail); i++ {
			if tail[i] < '0' || tail[i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			clean = clean[:idx]
		}
	}
	base := strings.ToLower(filepath.Base(filepath.ToSlash(clean)))
	kind := classifyFilename(base)
	return kind, fileKindColor(kind, p)
}

func classifyFilename(base string) FileIconKind {
	if base == "" || base == "." || base == "/" {
		return FileKindFile
	}

	// 1. Exact filename & prefix rules.
	switch base {
	case "dockerfile", "containerfile", "docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml":
		return FileKindDocker
	case "makefile", "gnumakefile", "justfile", ".zshrc", ".bashrc", ".bash_profile", ".zprofile", ".profile":
		return FileKindShell
	case "go.mod", "go.work":
		return FileKindGo
	case "cargo.toml":
		return FileKindRust
	case "go.sum", "go.work.sum", "cargo.lock", "pnpm-lock.yaml", "package-lock.json",
		"yarn.lock", "bun.lock", "bun.lockb", "uv.lock", "poetry.lock", "gemfile.lock", "composer.lock":
		return FileKindLock
	case ".gitignore", ".gitattributes", ".gitmodules", ".gitkeep", ".mailmap":
		return FileKindGit
	case "license", "licence", "readme", "changelog":
		return FileKindMarkdown
	}
	if strings.HasPrefix(base, "dockerfile.") || strings.HasPrefix(base, "containerfile.") {
		return FileKindDocker
	}
	if base == ".env" || strings.HasPrefix(base, ".env.") {
		return FileKindLock
	}
	if strings.HasPrefix(base, "tsconfig.") && strings.HasSuffix(base, ".json") {
		return FileKindTypeScript
	}

	// 2. Compound test / declaration suffixes (so test files pop out next to source files).
	for _, suf := range []string{
		"_test.go",
		".test.ts", ".test.tsx", ".test.js", ".test.jsx", ".test.mjs",
		".spec.ts", ".spec.tsx", ".spec.js", ".spec.jsx",
		"_test.rs", "_test.py",
	} {
		if strings.HasSuffix(base, suf) {
			return FileKindTest
		}
	}
	if strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py") {
		return FileKindTest
	}
	if strings.HasSuffix(base, ".d.ts") || strings.HasSuffix(base, ".d.mts") || strings.HasSuffix(base, ".d.cts") {
		return FileKindTypeScript
	}

	// 3. Single extension rules.
	switch filepath.Ext(base) {
	case ".go", ".s":
		return FileKindGo
	case ".ts", ".mts", ".cts":
		return FileKindTypeScript
	case ".tsx", ".jsx":
		return FileKindReact
	case ".js", ".mjs", ".cjs":
		return FileKindJavaScript
	case ".rs":
		return FileKindRust
	case ".py", ".pyi":
		return FileKindPython
	case ".swift":
		return FileKindSwift
	case ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".m", ".mm", ".zig", ".java", ".kt", ".kts", ".rb", ".php", ".cs", ".lua", ".proto":
		return FileKindCode
	case ".html", ".htm", ".vue", ".svelte", ".astro", ".xml", ".plist", ".xaml":
		return FileKindMarkup
	case ".css", ".scss", ".sass", ".less":
		return FileKindStyle
	case ".sh", ".bash", ".zsh", ".fish", ".ps1", ".bat", ".cmd":
		return FileKindShell
	case ".md", ".mdx", ".markdown", ".rst":
		return FileKindMarkdown
	case ".json", ".jsonc", ".json5", ".yaml", ".yml", ".toml", ".ini", ".conf", ".cfg", ".editorconfig":
		return FileKindConfig
	case ".sql", ".sqlite", ".sqlite3", ".db", ".prisma":
		return FileKindDatabase
	case ".lock":
		return FileKindLock
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".bmp", ".ico", ".icns", ".svg", ".tiff":
		return FileKindImage
	case ".mp4", ".mov", ".webm", ".mkv", ".avi", ".m4v":
		return FileKindVideo
	case ".mp3", ".wav", ".m4a", ".aac", ".ogg", ".flac", ".opus":
		return FileKindAudio
	case ".pdf":
		return FileKindPDF
	case ".zip", ".tar", ".gz", ".tgz", ".bz2", ".xz", ".7z", ".zst", ".dmg", ".pkg":
		return FileKindArchive
	default:
		return FileKindFile
	}
}

func fileKindColor(kind FileIconKind, p Palette) style.Color {
	pick := func(lightHex, darkHex uint32) style.Color {
		if p.Dark {
			return hexRGB(darkHex)
		}
		return hexRGB(lightHex)
	}
	switch kind {
	case FileKindFolder:
		return pick(0x7c6f5f, 0xa89b8a)
	case FileKindFolderOpen:
		return pick(0x8c6b43, 0xcba675)
	case FileKindGo:
		return pick(0x1f7a8c, 0x5eb3c4)
	case FileKindTypeScript:
		return p.Water
	case FileKindReact:
		return pick(0x23789c, 0x64b8db)
	case FileKindJavaScript:
		return pick(0xb57b1e, 0xe5b85c)
	case FileKindRust:
		return pick(0xa34e32, 0xd98266)
	case FileKindPython:
		return pick(0x346e8a, 0x70acc7)
	case FileKindSwift:
		return pick(0xc2552d, 0xe8835c)
	case FileKindCode:
		return pick(0x4b6478, 0x8ba6bd)
	case FileKindMarkup:
		return pick(0xad4b3e, 0xd97b6f)
	case FileKindStyle:
		return pick(0x6e3ca6, 0xb38ce0)
	case FileKindShell:
		if p.Dark {
			return p.Leaf
		}
		return p.OkInk
	case FileKindDocker:
		return p.Water
	case FileKindTest:
		if p.Dark {
			return p.Leaf
		}
		return p.Accent
	case FileKindMarkdown:
		return pick(0x52527a, 0xa3a3cc)
	case FileKindDatabase:
		if p.Dark {
			return p.Wheat
		}
		return p.WarnInk
	case FileKindImage:
		return pick(0x7a4ba3, 0xb68cd9)
	case FileKindVideo:
		return pick(0xa83a55, 0xd9758d)
	case FileKindAudio:
		return pick(0x2b7a78, 0x68bab7)
	case FileKindPDF:
		return p.Berry
	case FileKindConfig, FileKindArchive, FileKindFile:
		return p.Muted
	case FileKindGit, FileKindLock:
		return p.Faint
	default:
		return p.Muted
	}
}

// FileIcon renders a GPU-painted semantic file or folder vector icon sized to `size` DIPs.
// Generic kinds delegate to animated Kubai Line icons; language badges render crisp custom glyphs.
func FileIcon(nameOrPath string, isDir, expanded bool, size float32, p Palette) myui.Element {
	return FileIconWithHover(nameOrPath, isDir, expanded, size, nil, p)
}

// FileIconWithHover renders a FileIcon whose Kubai Line hover micro-animation is coupled
// to an enclosing row HoverGroup. Folders use Kubai's LineDuo variant for subtle surface depth.
func FileIconWithHover(nameOrPath string, isDir, expanded bool, size float32, hg *HoverGroup, p Palette) myui.Element {
	if size <= 0 {
		size = DefaultIconSize
	}
	kind, col := ResolveFileIcon(nameOrPath, isDir, expanded, p)
	if _, custom := customFileIconShapes[kind]; !custom {
		opts := IconOptions{
			Size:       size,
			Color:      col,
			HoverGroup: hg,
		}
		if kind == FileKindFolder || kind == FileKindFolderOpen {
			fillAlpha := float32(0.14)
			if kind == FileKindFolderOpen {
				fillAlpha = 0.19
			}
			if p.Dark {
				fillAlpha += 0.05
			}
			opts.Variant = IconLineDuo
			opts.FillColor = col.Alpha(fillAlpha)
		}
		return IconWithOptions(fallbackWorkbenchIcon(kind), opts)
	}
	return myui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		DrawFileIcon(pt, kind, r, col)
	})
}
