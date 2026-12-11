package projects

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// ShareCardRequest carries message, image, and workspace context from Projects Chat
// to the host Workbench's Share Card Studio modal without coupling to views.ShareCardConfig.
type ShareCardRequest struct {
	Text           string
	SourceLabel    string
	AuthorLabel    string
	ModelLabel     string
	Timestamp      string
	CodeLang       string
	ImageRaw       []byte
	ImageName      string
	CustomCaption  string
	UseCameraStyle bool
}

// extractSelectedText reads the currently highlighted text inside a Selectable container.
func extractSelectedText(el myui.Element) string {
	parts := el.SelectedTexts()
	if len(parts) == 0 {
		return ""
	}
	var out []string
	for _, part := range parts {
		rs := []rune(part.Text)
		start := max(0, min(part.Start, len(rs)))
		end := max(start, min(part.End, len(rs)))
		if end > start {
			out = append(out, string(rs[start:end]))
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func shareMenuLabel(s *shell.Shell) string {
	if s != nil && s.Locale == protocol.LocaleEn {
		return "Create VibeValley Share Card…"
	}
	return "生成 VibeValley 分享卡片…"
}

func shareImageMenuLabel(s *shell.Shell) string {
	if s != nil && s.Locale == protocol.LocaleEn {
		return "Create Watermark Share Card…"
	}
	return "生成 VibeValley 水印分享卡片…"
}

func repoNameOf(repo *RepoEntry) string {
	if repo == nil {
		return ""
	}
	return repo.Name
}

func repoSourceLabel(repo *RepoEntry) string {
	if repo == nil {
		return ""
	}
	if strings.TrimSpace(repo.Branch) != "" && strings.TrimSpace(repo.Name) != "" {
		return repo.Name + " · " + repo.Branch
	}
	return repo.Name
}

func buildChatMessageShareRequest(
	opts ChatFeedOptions,
	ev protocol.SessionEvent,
	selectedText string,
	imageRaw []byte,
	imageName string,
) ShareCardRequest {
	text := strings.TrimSpace(selectedText)
	if text == "" {
		text = strings.TrimSpace(ev.Text)
	}
	source := repoSourceLabel(opts.Repo)
	author := "User"
	model := ""
	if ev.Type != protocol.SessionEventTypeUserMessage {
		author = RuntimeDisplayName(nil, opts.ActiveRuntime)
		model = RuntimeDisplayName(nil, opts.ActiveRuntime)
	}
	ts := ""
	if ev.Time > 0 {
		ts = time.UnixMilli(ev.Time).Format("2006.01.02 15:04")
	}
	return ShareCardRequest{
		Text:        text,
		ImageRaw:    imageRaw,
		ImageName:   imageName,
		SourceLabel: source,
		AuthorLabel: author,
		ModelLabel:  model,
		Timestamp:   ts,
	}
}

func (pg *Page) openShareCard(s *shell.Shell, req ShareCardRequest) {
	if pg != nil && pg.OnOpenShareCard != nil && s != nil {
		pg.OnOpenShareCard(s, req)
	}
}

func (pg *Page) attachShareContextMenu(el myui.Element, s *shell.Shell, reqFn func(selectedText string) ShareCardRequest) {
	if s == nil || reqFn == nil {
		return
	}
	el.ContextMenu(func(m *myui.Menu) {
		m.EditItems()
		m.Separator()
		m.Item(shareMenuLabel(s)).OnClick(func() {
			pg.openShareCard(s, reqFn(extractSelectedText(el)))
		})
	})
}

func (pg *Page) attachChatMessageShare(el myui.Element, s *shell.Shell, opts ChatFeedOptions, ev protocol.SessionEvent) {
	pg.attachShareContextMenu(el, s, func(selected string) ShareCardRequest {
		var imgRaw []byte
		var imgName string
		if ev.Attachments != nil {
			for _, id := range *ev.Attachments {
				if cached := pg.cachedAttachmentImage(id); cached != nil && len(cached.Raw) > 0 {
					imgRaw = cached.Raw
					imgName = cached.Name
					break
				}
			}
		}
		return buildChatMessageShareRequest(opts, ev, selected, imgRaw, imgName)
	})
}

func (pg *Page) attachImageWatermarkShareMenu(el myui.Element, s *shell.Shell, rawBytes []byte, name, source, model string) {
	if s == nil || len(rawBytes) == 0 {
		return
	}
	el.ContextMenu(func(m *myui.Menu) {
		m.Item(shareImageMenuLabel(s)).OnClick(func() {
			pg.openShareCard(s, ShareCardRequest{
				ImageRaw:       rawBytes,
				ImageName:      name,
				SourceLabel:    source,
				ModelLabel:     model,
				UseCameraStyle: true,
			})
		})
		m.Item(locales.ChatCopy()).OnClick(func() {
			_ = platform.ClipboardWriteImage(rawBytes)
		})
	})
}

func (pg *Page) openMarkdownImageShare(s *shell.Shell, raw []byte, alt, source, model string) {
	pg.openShareCard(s, ShareCardRequest{
		ImageRaw:       raw,
		ImageName:      alt,
		CustomCaption:  alt,
		SourceLabel:    source,
		ModelLabel:     model,
		UseCameraStyle: true,
	})
}

// handleMarkdownLink routes Markdown link clicks inside Projects Chat and Plan Cards:
// image and code/text files open in the right-hand companion viewer,
// directories & other binary files reveal in Finder, and external URLs delegate to OnOpenMarkdownLink.
func (pg *Page) handleMarkdownLink(s *shell.Shell, repo *RepoEntry, rawURL string) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return
	}
	if pg != nil && repo == nil {
		pg.mu.Lock()
		repo = pg.activeRepoLocked()
		pg.mu.Unlock()
	}
	if parsed, ok := rich.ParseMarkdownLocalFileURL(trimmed); ok {
		if parsed.Kind == rich.FilePreviewImage {
			if pg != nil && repo != nil {
				pg.openFileInPrimarySource(s, repo, parsed.Path)
				return
			}
			if pg != nil && pg.OnOpenImageLightbox != nil {
				pg.OnOpenImageLightbox(s, parsed.Path, parsed.FileName())
				return
			}
			if pg != nil && pg.OnOpenMarkdownLink != nil {
				pg.OnOpenMarkdownLink(s, trimmed)
			}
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
		if pg != nil && repo != nil {
			target := parsed.Path
			if repo.Path != "" {
				if r, err := filepath.Rel(repo.Path, parsed.Path); err == nil && !strings.HasPrefix(r, "..") {
					target = r
				}
			}
			if line > 0 {
				target = fmt.Sprintf("%s:%d", target, line)
			}
			pg.openFileInPrimarySource(s, repo, target)
			return
		}
		if pg != nil && pg.OnOpenMarkdownLink != nil {
			pg.OnOpenMarkdownLink(s, trimmed)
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
	isExternal := strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "mailto:") || strings.HasPrefix(lower, "ftp://")
	isInternalRoute := strings.HasPrefix(trimmed, "#") ||
		strings.HasPrefix(lower, "/notes/") || strings.HasPrefix(lower, "/issues/") || strings.HasPrefix(lower, "/board")
	if pg != nil && repo != nil && !isExternal && !isInternalRoute {
		if res, ok := shell.ResolveTerminalFileLink(trimmed, repo.ActiveWorktree, repo.Path); ok {
			if res.IsDir {
				_ = platform.RevealInFileManager(res.AbsPath)
				return
			}
			pg.openFileInPrimarySource(s, repo, res.TargetWithLine())
			return
		}
	}

	if pg != nil && pg.OnOpenMarkdownLink != nil {
		pg.OnOpenMarkdownLink(s, trimmed)
		return
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "mailto:") {
		if c := myui.Current(); c != nil {
			c.OpenURL(trimmed)
			return
		}
		_ = platform.OpenExternalURL(trimmed)
	}
}
