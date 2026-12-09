package video

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/dolly"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func (st *Page) beginExportLocked(kind string) (context.Context, uint64, *kitcore.TaskGroup) {
	st.cancelExportLocked()
	st.exportGen++
	gen := st.exportGen
	st.ExportMenuOpen = false
	st.ExportRunning = true
	st.ExportKind = kind
	st.ExportProgress = 0
	ctx, cancel := context.WithCancel(context.Background())
	st.exportCancel = cancel
	return ctx, gen, st.ensureExportTasksLocked()
}

func (st *Page) exportPosterFrame(s *shell.Shell, proj *dollyCatalogEntry, dark bool) {
	var savePath string
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		if outPath, serr := platform.SaveFileDialog(locales.VideoExportDollyPosterSvg(), proj.Name+".svg"); serr == nil {
			savePath = outPath
		}
	}

	st.mu.Lock()
	t := st.CurrentTime
	ctx, gen, tg := st.beginExportLocked("svg")
	st.mu.Unlock()
	st.bump(s)

	spec := proj.Spec
	fps := proj.FPS
	st.exportWG.Add(1)
	tg.Go("video-export-svg", func(_ context.Context) {
		defer st.exportWG.Done()
		if ctx.Err() != nil {
			return
		}
		svg, err := dolly.EvaluateFrame(spec, t, dark)
		if ctx.Err() != nil {
			return
		}
		var digest string
		var savedNote string
		if err == nil {
			sum := sha256.Sum256([]byte(svg))
			digest = hex.EncodeToString(sum[:])
			if savePath != "" {
				if werr := os.WriteFile(savePath, []byte(svg), 0o644); werr == nil {
					savedNote = " -> " + filepath.Base(savePath)
				}
			}
		}
		st.mu.Lock()
		if st.exportGen != gen {
			st.mu.Unlock()
			return
		}
		st.ExportRunning = false
		st.ExportProgress = 1
		st.exportCancel = nil
		if err != nil {
			st.StatusMessage = err.Error()
		} else {
			st.ExportDigest = digest
			st.ExportBytes = len(svg)
			msg := fmt.Sprintf("%s (%d bytes SVG @ %s)%s", locales.VideoExportedFrameSvg(), len(svg), formatTimecode(t, fps), savedNote)
			st.StatusMessage = msg
			st.ActivityLogs = append([]dollyActivityEntry{{Level: "info", Message: msg, AtSecs: t}}, st.ActivityLogs...)
		}
		st.mu.Unlock()
		st.wakeFromBackground(s)
	})
}

func (st *Page) exportFramePNG(s *shell.Shell, proj *dollyCatalogEntry, dark bool) {
	var savePath string
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		if outPath, serr := platform.SaveFileDialog(locales.VideoExportDollyFramePng(), proj.Name+".png"); serr == nil {
			savePath = outPath
		}
	}

	st.mu.Lock()
	t := st.CurrentTime
	ctx, gen, tg := st.beginExportLocked("png")
	st.mu.Unlock()
	st.bump(s)

	spec := proj.Spec
	fps := proj.FPS
	st.exportWG.Add(1)
	tg.Go("video-export-png", func(_ context.Context) {
		defer st.exportWG.Done()
		if ctx.Err() != nil {
			return
		}
		rgba, err := dolly.RenderRGBAAt(spec, t, 640, 360, dark)
		if ctx.Err() != nil {
			return
		}
		var pngBytes []byte
		if err == nil {
			var buf bytes.Buffer
			err = png.Encode(&buf, rgba)
			pngBytes = buf.Bytes()
		}
		var savedNote string
		if err == nil && savePath != "" {
			if werr := os.WriteFile(savePath, pngBytes, 0o644); werr == nil {
				savedNote = " -> " + filepath.Base(savePath)
			}
		}
		st.mu.Lock()
		if st.exportGen != gen {
			st.mu.Unlock()
			return
		}
		st.ExportRunning = false
		st.ExportProgress = 1
		st.exportCancel = nil
		if err != nil {
			st.StatusMessage = err.Error()
		} else {
			st.ExportDigest = fmt.Sprintf("png-%d", len(pngBytes))
			st.ExportBytes = len(pngBytes)
			msg := fmt.Sprintf("%s (640×360, %d bytes PNG @ %s)%s", locales.VideoExportedFramePng(), len(pngBytes), formatTimecode(t, fps), savedNote)
			st.StatusMessage = msg
			st.ActivityLogs = append([]dollyActivityEntry{{Level: "info", Message: msg, AtSecs: t}}, st.ActivityLogs...)
		}
		st.mu.Unlock()
		st.wakeFromBackground(s)
	})
}

func (st *Page) exportVideoMP4(s *shell.Shell, proj *dollyCatalogEntry, dark bool) {
	outPath := filepath.Join(os.TempDir(), fmt.Sprintf("dolly-%s.mp4", dolly.SlugifyProjectName(proj.Name)))
	width, height := 640, 360
	fps := max(1, proj.FPS)
	dur := math.Min(math.Max(0.5, proj.DurationSecs), 0.5)
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		if picked, err := platform.SaveFileDialog(locales.VideoExportMp4Video(), proj.Name+".mp4"); err == nil && picked != "" {
			outPath = picked
		}
		width = max(320, proj.Width)
		height = max(180, proj.Height)
		dur = math.Max(1.0, proj.DurationSecs)
	}

	st.mu.Lock()
	t := st.CurrentTime
	ctx, gen, tg := st.beginExportLocked("mp4")
	st.mu.Unlock()
	st.bump(s)

	videoMP4ExporterMu.RLock()
	exporter := videoMP4Exporter
	videoMP4ExporterMu.RUnlock()

	projName := proj.Name
	projRoot := proj.Root
	projSpec := proj.Spec
	projScript := proj.Script

	st.exportWG.Add(1)
	tg.Go("video-export-mp4", func(_ context.Context) {
		defer st.exportWG.Done()
		var msg string
		var digest string
		var nbytes int
		if exporter != nil {
			summary, err := exporter(ctx, projName, projSpec, fps, outPath)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				msg = err.Error()
			} else {
				msg = summary
			}
		} else {
			res, err := platform.ExportVideo(ctx, platform.VideoExportRequest{
				ProjectDir:   projRoot,
				Spec:         projSpec,
				Script:       projScript,
				OutPath:      outPath,
				Width:        width,
				Height:       height,
				FPS:          float64(min(fps, 30)),
				DurationSecs: dur,
				Dark:         dark,
				Format:       platform.VideoFormatMP4,
				OnProgress: func(pr platform.VideoExportProgress) {
					st.mu.Lock()
					if st.exportGen == gen {
						st.ExportProgress = math.Max(0, math.Min(1, pr.Percent/100.0))
					}
					st.mu.Unlock()
					st.wakeFromBackground(s)
				},
			})
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				msg = err.Error()
			} else {
				digest = res.SHA256
				nbytes = int(res.Bytes)
				msg = fmt.Sprintf("%s: %s (%d frames · %s · %d bytes)", locales.VideoExportedMp4Video(), filepath.Base(res.Path), res.Frames, res.Codec, res.Bytes)
			}
		}

		st.mu.Lock()
		if st.exportGen != gen {
			st.mu.Unlock()
			return
		}
		st.ExportRunning = false
		st.ExportProgress = 1
		st.exportCancel = nil
		if digest != "" {
			st.ExportDigest = digest
		}
		if nbytes > 0 {
			st.ExportBytes = nbytes
		}
		st.StatusMessage = msg
		st.ActivityLogs = append([]dollyActivityEntry{{Level: "info", Message: msg, AtSecs: t}}, st.ActivityLogs...)
		st.mu.Unlock()
		st.wakeFromBackground(s)
	})
}

// --- #020: Video Project Parameters Progressive Disclosure (Presets + Collapsed Advanced Encoding) ---

type videoAspectPreset struct {
	ID, Label          string
	Width, Height, FPS int
}

var videoCommonPresets = []videoAspectPreset{
	{ID: "16x9", Label: "16:9 横屏 1080p", Width: 1920, Height: 1080, FPS: 60},
	{ID: "9x16", Label: "9:16 竖屏 Reel", Width: 1080, Height: 1920, FPS: 60},
	{ID: "1x1", Label: "1:1 方形", Width: 1080, Height: 1080, FPS: 30},
	{ID: "4k", Label: "4K 超清", Width: 3840, Height: 2160, FPS: 60},
}

type videoUXState struct {
	AspectPresetID, Codec                           string
	AdvancedOpen                                    bool
	CRF, BitrateMbps, AudioRateHz, AudioBitrateKbps int
}

func (st *Page) uxLocked() *videoUXState {
	if st.ux == nil {
		st.ux = &videoUXState{AspectPresetID: "16x9", AdvancedOpen: false, Codec: "H.264", CRF: 18, BitrateMbps: 12, AudioRateHz: 48000, AudioBitrateKbps: 192}
	}
	return st.ux
}

func (st *Page) applyVideoAspectPreset(s *shell.Shell, proj *dollyCatalogEntry, preset videoAspectPreset) {
	st.mu.Lock()
	st.uxLocked().AspectPresetID = preset.ID
	if proj != nil {
		proj.Width, proj.Height, proj.FPS = preset.Width, preset.Height, preset.FPS
		if proj.Spec != nil {
			w, h := float64(preset.Width), float64(preset.Height)
			proj.Spec.Width, proj.Spec.Height = &w, &h
		}
		totalFrames := max(int64(1), int64(math.Round(math.Max(1.0, proj.DurationSecs)*float64(preset.FPS))))
		st.Clock = dolly.NewFrameClock(uint32(preset.FPS), totalFrames)
	}
	st.mu.Unlock()
	st.bump(s)
}

func renderVideoResolutionButton(p components.Palette, s *shell.Shell, st *Page, proj *dollyCatalogEntry) {
	myui.ButtonBase().Label("video-params-trigger").
		Style(style.Direction(style.Horizontal), style.Height(24), style.PaddingX(6), style.Gap(4), style.Align(style.Center), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
		OnClick(func() {
			st.mu.Lock()
			st.ExportMenuOpen = !st.ExportMenuOpen
			st.mu.Unlock()
			st.bump(s)
		}).
		Children(func() {
			myui.Textf("%dx%d · %dfps", proj.Width, proj.Height, proj.FPS).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint), style.SingleLine(true))
			components.Icon("choose", 10, p.Faint)
		})
}

func renderVideoExportMenu(p components.Palette, s *shell.Shell, st *Page, proj *dollyCatalogEntry) {
	st.mu.Lock()
	ux := *st.uxLocked()
	st.mu.Unlock()
	presetTitle, advTitle := "常用画幅预设", "高级编码参数"
	if s != nil && s.LocaleCode() == "en" {
		presetTitle, advTitle = "Aspect Presets", "Advanced Encoding"
	}
	advIcon := "next"
	if ux.AdvancedOpen {
		advIcon = "choose"
	}
	myui.Column().Label("video-export-menu").Style(style.NoShrink(true), style.Padding(10, 16), style.Gap(8), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Wrap(true), style.Gap(8)).Children(func() {
			myui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
				myui.Text(presetTitle).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Muted))
				for _, pr := range videoCommonPresets {
					cur := pr
					kind := components.ButtonSecondary
					if ux.AspectPresetID == cur.ID {
						kind = components.ButtonPrimary
					}
					components.ActionButton(cur.Label, kind, p).Label("video-preset-"+cur.ID).Style(style.Height(24), style.PaddingX(8)).OnClick(func() { st.applyVideoAspectPreset(s, proj, cur) })
				}
			})
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				myui.Text(locales.VideoExportTarget()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
				components.ActionButtonWithIcon("media", locales.VideoExportFrameSvg(), components.ButtonSecondary, p).Label("video-export-svg").Style(style.Height(26)).OnClick(func() { st.exportPosterFrame(s, proj, p.Dark) })
				components.ActionButtonWithIcon("image", locales.VideoExportFramePng(), components.ButtonSecondary, p).Label("video-export-png").Style(style.Height(26)).OnClick(func() { st.exportFramePNG(s, proj, p.Dark) })
				components.ActionButtonWithIcon("video", locales.VideoExportMp4Video(), components.ButtonPrimary, p).Label("video-export-mp4").Style(style.Height(26)).OnClick(func() { st.exportVideoMP4(s, proj, p.Dark) })
			})
		})
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
			myui.ButtonBase().Label("video-advanced-encoding-toggle").
				Style(style.Direction(style.Horizontal), style.Height(24), style.PaddingX(6), style.Gap(5), style.Align(style.Center), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
				OnClick(func() {
					st.mu.Lock()
					st.uxLocked().AdvancedOpen = !st.uxLocked().AdvancedOpen
					st.mu.Unlock()
					st.bump(s)
				}).
				Children(func() {
					components.Icon(advIcon, 11, p.Muted)
					myui.Text(advTitle).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Ink))
					myui.Textf("%s · CRF %d · %d Mbps · %dkHz", ux.Codec, ux.CRF, ux.BitrateMbps, ux.AudioRateHz/1000).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint))
				})
		})
		if ux.AdvancedOpen {
			myui.Row().Label("video-advanced-encoding-panel").Style(style.Width(style.Percent(100)), style.Padding(8, 10), style.Gap(12), style.Wrap(true), style.Align(style.Center), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					myui.Text("Codec").Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
					for _, c := range []string{"H.264", "HEVC", "ProRes"} {
						codec := c
						kind := components.ButtonGhost
						if ux.Codec == codec {
							kind = components.ButtonSecondary
						}
						components.ActionButton(codec, kind, p).Label("video-codec-"+strings.ToLower(strings.ReplaceAll(codec, ".", ""))).Style(style.Height(22), style.PaddingX(6)).OnClick(func() {
							st.mu.Lock()
							st.uxLocked().Codec = codec
							st.mu.Unlock()
							st.bump(s)
						})
					}
				})
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					myui.Textf("CRF %d", ux.CRF).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Ink))
					components.CompactIconButton("minus", "CRF -", components.CompactToneDefault, p).Label("video-crf-dec").OnClick(func() {
						st.mu.Lock()
						st.uxLocked().CRF = max(14, st.uxLocked().CRF-2)
						st.mu.Unlock()
						st.bump(s)
					})
					components.CompactIconButton("add", "CRF +", components.CompactToneDefault, p).Label("video-crf-inc").OnClick(func() {
						st.mu.Lock()
						st.uxLocked().CRF = min(28, st.uxLocked().CRF+2)
						st.mu.Unlock()
						st.bump(s)
					})
				})
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					myui.Textf("%d Mbps", ux.BitrateMbps).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Ink))
					components.CompactIconButton("minus", "Bitrate -", components.CompactToneDefault, p).Label("video-bitrate-dec").OnClick(func() {
						st.mu.Lock()
						st.uxLocked().BitrateMbps = max(4, st.uxLocked().BitrateMbps-2)
						st.mu.Unlock()
						st.bump(s)
					})
					components.CompactIconButton("add", "Bitrate +", components.CompactToneDefault, p).Label("video-bitrate-inc").OnClick(func() {
						st.mu.Lock()
						st.uxLocked().BitrateMbps = min(50, st.uxLocked().BitrateMbps+2)
						st.mu.Unlock()
						st.bump(s)
					})
				})
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					myui.Text("Audio").Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
					components.ActionButton(fmt.Sprintf("%dkHz / %dkbps", ux.AudioRateHz/1000, ux.AudioBitrateKbps), components.ButtonGhost, p).Label("video-audio-rate-toggle").Style(style.Height(22), style.PaddingX(6)).OnClick(func() {
						st.mu.Lock()
						u := st.uxLocked()
						if u.AudioRateHz == 48000 {
							u.AudioRateHz, u.AudioBitrateKbps = 44100, 128
						} else {
							u.AudioRateHz, u.AudioBitrateKbps = 48000, 192
						}
						st.mu.Unlock()
						st.bump(s)
					})
				})
			})
		}
	})
}
