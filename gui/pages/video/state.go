// Package video implements the desktop Dolly Video Studio & Gallery page.
package video

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	myui "github.com/egoist/mygo/ui"

	"vibevalley.dev/vibevalley/gui/shell/desktop"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/dolly"
	"vibevalley.dev/vibevalley/locales"
)

// MP4ExportFunc is an optional pluggable MP4 exporter hook (e.g. wired to platform.ExportVideo).
type MP4ExportFunc func(ctx context.Context, projectName string, spec *dolly.DollySceneSpec, fps int, outPath string) (string, error)

var (
	videoMP4ExporterMu sync.RWMutex
	videoMP4Exporter   MP4ExportFunc
)

// RegisterVideoMP4Exporter registers a native MP4 exporter callback invoked by Dolly Studio.
func RegisterMP4Exporter(fn MP4ExportFunc) {
	videoMP4ExporterMu.Lock()
	videoMP4Exporter = fn
	videoMP4ExporterMu.Unlock()
}

// StudioSnapshot captures read-only Dolly Studio / Gallery state for verification and telemetry.
type StudioSnapshot struct {
	CatalogCount   int
	ActiveProject  string
	ActiveFile     string
	LeftPaneOpen   bool
	Playing        bool
	Looping        bool
	PlaybackRate   float64
	CurrentTime    float64
	TimelineZoom   float64
	ZoomMode       string
	ShowBoxes      bool
	ShowSafe       bool
	InspectorOpen  bool
	InspectorTab   string
	SelectedNodeID string
	SelectedKFID   string
	SelectedKFVal  float64
	KeyframeCount  int
	FileCount      int
	ExportMenuOpen bool
	ExportRunning  bool
	ExportKind     string
	ExportProgress float64
	ExportDigest   string
	ExportBytes    int
	StatusMessage  string
	NodeX          float64
	NodeY          float64
	NodeW          float64
	NodeH          float64
	NodeOpacity    float64
	NodeRotation   float64
	NodeFill       string
	NodeText       string
}

// Snapshot returns a thread-safe snapshot of the current `/video` state.
func (st *Page) Snapshot() StudioSnapshot {
	if st == nil {
		return StudioSnapshot{}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	snap := StudioSnapshot{
		CatalogCount:   len(st.Catalog),
		ActiveProject:  st.ActiveProjectID,
		ActiveFile:     st.ActiveFile,
		LeftPaneOpen:   st.LeftPaneOpen,
		Playing:        st.Playing,
		Looping:        st.Looping,
		PlaybackRate:   st.PlaybackRate,
		CurrentTime:    st.CurrentTime,
		TimelineZoom:   st.TimelineZoom,
		ZoomMode:       st.ZoomMode,
		ShowBoxes:      st.ShowBoxes,
		ShowSafe:       st.ShowSafe,
		InspectorOpen:  st.InspectorOpen,
		InspectorTab:   st.InspectorTab,
		SelectedNodeID: st.SelectedNodeID,
		SelectedKFID:   st.SelectedKFID,
		ExportMenuOpen: st.ExportMenuOpen,
		ExportRunning:  st.ExportRunning,
		ExportKind:     st.ExportKind,
		ExportProgress: st.ExportProgress,
		ExportDigest:   st.ExportDigest,
		ExportBytes:    st.ExportBytes,
		StatusMessage:  st.StatusMessage,
	}
	if proj := st.activeProjectLocked(); proj != nil {
		snap.KeyframeCount = len(proj.Keyframes)
		snap.FileCount = len(proj.Files)
		for _, kf := range proj.Keyframes {
			if kf.ID == st.SelectedKFID {
				snap.SelectedKFVal = kf.Value
				break
			}
		}
		if proj.Spec != nil {
			rows := flattenDollyOutline(&proj.Spec.Root, 0)
			var target *dollyOutlineRow
			for i := range rows {
				if rows[i].ID == st.SelectedNodeID {
					target = &rows[i]
					break
				}
			}
			if target == nil && len(rows) > 0 {
				target = &rows[0]
			}
			if target != nil {
				snap.NodeX = target.X
				snap.NodeY = target.Y
				snap.NodeW = target.W
				snap.NodeH = target.H
				snap.NodeOpacity = target.Opacity
				snap.NodeRotation = target.Rotation
				snap.NodeFill = target.FillHex
				if target.NodePtr != nil {
					if target.NodePtr.Kind == "txt" {
						snap.NodeText = target.NodePtr.Text
					} else {
						snap.NodeText = target.NodePtr.Label
					}
				}
			}
		}
	}
	return snap
}

type dollySceneTrackItem = SceneTrack

type dollyAudioTrackItem = AudioTrack

type dollyKeyframeItem = KeyframeItem

type dollyActivityEntry struct {
	Level   string // "info" | "warn" | "error"
	Message string
	AtSecs  float64
}

type dollyProjectAssetFile struct {
	Path  string
	Name  string
	Kind  string // "Script" | "Spec" | "Manifest" | "Audio" | "Asset" | "Other"
	Bytes int64
}

type dollyCatalogEntry struct {
	ID           string
	Name         string
	Root         string
	Blurb        string
	Width        int
	Height       int
	FPS          int
	DurationSecs float64
	PosterTime   float64
	Spec         *dolly.DollySceneSpec
	Script       string
	FileSources  map[string]string
	Files        []dollyProjectAssetFile
	Scenes       []dollySceneTrackItem
	AudioTracks  []dollyAudioTrackItem
	Keyframes    []dollyKeyframeItem
}

type dollyOutlineRow struct {
	ID       string
	Kind     string
	Depth    int
	X, Y     float64
	W, H     float64
	Opacity  float64
	Rotation float64
	FillHex  string
	Summary  string
	NodePtr  *dolly.DollyNode
}

type Page struct {
	mu                sync.Mutex
	rev               *myui.Signal[uint64]
	GallerySearch     *myui.Signal[string]
	FileFilter        *myui.Signal[string]
	OutlineSearch     *myui.Signal[string]
	NewProjectInput   *myui.Signal[string]
	OpenFolderInput   *myui.Signal[string]
	PropFillInput     *myui.Signal[string]
	PropTextInput     *myui.Signal[string]
	Catalog           []*dollyCatalogEntry
	CatalogTotalCount int
	VisibleLimit      int
	ActiveProjectID   string
	ActiveFile        string
	ActiveScript      string
	LeftPaneOpen      bool
	Clock             *dolly.FrameClock
	Playing           bool
	Looping           bool
	PlaybackRate      float64
	CurrentTime       float64
	lastPlayTick      time.Time
	TimelineZoom      float64 // 0.5 .. 4.0
	SelectedKFID      string
	ZoomMode          string // "fit" | "fill" | "50%" | "100%" | "200%"
	ShowBoxes         bool
	ShowSafe          bool
	ExportMenuOpen    bool
	exportMenuSig     *myui.Signal[bool]
	InspectorOpen     bool
	InspectorTab      string // "inspector" | "code" | "activity"
	SelectedNodeID    string
	SyncedPropNodeID  string
	NewDialogOpen     bool
	OpenFolderOpen    bool
	StatusMessage     string
	ExportDigest      string
	ExportBytes       int
	ExportRunning     bool
	ExportKind        string
	ExportProgress    float64
	exportTasks       *kitcore.TaskGroup
	exportCancel      context.CancelFunc
	exportWG          sync.WaitGroup
	exportGen         uint64
	ActivityLogs      []dollyActivityEntry
	NextSceneSeq      int
	NextKFSeq         int
	ux                *videoUXState
}

// New constructs a Video Studio & Gallery page initialized with the default Dolly catalog.
func New() *Page {
	catalog := defaultDollyCatalog()
	return &Page{
		rev:               myui.NewSignal(uint64(0)),
		exportMenuSig:     myui.NewSignal(false),
		GallerySearch:     myui.NewSignal(""),
		FileFilter:        myui.NewSignal(""),
		OutlineSearch:     myui.NewSignal(""),
		NewProjectInput:   myui.NewSignal(""),
		OpenFolderInput:   myui.NewSignal(""),
		PropFillInput:     myui.NewSignal(""),
		PropTextInput:     myui.NewSignal(""),
		Catalog:           catalog,
		CatalogTotalCount: 86,
		VisibleLimit:      12,
		LeftPaneOpen:      true,
		PlaybackRate:      1.0,
		TimelineZoom:      1.0,
		ZoomMode:          "fit",
		InspectorOpen:     true,
		InspectorTab:      "inspector",
		NextSceneSeq:      1,
		NextKFSeq:         4,
		ActivityLogs: []dollyActivityEntry{
			{Level: "info", Message: "Dolly runtime initialized (kit/dolly + kit/js sandbox)", AtSecs: 0.0},
			{Level: "info", Message: "Poster frame evaluated deterministically", AtSecs: 1.2},
		},
	}
}

// Close cancels any in-flight export goroutines and shuts down the export TaskGroup.
func (st *Page) Close() {
	if st == nil {
		return
	}
	st.mu.Lock()
	st.cancelExportLocked()
	tg := st.exportTasks
	st.exportTasks = nil
	st.mu.Unlock()
	if tg != nil {
		_ = tg.Shutdown(time.Second)
	}
}

// CancelExport cancels any in-flight video export job.
func (st *Page) CancelExport(s *shell.Shell) {
	if st == nil {
		return
	}
	st.mu.Lock()
	st.cancelExportLocked()
	st.mu.Unlock()
	st.bump(s)
}

// WaitExport blocks until any in-flight video export goroutines finish (for tests).
func (st *Page) WaitExport() {
	if st == nil {
		return
	}
	st.exportWG.Wait()
}

func (st *Page) ensureExportMenuSig() *myui.Signal[bool] {
	st.mu.Lock()
	if st.exportMenuSig == nil {
		st.exportMenuSig = myui.NewSignal(st.ExportMenuOpen)
	}
	sig := st.exportMenuSig
	st.mu.Unlock()
	return sig
}

func (st *Page) bump(s *shell.Shell) {
	sig := st.ensureExportMenuSig()
	st.mu.Lock()
	exportOpen := st.ExportMenuOpen
	st.mu.Unlock()
	if sig.Peek() != exportOpen {
		sig.Set(exportOpen)
	}
	if st.rev != nil {
		st.rev.Set(st.rev.Get() + 1)
	}
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

func (st *Page) wakeFromBackground(s *shell.Shell) {
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		s.Host.Update(func() {
			st.bump(s)
		})
	}
}

func (st *Page) ensureExportTasksLocked() *kitcore.TaskGroup {
	if st.exportTasks == nil {
		st.exportTasks = kitcore.NewTaskGroup(context.Background())
	}
	return st.exportTasks
}

func (st *Page) cancelExportLocked() {
	if st.exportCancel != nil {
		st.exportCancel()
		st.exportCancel = nil
	}
	st.ExportRunning = false
	st.ExportProgress = 0
}

func (st *Page) activeProjectLocked() *dollyCatalogEntry {
	if st.ActiveProjectID == "" {
		return nil
	}
	for _, entry := range st.Catalog {
		if entry.ID == st.ActiveProjectID {
			return entry
		}
	}
	return nil
}

func (st *Page) openProject(s *shell.Shell, entry *dollyCatalogEntry) {
	ensureProjectFilesPopulated(entry)
	st.mu.Lock()
	st.ActiveProjectID = entry.ID
	st.ActiveFile = "scenes/main.js"
	if len(entry.Files) > 0 {
		for _, f := range entry.Files {
			if f.Kind == "Script" || f.Kind == "Spec" {
				st.ActiveFile = f.Path
				break
			}
		}
	}
	st.ActiveScript = entry.Script
	if src, ok := entry.FileSources[st.ActiveFile]; ok && src != "" {
		st.ActiveScript = src
	}
	st.CurrentTime = entry.PosterTime
	fps := uint32(max(1, entry.FPS))
	totalFrames := max(int64(1), int64(math.Round(math.Max(1.0, entry.DurationSecs)*float64(fps))))
	st.Clock = dolly.NewFrameClock(fps, totalFrames)
	st.Clock.SeekFrame(int64(math.Round(entry.PosterTime * float64(fps))))
	st.Playing = false
	st.ExportMenuOpen = false
	st.StatusMessage = ""
	st.SelectedNodeID = ""
	st.SyncedPropNodeID = ""
	st.mu.Unlock()
	st.bump(s)
}

func (st *Page) selectProjectFile(s *shell.Shell, proj *dollyCatalogEntry, file dollyProjectAssetFile) {
	content := proj.Script
	if src, ok := proj.FileSources[file.Path]; ok && src != "" {
		content = src
	} else if proj.Root != "" && !strings.HasPrefix(proj.Root, "~") {
		if raw, err := os.ReadFile(filepath.Join(proj.Root, filepath.FromSlash(file.Path))); err == nil {
			content = string(raw)
		}
	}

	st.mu.Lock()
	st.ActiveFile = file.Path
	st.ActiveScript = content
	if file.Kind == "Script" || file.Kind == "Spec" || file.Kind == "Manifest" {
		st.InspectorOpen = true
		st.InspectorTab = "code"
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *Page) addNewSceneFile(s *shell.Shell, proj *dollyCatalogEntry) {
	st.mu.Lock()
	seq := st.NextSceneSeq
	st.NextSceneSeq++
	relPath := fmt.Sprintf("scenes/scene-%d.js", seq)
	src := defaultDollyScriptSource(fmt.Sprintf("%s Scene %d", proj.Name, seq))
	if proj.FileSources == nil {
		proj.FileSources = make(map[string]string)
	}
	proj.FileSources[relPath] = src
	proj.Files = append(proj.Files, dollyProjectAssetFile{
		Path:  relPath,
		Name:  filepath.Base(relPath),
		Kind:  "Script",
		Bytes: int64(len(src)),
	})
	st.ActiveFile = relPath
	st.ActiveScript = src
	st.InspectorOpen = true
	st.InspectorTab = "code"
	st.StatusMessage = fmt.Sprintf("%s: %s", locales.VideoCreatedSceneScript(), relPath)
	st.mu.Unlock()
	st.bump(s)
}

func (st *Page) reloadProjectFiles(s *shell.Shell, proj *dollyCatalogEntry) {
	scanned := scanDollyProjectAssetFiles(proj.Root)
	st.mu.Lock()
	if len(scanned) > 0 {
		proj.Files = scanned
	}
	st.StatusMessage = fmt.Sprintf("%s (%d %s)", locales.VideoReloadedProjectFiles(), len(proj.Files), locales.VideoFiles())
	st.mu.Unlock()
	st.bump(s)
}

func (st *Page) addKeyframeAtCurrentTime(s *shell.Shell, proj *dollyCatalogEntry) {
	st.mu.Lock()
	seq := st.NextKFSeq
	st.NextKFSeq++
	id := fmt.Sprintf("kf-%d", seq)
	kf := dollyKeyframeItem{
		ID:       id,
		Track:    "camera.zoom",
		TimeSecs: math.Round(st.CurrentTime*100) / 100,
		Value:    1.0,
	}
	proj.Keyframes = append(proj.Keyframes, kf)
	SortKeyframes(proj.Keyframes)
	syncProjectKeyframeTracksLocked(proj)
	st.SelectedKFID = id
	st.mu.Unlock()
	st.bump(s)
}

func (st *Page) nudgeSelectedKeyframe(s *shell.Shell, proj *dollyCatalogEntry, delta float64) {
	st.mu.Lock()
	NudgeKeyframe(proj.Keyframes, st.SelectedKFID, delta)
	syncProjectKeyframeTracksLocked(proj)
	st.mu.Unlock()
	st.bump(s)
}

func syncProjectKeyframeTracksLocked(proj *dollyCatalogEntry) {
	if proj == nil {
		return
	}
	SyncDollyScaleTrack(proj.Spec, proj.Keyframes)
}

func (st *Page) createAndOpenProject(s *shell.Shell, name string) {
	slug := dolly.SlugifyProjectName(name)
	spec := buildPosterSpecPurpleStage(name, "1.0.0", "new Dolly motion project")
	entry := &dollyCatalogEntry{
		ID:           "custom-" + slug,
		Name:         name,
		Root:         "~/dolly/" + slug,
		Blurb:        "Custom Dolly motion graphics project created in VibeValley Studio",
		Width:        1920,
		Height:       1080,
		FPS:          60,
		DurationSecs: 30,
		PosterTime:   1.0,
		Spec:         spec,
		Script:       defaultDollyScriptSource(name),
		Scenes:       defaultDollyScenes(30),
		AudioTracks:  []dollyAudioTrackItem{{ID: "aud-1", Label: "Ambient Bed", Gain: 0.8}},
		Keyframes:    defaultDollyKeyframes(30),
	}
	ensureProjectFilesPopulated(entry)
	st.mu.Lock()
	st.Catalog = append([]*dollyCatalogEntry{entry}, st.Catalog...)
	st.CatalogTotalCount++
	st.ActiveProjectID = entry.ID
	st.ActiveFile = "scenes/main.js"
	st.ActiveScript = entry.Script
	st.CurrentTime = 1.0
	st.NewDialogOpen = false
	st.StatusMessage = fmt.Sprintf("%s: %s", locales.VideoCreatedDollyProject(), name)
	st.mu.Unlock()
	st.NewProjectInput.Set("")
	st.bump(s)
}

func (st *Page) openFolderProject(s *shell.Shell, dir string) {
	scanned := scanDollyProjectAssetFiles(dir)
	name := filepath.Base(dir)
	if name == "" || name == "." || name == "/" {
		name = "local-dolly"
	}
	script := defaultDollyScriptSource(name)
	spec := buildPosterSpecNodeGraph(name)
	fileSources := make(map[string]string)
	for _, f := range scanned {
		if f.Kind == "Script" || f.Kind == "Spec" || f.Kind == "Manifest" {
			if raw, rerr := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.Path))); rerr == nil && len(raw) > 0 {
				fileSources[f.Path] = string(raw)
				if f.Kind == "Script" || f.Kind == "Spec" {
					script = string(raw)
					if ev, eerr := dolly.EvaluateScript(context.Background(), script, 1.0, false, dolly.DefaultRuntimeLimits()); eerr == nil && ev.Spec != nil {
						spec = ev.Spec
					}
				}
			}
		}
	}
	entry := &dollyCatalogEntry{
		ID:           "folder-" + dolly.SlugifyProjectName(name),
		Name:         name,
		Root:         dir,
		Blurb:        fmt.Sprintf("Local Dolly project (%d files scanned)", len(scanned)),
		Width:        1920,
		Height:       1080,
		FPS:          60,
		DurationSecs: 30,
		PosterTime:   1.0,
		Spec:         spec,
		Script:       script,
		FileSources:  fileSources,
		Files:        scanned,
		Scenes:       defaultDollyScenes(30),
		Keyframes:    defaultDollyKeyframes(30),
	}
	ensureProjectFilesPopulated(entry)
	st.mu.Lock()
	st.Catalog = append([]*dollyCatalogEntry{entry}, st.Catalog...)
	st.ActiveProjectID = entry.ID
	st.ActiveFile = "scenes/main.js"
	if len(entry.Files) > 0 {
		st.ActiveFile = entry.Files[0].Path
	}
	st.ActiveScript = entry.Script
	st.OpenFolderOpen = false
	st.StatusMessage = fmt.Sprintf("%s: %s", locales.VideoLoadedFolder(), dir)
	st.mu.Unlock()
	st.OpenFolderInput.Set("")
	st.bump(s)
}

func (st *Page) seekTo(s *shell.Shell, proj *dollyCatalogEntry, nextSecs float64) {
	dur := math.Max(1.0, proj.DurationSecs)
	clamped := math.Max(0, math.Min(dur, nextSecs))
	fps := max(1, proj.FPS)
	st.mu.Lock()
	st.CurrentTime = clamped
	if st.Clock != nil {
		st.Clock.SeekFrame(int64(math.Round(clamped * float64(fps))))
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *Page) seekRelativeFrames(s *shell.Shell, proj *dollyCatalogEntry, delta int) {
	fps := max(1, proj.FPS)
	st.mu.Lock()
	cur := st.CurrentTime
	st.mu.Unlock()
	st.seekTo(s, proj, cur+float64(delta)/float64(fps))
}

func (st *Page) evaluateProjectScript(s *shell.Shell, proj *dollyCatalogEntry, dark bool) {
	st.mu.Lock()
	t := st.CurrentTime
	script := st.ActiveScript
	if script == "" {
		script = proj.Script
	}
	st.mu.Unlock()

	ev, err := dolly.EvaluateScript(context.Background(), script, t, dark, dolly.DefaultRuntimeLimits())
	st.mu.Lock()
	if err != nil {
		st.StatusMessage = err.Error()
		st.ActivityLogs = append([]dollyActivityEntry{{Level: "error", Message: err.Error(), AtSecs: t}}, st.ActivityLogs...)
	} else {
		if ev.Spec != nil {
			proj.Spec = ev.Spec
		}
		st.ExportDigest = ev.SHA256
		st.ExportBytes = len(ev.SVG)
		msg := fmt.Sprintf("Evaluated %d nodes (SHA256 %s…)", ev.NodeCount, ev.SHA256[:min(10, len(ev.SHA256))])
		st.StatusMessage = msg
		st.ActivityLogs = append([]dollyActivityEntry{{Level: "info", Message: msg, AtSecs: t}}, st.ActivityLogs...)
	}
	st.mu.Unlock()
	st.bump(s)
}
