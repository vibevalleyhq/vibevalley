package media

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (r jobViewRow) isLibraryFile() bool { return strings.HasPrefix(r.ID, "library:") }

func (r jobViewRow) metadata() string {
	a := r.Attachment
	if a == nil {
		return r.Model
	}
	size := design.FormatHumanBytes(a.Size)
	if a.Width != nil && a.Height != nil {
		return fmt.Sprintf("%d × %d · %s", *a.Width, *a.Height, size)
	}
	return a.Type + " · " + size
}

func isImageAttachment(a *protocol.Attachment) bool {
	if a == nil {
		return false
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(a.Type)), "image/") {
		return true
	}
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(a.Name))) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".avif", ".tiff", ".tif", ".ico":
		return true
	default:
		return false
	}
}

func isAudioAttachment(a *protocol.Attachment) bool {
	if a == nil {
		return false
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(a.Type)), "audio/") {
		return true
	}
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(a.Name))) {
	case ".mp3", ".wav", ".m4a", ".aac", ".ogg", ".flac", ".opus":
		return true
	default:
		return false
	}
}

func isVideoAttachment(a *protocol.Attachment) bool {
	if a == nil {
		return false
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(a.Type)), "video/") {
		return true
	}
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(a.Name))) {
	case ".mp4", ".mov", ".webm", ".m4v", ".mkv":
		return true
	default:
		return false
	}
}

// resolvePreviewPath returns a reactive local file path signal for attachment a,
// fetching it via NativeEndpointAttachmentFile on first access (thread-safe).
func (pg *Page) resolvePreviewPath(s *shell.Shell, a *protocol.Attachment) *myui.Signal[string] {
	if a == nil || a.Id == "" || s == nil || s.Disconnected() {
		return nil
	}
	pg.mu.Lock()
	if pg.previewPaths == nil {
		pg.previewPaths = make(map[string]*myui.Signal[string])
	}
	pathSig := pg.previewPaths[a.Id]
	if pathSig != nil {
		pg.mu.Unlock()
		return pathSig
	}
	pathSig = myui.NewSignal("")
	pg.previewPaths[a.Id] = pathSig
	id := a.Id
	pg.mu.Unlock()

	shell.RequestServer(s, "media-preview-"+id, 15*time.Second, protocol.NativeEndpointAttachmentFile, protocol.AttachmentFileInput{Id: id}, func(file protocol.AttachmentFile, err error) {
		if err == nil && file.Path != "" {
			pathSig.Set(file.Path)
			return
		}
		pg.mu.Lock()
		if pg.previewPaths[id] == pathSig {
			delete(pg.previewPaths, id)
		}
		pg.mu.Unlock()
	})
	return pathSig
}

func (pg *Page) openImagePreview(s *shell.Shell, filePath, title string) {
	clean := strings.TrimSpace(filePath)
	if clean == "" {
		return
	}
	if pg.OnOpenImageLightbox != nil {
		pg.OnOpenImageLightbox(s, clean, title)
		return
	}
	if s != nil {
		if err := s.OpenLocalPath(clean); err != nil {
			s.NotifyError(locales.MediaLocalFile(), err)
		}
	}
}

func (pg *Page) openImageAttachmentPreview(s *shell.Shell, a *protocol.Attachment, title string) {
	if a == nil || a.Id == "" || s == nil || s.Disconnected() {
		return
	}
	if sig := pg.resolvePreviewPath(s, a); sig != nil {
		if p := strings.TrimSpace(sig.Peek()); p != "" {
			pg.openImagePreview(s, p, title)
			return
		}
	}
	shell.RequestServer(s, "media-preview-open-"+a.Id, 15*time.Second, protocol.NativeEndpointAttachmentFile, protocol.AttachmentFileInput{Id: a.Id}, func(file protocol.AttachmentFile, err error) {
		if err != nil || strings.TrimSpace(file.Path) == "" {
			if s != nil && err != nil {
				s.NotifyError(locales.MediaLocalFile(), err)
			}
			return
		}
		pg.openImagePreview(s, file.Path, title)
	})
}

func (pg *Page) preview(s *shell.Shell, r jobViewRow, p design.Palette, w, h float32) bool {
	a := r.Attachment
	if !isImageAttachment(a) || s == nil || s.Disconnected() {
		return false
	}
	pathSig := pg.resolvePreviewPath(s, a)
	if pathSig == nil {
		return false
	}
	myui.Box().
		Label("media-preview-"+a.Id).
		Style(style.Width(w), style.Height(h), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).
		Children(func() {
			fallback := func() { design.Icon("image", 18, p.Muted) }
			myui.Dynamic(func() {
				if v := pathSig.Get(); v != "" {
					rich.LocalThumbnail(v, w, h, fallback)
				} else {
					fallback()
				}
			})
		})
	return true
}

func (pg *Page) ensureMediaPlayer(path string) (*myui.VideoPlayer, bool) {
	clean := strings.TrimSpace(path)
	if clean == "" {
		return nil, false
	}
	pg.mu.Lock()
	if pg.activePlayerPath == clean {
		pl, failed := pg.activePlayer, pg.activePlayerErr
		pg.mu.Unlock()
		return pl, failed
	}
	old := pg.activePlayer
	pg.activePlayer = nil
	pg.activePlayerPath = clean
	pg.activePlayerErr = false
	pg.mu.Unlock()
	if old != nil {
		old.Close()
	}

	pl, err := video.Open(clean)
	if pl != nil {
		pl.Pause()
	}
	pg.mu.Lock()
	if pg.activePlayerPath == clean {
		pg.activePlayer = pl
		pg.activePlayerErr = err != nil || pl == nil
	} else if pl != nil {
		pl.Close()
		pl = pg.activePlayer
		err = nil
	}
	failed := pg.activePlayerErr
	pg.mu.Unlock()
	return pl, failed
}

func formatMediaClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	secs := int(d / time.Second)
	return fmt.Sprintf("%02d:%02d", secs/60, secs%60)
}

func (pg *Page) renderInspectorPreview(s *shell.Shell, r jobViewRow, p design.Palette) {
	a := r.Attachment
	if a == nil || a.Id == "" || s == nil || s.Disconnected() {
		return
	}
	zh := s.Locale == protocol.LocaleZh
	title := strings.TrimSpace(a.Name)
	if title == "" {
		title = strings.TrimSpace(r.Prompt)
	}

	switch {
	case isImageAttachment(a):
		pathSig := pg.resolvePreviewPath(s, a)
		if pathSig == nil {
			return
		}
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
			myui.ButtonBase().
				Label("media-inspector-preview-open").
				Tooltip(design.PickLocale(zh, "点击全屏预览大图", "Click to open full-size preview")).
				Style(
					style.Position(style.Relative),
					style.Width(280),
					style.Height(216),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(design.DefaultRadii.LG),
					style.Background(p.Card),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
					style.Cursor(style.CursorPointer),
					style.Hover(style.BorderColor(p.Accent)),
				).
				OnClick(func() {
					pg.openImageAttachmentPreview(s, a, title)
				}).
				Children(func() {
					fallback := func() { design.Icon("image", 24, p.Muted) }
					myui.Dynamic(func() {
						if v := pathSig.Get(); v != "" {
							rich.LocalThumbnail(v, 272, 208, fallback)
						} else {
							fallback()
						}
					})
				})
			design.ActionButtonWithIcon("enlarge", design.PickLocale(zh, "预览大图", "Preview Full Size"), design.ButtonSecondary, p).
				Label("media-inspector-lightbox-btn").
				OnClick(func() {
					pg.openImageAttachmentPreview(s, a, title)
				})
		})

	case isAudioAttachment(a):
		pathSig := pg.resolvePreviewPath(s, a)
		if pathSig == nil {
			return
		}
		myui.Dynamic(func() {
			localPath := strings.TrimSpace(pathSig.Get())
			pg.renderInlineMediaPlayer(p, localPath, false, zh)
		})

	case isVideoAttachment(a):
		pathSig := pg.resolvePreviewPath(s, a)
		if pathSig == nil {
			return
		}
		myui.Dynamic(func() {
			localPath := strings.TrimSpace(pathSig.Get())
			pg.renderInlineMediaPlayer(p, localPath, true, zh)
		})
	}
}

func (pg *Page) renderInlineMediaPlayer(p design.Palette, localPath string, showVideoFrame, zh bool) {
	kindIcon := "audio"
	if showVideoFrame {
		kindIcon = "video"
	}
	if localPath == "" {
		myui.Row().
			Style(
				style.Width(280),
				style.Padding(12),
				style.Gap(8),
				style.Align(style.Center),
				style.Radius(design.DefaultRadii.LG),
				style.Background(p.Card),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
			).
			Children(func() {
				design.Icon(kindIcon, 16, p.Muted)
				design.Text(design.PickLocale(zh, "正在加载媒体预览…", "Loading media preview…"), design.RoleMuted, p)
			})
		return
	}

	player, failed := pg.ensureMediaPlayer(localPath)
	if failed || player == nil {
		myui.Row().
			Style(
				style.Width(280),
				style.Padding(12),
				style.Gap(8),
				style.Align(style.Center),
				style.Radius(design.DefaultRadii.LG),
				style.Background(p.Card),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
			).
			Children(func() {
				design.Icon(kindIcon, 16, p.Faint)
				design.Text(design.PickLocale(zh, "无法内联播放，请点击本地文件打开", "Inline playback unavailable; open local file"), design.RoleMuted, p, style.Grow(1), style.MinWidth(0))
			})
		return
	}
	myui.OnCleanup(player.Pause)

	myui.Column().
		Label("media-inline-player").
		Style(
			style.Width(280),
			style.Padding(10),
			style.Gap(8),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Card),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			if showVideoFrame {
				myui.Box().
					Style(
						style.Width(style.Percent(100)),
						style.Height(168),
						style.Radius(design.DefaultRadii.MD),
						style.Background(p.Page),
						style.Overflow(style.Clip),
					).
					Children(func() {
						myui.Video(player).Fit(myui.Contain).Label("media-inspector-video").
							Style(style.Width(style.Percent(100)), style.Height(style.Percent(100)))
					})
			} else {
				// Keep a 1x1 mounted Video element so MyGo's native AVFoundation player stays active for audio-only playback.
				myui.Video(player).Label("media-inspector-audio-host").Style(style.Width(1), style.Height(1), style.Opacity(0.01))
			}

			myui.Dynamic(func() {
				ready := player.Ready() && player.Err() == nil
				playing := ready && player.IsPlaying()
				pos := player.Position()
				dur := player.Duration()
				var ratio float32
				if dur > 0 {
					ratio = max(0, min(float32(pos)/float32(dur), 1))
				}

				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
					icon, lbl := "play", locales.CommonPlay()
					if playing {
						icon, lbl = "pause", locales.CommonPause()
					}
					btn := design.ActionButtonWithIcon(icon, lbl, design.ButtonSecondary, p).
						Label("media-player-toggle").
						Disabled(!ready)
					if ready {
						btn.OnClick(func() {
							if player.Playing() {
								player.Pause()
							} else {
								if dur > 0 && player.Ended() {
									player.Seek(0)
								}
								player.Play()
							}
						})
					}
					myui.Box().Style(style.Grow(1))
					myui.Text(formatMediaClock(pos)+" / "+formatMediaClock(dur)).
						Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Muted), style.NoShrink(true), style.SingleLine(true))
				})

				// Progress bar track
				myui.Box().
					Style(style.Width(style.Percent(100)), style.Height(6), style.Radius(3)).
					Draw(func(pt *myui.Painter, r myui.Rect) {
						pt.Fill(r, p.Line, 3)
						if ratio > 0 {
							pt.Fill(myui.Rect{X: r.X, Y: r.Y, W: max(4, r.W*ratio), H: r.H}, p.Accent, 3)
						}
					})
			})
		})
}
