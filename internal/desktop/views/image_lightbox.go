package views

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/rich"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	"vibevalley.dev/vibevalley/locales"
)

const imageLightboxModalID = "global-image-lightbox"

type imageLightboxState struct {
	mu       sync.Mutex
	open     *myui.Signal[bool]
	rev      *myui.Signal[int]
	tasks    *kitcore.TaskGroup
	filePath string
	title    string
	rawBytes []byte
	imgSrc   myui.ImageSource
	imgW     float32
	imgH     float32
	hasDims  bool
	loading  bool
	errMsg   string
}

var (
	imageLightboxMu   sync.Mutex
	imageLightboxBySh = make(map[*shell.Shell]*imageLightboxState)
)

func imageLightboxFor(s *shell.Shell) *imageLightboxState {
	imageLightboxMu.Lock()
	defer imageLightboxMu.Unlock()
	if st, ok := imageLightboxBySh[s]; ok {
		return st
	}
	st := &imageLightboxState{
		open:  myui.NewSignal(false),
		rev:   myui.NewSignal(0),
		tasks: kitcore.NewTaskGroup(context.Background()),
	}
	if s != nil {
		imageLightboxBySh[s] = st
	}
	return st
}

// IsImageLightboxOpen reports whether the global Paper image lightbox dialog is open for s.
func IsImageLightboxOpen(s *shell.Shell) (bool, string) {
	st := imageLightboxFor(s)
	st.mu.Lock()
	path := st.filePath
	st.mu.Unlock()
	return st.open.Peek(), path
}

func openImageLightbox(s *shell.Shell, filePath, title string) {
	cleanPath := strings.TrimSpace(filePath)
	if cleanPath == "" {
		return
	}
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		cleanTitle = filepath.Base(cleanPath)
	}

	st := imageLightboxFor(s)
	st.mu.Lock()
	st.filePath = cleanPath
	st.title = cleanTitle
	st.rawBytes = nil
	st.imgSrc = nil
	st.imgW, st.imgH = 0, 0
	st.hasDims = false
	st.loading = true
	st.errMsg = ""
	st.mu.Unlock()

	st.open.Set(true)
	st.rev.Update(func(v int) int { return v + 1 })
	if s != nil {
		s.Bump()
	}

	applyLoaded := func(raw []byte, src myui.ImageSource, w, h float32, hasDims bool, errStr string) {
		st.mu.Lock()
		if st.filePath == cleanPath {
			st.rawBytes = raw
			st.imgSrc = src
			st.imgW = w
			st.imgH = h
			st.hasDims = hasDims
			st.loading = false
			st.errMsg = errStr
		}
		st.mu.Unlock()
		st.rev.Update(func(v int) int { return v + 1 })
		if s != nil {
			s.Bump()
		}
	}

	loadFn := func() ([]byte, myui.ImageSource, float32, float32, bool, string) {
		raw, err := os.ReadFile(cleanPath)
		if err != nil {
			return nil, nil, 0, 0, false, err.Error()
		}
		src, decErr := myui.DecodeImage(raw)
		if decErr != nil || src == nil {
			errText := locales.WebBaseRichImageMissing()
			if decErr != nil {
				errText = decErr.Error()
			}
			return raw, nil, 0, 0, false, errText
		}
		w, h, hasDims := lightboxImageDims(src)
		return raw, src, w, h, hasDims, ""
	}

	// Headless ui.NewTester tests run without a live platform window (s == nil || s.Host == nil || !s.Host.Ready());
	// decode synchronously on the test thread so single-frame assertions are deterministic.
	if s == nil || s.Host == nil {
		raw, src, w, h, hasDims, errStr := loadFn()
		applyLoaded(raw, src, w, h, hasDims, errStr)
		return
	}

	_ = st.tasks.Go("lightbox-decode-image", func(_ context.Context) {
		raw, src, w, h, hasDims, errStr := loadFn()
		s.Host.Update(func() {
			applyLoaded(raw, src, w, h, hasDims, errStr)
		})
	})
}

func lightboxImageDims(src myui.ImageSource) (float32, float32, bool) {
	switch v := src.(type) {
	case *myui.Bitmap:
		w, h := v.Size()
		if w > 0 && h > 0 {
			return float32(w), float32(h), true
		}
	case *myui.SVG:
		w, h := v.Size()
		if w > 0 && h > 0 {
			return w, h, true
		}
	}
	return 0, 0, false
}

func fitLightboxDimensions(nw, nh float32, hasDims bool, maxW, maxH float32) (float32, float32) {
	if !hasDims || nw <= 0 || nh <= 0 {
		return min(560, maxW), min(380, maxH)
	}
	scale := min(min(maxW/nw, maxH/nh), float32(1.0))
	w := max(72, float32(math.Round(float64(nw*scale))))
	h := max(72, float32(math.Round(float64(nh*scale))))
	return w, h
}

func renderImageLightboxModal(s *shell.Shell, p components.Palette) {
	if s == nil {
		return
	}
	st := imageLightboxFor(s)
	st.mu.Lock()
	title := st.title
	st.mu.Unlock()
	if title == "" {
		title = locales.BoardMediaPreview()
	}

	components.Dialog(st.open, components.DialogOptions{
		ID:         imageLightboxModalID,
		Title:      title,
		CloseLabel: locales.CommonClose(),
		Width:      860,
		Body: func() {
			myui.Dynamic(func() {
				_ = st.rev.Get()
				st.mu.Lock()
				filePath := st.filePath
				titleCur := st.title
				rawBytes := st.rawBytes
				imgSrc := st.imgSrc
				imgW, imgH := st.imgW, st.imgH
				hasDims := st.hasDims
				loading := st.loading
				errMsg := st.errMsg
				st.mu.Unlock()

				metaParts := make([]string, 0, 2)
				if hasDims {
					metaParts = append(metaParts, fmt.Sprintf("%d×%d", int(imgW), int(imgH)))
				}
				if len(rawBytes) > 0 {
					metaParts = append(metaParts, rich.FormatBytes(uint64(len(rawBytes))))
				}
				metaText := strings.Join(metaParts, " · ")

				myui.Column().
					Label("image-lightbox-body").
					Style(style.Width(style.Percent(100)), style.Gap(10)).
					Children(func() {
						// Metadata & Action bar
						myui.Row().
							Style(
								style.Width(style.Percent(100)),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
								style.Gap(8),
								style.Wrap(true),
							).
							Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(8), style.Grow(1), style.MinWidth(0)).Children(func() {
									if metaText != "" {
										components.PillBadge(metaText, p)
									}
									if filePath != "" {
										components.MiddlePathText(
											filePath,
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(11.5),
											style.TextColor(p.Muted),
										)
									}
								})

								myui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
									if len(rawBytes) > 0 {
										rawCopy := rawBytes
										components.ActionButtonWithIcon("copy", locales.ChatCopy(), components.ButtonSecondary, p).
											Label("image-lightbox-copy").
											OnClick(func() {
												_ = platform.ClipboardWriteImage(rawCopy)
											})
										components.ActionButtonWithIcon("upload", shareImageMenuLabel(s), components.ButtonSecondary, p).
											Label("image-lightbox-share").
											OnClick(func() {
												st.open.Set(false)
												openMarkdownImageShare(s, rawCopy, titleCur, "", "")
											})
									}
									if filePath != "" {
										target := filePath
										components.ActionButtonWithIcon("folder", locales.ProjectsRevealInFinder(), components.ButtonSecondary, p).
											Label("image-lightbox-reveal").
											OnClick(func() {
												_ = platform.RevealInFileManager(target)
											})
									}
								})
							})

						// Image canvas stage
						fitW, fitH := fitLightboxDimensions(imgW, imgH, hasDims, 800, 500)
						stageH := max(float32(220), fitH+24)
						myui.Box().
							Label("image-lightbox-stage").
							Style(
								style.Width(style.Percent(100)),
								style.Height(stageH),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(10),
								style.Background(p.Side),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Overflow(style.Clip),
							).
							Children(func() {
								switch {
								case imgSrc != nil:
									src := imgSrc
									myui.Image(func() myui.ImageSource { return src }).
										Fit(myui.Contain).
										Style(style.Width(fitW), style.Height(fitH))
								case loading:
									components.Icon("image", 24, p.Faint)
								default:
									msg := errMsg
									if msg == "" {
										msg = locales.WebBaseRichImageMissing()
									}
									myui.Text(msg).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12.5),
										style.TextColor(p.Muted),
									)
								}
							})
					})
			})
		},
	}, p)
}

// handleDesktopMarkdownLink routes Markdown link clicks consistently across Chat, Channels,
// Plan Cards, and Sessions: image file links open in the in-app Paper Image Lightbox; code/text
// file links open in the project/split source viewer; directories & binary files reveal in Finder;
// and external http(s)/mailto links open in the system browser.
func handleDesktopMarkdownLink(
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	rawURL string,
) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return
	}
	if parsed, ok := rich.ParseMarkdownLocalFileURL(trimmed); ok {
		if parsed.Kind == rich.FilePreviewImage {
			openImageLightbox(s, parsed.Path, parsed.FileName())
			return
		}
		if info, err := os.Stat(parsed.Path); err == nil && info.IsDir() {
			_ = platform.RevealInFileManager(parsed.Path)
			return
		}
		switch parsed.Kind {
		case rich.FilePreviewDocument, rich.FilePreviewAudio, rich.FilePreviewVideo, rich.FilePreviewOther:
			_ = platform.RevealInFileManager(parsed.Path)
			return
		}

		line := 0
		if parsed.LineStart != nil && *parsed.LineStart > 0 {
			line = int(*parsed.LineStart)
		}
		if st != nil && repo == nil {
			st.mu.Lock()
			for _, rp := range st.Repos {
				if rp != nil && rp.ID == st.ActiveRepoID {
					repo = rp
					break
				}
			}
			st.mu.Unlock()
		}
		if st != nil && repo != nil {
			target := parsed.Path
			if repo.Path != "" {
				if r, err := filepath.Rel(repo.Path, parsed.Path); err == nil && !strings.HasPrefix(r, "..") {
					target = r
				}
			}
			if line > 0 {
				target = fmt.Sprintf("%s:%d", target, line)
			}
			st.openFileInPrimarySource(s, repo, target)
			return
		}
		if s != nil && s.OnOpenFile != nil {
			s.OnOpenFile(parsed.Path, line)
			return
		}
		_ = platform.RevealInFileManager(parsed.Path)
		return
	}

	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "mailto:") {
		if c := myui.Current(); c != nil {
			c.OpenURL(trimmed)
			return
		}
		_ = platform.OpenExternalURL(trimmed)
	}
}

func scanMarkdownSafeTokenEnd(line string, start int) int {
	inBackticks := false
	parenDepth := 0
	i := start
	for i < len(line) {
		ch := line[i]
		if ch == '`' {
			inBackticks = !inBackticks
			i++
			continue
		}
		if !inBackticks {
			if ch == ']' && i+1 < len(line) && line[i+1] == '(' {
				parenDepth++
				i += 2
				continue
			}
			if parenDepth > 0 {
				if ch == '(' {
					parenDepth++
				} else if ch == ')' {
					parenDepth--
				}
				i++
				continue
			}
			if ch == ' ' || ch == '\t' {
				break
			}
		}
		i++
	}
	return i
}

func isProtectedMarkdownToken(tok string) bool {
	return strings.Contains(tok, "://") ||
		strings.Contains(tok, "](") ||
		strings.ContainsRune(tok, '`') ||
		strings.HasPrefix(tok, "/") ||
		strings.HasPrefix(tok, "~/")
}

func openPathInSplitViewer(w *Workbench, s *shell.Shell, path string) {
	var loaded string
	var loadedOK bool
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			if len(data) > 64*1024 {
				loaded = string(data[:64*1024]) + "\n// ... truncated at 64 KiB ..."
			} else {
				loaded = string(data)
			}
			loadedOK = true
		}
	}
	w.mu.Lock()
	w.SplitMode = "viewer"
	if path != "" {
		w.ViewerFilePath = path
		if loadedOK {
			w.ViewerContent = loaded
			w.ViewerOldContent = ""
			w.splitDiffComputed = false
		}
	}
	w.mu.Unlock()
	if loadedOK && w.ViewerState != nil && w.ViewerState.Mode != nil {
		ext := strings.ToLower(filepath.Ext(path))
		if ext == ".md" || ext == ".mdx" {
			w.ViewerState.Mode.Set(surfaces.ViewerMarkdown)
		} else {
			w.ViewerState.Mode.Set(surfaces.ViewerSource)
		}
	}
	s.SetSplitPaneOpen(true)
	s.Bump()
}
