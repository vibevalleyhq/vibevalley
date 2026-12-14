package video

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/pkg/motion"
)

func applyCachedMetaToEntryLocked(entry *motionCatalogEntry, meta cachedProjectMeta) {
	if entry == nil {
		return
	}
	if strings.TrimSpace(meta.Title) != "" && meta.Title != "Untitled Motion" {
		entry.Name = meta.Title
	}
	if meta.Width > 0 && meta.Height > 0 {
		cw, ch := Canonical1080pCanvas(meta.Width, meta.Height)
		entry.Width, entry.Height = cw, ch
		entry.RenderWidth, entry.RenderHeight = cw*2, ch*2
		entry.Aspect = AspectLabel(cw, ch)
	}
	if meta.FPS > 0 {
		entry.FPS = meta.FPS
	}
	if meta.DurationSecs > 0 {
		entry.DurationSecs = meta.DurationSecs
	}
	if meta.PosterTime > 0 {
		entry.PosterTime = meta.PosterTime
	}
	entry.Blurb = fmt.Sprintf("1080p Canvas (%d×%d) · 4K Direct TSX · %dfps", entry.Width, entry.Height, max(1, entry.FPS))
}

func applyMotionMetaToEntryLocked(entry *motionCatalogEntry, m *motion.Project) bool {
	if entry == nil || m == nil {
		return false
	}
	changed := false
	name := strings.TrimSpace(m.Title)
	if name == "" || name == "Untitled Motion" {
		if m.Dir != "" {
			name = filepath.Base(m.Dir)
		}
	}
	if name != "" && name != "." && name != "/" && entry.Name != name {
		entry.Name = name
		changed = true
	}
	cw, ch := Canonical1080pCanvas(m.Stage.Width, m.Stage.Height)
	fps := max(1, int(math.Round(m.Stage.FPS)))
	dur := math.Max(1.0, m.Stage.Duration)
	if entry.Width != cw || entry.Height != ch || entry.FPS != fps || math.Abs(entry.DurationSecs-dur) > 0.05 {
		changed = true
	}
	entry.Width, entry.Height = cw, ch
	entry.RenderWidth, entry.RenderHeight = cw*2, ch*2
	entry.Aspect = AspectLabel(cw, ch)
	entry.FPS = fps
	entry.DurationSecs = dur
	if m.PosterTime > 0 {
		entry.PosterTime = m.PosterTime
	}
	if m.EntryFile != "" {
		entry.EntryFile = m.EntryFile
	}
	entry.Blurb = fmt.Sprintf("1080p Canvas (%d×%d) · 4K Direct TSX · %dfps", cw, ch, fps)
	return changed
}

func populateEntryFromMotion(entry *motionCatalogEntry, m *motion.Project) {
	if entry == nil || m == nil {
		return
	}
	applyMotionMetaToEntryLocked(entry, m)
	entry.Motion = m

	scenes := make([]motionSceneTrackItem, 0, len(m.Scenes))
	for _, sc := range m.Scenes {
		scenes = append(scenes, motionSceneTrackItem{
			ID:           sc.ID,
			Label:        sc.Name,
			File:         m.EntryFile,
			StartSecs:    sc.Start,
			DurationSecs: sc.Duration,
		})
	}
	if len(scenes) == 0 {
		scenes = defaultMotionScenes(entry.DurationSecs)
	}
	entry.Scenes = scenes

	audios := make([]motionAudioTrackItem, 0, len(m.Audio))
	for _, a := range m.Audio {
		gain := math.Pow(10, a.GainDB/20.0)
		if gain <= 0 {
			gain = 1.0
		}
		audios = append(audios, motionAudioTrackItem{
			ID:    a.ID,
			Label: a.Label,
			Gain:  gain,
		})
	}
	entry.AudioTracks = audios

	var cues []motionKeyframeItem
	for si, sc := range m.Scenes {
		for ci, c := range sc.Cues {
			cues = append(cues, motionKeyframeItem{
				ID:       fmt.Sprintf("cue-%d-%d", si, ci),
				Track:    c.Name,
				TimeSecs: sc.Start + c.AtSecs,
				Value:    1.0,
			})
		}
	}
	if len(cues) == 0 {
		cues = defaultMotionKeyframes(entry.DurationSecs)
	}
	entry.Keyframes = cues

	if m.Dir != "" && m.EntryFile != "" {
		if raw, err := os.ReadFile(filepath.Join(m.Dir, m.EntryFile)); err == nil {
			entry.Script = string(raw)
			entry.FileSources = map[string]string{m.EntryFile: entry.Script}
		}
		writeCachedProjectMeta(m.Dir, entry.ModifiedUnix, cachedProjectMeta{
			Title:        entry.Name,
			Width:        entry.Width,
			Height:       entry.Height,
			FPS:          entry.FPS,
			DurationSecs: entry.DurationSecs,
			PosterTime:   entry.PosterTime,
		})
	}
}

func (e *motionCatalogEntry) motionProject() *motion.Project {
	if e == nil {
		return nil
	}
	e.loadMu.Lock()
	mp := e.Motion
	e.loadMu.Unlock()
	return mp
}

func (e *motionCatalogEntry) outlineAtLocked(tSecs float64) []motion.OutlineItem {
	mp := e.motionProject()
	if mp == nil {
		return nil
	}
	rows := mp.OutlineAt(tSecs)
	if len(e.NodeOverrides) == 0 {
		return rows
	}
	for i := range rows {
		ov, ok := e.NodeOverrides[rows[i].ID]
		if !ok {
			continue
		}
		if ov.HasX {
			rows[i].X = ov.X
		}
		if ov.HasY {
			rows[i].Y = ov.Y
		}
		if ov.HasW {
			rows[i].W = ov.W
		}
		if ov.HasH {
			rows[i].H = ov.H
		}
		if ov.HasOpacity {
			rows[i].Opacity = ov.Opacity
		}
		if ov.HasRot {
			rows[i].Rotation = ov.Rotation
		}
		if ov.FillHex != "" {
			rows[i].FillHex = ov.FillHex
		}
		if ov.Text != "" {
			rows[i].Summary = ov.Text
		}
	}
	return rows
}

func (e *motionCatalogEntry) ensureMotionLoaded() *motion.Project {
	if e == nil {
		return nil
	}
	e.loadMu.Lock()
	defer e.loadMu.Unlock()
	if e.Motion != nil {
		return e.Motion
	}
	if e.Root == "" {
		return nil
	}
	mp, err := motion.OpenProject(e.Root)
	if err != nil || mp == nil {
		return nil
	}
	populateEntryFromMotion(e, mp)
	return mp
}

// ensureThumbMotion opens an isolated thumbnail Project instance so background
// filmstrip and hover thumbnail renders never contend with live Studio playback.
func (e *motionCatalogEntry) ensureThumbMotion() *motion.Project {
	if e == nil {
		return nil
	}
	e.thumbMu.Lock()
	defer e.thumbMu.Unlock()
	if e.thumbMotion != nil {
		return e.thumbMotion
	}
	if e.Root == "" {
		e.loadMu.Lock()
		mp := e.Motion
		e.loadMu.Unlock()
		return mp
	}
	mp, err := motion.OpenProject(e.Root)
	if err != nil || mp == nil {
		return nil
	}
	e.thumbMotion = mp
	return mp
}

func (e *motionCatalogEntry) takeThumbMotion() *motion.Project {
	if e == nil {
		return nil
	}
	e.thumbMu.Lock()
	tm := e.thumbMotion
	e.thumbMotion = nil
	e.thumbMu.Unlock()
	return tm
}

func (st *Page) finishProjectOpenAsync(s *shell.Shell, entry *motionCatalogEntry, startSecs float64) {
	if st == nil || entry == nil {
		return
	}
	st.mu.Lock()
	st.audioPrewarmGen++
	gen := st.audioPrewarmGen
	tg := st.ensureExportTasksLocked()
	st.mu.Unlock()

	tg.Go("video-studio-open", func(ctx context.Context) {
		mp := entry.ensureMotionLoaded()
		if ctx.Err() != nil {
			return
		}
		ensureProjectFilesPopulated(entry)

		st.mu.Lock()
		stillActive := st.ActiveProjectID == entry.ID && st.audioPrewarmGen == gen
		if stillActive {
			if mp != nil && mp.EntryFile != "" && st.ActiveScript == "" {
				st.ActiveFile = mp.EntryFile
			}
			if st.ActiveScript == "" {
				for _, f := range entry.Files {
					if f.Kind == "Script" || f.Kind == "Spec" {
						st.ActiveFile = f.Path
						break
					}
				}
				st.ActiveScript = entry.Script
				if src, ok := entry.FileSources[st.ActiveFile]; ok && src != "" {
					st.ActiveScript = src
				}
			}
		}
		needPeaks := stillActive && mp != nil && len(entry.AudioTracks) > 0 && len(entry.AudioTracks[0].Peaks) == 0
		st.mu.Unlock()

		var needAudio bool
		var curTime float64
		if stillActive {
			st.transport.mu.Lock()
			if entry.DurationSecs > 0 && st.transport.CurrentTime > entry.DurationSecs {
				st.transport.CurrentTime = entry.DurationSecs
			}
			needAudio = st.transport.audioPlayer == nil && mp != nil
			curTime = st.transport.CurrentTime
			st.transport.mu.Unlock()
			if curTime == 0 && startSecs > 0 {
				curTime = startSecs
			}
		}

		if !stillActive || mp == nil {
			return
		}
		st.startMotionWatcher(s, entry)
		st.ensureFilmstripAsync(s, entry)
		st.wakeFromBackground(s)

		if needAudio {
			st.prewarmAudioOffThread(entry, mp, curTime, gen)
		}
		if needPeaks && ctx.Err() == nil {
			if peaks := mp.EnsureAudioPeaks(); len(peaks) > 0 {
				st.mu.Lock()
				if len(entry.AudioTracks) > 0 {
					entry.AudioTracks[0].Peaks = peaks
				}
				st.mu.Unlock()
				st.wakeFromBackground(s)
			}
		}
	})
}

func (st *Page) ensureHoverMotionAsync(s *shell.Shell, entry *motionCatalogEntry, cardEl myui.Element) {
	if st == nil || entry == nil || entry.Root == "" || s == nil || s.Host == nil || s.Host.MainWindow() == nil {
		return
	}
	entry.loadMu.Lock()
	if entry.Motion != nil || entry.hoverLoading {
		entry.loadMu.Unlock()
		return
	}
	entry.hoverLoading = true
	entry.loadMu.Unlock()

	st.mu.Lock()
	tg := st.ensureExportTasksLocked()
	st.mu.Unlock()

	tg.Go("video-hover-load", func(_ context.Context) {
		mp := entry.ensureMotionLoaded()
		entry.loadMu.Lock()
		entry.hoverLoading = false
		entry.loadMu.Unlock()
		if mp == nil {
			return
		}
		var toClose *motion.Project
		st.mu.Lock()
		if st.hoverLoadedID != "" && st.hoverLoadedID != entry.ID && st.hoverLoadedID != st.ActiveProjectID {
			for _, other := range st.Catalog {
				if other.ID == st.hoverLoadedID && other.Motion != nil {
					other.loadMu.Lock()
					toClose = other.Motion
					other.Motion = nil
					other.loadMu.Unlock()
					break
				}
			}
		}
		st.hoverLoadedID = entry.ID
		st.mu.Unlock()
		if toClose != nil {
			toClose.Close()
		}
		if s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() {
				if cardEl.Valid() {
					cardEl.Repaint()
				}
			})
		}
	})
}

func catalogEntryFromMotion(m *motion.Project) *motionCatalogEntry {
	idBase := strings.TrimSpace(m.Title)
	if m.Dir != "" {
		idBase = motionProjectDirName(m.Dir)
	}
	if idBase == "" {
		idBase = "Untitled Motion"
	}
	entry := &motionCatalogEntry{
		ID:           "tsx-" + slugifyProjectName(idBase),
		Root:         m.Dir,
		EntryFile:    m.EntryFile,
		ModifiedUnix: projectEntryModUnix(m.Dir, m.EntryFile),
	}
	populateEntryFromMotion(entry, m)
	return entry
}

func (st *Page) closeMotionWatcherLocked() {
	if st.motionWatcher != nil {
		w := st.motionWatcher
		st.motionWatcher = nil
		tg := st.ensureExportTasksLocked()
		tg.Go("motion-watcher-close", func(_ context.Context) {
			w.Close()
		})
	}
}

func (st *Page) startMotionWatcher(s *shell.Shell, entry *motionCatalogEntry) {
	if st == nil || entry == nil || entry.motionProject() == nil || entry.Root == "" {
		return
	}
	if s == nil || s.Host == nil || s.Host.MainWindow() == nil {
		return
	}
	w, err := motion.WatchProject(entry.Root, func(reloaded *motion.Project, rErr error) {
		if rErr != nil {
			st.mu.Lock()
			if st.ActiveProjectID == entry.ID {
				st.StatusMessage = fmt.Sprintf("TSX reload error: %v", rErr)
			}
			st.mu.Unlock()
			st.wakeFromBackground(s)
			return
		}
		if reloaded == nil {
			return
		}
		entry.loadMu.Lock()
		old := entry.Motion
		entry.Motion = reloaded
		entry.loadMu.Unlock()
		oldThumb := entry.takeThumbMotion()
		st.mu.Lock()
		entry.DurationSecs = math.Max(1.0, reloaded.Stage.Duration)
		entry.FPS = max(1, int(math.Round(reloaded.Stage.FPS)))
		cw, ch := Canonical1080pCanvas(reloaded.Stage.Width, reloaded.Stage.Height)
		entry.Width, entry.Height = cw, ch
		entry.RenderWidth, entry.RenderHeight = cw*2, ch*2
		scenes := make([]motionSceneTrackItem, 0, len(reloaded.Scenes))
		for _, sc := range reloaded.Scenes {
			scenes = append(scenes, motionSceneTrackItem{
				ID: sc.ID, Label: sc.Name, File: reloaded.EntryFile,
				StartSecs: sc.Start, DurationSecs: sc.Duration,
			})
		}
		if len(scenes) > 0 {
			entry.Scenes = scenes
		}
		if st.ActiveProjectID == entry.ID {
			st.StatusMessage = fmt.Sprintf("Hot-reloaded %s (%s)", entry.Name, reloaded.EntryFile)
		}
		st.mu.Unlock()
		if old != nil {
			old.Close()
		}
		if oldThumb != nil {
			oldThumb.Close()
		}
		st.wakeFromBackground(s)
	})
	if err != nil {
		return
	}
	st.mu.Lock()
	st.closeMotionWatcherLocked()
	st.motionWatcher = w
	st.mu.Unlock()
}
