package video

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/pkg/motion"
)

func catalogEntryFromMotion(m *motion.Project) *motionCatalogEntry {
	name := strings.TrimSpace(m.Title)
	if name == "" {
		name = filepath.Base(m.Dir)
	}
	if name == "" || name == "." || name == "/" {
		name = "Untitled Motion"
	}
	id := "tsx-" + slugifyProjectName(name)
	cw, ch := Canonical1080pCanvas(m.Stage.Width, m.Stage.Height)
	fps := max(1, int(math.Round(m.Stage.FPS)))
	dur := math.Max(1.0, m.Stage.Duration)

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
		scenes = defaultMotionScenes(dur)
	}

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

	var modUnix int64
	if m.Dir != "" && m.EntryFile != "" {
		if info, err := os.Stat(filepath.Join(m.Dir, m.EntryFile)); err == nil {
			modUnix = info.ModTime().Unix()
		}
	}

	entrySrc := ""
	if m.Dir != "" && m.EntryFile != "" {
		if raw, err := os.ReadFile(filepath.Join(m.Dir, m.EntryFile)); err == nil {
			entrySrc = string(raw)
		}
	}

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
		cues = defaultMotionKeyframes(dur)
	}

	entry := &motionCatalogEntry{
		ID:           id,
		Name:         name,
		Root:         m.Dir,
		Blurb:        fmt.Sprintf("1080p Canvas (%d×%d) · 4K Direct TSX · %dfps", cw, ch, fps),
		Aspect:       AspectLabel(cw, ch),
		ModifiedUnix: modUnix,
		Width:        cw,
		Height:       ch,
		RenderWidth:  cw * 2, // Native Retina 4K vector direct render
		RenderHeight: ch * 2,
		FPS:          fps,
		DurationSecs: dur,
		PosterTime:   m.PosterTime,
		Motion:       m,
		Script:       entrySrc,
		Files:        scanMotionProjectAssetFiles(m.Dir),
		Scenes:       scenes,
		AudioTracks:  audios,
		Keyframes:    cues,
	}
	if entrySrc != "" && m.EntryFile != "" {
		entry.FileSources = map[string]string{m.EntryFile: entrySrc}
	}
	ensureProjectFilesPopulated(entry)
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
	if st == nil || entry == nil || entry.Motion == nil || entry.Root == "" {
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
		st.mu.Lock()
		old := entry.Motion
		entry.Motion = reloaded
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
