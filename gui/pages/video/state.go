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
	"sync/atomic"
	"time"

	_ "github.com/egoist/mygo/audio/mp3"
	myui "github.com/egoist/mygo/ui"

	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/motion"
)

// MP4ExportFunc is an optional pluggable MP4 exporter hook (e.g. wired to platform.ExportVideo).
type MP4ExportFunc func(ctx context.Context, projectName string, proj *motion.Project, fps int, outPath string) (string, error)

var (
	videoMP4ExporterMu sync.RWMutex
	videoMP4Exporter   MP4ExportFunc
)

// RegisterMP4Exporter registers a native MP4 exporter callback invoked by Motion Studio.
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
	st.ensureSignals()

	st.mu.Lock()
	proj := st.activeProjectLocked()
	layout := st.layout
	job := st.exportJob
	selectedNodeID := st.SelectedNodeID
	selectedKFID := st.SelectedKFID
	snap := StudioSnapshot{
		CatalogCount:   len(st.Catalog),
		ActiveProject:  st.ActiveProjectID,
		ActiveFile:     st.ActiveFile,
		LeftPaneOpen:   layout.LeftPaneOpen,
		InspectorOpen:  layout.InspectorOpen,
		InspectorTab:   layout.InspectorTab,
		SelectedNodeID: selectedNodeID,
		SelectedKFID:   selectedKFID,
		ExportMenuOpen: st.ExportMenuOpen.Peek(),
		ExportRunning:  job.Running(),
		ExportKind:     job.Kind,
		ExportProgress: job.Progress,
		ExportDigest:   job.Digest,
		ExportBytes:    job.Bytes,
		StatusMessage:  st.StatusMessage,
	}
	if proj != nil {
		snap.KeyframeCount = len(proj.Keyframes)
		snap.FileCount = len(proj.Files)
		for _, kf := range proj.Keyframes {
			if kf.ID == selectedKFID {
				snap.SelectedKFVal = kf.Value
				break
			}
		}
	}
	st.mu.Unlock()

	st.transport.mu.Lock()
	snap.Playing = st.transport.playingLocked()
	snap.Looping = st.transport.Looping
	snap.PlaybackRate = st.transport.PlaybackRate
	snap.CurrentTime = st.transport.CurrentTime
	snap.TimelineZoom = st.transport.TimelineZoom
	snap.ZoomMode = st.transport.ZoomMode
	snap.ShowBoxes = st.transport.ShowBoxes
	snap.ShowIDs = st.transport.ShowIDs
	snap.ShowSafe = st.transport.ShowSafe
	snap.Muted = st.transport.Muted
	curTime := st.transport.CurrentTime
	st.transport.mu.Unlock()

	// Evaluate Motion JS outline outside Page.mu and TransportClock.mu so JS never blocks locks.
	if proj != nil && proj.motionProject() != nil {
		rows := proj.outlineAtLocked(curTime)
		var target *motion.OutlineItem
		for i := range rows {
			if rows[i].ID == selectedNodeID {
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
	thumbMu          sync.Mutex
	thumbMotion      *motion.Project
	posterMu         sync.Mutex
	posterBM         *myui.Bitmap
	posterQueued     bool
}

// Page partitions `/video` state into Three Tracks:
//   - Track 1 (1-layer leaf `*myui.Signal[T]`): ExportMenuOpen, NewDialogOpen, OpenFolderOpen, text inputs, split widths.
//   - Track 2 (L1 facts -> L2 StudioLayout / state.AsyncJob / TimelineState -> L3 domain signals): catalog, document, inspector, export.
//   - Track 3 (60Hz TransportClock leaf lock): playback clock, audio PLL, viewport pan/zoom, work range, and retained canvas refs.
type Page struct {
	mu           sync.Mutex
	rev          *myui.Signal[uint64]
	catalogRev   *myui.Signal[uint64]
	chromeRev    *myui.Signal[uint64]
	docRev       *myui.Signal[uint64]
	inspectorRev *myui.Signal[uint64]
	timelineRev  *myui.Signal[uint64]

	// Track 1: Single-source leaf UI signals (zero bool mirrors).
	ExportMenuOpen  *myui.Signal[bool]
	NewDialogOpen   *myui.Signal[bool]
	OpenFolderOpen  *myui.Signal[bool]
	GallerySearch   *myui.Signal[string]
	FileFilter      *myui.Signal[string]
	OutlineSearch   *myui.Signal[string]
	NewProjectInput *myui.Signal[string]
	OpenFolderInput *myui.Signal[string]
	PropFillInput   *myui.Signal[string]
	PropTextInput   *myui.Signal[string]
	LeftPaneWidth   *myui.Signal[float32]
	InspectorWidth  *myui.Signal[float32]

	// Track 2: Document, catalog, L2 StudioLayout, and L2 state.AsyncJob export machine.
	Catalog            []*motionCatalogEntry
	LibraryDirs        []string
	autoDiscovered     bool
	CatalogTotalCount  int
	hoverLoadedID      string
	ActiveProjectID    string
	LastOpenedID       string
	ActiveFile         string
	ActiveScript       string
	LibraryAspect      string // "All" | "16:9" | "9:16" | "4:5"
	LibrarySort        string // "recent" | "name"
	layout             StudioLayout
	FoldedNodes        map[string]bool
	SelectedNodeID     string
	selectedNodeAtomic atomic.Value // string mirror for lock-free 60Hz viewport overlay reads
	SelectedKFID       string
	NextSceneSeq       int
	NextKFSeq          int
	StatusMessage      string
	ActivityLogs       []motionActivityEntry
	ux                 *videoUXState

	exportJob     state.AsyncJob
	ExportJobSig  *myui.Signal[state.AsyncJob]
	exportTasks   *kitcore.TaskGroup
	exportCancel  context.CancelFunc
	exportWG      sync.WaitGroup
	headlessReady chan struct{}

	audioPrewarmGen uint64
	motionWatcher   *motion.Watcher

	hoverThumbMu       sync.Mutex
	hoverThumbCache    map[string]*myui.Bitmap
	hoverThumbInFlight map[string]bool
	posterSem          chan struct{}

	// Track 3: Isolated 60Hz transport & viewport clock.
	transport TransportClock
}

// New constructs a Video Studio & Gallery page with zero synchronous disk I/O at boot.
func New() *Page {
	var catalog []*motionCatalogEntry
	if strings.TrimSpace(os.Getenv("VIBEVALLEY_FILM_DIRS")) != "" {
		catalog = DiscoverMotionProjects()
	}
	pg := &Page{
		rev:               myui.NewSignal(uint64(0)),
		catalogRev:        myui.NewSignal(uint64(0)),
		chromeRev:         myui.NewSignal(uint64(0)),
		docRev:            myui.NewSignal(uint64(0)),
		inspectorRev:      myui.NewSignal(uint64(0)),
		timelineRev:       myui.NewSignal(uint64(0)),
		ExportMenuOpen:    myui.NewSignal(false),
		NewDialogOpen:     myui.NewSignal(false),
		OpenFolderOpen:    myui.NewSignal(false),
		ExportJobSig:      myui.NewSignal(state.AsyncJob{}),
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
		layout:            defaultStudioLayout(),
		FoldedNodes:       make(map[string]bool),
		LibraryAspect:     "All",
		LibrarySort:       "recent",
		NextSceneSeq:      1,
		NextKFSeq:         4,
		ActivityLogs: []motionActivityEntry{
			{Level: "info", Message: "Motion IR v1 runtime initialized (mygo GPU + audio)", AtSecs: 0.0},
		},
		transport: defaultTransportClock(),
	}
	pg.selectedNodeAtomic.Store("")
	return pg
}

func (st *Page) setSelectedNodeLocked(id string) {
	st.SelectedNodeID = id
	st.selectedNodeAtomic.Store(id)
}

func (st *Page) selectedNodeFast() string {
	if v := st.selectedNodeAtomic.Load(); v != nil {
		if id, ok := v.(string); ok {
			return id
		}
	}
	return ""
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
	st.transport.mu.Lock()
	st.transport.closeAudioLocked()
	st.transport.setPlayingLocked(false)
	st.transport.mu.Unlock()

	st.mu.Lock()
	st.closeMotionWatcherLocked()
	st.cancelExportLocked()
	tg := st.exportTasks
	st.exportTasks = nil
	var loaded []*motion.Project
	for _, entry := range st.Catalog {
		if entry == nil {
			continue
		}
		entry.loadMu.Lock()
		if entry.Motion != nil {
			loaded = append(loaded, entry.Motion)
			entry.Motion = nil
		}
		entry.loadMu.Unlock()
		if tm := entry.takeThumbMotion(); tm != nil {
			loaded = append(loaded, tm)
		}
	}
	st.mu.Unlock()
	if tg != nil {
		_ = tg.Shutdown(time.Second)
	}
	for _, mp := range loaded {
		mp.Close()
	}
}

// CancelExport cancels any in-flight video export job.
func (st *Page) CancelExport(s *shell.Shell) {
	if st == nil {
		return
	}
	st.mu.Lock()
	st.cancelExportLocked()
	job := st.exportJob
	st.mu.Unlock()
	st.publishExportJobOnUI(job)
	st.bumpDomains(s, VideoDomainChrome)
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

func (st *Page) wakeDomainsFromBackground(s *shell.Shell, mask VideoDomainMask) {
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		s.Host.Update(func() {
			st.bumpDomains(s, mask)
		})
	}
}

func (st *Page) wakeFromBackground(s *shell.Shell) {
	st.wakeDomainsFromBackground(s, VideoDomainAll)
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
	st.exportJob.Cancel()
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
	st.ensureSignals()
	liveWindow := s != nil && s.Host != nil && s.Host.MainWindow() != nil
	entry.loadMu.Lock()
	alreadyLoaded := entry.Motion != nil
	entry.loadMu.Unlock()
	if !liveWindow || alreadyLoaded || entry.Root == "" {
		entry.ensureMotionLoaded()
		ensureProjectFilesPopulated(entry)
	}

	if startSecs < 0 || math.IsNaN(startSecs) {
		startSecs = entry.PosterTime
	}
	if entry.DurationSecs > 0 && startSecs > entry.DurationSecs {
		startSecs = entry.DurationSecs
	}

	var staleThumbs []*motion.Project
	st.mu.Lock()
	for _, other := range st.Catalog {
		if other != nil && other.ID != entry.ID {
			if tm := other.takeThumbMotion(); tm != nil {
				staleThumbs = append(staleThumbs, tm)
			}
		}
	}
	st.closeMotionWatcherLocked()
	st.ActiveProjectID = entry.ID
	st.LastOpenedID = entry.ID
	st.ActiveFile = "project.tsx"
	if entry.EntryFile != "" {
		st.ActiveFile = entry.EntryFile
	}
	if mp := entry.motionProject(); mp != nil && mp.EntryFile != "" {
		st.ActiveFile = mp.EntryFile
	}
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
	st.StatusMessage = ""
	st.setSelectedNodeLocked("")
	st.mu.Unlock()

	st.transport.mu.Lock()
	st.transport.resetForProjectLocked(startSecs)
	if !liveWindow {
		st.transport.prewarmAudioLocked(entry, startSecs)
	}
	st.transport.mu.Unlock()

	if st.ExportMenuOpen.Peek() {
		st.ExportMenuOpen.Set(false)
	}

	for _, tm := range staleThumbs {
		tm.Close()
	}
	if liveWindow {
		st.finishProjectOpenAsync(s, entry, startSecs)
	}
	st.bump(s)
	st.RepaintPlayhead()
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
		st.layout.OpenTab("code")
	}
	st.mu.Unlock()
	st.bumpDomains(s, VideoDomainDoc|VideoDomainInspector|VideoDomainChrome)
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
	st.layout.OpenTab("code")
	st.StatusMessage = fmt.Sprintf("%s: %s", locales.VideoCreatedSceneScript(), relPath)
	st.mu.Unlock()
	st.bumpDomains(s, VideoDomainDoc|VideoDomainInspector|VideoDomainChrome)
}

func (st *Page) reloadProjectFiles(s *shell.Shell, proj *motionCatalogEntry) {
	scanned := scanMotionProjectAssetFiles(proj.Root)
	st.mu.Lock()
	if len(scanned) > 0 {
		proj.Files = scanned
	}
	st.StatusMessage = fmt.Sprintf("%s (%d %s)", locales.VideoReloadedProjectFiles(), len(proj.Files), locales.VideoFiles())
	st.mu.Unlock()
	st.bumpDomains(s, VideoDomainDoc|VideoDomainChrome)
}

// timelineStateLocked binds the pure L2 TimelineState reducer directly to active project keyframes.
func (st *Page) timelineStateLocked(proj *motionCatalogEntry, curTime float64) TimelineState {
	return TimelineState{
		CurrentTime:  curTime,
		DurationSecs: proj.DurationSecs,
		FPS:          proj.FPS,
		SelectedKFID: st.SelectedKFID,
		NextKFSeq:    st.NextKFSeq,
		Scenes:       proj.Scenes,
		AudioTracks:  proj.AudioTracks,
		Keyframes:    proj.Keyframes,
	}
}

func (st *Page) applyTimelineStateLocked(proj *motionCatalogEntry, tl TimelineState) {
	proj.Keyframes = tl.Keyframes
	st.SelectedKFID = tl.SelectedKFID
	st.NextKFSeq = tl.NextKFSeq
}

func (st *Page) addKeyframeAtCurrentTime(s *shell.Shell, proj *motionCatalogEntry) {
	curTime, _, _ := st.LivePlayhead()
	st.mu.Lock()
	tl := st.timelineStateLocked(proj, curTime)
	tl.AddKeyframe("camera.zoom", 1.0)
	st.applyTimelineStateLocked(proj, tl)
	st.mu.Unlock()
	st.bumpDomains(s, VideoDomainTimeline)
	st.RepaintPlayhead()
}

func (st *Page) nudgeSelectedKeyframe(s *shell.Shell, proj *motionCatalogEntry, delta float64) {
	curTime, _, _ := st.LivePlayhead()
	st.mu.Lock()
	tl := st.timelineStateLocked(proj, curTime)
	tl.NudgeSelectedKeyframe(delta)
	st.applyTimelineStateLocked(proj, tl)
	st.mu.Unlock()
	st.bumpDomains(s, VideoDomainTimeline)
	st.RepaintPlayhead()
}

func (st *Page) createAndOpenProject(s *shell.Shell, name string) {
	st.ensureSignals()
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
	st.Catalog = append([]*motionCatalogEntry{entry}, st.Catalog...)
	st.CatalogTotalCount = len(st.Catalog)
	st.ActiveProjectID = entry.ID
	st.ActiveFile = "project.tsx"
	st.ActiveScript = entry.Script
	st.StatusMessage = fmt.Sprintf("%s: %s", locales.VideoCreatedMotionProject(), name)
	st.mu.Unlock()

	st.transport.mu.Lock()
	st.transport.resetForProjectLocked(entry.PosterTime)
	st.transport.mu.Unlock()

	st.NewDialogOpen.Set(false)
	st.NewProjectInput.Set("")
	st.bump(s)
}

func (st *Page) openFolderProject(s *shell.Shell, dir string) {
	st.ensureSignals()
	dir = expandHomeDir(dir)
	if projects := DiscoverMotionProjects(dir); len(projects) > 0 {
		first := projects[0]
		st.mu.Lock()
		st.LibraryDirs = append(st.LibraryDirs, dir)
		st.Catalog = append(projects, st.Catalog...)
		st.CatalogTotalCount = len(st.Catalog)
		st.ActiveProjectID = first.ID
		st.ActiveFile = "project.tsx"
		if mp := first.motionProject(); mp != nil && mp.EntryFile != "" {
			st.ActiveFile = mp.EntryFile
		}
		st.ActiveScript = first.Script
		st.StatusMessage = fmt.Sprintf("%s: %s", locales.VideoLoadedFolder(), dir)
		st.mu.Unlock()

		st.transport.mu.Lock()
		st.transport.resetForProjectLocked(first.PosterTime)
		st.transport.mu.Unlock()

		st.OpenFolderOpen.Set(false)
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
	st.Catalog = append([]*motionCatalogEntry{entry}, st.Catalog...)
	st.CatalogTotalCount = len(st.Catalog)
	st.ActiveProjectID = entry.ID
	if len(entry.Files) > 0 {
		st.ActiveFile = entry.Files[0].Path
	}
	st.ActiveScript = entry.Script
	st.StatusMessage = fmt.Sprintf("%s: %s", locales.VideoLoadedFolder(), dir)
	st.mu.Unlock()

	st.transport.mu.Lock()
	st.transport.resetForProjectLocked(entry.PosterTime)
	st.transport.mu.Unlock()

	st.OpenFolderOpen.Set(false)
	st.OpenFolderInput.Set("")
	st.bump(s)
}
