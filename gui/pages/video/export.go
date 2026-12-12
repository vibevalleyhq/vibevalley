package video

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/motion"
	"vibevalley.dev/vibevalley/locales"
)

func (st *Page) beginExportLocked(kind string) (context.Context, uint64, *kitcore.TaskGroup) {
	st.cancelExportLocked()
	gen := st.exportJob.Begin(kind)
	ctx, cancel := context.WithCancel(context.Background())
	st.exportCancel = cancel
	return ctx, gen, st.ensureExportTasksLocked()
}

func (st *Page) exportPosterFrame(s *shell.Shell, proj *motionCatalogEntry, dark bool) {
	st.ensureSignals()
	var savePath string
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		if outPath, serr := platform.SaveFileDialog(locales.VideoExportMotionPosterSvg(), proj.Name+".svg"); serr == nil {
			savePath = outPath
		}
	}

	t, _, _ := st.LivePlayhead()
	st.mu.Lock()
	activeScript := st.ActiveScript
	if activeScript == "" {
		activeScript = proj.Script
	}
	ctx, gen, tg := st.beginExportLocked("svg")
	job := st.exportJob
	st.mu.Unlock()
	if st.ExportMenuOpen.Peek() {
		st.ExportMenuOpen.Set(false)
	}
	st.publishExportJobOnUI(job)
	st.bumpDomains(s, VideoDomainChrome)

	fps := proj.FPS
	w, h := proj.Width, proj.Height
	st.exportWG.Add(1)
	tg.Go("video-export-svg", func(_ context.Context) {
		defer st.exportWG.Done()
		if ctx.Err() != nil {
			return
		}
		svg := activeScript
		if strings.TrimSpace(svg) == "" {
			svg = fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d"/>`, w, h)
		}
		var err error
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
		if err != nil {
			if !st.exportJob.Fail(gen, err.Error()) {
				st.mu.Unlock()
				return
			}
			st.StatusMessage = err.Error()
		} else {
			msg := fmt.Sprintf("%s (%d bytes SVG @ %s)%s", locales.VideoExportedFrameSvg(), len(svg), formatTimecode(t, fps), savedNote)
			if !st.exportJob.Succeed(gen, digest, len(svg), msg) {
				st.mu.Unlock()
				return
			}
			st.StatusMessage = msg
			st.ActivityLogs = append([]motionActivityEntry{{Level: "info", Message: msg, AtSecs: t}}, st.ActivityLogs...)
		}
		st.exportCancel = nil
		doneJob := st.exportJob
		st.mu.Unlock()
		st.publishExportJobFromBackground(s, doneJob)
		st.wakeDomainsFromBackground(s, VideoDomainChrome|VideoDomainInspector)
	})
}

func (st *Page) exportFramePNG(s *shell.Shell, proj *motionCatalogEntry, dark bool) {
	var savePath string
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		if outPath, serr := platform.SaveFileDialog(locales.VideoExportMotionFramePng(), proj.Name+".png"); serr == nil {
			savePath = outPath
		}
	}

	st.ensureSignals()
	headless := s == nil || s.Host == nil || s.Host.MainWindow() == nil
	t, _, _ := st.LivePlayhead()
	st.mu.Lock()
	ctx, gen, tg := st.beginExportLocked("png")
	var headlessGate chan struct{}
	if st.headlessReady != nil {
		close(st.headlessReady)
		st.headlessReady = nil
	}
	if headless {
		headlessGate = make(chan struct{})
		st.headlessReady = headlessGate
	}
	job := st.exportJob
	st.mu.Unlock()
	if st.ExportMenuOpen.Peek() {
		st.ExportMenuOpen.Set(false)
	}
	st.publishExportJobOnUI(job)
	st.bumpDomains(s, VideoDomainChrome)

	fps := proj.FPS
	mproj := proj.motionProject()
	st.exportWG.Add(1)
	tg.Go("video-export-png", func(_ context.Context) {
		defer st.exportWG.Done()
		if headlessGate != nil {
			select {
			case <-headlessGate:
			case <-ctx.Done():
				return
			}
		}
		if ctx.Err() != nil {
			return
		}
		var rgba *image.RGBA
		var err error
		if mproj != nil {
			rgba, err = mproj.RenderStill(t, 640, 360)
		} else {
			err = fmt.Errorf("motion project not loaded")
		}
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
		if err != nil {
			if !st.exportJob.Fail(gen, err.Error()) {
				st.mu.Unlock()
				return
			}
			st.StatusMessage = err.Error()
		} else {
			digest := fmt.Sprintf("png-%d", len(pngBytes))
			msg := fmt.Sprintf("%s (640×360, %d bytes PNG @ %s)%s", locales.VideoExportedFramePng(), len(pngBytes), formatTimecode(t, fps), savedNote)
			if !st.exportJob.Succeed(gen, digest, len(pngBytes), msg) {
				st.mu.Unlock()
				return
			}
			st.StatusMessage = msg
			st.ActivityLogs = append([]motionActivityEntry{{Level: "info", Message: msg, AtSecs: t}}, st.ActivityLogs...)
		}
		st.exportCancel = nil
		doneJob := st.exportJob
		st.mu.Unlock()
		st.publishExportJobFromBackground(s, doneJob)
		st.wakeDomainsFromBackground(s, VideoDomainChrome|VideoDomainInspector)
	})
}

func (st *Page) exportVideoMP4(s *shell.Shell, proj *motionCatalogEntry, dark bool) {
	outPath := filepath.Join(os.TempDir(), fmt.Sprintf("motion-%s.mp4", slugifyProjectName(proj.Name)))
	width, height := 640, 360
	fps := max(1, proj.FPS)
	dur := math.Min(math.Max(0.5, proj.DurationSecs), 0.5)
	startSecs := 0.0
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		if picked, err := platform.SaveFileDialog(locales.VideoExportMp4Video(), proj.Name+".mp4"); err == nil && picked != "" {
			outPath = picked
		}
		width = max(320, proj.Width)
		height = max(180, proj.Height)
		dur = math.Max(1.0, proj.DurationSecs)
		if inS, outS, active := st.WorkRange(proj.DurationSecs); active && outS > inS {
			startSecs = inS
			dur = outS - inS
		}
	}

	videoMP4ExporterMu.RLock()
	exporter := videoMP4Exporter
	videoMP4ExporterMu.RUnlock()
	headless := s == nil || s.Host == nil || s.Host.MainWindow() == nil

	st.ensureSignals()
	t, _, _ := st.LivePlayhead()
	st.mu.Lock()
	ctx, gen, tg := st.beginExportLocked("mp4")
	var headlessGate chan struct{}
	if st.headlessReady != nil {
		close(st.headlessReady)
		st.headlessReady = nil
	}
	if headless && exporter == nil {
		headlessGate = make(chan struct{})
		st.headlessReady = headlessGate
	}
	job := st.exportJob
	st.mu.Unlock()
	if st.ExportMenuOpen.Peek() {
		st.ExportMenuOpen.Set(false)
	}
	st.publishExportJobOnUI(job)
	st.bumpDomains(s, VideoDomainChrome)

	projName := proj.Name
	projRoot := proj.Root
	projMotion := proj.motionProject()
	projScript := proj.Script
	launched := make(chan struct{})
	defer close(launched)

	st.exportWG.Add(1)
	tg.Go("video-export-mp4", func(_ context.Context) {
		defer st.exportWG.Done()
		<-launched
		if headlessGate != nil {
			select {
			case <-headlessGate:
			case <-ctx.Done():
				return
			}
		}
		var msg string
		var digest string
		var nbytes int
		if exporter != nil {
			summary, err := exporter(ctx, projName, projMotion, fps, outPath)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				msg = err.Error()
			} else {
				msg = summary
			}
		} else if projMotion != nil {
			rec, err := projMotion.ExportVideo(ctx, outPath, motion.ExportOptions{
				Width:     width,
				Height:    height,
				FPS:       float64(min(fps, 60)),
				StartSecs: startSecs,
				Duration:  dur,
				OnProgress: func(frame, total int) {
					if total <= 0 {
						return
					}
					st.mu.Lock()
					ok := st.exportJob.Advance(gen, float64(frame)/float64(total))
					curJob := st.exportJob
					st.mu.Unlock()
					if ok {
						st.publishExportJobFromBackground(s, curJob)
					}
				},
			})
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				msg = err.Error()
			} else {
				digest = rec.SHA256
				nbytes = int(rec.Bytes)
				msg = fmt.Sprintf("%s: %s (%d frames · moejs-direct · %d bytes)", locales.VideoExportedMp4Video(), filepath.Base(rec.Path), rec.Frames, rec.Bytes)
			}
		} else {
			res, err := platform.ExportVideo(ctx, platform.VideoExportRequest{
				ProjectDir:   projRoot,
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
					ok := st.exportJob.Advance(gen, pr.Percent/100.0)
					curJob := st.exportJob
					st.mu.Unlock()
					if ok {
						st.publishExportJobFromBackground(s, curJob)
					}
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
		prevDigest, prevBytes := st.exportJob.Digest, st.exportJob.Bytes
		if digest == "" {
			digest = prevDigest
		}
		if nbytes <= 0 {
			nbytes = prevBytes
		}
		if !st.exportJob.Succeed(gen, digest, nbytes, msg) {
			st.mu.Unlock()
			return
		}
		st.exportCancel = nil
		st.StatusMessage = msg
		st.ActivityLogs = append([]motionActivityEntry{{Level: "info", Message: msg, AtSecs: t}}, st.ActivityLogs...)
		doneJob := st.exportJob
		st.mu.Unlock()
		st.publishExportJobFromBackground(s, doneJob)
		st.wakeDomainsFromBackground(s, VideoDomainChrome|VideoDomainInspector)
	})
}

// --- #020: Video Project Parameters Progressive Disclosure (Presets + Collapsed Advanced Encoding) ---

type videoAspectPreset struct {
	ID, Label          string
	Width, Height, FPS int
}

var videoCommonPresets = []videoAspectPreset{
	{ID: "4k", Label: "4K 超清 · 60fps", Width: 3840, Height: 2160, FPS: 60},
	{ID: "16x9", Label: "16:9 横屏 1080p", Width: 1920, Height: 1080, FPS: 60},
	{ID: "9x16", Label: "9:16 竖屏 Reel", Width: 1080, Height: 1920, FPS: 60},
	{ID: "1x1", Label: "1:1 方形", Width: 1080, Height: 1080, FPS: 30},
}

type videoUXState struct {
	AspectPresetID, Codec                           string
	AdvancedOpen                                    bool
	CRF, BitrateMbps, AudioRateHz, AudioBitrateKbps int
}

func (st *Page) uxLocked() *videoUXState {
	if st.ux == nil {
		st.ux = &videoUXState{AspectPresetID: "4k", AdvancedOpen: false, Codec: "H.264", CRF: 18, BitrateMbps: 12, AudioRateHz: 48000, AudioBitrateKbps: 192}
	}
	return st.ux
}

func (st *Page) applyVideoAspectPreset(s *shell.Shell, proj *motionCatalogEntry, preset videoAspectPreset) {
	st.mu.Lock()
	st.uxLocked().AspectPresetID = preset.ID
	if proj != nil {
		proj.Width, proj.Height, proj.FPS = preset.Width, preset.Height, preset.FPS
		proj.RenderWidth, proj.RenderHeight = preset.Width*2, preset.Height*2
		if isNative4K(preset.Width, preset.Height) {
			proj.RenderWidth, proj.RenderHeight = preset.Width, preset.Height
		}
		if mp := proj.motionProject(); mp != nil {
			mp.Stage.Width = preset.Width
			mp.Stage.Height = preset.Height
			mp.Stage.FPS = float64(preset.FPS)
		}
	}
	st.mu.Unlock()
	st.bump(s)
}

func renderVideoResolutionButton(p design.Palette, s *shell.Shell, st *Page, proj *motionCatalogEntry) {
	myui.ButtonBase().Label("video-params-trigger").
		Style(style.Direction(style.Horizontal), style.Height(24), style.PaddingX(6), style.Gap(5), style.Align(style.Center), style.Radius(design.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
		OnClick(func() {
			st.ensureSignals()
			st.ExportMenuOpen.Set(!st.ExportMenuOpen.Peek())
		}).
		Children(func() {
			effFPS := EffectiveProjectFPS(proj)
			if isNative4K(proj.RenderWidth, proj.RenderHeight) && effFPS >= 20 {
				myui.Box().
					Style(style.PaddingX(5), style.PaddingY(1), style.Radius(4), style.Background(p.Accent.Alpha(0.16))).
					Children(func() {
						badgeText := "4K Preview"
						if proj.motionProject() != nil {
							badgeText = "4K Direct · TSX"
						}
						design.Text(badgeText, design.RoleCode, p, style.FontSize(10), style.TextColor(p.Accent), style.SingleLine(true))
					})
			}
			myui.Textf("1080p · %dx%d · %dfps", proj.Width, proj.Height, effFPS).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Faint), style.SingleLine(true))
			design.Icon("choose", 10, p.Faint)
		})
}

func renderVideoExportMenu(p design.Palette, s *shell.Shell, st *Page, proj *motionCatalogEntry) {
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
	myui.Column().Label("video-export-menu").Style(style.Width(style.Percent(100)), style.Padding(4), style.Gap(10)).Children(func() {
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
			design.Text(presetTitle, design.RoleMuted, p)
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(5), style.Align(style.Center), style.Wrap(true)).Children(func() {
				for _, pr := range videoCommonPresets {
					cur := pr
					kind := design.ButtonSecondary
					if ux.AspectPresetID == cur.ID {
						kind = design.ButtonPrimary
					}
					design.ActionButton(cur.Label, kind, p).Label("video-preset-"+cur.ID).Style(style.Height(24), style.PaddingX(8)).OnClick(func() { st.applyVideoAspectPreset(s, proj, cur) })
				}
			})
		})
		design.Divider(p)
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
			design.Text(locales.VideoExportTarget(), design.RoleMuted, p)
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
				design.ActionButtonWithIcon("media", locales.VideoExportFrameSvg(), design.ButtonSecondary, p).Label("video-export-svg").Style(style.Height(26)).OnClick(func() { st.exportPosterFrame(s, proj, p.Dark) })
				design.ActionButtonWithIcon("image", locales.VideoExportFramePng(), design.ButtonSecondary, p).Label("video-export-png").Style(style.Height(26)).OnClick(func() { st.exportFramePNG(s, proj, p.Dark) })
				design.ActionButtonWithIcon("video", locales.VideoExportMp4Video(), design.ButtonPrimary, p).Label("video-export-mp4").Style(style.Height(26)).OnClick(func() { st.exportVideoMP4(s, proj, p.Dark) })
			})
		})
		design.Divider(p)
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
			myui.ButtonBase().Label("video-advanced-encoding-toggle").
				Style(style.Direction(style.Horizontal), style.Height(24), style.PaddingX(6), style.Gap(5), style.Align(style.Center), style.Radius(design.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
				OnClick(func() {
					st.mu.Lock()
					st.uxLocked().AdvancedOpen = !st.uxLocked().AdvancedOpen
					st.mu.Unlock()
					st.bump(s)
				}).
				Children(func() {
					design.Icon(advIcon, 11, p.Muted)
					design.Text(advTitle, design.RoleMuted, p, style.TextColor(p.Ink))
					myui.Textf("%s · CRF %d · %d Mbps · %dkHz", ux.Codec, ux.CRF, ux.BitrateMbps, ux.AudioRateHz/1000).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Faint))
				})
		})
		if ux.AdvancedOpen {
			myui.Row().Label("video-advanced-encoding-panel").Style(style.Width(style.Percent(100)), style.Padding(8, 10), style.Gap(12), style.Wrap(true), style.Align(style.Center), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					design.Text("Codec", design.RoleCode, p, style.TextColor(p.Faint))
					design.SegmentedControl([]design.SegmentedOption{
						{ID: "H.264", Label: "H.264", TestLabel: "video-codec-h264"},
						{ID: "HEVC", Label: "HEVC", TestLabel: "video-codec-hevc"},
						{ID: "ProRes", Label: "ProRes", TestLabel: "video-codec-prores"},
					}, ux.Codec, func(codec string) {
						st.mu.Lock()
						st.uxLocked().Codec = codec
						st.mu.Unlock()
						st.bump(s)
					}, p)
				})
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					myui.Textf("CRF %d", ux.CRF).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Ink))
					design.CompactIconButton("minus", "CRF -", design.CompactToneDefault, p).Label("video-crf-dec").OnClick(func() {
						st.mu.Lock()
						st.uxLocked().CRF = max(14, st.uxLocked().CRF-2)
						st.mu.Unlock()
						st.bump(s)
					})
					design.CompactIconButton("add", "CRF +", design.CompactToneDefault, p).Label("video-crf-inc").OnClick(func() {
						st.mu.Lock()
						st.uxLocked().CRF = min(28, st.uxLocked().CRF+2)
						st.mu.Unlock()
						st.bump(s)
					})
				})
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					myui.Textf("%d Mbps", ux.BitrateMbps).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Ink))
					design.CompactIconButton("minus", "Bitrate -", design.CompactToneDefault, p).Label("video-bitrate-dec").OnClick(func() {
						st.mu.Lock()
						st.uxLocked().BitrateMbps = max(4, st.uxLocked().BitrateMbps-2)
						st.mu.Unlock()
						st.bump(s)
					})
					design.CompactIconButton("add", "Bitrate +", design.CompactToneDefault, p).Label("video-bitrate-inc").OnClick(func() {
						st.mu.Lock()
						st.uxLocked().BitrateMbps = min(50, st.uxLocked().BitrateMbps+2)
						st.mu.Unlock()
						st.bump(s)
					})
				})
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					design.Text("Audio", design.RoleCode, p, style.TextColor(p.Faint))
					design.ActionButton(fmt.Sprintf("%dkHz / %dkbps", ux.AudioRateHz/1000, ux.AudioBitrateKbps), design.ButtonGhost, p).Label("video-audio-rate-toggle").Style(style.Height(22), style.PaddingX(6)).OnClick(func() {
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

func (st *Page) evaluateProjectScript(s *shell.Shell, proj *motionCatalogEntry, _ bool) {
	t, _, _ := st.LivePlayhead()
	st.mu.Lock()
	script := st.ActiveScript
	if script == "" {
		script = proj.Script
	}
	entryFile := st.ActiveFile
	if entryFile == "" {
		entryFile = "project.tsx"
	}
	st.mu.Unlock()

	reloaded, err := motion.CompileProjectSource(context.Background(), proj.Root, entryFile, script)
	var oldMotion *motion.Project
	st.mu.Lock()
	if err != nil {
		st.StatusMessage = err.Error()
		st.ActivityLogs = append([]motionActivityEntry{{Level: "error", Message: err.Error(), AtSecs: t}}, st.ActivityLogs...)
	} else {
		proj.loadMu.Lock()
		oldMotion = proj.Motion
		proj.Motion = reloaded
		proj.loadMu.Unlock()
		if tm := proj.takeThumbMotion(); tm != nil {
			tm.Close()
		}
		proj.Script = script
		sum := sha256.Sum256([]byte(script))
		digest := hex.EncodeToString(sum[:])
		msg := fmt.Sprintf("Evaluated TSX (%d scenes, SHA256 %s…)", len(reloaded.Scenes), digest[:10])
		gen := st.exportJob.Begin("tsx")
		st.exportJob.Succeed(gen, digest, len(script), msg)
		st.StatusMessage = msg
		st.ActivityLogs = append([]motionActivityEntry{{Level: "info", Message: msg, AtSecs: t}}, st.ActivityLogs...)
	}
	job := st.exportJob
	st.mu.Unlock()
	if oldMotion != nil {
		oldMotion.Close()
	}
	st.publishExportJobOnUI(job)
	st.bumpDomains(s, VideoDomainDoc|VideoDomainInspector|VideoDomainChrome)
	st.RepaintPlayhead()
}
