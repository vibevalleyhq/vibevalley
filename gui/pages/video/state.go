// Package video implements the desktop Motion Video Studio & Gallery page.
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

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/mp3"
	myui "github.com/egoist/mygo/ui"

	"vibevalley.dev/vibevalley/gui/shell/desktop"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/motion"
	"vibevalley.dev/vibevalley/locales"
)

// MP4ExportFunc is an optional pluggable MP4 exporter hook (e.g. wired to platform.ExportVideo).
type MP4ExportFunc func(ctx context.Context, projectName string, proj *motion.Project, fps int, outPath string) (string, error)

var (
	videoMP4ExporterMu sync.RWMutex
	videoMP4Exporter   MP4ExportFunc
)

// RegisterVideoMP4Exporter registers a native MP4 exporter callback invoked by Motion Studio.
func RegisterMP4Exporter(fn MP4ExportFunc) {
	videoMP4ExporterMu.Lock()
	videoMP4Exporter = fn
	videoMP4ExporterMu.Unlock()
}

// StudioSnapshot captures read-only Motion Studio / Gallery state for verification and telemetry.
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
	ShowIDs        bool
	ShowSafe       bool
	Muted          bool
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
		ShowIDs:        st.ShowIDs,
		ShowSafe:       st.ShowSafe,
		Muted:          st.Muted,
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
		if proj.Motion != nil {
			rows := proj.outlineAtLocked(st.CurrentTime)
			var target *motion.OutlineItem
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
				snap.NodeText = target.Summary
			}
		}
	}
	return snap
}

type motionSceneTrackItem = SceneTrack

type motionAudioTrackItem = AudioTrack

type motionKeyframeItem = KeyframeItem

type motionActivityEntry struct {
	Level   string // "info" | "warn" | "error"
	Message string
	AtSecs  float64
}

type motionProjectAssetFile struct {
	Path  string
	Name  string
	Kind  string // "Script" | "Spec" | "Manifest" | "Audio" | "Asset" | "Other"
	Bytes int64
}

type nodePropOverride struct {
	HasX       bool
	X          float64
	HasY       bool
	Y          float64
	HasW       bool
	W          float64
	HasH       bool
	H          float64
	HasOpacity bool
	Opacity    float64
	HasRot     bool
	Rotation   float64
	FillHex    string
	Text       string
}

func (e *motionCatalogEntry) outlineAtLocked(tSecs float64) []motion.OutlineItem {
	if e == nil || e.Motion == nil {
		return nil
	}
	rows := e.Motion.OutlineAt(tSecs)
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

type motionCatalogEntry struct {
	ID               string
	Name             string
	Root             string
	EntryFile        string
	Blurb            string
	Aspect           string
	ModifiedUnix     int64
	Width            int
	Height           int
	RenderWidth      int
	RenderHeight     int
	FPS              int
	DurationSecs     float64
	PosterTime       float64
	Motion           *motion.Project
	loadMu           sync.Mutex
	hoverLoading     bool
	NodeOverrides    map[string]nodePropOverride
	Script           string
	FileSources      map[string]string
	Files            []motionProjectAssetFile
	Scenes           []motionSceneTrackItem
	AudioTracks      []motionAudioTrackItem
	Keyframes        []motionKeyframeItem
	filmstripMu      sync.Mutex
	filmstripTiles   []*myui.Bitmap
	filmstripLoading bool
	posterMu         sync.Mutex
	posterBM         *myui.Bitmap
	posterQueued     bool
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
	LeftPaneWidth     *myui.Signal[float32]
	InspectorWidth    *myui.Signal[float32]
	Catalog           []*motionCatalogEntry
	LibraryDirs       []string
	autoDiscovered    bool
	CatalogTotalCount int
	hoverLoadedID     string
	ActiveProjectID   string
	ActiveFile        string
	ActiveScript      string
	LeftPaneOpen      bool
	audioPlayer       *audio.Player
	audioFile         *os.File
	audioClipStart    float64
	audioClipDur      float64
	audioGraceUntil   time.Time
	scrubbing         bool
	motionWatcher     *motion.Watcher
	lastPlayTick      time.Time
	lastAudioSeek     time.Time
	lastAudioPLL      time.Time
	stageEl           myui.Element
	timelineEl        myui.Element
	timecodeEl        myui.Element
	Playing           bool
	Looping           bool
	PlaybackRate      float64
	CurrentTime       float64
	TimelineZoom      float64 // 0.5 .. 4.0
	SelectedKFID      string
	ZoomMode          string // "fit" | "fill" | "50%" | "100%" | "200%"
	ShowBoxes         bool
	ShowIDs           bool
	ShowSafe          bool
	Muted             bool
	PanX, PanY        float32
	TimelineScroll    float32
	FoldedNodes       map[string]bool
	LibraryAspect     string // "All" | "16:9" | "9:16" | "4:5"
	LibrarySort       string // "recent" | "name"
	HoverCardID       string
	HoverCardTime     float64
	HoverCardActive   bool
	ExportMenuOpen    bool
	exportMenuSig     *myui.Signal[bool]
	InspectorOpen     bool
	TheaterMode       bool
	prevInspectorOpen bool
	ShowRemainingTime bool
	LastOpenedID      string
	HasInPoint        bool
	InPointSecs       float64
	HasOutPoint       bool
	OutPointSecs      float64
	hoverThumbMu      sync.Mutex
	hoverThumbCache   map[string]*myui.Bitmap
	hoverThumbInFlight map[string]bool
	posterSem         chan struct{}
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
	headlessReady     chan struct{}
	ActivityLogs      []motionActivityEntry
	NextSceneSeq      int
	NextKFSeq         int
	ux                *videoUXState
}

// New constructs a Video Studio & Gallery page with zero synchronous disk I/O at boot.
// External Motion IR v1 `.film` bundles are discovered asynchronously when `/video` mounts
// or immediately when VIBEVALLEY_FILM_DIRS is explicitly configured.
func New() *Page {
	var catalog []*motionCatalogEntry
	if strings.TrimSpace(os.Getenv("VIBEVALLEY_FILM_DIRS")) != "" {
		catalog = DiscoverMotionProjects()
	}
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
		LeftPaneWidth:     myui.NewSignal(float32(228)),
		InspectorWidth:    myui.NewSignal(float32(316)),
		Catalog:           catalog,
		CatalogTotalCount: len(catalog),
		LeftPaneOpen:      false,
		PlaybackRate:      1.0,
		TimelineZoom:      1.0,
		ZoomMode:          "fit",
		InspectorOpen:     true,
		InspectorTab:      "inspector",
		FoldedNodes:       make(map[string]bool),
		LibraryAspect:     "All",
		LibrarySort:       "recent",
		NextSceneSeq:      1,
		NextKFSeq:         4,
		ActivityLogs: []motionActivityEntry{
			{Level: "info", Message: "Motion IR v1 runtime initialized (mygo GPU + audio)", AtSecs: 0.0},
		},
	}
}

// EnsureDiscoveredAsync performs an instant (<2ms) directory + metadata-cache scan when
// running inside a real desktop window so the very first frame renders all motion projects
// without waiting for JS VM startup or TSX compilation.
func (st *Page) EnsureDiscoveredAsync(s *shell.Shell) {
	if st == nil || s == nil || s.Host == nil || s.Host.MainWindow() == nil {
		return
	}
	st.mu.Lock()
	if st.autoDiscovered || len(st.Catalog) > 0 {
		st.mu.Unlock()
		return
	}
	st.autoDiscovered = true
	dirs := append([]string(nil), st.LibraryDirs...)
	st.mu.Unlock()

	found := DiscoverMotionProjectsFast(dirs...)
	if len(found) == 0 {
		return
	}
	st.mu.Lock()
	if len(st.Catalog) == 0 {
		st.Catalog = found
		st.CatalogTotalCount = len(found)
	}
	st.mu.Unlock()
}

// LoadLibraryDirs replaces the discovered catalog with motion projects from dirs using
// the instant lightweight scanner.
func (st *Page) LoadLibraryDirs(dirs ...string) int {
	found := DiscoverMotionProjectsFast(dirs...)
	st.mu.Lock()
	st.LibraryDirs = append([]string(nil), dirs...)
	st.Catalog = found
	st.CatalogTotalCount = len(found)
	st.mu.Unlock()
	return len(found)
}

// Close cancels any in-flight export goroutines, stops audio, closes loaded runtimes, and shuts down the TaskGroup.
func (st *Page) Close() {
	if st == nil {
		return
	}
	st.mu.Lock()
	st.closeAudioLocked()
	st.closeMotionWatcherLocked()
	st.cancelExportLocked()
	tg := st.exportTasks
	st.exportTasks = nil
	var loaded []*motion.Project
	for _, entry := range st.Catalog {
		if entry != nil && entry.Motion != nil {
			loaded = append(loaded, entry.Motion)
			entry.Motion = nil
		}
	}
	st.mu.Unlock()
	for _, mp := range loaded {
		mp.Close()
	}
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
	st.mu.Lock()
	if st.headlessReady != nil {
		close(st.headlessReady)
		st.headlessReady = nil
	}
	st.mu.Unlock()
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
	st.RepaintPlayhead()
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

func (st *Page) activeProjectLocked() *motionCatalogEntry {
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

func (st *Page) openProject(s *shell.Shell, entry *motionCatalogEntry) {
	st.openProjectAt(s, entry, 0)
}

func (st *Page) openProjectAt(s *shell.Shell, entry *motionCatalogEntry, startSecs float64) {
	entry.ensureMotionLoaded()
	ensureProjectFilesPopulated(entry)
	st.mu.Lock()
	st.closeAudioLocked()
	st.closeMotionWatcherLocked()
	st.ActiveProjectID = entry.ID
	st.LastOpenedID = entry.ID
	st.ActiveFile = "project.tsx"
	if entry.Motion != nil && entry.Motion.EntryFile != "" {
		st.ActiveFile = entry.Motion.EntryFile
	}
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
	if startSecs < 0 || math.IsNaN(startSecs) {
		startSecs = entry.PosterTime
	}
	if entry.DurationSecs > 0 && startSecs > entry.DurationSecs {
		startSecs = entry.DurationSecs
	}
	st.CurrentTime = startSecs
	st.Playing = false
	st.prewarmAudioLocked(entry, startSecs)
	st.PanX, st.PanY = 0, 0
	st.TimelineScroll = 0
	st.HasInPoint = false
	st.InPointSecs = 0
	st.HasOutPoint = false
	st.OutPointSecs = 0
	st.ExportMenuOpen = false
	st.StatusMessage = ""
	st.SelectedNodeID = ""
	st.SyncedPropNodeID = ""
	var peaksMotion *motion.Project
	var tg *kitcore.TaskGroup
	if len(entry.AudioTracks) > 0 && len(entry.AudioTracks[0].Peaks) == 0 && s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		if entry.Motion != nil {
			peaksMotion = entry.Motion
			tg = st.ensureExportTasksLocked()
		}
	}
	st.mu.Unlock()
	if peaksMotion != nil && tg != nil {
		tg.Go("video-audio-peaks", func(_ context.Context) {
			peaks := peaksMotion.EnsureAudioPeaks()
			if len(peaks) == 0 {
				return
			}
			st.mu.Lock()
			if len(entry.AudioTracks) > 0 {
				entry.AudioTracks[0].Peaks = peaks
			}
			st.mu.Unlock()
			st.wakeFromBackground(s)
		})
	}
	if entry.Motion != nil && s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		st.startMotionWatcher(s, entry)
		st.ensureFilmstripAsync(s, entry)
	}
	st.bump(s)
}

func (st *Page) selectProjectFile(s *shell.Shell, proj *motionCatalogEntry, file motionProjectAssetFile) {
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

func (st *Page) addNewSceneFile(s *shell.Shell, proj *motionCatalogEntry) {
	st.mu.Lock()
	seq := st.NextSceneSeq
	st.NextSceneSeq++
	relPath := fmt.Sprintf("scenes/scene-%d.js", seq)
	src := defaultMotionScriptSource(fmt.Sprintf("%s Scene %d", proj.Name, seq))
	if proj.FileSources == nil {
		proj.FileSources = make(map[string]string)
	}
	proj.FileSources[relPath] = src
	proj.Files = append(proj.Files, motionProjectAssetFile{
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

func (st *Page) reloadProjectFiles(s *shell.Shell, proj *motionCatalogEntry) {
	scanned := scanMotionProjectAssetFiles(proj.Root)
	st.mu.Lock()
	if len(scanned) > 0 {
		proj.Files = scanned
	}
	st.StatusMessage = fmt.Sprintf("%s (%d %s)", locales.VideoReloadedProjectFiles(), len(proj.Files), locales.VideoFiles())
	st.mu.Unlock()
	st.bump(s)
}

func (st *Page) addKeyframeAtCurrentTime(s *shell.Shell, proj *motionCatalogEntry) {
	st.mu.Lock()
	seq := st.NextKFSeq
	st.NextKFSeq++
	id := fmt.Sprintf("kf-%d", seq)
	kf := motionKeyframeItem{
		ID:       id,
		Track:    "camera.zoom",
		TimeSecs: math.Round(st.CurrentTime*100) / 100,
		Value:    1.0,
	}
	proj.Keyframes = append(proj.Keyframes, kf)
	SortKeyframes(proj.Keyframes)
	st.SelectedKFID = id
	st.mu.Unlock()
	st.bump(s)
}

func (st *Page) nudgeSelectedKeyframe(s *shell.Shell, proj *motionCatalogEntry, delta float64) {
	st.mu.Lock()
	NudgeKeyframe(proj.Keyframes, st.SelectedKFID, delta)
	st.mu.Unlock()
	st.bump(s)
}

func (st *Page) createAndOpenProject(s *shell.Shell, name string) {
	mp, src := newStarterMotionProject(name)
	entry := catalogEntryFromMotion(mp)
	entry.ID = "custom-" + slugifyProjectName(name)
	entry.Name = name
	entry.Script = src
	entry.FileSources = map[string]string{"project.tsx": src}
	entry.Files = []motionProjectAssetFile{
		{Path: "project.tsx", Name: "project.tsx", Kind: "Script", Bytes: int64(len(src))},
	}
	st.mu.Lock()
	st.closeAudioLocked()
	st.Catalog = append([]*motionCatalogEntry{entry}, st.Catalog...)
	st.CatalogTotalCount = len(st.Catalog)
	st.ActiveProjectID = entry.ID
	st.ActiveFile = "project.tsx"
	st.ActiveScript = entry.Script
	st.CurrentTime = entry.PosterTime
	st.NewDialogOpen = false
	st.StatusMessage = fmt.Sprintf("%s: %s", locales.VideoCreatedMotionProject(), name)
	st.mu.Unlock()
	st.NewProjectInput.Set("")
	st.bump(s)
}

func (st *Page) openFolderProject(s *shell.Shell, dir string) {
	dir = expandHomeDir(dir)
	if projects := DiscoverMotionProjects(dir); len(projects) > 0 {
		st.mu.Lock()
		st.closeAudioLocked()
		st.LibraryDirs = append(st.LibraryDirs, dir)
		st.Catalog = append(projects, st.Catalog...)
		st.CatalogTotalCount = len(st.Catalog)
		first := projects[0]
		st.ActiveProjectID = first.ID
		st.ActiveFile = "project.tsx"
		if first.Motion != nil && first.Motion.EntryFile != "" {
			st.ActiveFile = first.Motion.EntryFile
		}
		st.ActiveScript = first.Script
		st.CurrentTime = first.PosterTime
		st.OpenFolderOpen = false
		st.StatusMessage = fmt.Sprintf("%s: %s", locales.VideoLoadedFolder(), dir)
		st.mu.Unlock()
		st.OpenFolderInput.Set("")
		st.bump(s)
		return
	}
	scanned := scanMotionProjectAssetFiles(dir)
	name := filepath.Base(dir)
	if name == "" || name == "." || name == "/" {
		name = "local-motion"
	}
	mp, src := newStarterMotionProject(name)
	entry := catalogEntryFromMotion(mp)
	entry.ID = "folder-" + slugifyProjectName(name)
	entry.Name = name
	entry.Root = dir
	entry.Script = src
	entry.Blurb = fmt.Sprintf("Local Motion project (%d files scanned)", len(scanned))
	if len(scanned) > 0 {
		entry.Files = scanned
	}
	st.mu.Lock()
	st.closeAudioLocked()
	st.Catalog = append([]*motionCatalogEntry{entry}, st.Catalog...)
	st.CatalogTotalCount = len(st.Catalog)
	st.ActiveProjectID = entry.ID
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
