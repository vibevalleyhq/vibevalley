package views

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
	"slices"
	"strings"
	"sync"
	"time"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/dolly"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/kit/vfs"
)

func init() {
	RegisterVideoView(renderVideoView)
}

// VideoMP4ExportFunc is an optional pluggable MP4 exporter hook (e.g. wired to platform.ExportVideo).
type VideoMP4ExportFunc func(ctx context.Context, projectName string, spec *dolly.DollySceneSpec, fps int, outPath string) (string, error)

var (
	videoMP4ExporterMu sync.RWMutex
	videoMP4Exporter   VideoMP4ExportFunc
)

// RegisterVideoMP4Exporter registers a native MP4 exporter callback invoked by Dolly Studio.
func RegisterVideoMP4Exporter(fn VideoMP4ExportFunc) {
	videoMP4ExporterMu.Lock()
	videoMP4Exporter = fn
	videoMP4ExporterMu.Unlock()
}

// VideoStudioSnapshot captures read-only Dolly Studio / Gallery state for verification and telemetry.
type VideoStudioSnapshot struct {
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

// SnapshotVideoStudio returns a thread-safe snapshot of the current `/video` state for w.
func SnapshotVideoStudio(w *Workbench) VideoStudioSnapshot {
	st := videoStateFor(w)
	st.mu.Lock()
	defer st.mu.Unlock()
	snap := VideoStudioSnapshot{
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

type dollySceneTrackItem struct {
	ID           string
	Label        string
	File         string
	StartSecs    float64
	DurationSecs float64
}

type dollyAudioTrackItem struct {
	ID    string
	Label string
	Gain  float64
}

type dollyKeyframeItem struct {
	ID       string
	Track    string // "camera.zoom" | "camera.x" | "scene.opacity"
	TimeSecs float64
	Value    float64
}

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

type videoViewState struct {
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
	TimelineZoom      float64 // 0.5 .. 4.0
	SelectedKFID      string
	ZoomMode          string // "fit" | "fill" | "50%" | "100%" | "200%"
	ShowBoxes         bool
	ShowSafe          bool
	ExportMenuOpen    bool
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
}

var videoStateMu sync.Mutex

func videoStateFor(w *Workbench) *videoViewState {
	videoStateMu.Lock()
	defer videoStateMu.Unlock()
	if w != nil && w.videoState != nil {
		return w.videoState
	}
	catalog := defaultDollyCatalog()
	st := &videoViewState{
		rev:               myui.NewSignal(uint64(0)),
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
	if w != nil {
		w.videoState = st
	}
	return st
}

func (st *videoViewState) bump(s *shell.Shell) {
	if st.rev != nil {
		st.rev.Set(st.rev.Get() + 1)
	}
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

func (st *videoViewState) wakeFromBackground(s *shell.Shell) {
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		s.Host.Update(func() {
			st.bump(s)
		})
	}
}

func (st *videoViewState) ensureExportTasksLocked() *kitcore.TaskGroup {
	if st.exportTasks == nil {
		st.exportTasks = kitcore.NewTaskGroup(context.Background())
	}
	return st.exportTasks
}

func (st *videoViewState) cancelExportLocked() {
	if st.exportCancel != nil {
		st.exportCancel()
		st.exportCancel = nil
	}
	st.ExportRunning = false
	st.ExportProgress = 0
}

// CancelVideoExport cancels any in-flight video export job.
func CancelVideoExport(w *Workbench, s *shell.Shell) {
	st := videoStateFor(w)
	st.mu.Lock()
	st.cancelExportLocked()
	st.mu.Unlock()
	st.bump(s)
}

// WaitVideoExport blocks until any in-flight video export goroutines finish (for tests).
func WaitVideoExport(w *Workbench) {
	st := videoStateFor(w)
	st.exportWG.Wait()
}

func (st *videoViewState) activeProjectLocked() *dollyCatalogEntry {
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

func renderVideoView(w *Workbench, s *shell.Shell) {
	p := s.Env.Palette
	st := videoStateFor(w)
	winCtx := myui.Current()
	myui.Dynamic(func() {
		_ = st.rev.Get()
		if s != nil && s.Rev != nil {
			_ = s.Rev.Get()
		}

		st.mu.Lock()
		activeProj := st.activeProjectLocked()
		catalog := make([]*dollyCatalogEntry, len(st.Catalog))
		copy(catalog, st.Catalog)
		totalCount := max(st.CatalogTotalCount, len(st.Catalog))
		visibleLimit := st.VisibleLimit
		newDialogOpen := st.NewDialogOpen
		openFolderOpen := st.OpenFolderOpen
		statusMsg := st.StatusMessage
		st.mu.Unlock()

		myui.Column().
			Label("video-view").
			Style(
				style.Grow(1),
				style.Width(style.Percent(100)),
				style.Height(style.Percent(100)),
				style.Background(p.Page),
				style.Overflow(style.Clip),
			).
			Children(func() {
				if activeProj == nil {
					renderVideoGalleryTopBar(p, s, st, totalCount, newDialogOpen, openFolderOpen)
					if newDialogOpen {
						renderVideoNewProjectBar(p, s, st)
					}
					if openFolderOpen {
						renderVideoOpenFolderBar(p, s, st)
					}
					if statusMsg != "" {
						components.NoticeStrip("info", statusMsg, locales.CommonDismiss(), components.TagToneOk, func() {
							st.mu.Lock()
							st.StatusMessage = ""
							st.mu.Unlock()
							st.bump(s)
						}, p)
					}
					renderDollyGalleryGrid(p, s, st, catalog, visibleLimit)
				} else {
					renderDollyStudioView(p, s, st, activeProj, winCtx)
				}
			})
	})
}

func renderVideoGalleryTopBar(
	p components.Palette,
	s *shell.Shell,
	st *videoViewState,
	totalCount int,
	newDialogOpen bool,
	openFolderOpen bool,
) {
	components.Toolbar(p, func() {
		components.Icon("video", 15, p.Accent)
		myui.Text(locales.VideoDollyProjects()).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(14),
			style.FontWeight(500),
			style.TextColor(p.Ink),
			style.SingleLine(true),
		)
		if totalCount > 0 {
			countPill(totalCount, p)
		}
	}, func() {
		// Quiet search field matching video-light.png (w-48 = 192px)
		myui.Row().
			Style(
				style.Width(196),
				style.Height(28),
				style.PaddingX(8),
				style.Gap(6),
				style.Align(style.Center),
				style.Radius(6),
				style.Background(style.Transparent),
				style.Hover(style.Background(p.Hover)),
			).
			Children(func() {
				components.Icon("search", 13.5, p.Faint)
				inp := myui.TextInputBase(st.GallerySearch)
				inp.Placeholder(locales.VideoSearchProjects())
				inp.Label("video-gallery-search").Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Height(24),
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.FontWeight(400),
					style.TextColor(p.Ink),
					style.Background(style.Transparent),
				)
			})

		components.IconButton("refresh", locales.VideoRefreshCatalog(), false, p).
			Label("video-gallery-refresh").
			OnClick(func() {
				st.mu.Lock()
				st.StatusMessage = fmt.Sprintf("%s (%d)", locales.VideoRefreshedDollyCatalog(), len(st.Catalog))
				st.mu.Unlock()
				st.bump(s)
			})

		components.IconButton("folder", locales.VideoOpenFolder(), openFolderOpen, p).
			Label("video-gallery-open-folder").
			OnClick(func() {
				if s.Host != nil && s.Host.MainWindow() != nil {
					if picked, err := platform.PickFolder(locales.VideoSelectDollyProjectFolder()); err == nil && picked != "" {
						st.openFolderProject(s, picked)
						return
					}
				}
				st.mu.Lock()
				st.OpenFolderOpen = !st.OpenFolderOpen
				st.NewDialogOpen = false
				st.mu.Unlock()
				st.bump(s)
			})

		components.IconButton("add", locales.VideoNewDollyProject(), newDialogOpen, p).
			Label("video-gallery-new-project").
			OnClick(func() {
				st.mu.Lock()
				st.NewDialogOpen = !st.NewDialogOpen
				st.OpenFolderOpen = false
				st.mu.Unlock()
				st.bump(s)
			})
	})
}

func renderVideoNewProjectBar(p components.Palette, s *shell.Shell, st *videoViewState) {
	myui.Row().
		Label("video-new-project-bar").
		Style(
			style.NoShrink(true),
			style.Padding(10, 24, 10, 24),
			style.Gap(8),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			components.Icon("video", 14, p.Accent)
			myui.Text(locales.VideoNewDollyProject()).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12.5),
				style.FontWeight(500),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			components.TextField(st.NewProjectInput, locales.VideoProjectNameEG(), p).
				Label("video-new-project-input").
				Style(style.Width(280))
			components.ActionButton(locales.VideoCreateOpen(), components.ButtonPrimary, p).
				Label("video-create-confirm").
				OnClick(func() {
					name := strings.TrimSpace(st.NewProjectInput.Get())
					if name == "" {
						name = fmt.Sprintf("P%03d-custom-reel", len(st.Catalog)+12)
					}
					st.createAndOpenProject(s, name)
				})
			components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).
				OnClick(func() {
					st.mu.Lock()
					st.NewDialogOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
		})
}

func renderVideoOpenFolderBar(p components.Palette, s *shell.Shell, st *videoViewState) {
	myui.Row().
		Label("video-open-folder-bar").
		Style(
			style.NoShrink(true),
			style.Padding(10, 24, 10, 24),
			style.Gap(8),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			components.Icon("folder", 14, p.Muted)
			myui.Text(locales.VideoOpenLocalDollyFolder()).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12.5),
				style.FontWeight(500),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			components.TextField(st.OpenFolderInput, locales.VideoPathToDollyProject(), p).
				Label("video-open-folder-input").
				Style(style.Width(300))
			components.ActionButton(locales.VideoScanOpen(), components.ButtonPrimary, p).
				Label("video-open-folder-confirm").
				OnClick(func() {
					dir := strings.TrimSpace(st.OpenFolderInput.Get())
					if dir == "" {
						return
					}
					st.openFolderProject(s, dir)
				})
			components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).
				OnClick(func() {
					st.mu.Lock()
					st.OpenFolderOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
		})
}

func renderDollyGalleryGrid(
	p components.Palette,
	s *shell.Shell,
	st *videoViewState,
	catalog []*dollyCatalogEntry,
	visibleLimit int,
) {
	myui.Dynamic(func() {
		query := strings.TrimSpace(strings.ToLower(st.GallerySearch.Get()))
		filtered := make([]*dollyCatalogEntry, 0, len(catalog))
		for _, item := range catalog {
			if query != "" {
				hay := strings.ToLower(item.Name + " " + item.Blurb + " " + item.ID)
				if !strings.Contains(hay, query) {
					continue
				}
			}
			filtered = append(filtered, item)
		}

		if len(filtered) == 0 {
			myui.Column().
				Label("video-empty-state").
				Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(32)).
				Children(func() {
					myui.Box().Style(style.Width(420)).Children(func() {
						components.EmptyCard(
							locales.VideoNoMatchingDollyProjects(),
							locales.VideoClearYourSearchFilter(),
							locales.VideoNewProject(),
							"",
							func() {
								st.mu.Lock()
								st.NewDialogOpen = true
								st.mu.Unlock()
								st.bump(s)
							},
							p,
						)
					})
				})
			return
		}

		if visibleLimit <= 0 {
			visibleLimit = 12
		}
		visible := filtered
		remaining := 0
		if len(filtered) > visibleLimit {
			visible = filtered[:visibleLimit]
			remaining = len(filtered) - visibleLimit
		}

		components.ScrollContainer(p, func() {
			myui.Column().
				Label("video-gallery-grid").
				Style(
					style.Width(style.Percent(100)),
					style.Padding(24),
					style.Gap(16),
				).
				Children(func() {
					const cols = 4
					for rowStart := 0; rowStart < len(visible); rowStart += cols {
						rowEnd := min(rowStart+cols, len(visible))
						myui.Row().
							Style(style.Width(style.Percent(100)), style.Gap(16), style.Align(style.Start)).
							Children(func() {
								for i := rowStart; i < rowEnd; i++ {
									renderDollyProjectCard(p, s, st, visible[i])
								}
							})
					}

					if remaining > 0 {
						myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.Center), style.PaddingTop(4)).Children(func() {
							components.ActionButton(
								fmt.Sprintf("%s (%d)", locales.VideoLoadMoreProjects(), remaining),
								components.ButtonSecondary,
								p,
							).Label("video-gallery-load-more").OnClick(func() {
								st.mu.Lock()
								st.VisibleLimit += 12
								st.mu.Unlock()
								st.bump(s)
							})
						})
					}
				})
		}).Style(style.Grow(1), style.MinHeight(0))
	})
}

func renderDollyProjectCard(p components.Palette, s *shell.Shell, st *videoViewState, entry *dollyCatalogEntry) {
	item := entry
	cardAttrs := []style.Attr{
		style.Width(288),
		style.NoShrink(true),
		style.Radius(12),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Overflow(style.Clip),
		style.Cursor(style.CursorPointer),
		style.Hover(style.BorderColor(p.LineStrong)),
	}
	if !p.Dark {
		cardAttrs = append(cardAttrs, style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Color: p.Raise}))
	}

	myui.Column().
		Label("video-card-" + item.Name).
		Style(cardAttrs...).
		OnClick(func() {
			st.openProject(s, item)
		}).
		Children(func() {
			myui.Box().
				Label("video-poster-"+item.Name).
				Style(
					style.Width(style.Percent(100)),
					style.Height(160),
					style.Background(p.Side),
					style.Overflow(style.Clip),
				).
				Draw(func(painter *myui.Painter, r myui.Rect) {
					dolly.PaintFrame(painter, r, item.Spec, item.PosterTime, p.Dark)
				}).
				Children(func() {
					myui.Box().
						Style(
							style.Position(style.Absolute),
							style.Right(8),
							style.Bottom(8),
							style.PaddingX(6),
							style.PaddingY(2),
							style.Radius(5),
							style.Background(p.Ink.Alpha(0.76)),
						).
						Children(func() {
							myui.Text(formatDollyDuration(item.DurationSecs)).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(p.OnAccent),
								style.SingleLine(true),
							)
						})
				})

			myui.Column().
				Style(
					style.Width(style.Percent(100)),
					style.Padding(12),
					style.Gap(4),
					style.Background(p.Elevated),
				).
				Children(func() {
					myui.Text(item.Name).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13.5),
						style.FontWeight(500),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					myui.Box().Style(style.Height(34), style.Overflow(style.Clip)).Children(func() {
						myui.Text(item.Blurb).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Muted),
						)
					})
					myui.Textf("%d×%d · %dfps", item.Width, item.Height, item.FPS).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(400),
						style.TextColor(p.Faint),
						style.PaddingTop(2),
						style.SingleLine(true),
					)
				})
		})
}

func renderDollyStudioView(p components.Palette, s *shell.Shell, st *videoViewState, proj *dollyCatalogEntry, winCtx *myui.Context) {
	st.mu.Lock()
	activeFile := st.ActiveFile
	if activeFile == "" {
		activeFile = "scenes/main.js"
	}
	activeScript := st.ActiveScript
	if activeScript == "" {
		activeScript = proj.Script
	}
	leftPaneOpen := st.LeftPaneOpen
	playing := st.Playing
	looping := st.Looping
	rate := st.PlaybackRate
	currentTime := st.CurrentTime
	tlZoom := st.TimelineZoom
	selectedKFID := st.SelectedKFID
	zoomMode := st.ZoomMode
	showBoxes := st.ShowBoxes
	showSafe := st.ShowSafe
	exportMenuOpen := st.ExportMenuOpen
	exportRunning := st.ExportRunning
	exportKind := st.ExportKind
	exportProgress := st.ExportProgress
	inspectorOpen := st.InspectorOpen
	inspectorTab := st.InspectorTab
	selectedNodeID := st.SelectedNodeID
	statusMsg := st.StatusMessage
	exportDigest := st.ExportDigest
	exportBytes := st.ExportBytes
	logs := make([]dollyActivityEntry, len(st.ActivityLogs))
	copy(logs, st.ActivityLogs)
	st.mu.Unlock()

	// Top 44px Studio Toolbar matching VideoTopBar.tsx
	components.Toolbar(p, func() {
		components.ActionButtonWithIcon("back", locales.VideoProjects(), components.ButtonGhost, p).
			Label("video-back-gallery").
			Style(style.Height(28), style.PaddingX(8)).
			OnClick(func() {
				st.mu.Lock()
				st.ActiveProjectID = ""
				st.Playing = false
				st.ExportMenuOpen = false
				st.mu.Unlock()
				st.bump(s)
			})
		components.IconToggleButton("sidebar", 14, locales.VideoProjectFiles(), leftPaneOpen, p).
			Label("video-toggle-left-pane").
			OnClick(func() {
				st.mu.Lock()
				st.LeftPaneOpen = !st.LeftPaneOpen
				st.mu.Unlock()
				st.bump(s)
			})
		myui.Box().Style(style.Width(1), style.Height(14), style.Background(p.Line), style.NoShrink(true))
		myui.Text(proj.Name).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(14),
			style.FontWeight(500),
			style.TextColor(p.Ink),
			style.SingleLine(true),
		)
		components.PillBadge(activeFile, p)
		myui.Textf("%d×%d · %dfps", proj.Width, proj.Height, proj.FPS).Style(
			style.Font(components.DefaultTypography.Mono),
			style.FontSize(11),
			style.TextColor(p.Faint),
			style.SingleLine(true),
		)
	}, func() {
		components.ActionButtonWithIcon("wbFit", strings.ToUpper(zoomMode), components.ButtonSecondary, p).
			Label("video-zoom-cycle").
			Style(style.Height(26), style.PaddingX(8)).
			OnClick(func() {
				modes := []string{"fit", "fill", "50%", "100%", "200%"}
				next := "fit"
				for i, m := range modes {
					if m == zoomMode {
						next = modes[(i+1)%len(modes)]
						break
					}
				}
				st.mu.Lock()
				st.ZoomMode = next
				st.mu.Unlock()
				st.bump(s)
			})

		components.IconToggleButton("wbRect", 14, locales.VideoShowBoxes(), showBoxes, p).
			Label("video-toggle-boxes").
			OnClick(func() {
				st.mu.Lock()
				st.ShowBoxes = !st.ShowBoxes
				st.mu.Unlock()
				st.bump(s)
			})

		components.IconToggleButton("wbFrame", 14, locales.VideoSafeArea(), showSafe, p).
			Label("video-toggle-safe").
			OnClick(func() {
				st.mu.Lock()
				st.ShowSafe = !st.ShowSafe
				st.mu.Unlock()
				st.bump(s)
			})

		myui.Box().Style(style.Width(1), style.Height(14), style.Background(p.Line), style.NoShrink(true))

		components.ActionButtonWithIcon("download", locales.VideoExport(), components.ButtonPrimary, p).
			Label("video-export-menu-btn").
			Style(style.Height(28)).
			OnClick(func() {
				st.mu.Lock()
				st.ExportMenuOpen = !st.ExportMenuOpen
				st.mu.Unlock()
				st.bump(s)
			})

		components.IconToggleButton("sidebarRight", 14, locales.VideoToggleInspector(), inspectorOpen, p).
			Label("video-toggle-inspector").
			OnClick(func() {
				st.mu.Lock()
				st.InspectorOpen = !st.InspectorOpen
				st.mu.Unlock()
				st.bump(s)
			})
	})

	// Export Dropdown Bar (SVG / PNG / MP4)
	if exportMenuOpen {
		myui.Row().
			Label("video-export-menu").
			Style(
				style.NoShrink(true),
				style.Padding(8, 16, 8, 16),
				style.Gap(8),
				style.Align(style.Center),
				style.Justify(style.End),
				style.Background(p.Side),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
			).
			Children(func() {
				myui.Text(locales.VideoExportTarget()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Muted),
				)
				components.ActionButtonWithIcon("media", locales.VideoExportFrameSvg(), components.ButtonSecondary, p).
					Label("video-export-svg").
					Style(style.Height(26)).
					OnClick(func() {
						st.exportPosterFrame(s, proj, p.Dark)
					})
				components.ActionButtonWithIcon("image", locales.VideoExportFramePng(), components.ButtonSecondary, p).
					Label("video-export-png").
					Style(style.Height(26)).
					OnClick(func() {
						st.exportFramePNG(s, proj, p.Dark)
					})
				components.ActionButtonWithIcon("video", locales.VideoExportMp4Video(), components.ButtonPrimary, p).
					Label("video-export-mp4").
					Style(style.Height(26)).
					OnClick(func() {
						st.exportVideoMP4(s, proj, p.Dark)
					})
			})
	}

	if exportRunning {
		pct := int(math.Round(exportProgress * 100))
		progressLabel := fmt.Sprintf("%s (%s %d%%)", locales.VideoExportTarget(), strings.ToUpper(exportKind), pct)
		components.NoticeStrip("video", progressLabel, locales.CommonCancel(), components.TagToneOk, func() {
			st.mu.Lock()
			st.cancelExportLocked()
			st.mu.Unlock()
			st.bump(s)
		}, p)
	}
	if statusMsg != "" {
		components.NoticeStrip("check", statusMsg, locales.CommonDismiss(), components.TagToneOk, func() {
			st.mu.Lock()
			st.StatusMessage = ""
			st.mu.Unlock()
			st.bump(s)
		}, p)
	}

	// 3-Pane Studio Body: Collapsible Left Asset/File Tree | Stage + Multi-Track Timeline | Collapsible Right Inspector/Script/Activity
	// Auto-collapse secondary inspector pane on compact windows (<1100px) so the stage never clips (VV-075).
	compactWin := false
	if winW := windowWidthOf(winCtx); winW > 0 && winW < 1100 {
		compactWin = true
	}
	if compactWin {
		inspectorOpen = false
	}
	myui.Row().
		Label("video-studio-body").
		Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Overflow(style.Clip)).
		Children(func() {
			if leftPaneOpen {
				renderVideoLeftPane(p, s, st, proj, activeFile)
			}

			// Center: Live DollyHost Stage + Multi-Track Timeline
			myui.Column().
				Label("video-stage-column").
				Style(style.Grow(1), style.MinWidth(0), style.Height(style.Percent(100)), style.Background(p.Side)).
				Children(func() {
					myui.Column().
						Style(
							style.Grow(1),
							style.MinHeight(0),
							style.Width(style.Percent(100)),
							style.Padding(16),
							style.Align(style.Center),
							style.Justify(style.Center),
						).
						Children(func() {
							stageW := float32(640)
							stageH := float32(360)
							switch zoomMode {
							case "50%":
								stageW, stageH = 440, 248
							case "100%":
								stageW, stageH = 720, 405
							case "200%":
								stageW, stageH = 780, 438
							}
							myui.Box().
								Label("video-dolly-stage-frame").
								Style(
									style.Width(stageW),
									style.Height(stageH),
									style.Radius(10),
									style.BorderWidth(1),
									style.BorderColor(p.LineStrong),
									style.Overflow(style.Clip),
									style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 16, Color: p.Float}),
								).
								Children(func() {
									surfaces.DollyHost(p, playing, func(painter *myui.Painter, viewport myui.Rect, _ surfaces.CameraState) {
										tEval := currentTime
										if playing {
											st.mu.Lock()
											step := (1.0 / 60.0) * st.PlaybackRate
											next := st.CurrentTime + step
											if next >= proj.DurationSecs {
												if st.Looping {
													next = 0
												} else {
													next = proj.DurationSecs
													st.Playing = false
												}
											}
											st.CurrentTime = next
											tEval = next
											st.mu.Unlock()
										}
										dolly.PaintFrame(painter, viewport, proj.Spec, tEval, p.Dark)

										if showBoxes {
											inset := myui.Rect{X: viewport.X + 12, Y: viewport.Y + 12, W: viewport.W - 24, H: viewport.H - 24}
											painter.Border(inset, p.Accent.Alpha(0.65), 1.0, 4)
										}
										if showSafe {
											ax := viewport.W * 0.05
											ay := viewport.H * 0.05
											actionRect := myui.Rect{X: viewport.X + ax, Y: viewport.Y + ay, W: viewport.W - 2*ax, H: viewport.H - 2*ay}
											painter.Border(actionRect, p.Wheat.Alpha(0.7), 1.0, 0)
											tx := viewport.W * 0.10
											ty := viewport.H * 0.10
											titleRect := myui.Rect{X: viewport.X + tx, Y: viewport.Y + ty, W: viewport.W - 2*tx, H: viewport.H - 2*ty}
											painter.Border(titleRect, p.Water.Alpha(0.65), 1.0, 0)
										}
									})
								})
						})

					renderDollyTimelineBar(p, s, st, proj, currentTime, playing, looping, rate, tlZoom, selectedKFID)
				})

			if inspectorOpen {
				renderDollyInspectorPanel(p, s, st, proj, inspectorTab, selectedNodeID, activeFile, activeScript, exportDigest, exportBytes, logs)
			}
		})
}

func renderVideoLeftPane(p components.Palette, s *shell.Shell, st *videoViewState, proj *dollyCatalogEntry, activeFile string) {
	myui.Dynamic(func() {
		query := strings.TrimSpace(strings.ToLower(st.FileFilter.Get()))
		st.mu.Lock()
		files := append([]dollyProjectAssetFile(nil), proj.Files...)
		st.mu.Unlock()

		var scenes, manifests, audios, assets []dollyProjectAssetFile
		for _, f := range files {
			if query != "" && !strings.Contains(strings.ToLower(f.Path+" "+f.Name), query) {
				continue
			}
			switch f.Kind {
			case "Script", "Spec":
				scenes = append(scenes, f)
			case "Manifest":
				manifests = append(manifests, f)
			case "Audio":
				audios = append(audios, f)
			default:
				assets = append(assets, f)
			}
		}

		myui.Column().
			Label("video-left-pane").
			Style(
				style.Width(232),
				style.NoShrink(true),
				style.Height(style.Percent(100)),
				style.Background(p.Side),
				style.BorderWidth(0, 1, 0, 0),
				style.BorderColor(p.Line),
			).
			Children(func() {
				// Filter + New Scene + Reload Project
				myui.Row().
					Style(
						style.NoShrink(true),
						style.Padding(8),
						style.Gap(4),
						style.Align(style.Center),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
					).
					Children(func() {
						inp := myui.TextInputBase(st.FileFilter)
						inp.Placeholder(locales.VideoFilterFiles())
						inp.Label("video-file-filter").Style(
							style.Grow(1),
							style.MinWidth(0),
							style.Height(26),
							style.PaddingX(8),
							style.Radius(6),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Ink),
						)
						components.IconToggleButton("add", 13.5, locales.VideoNewScene(), false, p).
							Label("video-new-scene-btn").
							OnClick(func() {
								st.addNewSceneFile(s, proj)
							})
						components.IconToggleButton("refresh", 13, locales.VideoReloadProject(), false, p).
							Label("video-reload-project").
							OnClick(func() {
								st.reloadProjectFiles(s, proj)
							})
					})

				components.ScrollContainer(p, func() {
					myui.Column().Style(style.Padding(6, 0, 10, 0), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
						total := len(scenes) + len(manifests) + len(audios) + len(assets)
						if total == 0 {
							myui.Text(locales.VideoNoMatchingProjectFiles()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(p.Faint),
								style.Padding(12),
							)
							return
						}
						renderVideoFileSection(p, s, st, proj, locales.VideoScenes(), scenes, activeFile)
						renderVideoFileSection(p, s, st, proj, locales.VideoManifest(), manifests, activeFile)
						renderVideoFileSection(p, s, st, proj, locales.VideoAudio2(), audios, activeFile)
						renderVideoFileSection(p, s, st, proj, locales.VideoAssets(), assets, activeFile)
					})
				}).Style(style.Grow(1), style.MinHeight(0))
			})
	})
}

func renderVideoFileSection(
	p components.Palette,
	s *shell.Shell,
	st *videoViewState,
	proj *dollyCatalogEntry,
	title string,
	items []dollyProjectAssetFile,
	activeFile string,
) {
	if len(items) == 0 {
		return
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
		myui.Row().Style(style.Padding(2, 10, 2, 10), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			myui.Text(title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(10.5),
				style.FontWeight(500),
				style.TextColor(p.Faint),
			)
			myui.Textf("%d", len(items)).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(10),
				style.TextColor(p.Faint),
			)
		})
		for _, f := range items {
			file := f
			active := file.Path == activeFile
			bg := style.Transparent
			iconCol := p.Muted
			weight := style.Weight(400)
			if active {
				bg = p.Selected
				iconCol = p.Accent
				weight = style.Weight(500)
			}
			iconName := "file"
			switch file.Kind {
			case "Manifest":
				iconName = "settings"
			case "Script":
				iconName = "terminal"
			case "Spec":
				iconName = "play"
			case "Audio":
				iconName = "audio"
			case "Asset":
				iconName = "media"
			}
			myui.ButtonBase().
				Label("video-file-"+file.Path).
				Style(
					style.Direction(style.Horizontal),
					style.Margin(0, 6, 0, 6),
					style.Padding(5, 8, 5, 8),
					style.Gap(6),
					style.Align(style.Center),
					style.Radius(6),
					style.Background(bg),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					st.selectProjectFile(s, proj, file)
				}).
				Children(func() {
					components.Icon(iconName, 12.5, iconCol)
					myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() {
						myui.Text(projectsTruncateRunes(file.Path, 20)).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11.5),
							style.FontWeight(weight),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
					})
					myui.Text(formatVideoBytes(file.Bytes)).Style(
						style.NoShrink(true),
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(10),
						style.TextColor(p.Faint),
						style.SingleLine(true),
					)
				})
		}
	})
}

func renderDollyTimelineBar(
	p components.Palette,
	s *shell.Shell,
	st *videoViewState,
	proj *dollyCatalogEntry,
	currentTime float64,
	playing bool,
	looping bool,
	rate float64,
	tlZoom float64,
	selectedKFID string,
) {
	dur := math.Max(1.0, proj.DurationSecs)
	fps := max(1, proj.FPS)
	curFrame := int(math.Round(currentTime * float64(fps)))
	totalFrames := max(1, int(math.Round(dur*float64(fps))))
	progress := math.Max(0, math.Min(1, currentTime/dur))

	st.mu.Lock()
	keyframes := append([]dollyKeyframeItem(nil), proj.Keyframes...)
	st.mu.Unlock()

	var selectedKF *dollyKeyframeItem
	for i := range keyframes {
		if keyframes[i].ID == selectedKFID {
			cp := keyframes[i]
			selectedKF = &cp
			break
		}
	}

	myui.Column().
		Label("video-timeline").
		Style(
			style.NoShrink(true),
			style.Width(style.Percent(100)),
			style.Background(p.Elevated),
			style.BorderWidth(1, 0, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Transport + Frame Scrubber + Zoom Row
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.Padding(7, 12, 7, 12),
					style.Gap(8),
					style.Align(style.Center),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(2), style.NoShrink(true)).Children(func() {
						playIcon := "play"
						playLabel := locales.CommonPlay()
						if playing {
							playIcon = "stop"
							playLabel = locales.CommonPause()
						}
						components.IconButton(playIcon, playLabel, playing, p).
							Label("video-play-btn").
							OnClick(func() {
								st.mu.Lock()
								st.Playing = !st.Playing
								if st.Clock != nil {
									if st.Playing {
										st.Clock.Play()
									} else {
										st.Clock.Pause()
									}
								}
								st.mu.Unlock()
								st.bump(s)
							})
						components.IconButton("refresh", locales.VideoReplay(), false, p).
							Label("video-replay-btn").
							OnClick(func() {
								st.mu.Lock()
								st.CurrentTime = 0
								st.Playing = true
								if st.Clock != nil {
									st.Clock.SeekFrame(0)
									st.Clock.Play()
								}
								st.mu.Unlock()
								st.bump(s)
							})
						components.IconButton("previous", locales.VideoStepBack(), false, p).
							Label("video-step-back-btn").
							OnClick(func() {
								st.seekRelativeFrames(s, proj, -1)
							})
						components.IconButton("next", locales.VideoStepForward(), false, p).
							Label("video-step-fwd-btn").
							OnClick(func() {
								st.seekRelativeFrames(s, proj, 1)
							})
					})

					// Interactive Frame Scrubber Track + Timecode Ruler ticks
					var scrubWidth float32 = 300
					myui.Box().
						Label("video-scrub-bar").
						Style(
							style.Grow(1),
							style.MinWidth(80),
							style.Height(26),
							style.Cursor(style.CursorPointer),
						).
						OnPointer(func(ev myui.PointerEvent) {
							if ev.Kind == myui.PointerPress || (ev.Kind == myui.PointerMove && ev.Button == 1) {
								w := scrubWidth
								if w <= 1 {
									w = 360
								}
								frac := math.Max(0, math.Min(1, float64(ev.X)/float64(w)))
								st.seekTo(s, proj, frac*dur)
							}
						}).
						Draw(func(painter *myui.Painter, r myui.Rect) {
							scrubWidth = r.W
							// Timecode ruler ticks scaled by tlZoom
							ticks := max(6, int(10*tlZoom))
							for i := range ticks + 1 {
								tx := r.X + r.W*float32(i)/float32(ticks)
								th := float32(4)
								if i%2 == 0 {
									th = 7
								}
								painter.Line(tx, r.Y+1, tx, r.Y+1+th, 1, p.LineStrong)
							}
							trackY := r.Y + r.H*0.64
							painter.Fill(myui.Rect{X: r.X, Y: trackY, W: r.W, H: 5}, p.Hover, 2.5)
							fillW := r.W * float32(progress)
							if fillW > 0 {
								painter.Fill(myui.Rect{X: r.X, Y: trackY, W: fillW, H: 5}, p.Accent, 2.5)
							}
							// Keyframe diamonds along scrub track
							for _, kf := range keyframes {
								kfFrac := float32(math.Max(0, math.Min(1, kf.TimeSecs/dur)))
								kx := r.X + r.W*kfFrac
								ky := trackY + 2.5
								col := p.WarnInk
								if kf.ID == selectedKFID {
									col = p.Accent
								}
								var dia myui.Path
								dia.MoveTo(kx, ky-4)
								dia.LineTo(kx+4, ky)
								dia.LineTo(kx, ky+4)
								dia.LineTo(kx-4, ky)
								dia.Close()
								painter.FillPath(&dia, col)
							}
							// Playhead knob
							knobX := r.X + fillW
							knobY := trackY + 2.5
							var knob myui.Path
							knob.Circle(knobX, knobY, 5.5)
							painter.FillPath(&knob, p.Elevated)
							painter.StrokePath(&knob, 2, p.Accent)
						})

					// Timeline Zoom (- / Fit / +), Rate, Loop, Timecode & Frame Counter
					myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
						components.CompactIconButton("minus", locales.VideoZoomOut(), components.CompactToneDefault, p).
							Label("video-tl-zoom-out").
							OnClick(func() {
								st.mu.Lock()
								st.TimelineZoom = math.Max(0.5, st.TimelineZoom/1.5)
								st.mu.Unlock()
								st.bump(s)
							})
						components.ActionButton(fmt.Sprintf("%.1f×", tlZoom), components.ButtonGhost, p).
							Label("video-tl-zoom-fit").
							Style(style.Height(22), style.PaddingX(5)).
							OnClick(func() {
								st.mu.Lock()
								st.TimelineZoom = 1.0
								st.mu.Unlock()
								st.bump(s)
							})
						components.CompactIconButton("add", locales.VideoZoomIn(), components.CompactToneDefault, p).
							Label("video-tl-zoom-in").
							OnClick(func() {
								st.mu.Lock()
								st.TimelineZoom = math.Min(4.0, st.TimelineZoom*1.5)
								st.mu.Unlock()
								st.bump(s)
							})

						components.ActionButton(fmt.Sprintf("%.1gx", rate), components.ButtonSecondary, p).
							Label("video-rate-btn").
							Style(style.Height(24), style.PaddingX(7)).
							OnClick(func() {
								st.mu.Lock()
								switch st.PlaybackRate {
								case 1.0:
									st.PlaybackRate = 2.0
								case 2.0:
									st.PlaybackRate = 0.5
								default:
									st.PlaybackRate = 1.0
								}
								if st.Clock != nil {
									st.Clock.SetRate(st.PlaybackRate, time.Now())
								}
								st.mu.Unlock()
								st.bump(s)
							})
						components.IconToggleButton("retry", 13, locales.VideoLoop(), looping, p).
							Label("video-loop-btn").
							OnClick(func() {
								st.mu.Lock()
								st.Looping = !st.Looping
								if st.Clock != nil {
									st.Clock.SetLoop(st.Looping, nil)
								}
								st.mu.Unlock()
								st.bump(s)
							})
						myui.Textf("%s / %s", formatTimecode(currentTime, fps), formatTimecode(dur, fps)).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
						myui.Textf("F %04d/%d · %dfps", curFrame, totalFrames, fps).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(10.5),
							style.TextColor(p.Faint),
							style.SingleLine(true),
						)
					})
				})

			// Multi-Track Rows: Scene Track + Camera/Keyframes Track + Audio Track
			myui.Column().Style(style.Padding(7, 12, 9, 12), style.Gap(5)).Children(func() {
				// 1. Scene Track
				myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					myui.Text(locales.VideoScenes2()).Style(
						style.Width(58),
						style.NoShrink(true),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Faint),
					)
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						for _, sc := range proj.Scenes {
							cur := sc
							isActive := currentTime >= cur.StartSecs-0.01 && currentTime < cur.StartSecs+math.Max(0.1, cur.DurationSecs)
							bg := p.Page
							border := p.Line
							iconCol := p.Muted
							if isActive {
								bg = p.OkSoft
								border = p.Accent
								iconCol = p.Accent
							}
							myui.ButtonBase().
								Label("video-scene-"+cur.ID).
								Style(
									style.Direction(style.Horizontal),
									style.Padding(3, 9, 3, 7),
									style.Gap(5),
									style.Align(style.Center),
									style.Radius(6),
									style.Background(bg),
									style.BorderWidth(1),
									style.BorderColor(border),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									st.seekTo(s, proj, cur.StartSecs)
								}).
								Children(func() {
									components.Icon("play", 10.5, iconCol)
									myui.Text(cur.Label).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11.5),
										style.FontWeight(500),
										style.TextColor(p.Ink),
										style.SingleLine(true),
									)
									myui.Textf("%.1fs", cur.DurationSecs).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(10.5),
										style.TextColor(p.Muted),
										style.SingleLine(true),
									)
								})
						}
					})
				})

				// 2. Camera / Keyframe Track
				myui.Row().Style(style.Align(style.Center), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
					myui.Text(locales.VideoKeyframes()).Style(
						style.Width(58),
						style.NoShrink(true),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Faint),
					)
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(5), style.Align(style.Center), style.Wrap(true)).Children(func() {
						for _, kf := range keyframes {
							cur := kf
							isSel := cur.ID == selectedKFID
							bg := p.Page
							border := p.Line
							if isSel {
								bg = p.WarnSoft
								border = p.WarnInk
							}
							shortTrack := strings.TrimPrefix(cur.Track, "camera.")
							myui.ButtonBase().
								Label("video-kf-"+cur.ID).
								Style(
									style.Direction(style.Horizontal),
									style.Padding(2, 6, 2, 6),
									style.Gap(4),
									style.Align(style.Center),
									style.Radius(5),
									style.Background(bg),
									style.BorderWidth(1),
									style.BorderColor(border),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									st.mu.Lock()
									st.SelectedKFID = cur.ID
									st.CurrentTime = cur.TimeSecs
									st.mu.Unlock()
									st.bump(s)
								}).
								Children(func() {
									components.Icon("spark", 10, p.WarnInk)
									myui.Textf("%s %.2f @%.1fs", shortTrack, cur.Value, cur.TimeSecs).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(10.5),
										style.TextColor(p.Ink),
										style.SingleLine(true),
									)
								})
						}

						components.ActionButtonWithIcon("add", locales.VideoKeyframe(), components.ButtonSecondary, p).
							Label("video-add-keyframe").
							Style(style.Height(22), style.PaddingX(7)).
							OnClick(func() {
								st.addKeyframeAtCurrentTime(s, proj)
							})

						if selectedKF != nil {
							components.ActionButton("+0.1", components.ButtonGhost, p).
								Label("video-kf-inc").
								Style(style.Height(22), style.PaddingX(6)).
								OnClick(func() {
									st.nudgeSelectedKeyframe(s, proj, 0.1)
								})
							components.ActionButton("-0.1", components.ButtonGhost, p).
								Label("video-kf-dec").
								Style(style.Height(22), style.PaddingX(6)).
								OnClick(func() {
									st.nudgeSelectedKeyframe(s, proj, -0.1)
								})
						}
					})
				})

				// 3. Audio Track
				myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					myui.Text(locales.VideoAudio()).Style(
						style.Width(58),
						style.NoShrink(true),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Faint),
					)
					if len(proj.AudioTracks) == 0 {
						myui.Text(locales.VideoNoAudioTracks()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.TextColor(p.Faint),
						)
					} else {
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							for _, tr := range proj.AudioTracks {
								myui.Row().
									Style(
										style.Padding(3, 9, 3, 8),
										style.Gap(5),
										style.Align(style.Center),
										style.Radius(6),
										style.Background(p.Side),
										style.BorderWidth(1),
										style.BorderColor(p.Line),
									).
									Children(func() {
										components.Icon("audio", 11, p.Muted)
										myui.Text(tr.Label).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(11.5),
											style.TextColor(p.Ink),
											style.SingleLine(true),
										)
										myui.Textf("%d%%", int(math.Round(tr.Gain*100))).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.SingleLine(true),
										)
									})
							}
						})
					}
				})
			})
		})
}

func renderDollyInspectorPanel(
	p components.Palette,
	s *shell.Shell,
	st *videoViewState,
	proj *dollyCatalogEntry,
	activeTab string,
	selectedNodeID string,
	activeFile string,
	activeScript string,
	exportDigest string,
	exportBytes int,
	logs []dollyActivityEntry,
) {
	myui.Column().
		Label("video-inspector-pane").
		Style(
			style.Width(332),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Elevated),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().
				Style(
					style.Height(40),
					style.PaddingX(10),
					style.Align(style.Center),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
					style.NoShrink(true),
				).
				Children(func() {
					segmentedTabs([]labeledSegment{
						{ID: "inspector", Display: locales.VideoInspector(), TestLabel: "Dolly Inspector", Icon: "indent"},
						{ID: "code", Display: locales.VideoScript(), TestLabel: "Dolly Script", Icon: "terminal"},
						{ID: "activity", Display: locales.VideoActivity(), TestLabel: "Dolly Activity", Icon: "log"},
					}, activeTab, true, func(next string) {
						st.mu.Lock()
						st.InspectorTab = next
						st.mu.Unlock()
						st.bump(s)
					}, p)
				})

			switch activeTab {
			case "code":
				renderDollyScriptTab(p, s, st, proj, activeFile, activeScript)
			case "activity":
				renderDollyActivityTab(p, s, st, proj, exportDigest, exportBytes, logs)
			default:
				renderDollyNodesTab(p, s, st, proj, selectedNodeID)
			}
		})
}

func renderDollyNodesTab(p components.Palette, s *shell.Shell, st *videoViewState, proj *dollyCatalogEntry, selectedNodeID string) {
	myui.Dynamic(func() {
		q := strings.TrimSpace(strings.ToLower(st.OutlineSearch.Get()))
		rows := flattenDollyOutline(&proj.Spec.Root, 0)
		filtered := make([]dollyOutlineRow, 0, len(rows))
		var selectedRow *dollyOutlineRow
		for i := range rows {
			r := rows[i]
			if q != "" && !strings.Contains(strings.ToLower(r.ID+" "+r.Kind+" "+r.Summary), q) {
				continue
			}
			filtered = append(filtered, r)
			if r.ID == selectedNodeID {
				cp := r
				selectedRow = &cp
			}
		}
		if selectedRow == nil && len(filtered) > 0 {
			cp := filtered[0]
			selectedRow = &cp
		}

		myui.Column().Label("video-inspector-nodes").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			myui.Box().Style(style.Padding(8, 10, 8, 10), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line), style.NoShrink(true)).Children(func() {
				components.SearchField(st.OutlineSearch, locales.VideoFilterSceneNodes(), p)
			})

			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(8), style.Gap(2), style.Width(style.Percent(100))).Children(func() {
					for _, row := range filtered {
						r := row
						isSel := selectedRow != nil && selectedRow.ID == r.ID
						bg := style.Transparent
						if isSel {
							bg = p.Selected
						}
						myui.ButtonBase().
							Label("dolly-node-"+r.ID).
							Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Padding(5, 8, 5, float32(8+min(r.Depth, 5)*12)),
								style.Gap(6),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
								style.Radius(5),
								style.Background(bg),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								st.mu.Lock()
								st.SelectedNodeID = r.ID
								st.SyncedPropNodeID = r.ID
								st.PropFillInput.Set(r.FillHex)
								txt := ""
								if r.NodePtr != nil {
									txt = r.NodePtr.Text
									if txt == "" {
										txt = r.NodePtr.Label
									}
								}
								st.PropTextInput.Set(txt)
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								myui.Text(r.Kind+" · "+r.ID).Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(11.5),
									style.FontWeight(400),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
								if r.Summary != "" {
									myui.Text(r.Summary).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(10),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								}
							})
					}
				})
			}).Style(style.Grow(1), style.MinHeight(0))

			// Live Node Property Editor updating the DollyHost stage immediately
			if selectedRow != nil && selectedRow.NodePtr != nil {
				node := selectedRow.NodePtr
				myui.Column().
					Label("video-selected-node-card").
					Style(
						style.NoShrink(true),
						style.Padding(10, 12, 12, 12),
						style.Gap(6),
						style.Background(p.Page),
						style.BorderWidth(1, 0, 0, 0),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
							myui.Textf("%s (%s)", selectedRow.Kind, selectedRow.ID).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(12),
								style.FontWeight(500),
								style.TextColor(p.Ink),
							)
							components.PillBadge(fmt.Sprintf("depth %d", selectedRow.Depth), p)
						})

						// Live numeric steppers wired via kit/dolly.ApplyPropertyOverride
						renderNodePropStepper(p, s, st, "X", fmt.Sprintf("%.0f", selectedRow.X), "video-prop-x", func(delta float64) {
							next := selectedRow.X + delta*10
							if err := dolly.ApplyPropertyOverride(proj.Spec, selectedRow.ID+".x", next); err != nil {
								node.X = dolly.StaticNum(next)
							}
						})
						renderNodePropStepper(p, s, st, "Y", fmt.Sprintf("%.0f", selectedRow.Y), "video-prop-y", func(delta float64) {
							next := selectedRow.Y + delta*10
							if err := dolly.ApplyPropertyOverride(proj.Spec, selectedRow.ID+".y", next); err != nil {
								node.Y = dolly.StaticNum(next)
							}
						})
						renderNodePropStepper(p, s, st, "W / H", fmt.Sprintf("%.0f×%.0f", selectedRow.W, selectedRow.H), "video-prop-wh", func(delta float64) {
							nw := math.Max(10, selectedRow.W+delta*10)
							nh := math.Max(10, selectedRow.H+delta*10)
							if err := dolly.ApplyPropertyOverride(proj.Spec, selectedRow.ID+".width", nw); err != nil {
								node.Width = new(nw)
							}
							if err := dolly.ApplyPropertyOverride(proj.Spec, selectedRow.ID+".height", nh); err != nil {
								node.Height = new(nh)
							}
						})
						renderNodePropStepper(p, s, st, "Opacity", fmt.Sprintf("%.2f", selectedRow.Opacity), "video-prop-opacity", func(delta float64) {
							next := math.Max(0.05, math.Min(1.0, selectedRow.Opacity+delta*0.1))
							if err := dolly.ApplyPropertyOverride(proj.Spec, selectedRow.ID+".opacity", next); err != nil {
								node.Opacity = dolly.StaticNum(next)
							}
						})
						renderNodePropStepper(p, s, st, "Rotate", fmt.Sprintf("%.0f°", selectedRow.Rotation), "video-prop-rot", func(delta float64) {
							next := selectedRow.Rotation + delta*15
							if err := dolly.ApplyPropertyOverride(proj.Spec, selectedRow.ID+".rotation", next); err != nil {
								node.Rotation = dolly.StaticNum(next)
							}
						})

						// Live Fill Color & Text editor
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							myui.Text("Fill").Style(style.Width(48), style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
							components.TextField(st.PropFillInput, "#7B5CE8", p).Label("video-prop-fill-input").Style(style.Grow(1), style.Height(24))
							components.ActionButton(locales.VideoApply(), components.ButtonSecondary, p).
								Label("video-prop-apply-fill").
								Style(style.Height(24), style.PaddingX(8)).
								OnClick(func() {
									hex := strings.TrimSpace(st.PropFillInput.Get())
									if hex != "" {
										st.mu.Lock()
										node.Fill = &dolly.DollyPaint{Color: hex}
										st.mu.Unlock()
										st.bump(s)
									}
								})
						})

						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							myui.Text("Text").Style(style.Width(48), style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
							components.TextField(st.PropTextInput, locales.VideoNodeText(), p).Label("video-prop-text-input").Style(style.Grow(1), style.Height(24))
							components.ActionButton(locales.VideoSet(), components.ButtonSecondary, p).
								Label("video-prop-apply-text").
								Style(style.Height(24), style.PaddingX(8)).
								OnClick(func() {
									val := st.PropTextInput.Get()
									st.mu.Lock()
									if node.Kind == "txt" {
										node.Text = val
									} else {
										node.Label = val
									}
									st.mu.Unlock()
									st.bump(s)
								})
						})
					})
			}
		})
	})
}

func renderNodePropStepper(
	p components.Palette,
	s *shell.Shell,
	st *videoViewState,
	label string,
	valueText string,
	baseID string,
	apply func(delta float64),
) {
	myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
		myui.Text(label).Style(
			style.Width(52),
			style.Font(components.DefaultTypography.Mono),
			style.FontSize(11),
			style.TextColor(p.Faint),
		)
		myui.Text(valueText).Style(
			style.Grow(1),
			style.Font(components.DefaultTypography.Mono),
			style.FontSize(11),
			style.TextColor(p.Ink),
		)
		myui.Row().Style(style.Gap(3)).Children(func() {
			components.CompactIconButton("minus", "-"+label, components.CompactToneDefault, p).
				Label(baseID + "-dec").
				OnClick(func() {
					st.mu.Lock()
					apply(-1)
					st.mu.Unlock()
					st.bump(s)
				})
			components.CompactIconButton("add", "+"+label, components.CompactToneDefault, p).
				Label(baseID + "-inc").
				OnClick(func() {
					st.mu.Lock()
					apply(1)
					st.mu.Unlock()
					st.bump(s)
				})
		})
	})
}

func renderDollyScriptTab(p components.Palette, s *shell.Shell, st *videoViewState, proj *dollyCatalogEntry, activeFile, activeScript string) {
	lang := detectShikiLanguage(activeFile)
	if lang == "go" {
		lang = "javascript"
	}
	myui.Column().Label("video-script-tab").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		myui.Row().
			Style(
				style.NoShrink(true),
				style.Padding(8, 10, 8, 10),
				style.Gap(6),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
			).
			Children(func() {
				myui.Text(activeFile).Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(11.5),
					style.TextColor(p.Muted),
				)
				components.ActionButtonWithIcon("play", locales.VideoEvaluate(), components.ButtonSecondary, p).
					Label("video-eval-script").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(func() {
						st.evaluateProjectScript(s, proj, p.Dark)
					})
			})

		components.ScrollContainer(p, func() {
			myui.Box().Style(style.Padding(10)).Children(func() {
				widgets.CodeBlock(p, widgets.CodeBlockOptions{
					Language:        lang,
					Code:            activeScript,
					Highlight:       widgets.ShikiHighlight,
					ShowLineNumbers: true,
					OnCopy: func(code string) {
						platform.ClipboardWrite(code)
					},
				})
			})
		}).Style(style.Grow(1), style.MinHeight(0))
	})
}

func renderDollyActivityTab(
	p components.Palette,
	s *shell.Shell,
	st *videoViewState,
	proj *dollyCatalogEntry,
	exportDigest string,
	exportBytes int,
	logs []dollyActivityEntry,
) {
	myui.Column().Label("video-activity-tab").Style(style.Grow(1), style.MinHeight(0), style.Padding(10), style.Gap(8)).Children(func() {
		if exportDigest != "" {
			components.Card(p, func() {
				myui.Text(locales.VideoLatestExportDigest()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(p.Ink),
				)
				myui.Textf("SHA256: %s… (%d bytes)", exportDigest[:min(16, len(exportDigest))], exportBytes).Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(11),
					style.TextColor(p.OkInk),
				)
			})
		}

		components.ScrollContainer(p, func() {
			myui.Column().Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
				for idx, entry := range logs {
					e := entry
					myui.ButtonBase().
						Label(fmt.Sprintf("video-activity-%d", idx)).
						Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Padding(8),
							style.Gap(8),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
							style.Radius(6),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							st.seekTo(s, proj, e.AtSecs)
						}).
						Children(func() {
							myui.Text(e.Message).Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.TextColor(p.Ink),
							)
							myui.Textf("t=%.2fs", e.AtSecs).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(10.5),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						})
				}
			})
		}).Style(style.Grow(1), style.MinHeight(0))
	})
}

func (st *videoViewState) openProject(s *shell.Shell, entry *dollyCatalogEntry) {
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

func (st *videoViewState) selectProjectFile(s *shell.Shell, proj *dollyCatalogEntry, file dollyProjectAssetFile) {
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

func (st *videoViewState) addNewSceneFile(s *shell.Shell, proj *dollyCatalogEntry) {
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

func (st *videoViewState) reloadProjectFiles(s *shell.Shell, proj *dollyCatalogEntry) {
	scanned := scanDollyProjectAssetFiles(proj.Root)
	st.mu.Lock()
	if len(scanned) > 0 {
		proj.Files = scanned
	}
	st.StatusMessage = fmt.Sprintf("%s (%d %s)", locales.VideoReloadedProjectFiles(), len(proj.Files), locales.VideoFiles())
	st.mu.Unlock()
	st.bump(s)
}

func (st *videoViewState) addKeyframeAtCurrentTime(s *shell.Shell, proj *dollyCatalogEntry) {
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
	slices.SortFunc(proj.Keyframes, func(a, b dollyKeyframeItem) int {
		if a.TimeSecs < b.TimeSecs {
			return -1
		}
		if a.TimeSecs > b.TimeSecs {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	syncProjectKeyframeTracksLocked(proj)
	st.SelectedKFID = id
	st.mu.Unlock()
	st.bump(s)
}

func (st *videoViewState) nudgeSelectedKeyframe(s *shell.Shell, proj *dollyCatalogEntry, delta float64) {
	st.mu.Lock()
	for i := range proj.Keyframes {
		if proj.Keyframes[i].ID == st.SelectedKFID {
			proj.Keyframes[i].Value = math.Max(0.1, math.Round((proj.Keyframes[i].Value+delta)*100)/100)
			break
		}
	}
	syncProjectKeyframeTracksLocked(proj)
	st.mu.Unlock()
	st.bump(s)
}

func syncProjectKeyframeTracksLocked(proj *dollyCatalogEntry) {
	if proj == nil || proj.Spec == nil {
		return
	}
	kfs := make([]dolly.Keyframe, 0, len(proj.Keyframes))
	for _, k := range proj.Keyframes {
		kfs = append(kfs, dolly.Keyframe{T: k.TimeSecs, Value: k.Value, Ease: dolly.EaseEaseInOutCubic})
	}
	proj.Spec.Tracks = []dolly.DollyTrack{{
		Target:    proj.Spec.Root.ID,
		Property:  "scale",
		Keyframes: kfs,
	}}
}

func (st *videoViewState) createAndOpenProject(s *shell.Shell, name string) {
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

func (st *videoViewState) openFolderProject(s *shell.Shell, dir string) {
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

func (st *videoViewState) seekTo(s *shell.Shell, proj *dollyCatalogEntry, nextSecs float64) {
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

func (st *videoViewState) seekRelativeFrames(s *shell.Shell, proj *dollyCatalogEntry, delta int) {
	fps := max(1, proj.FPS)
	st.mu.Lock()
	cur := st.CurrentTime
	st.mu.Unlock()
	st.seekTo(s, proj, cur+float64(delta)/float64(fps))
}

func (st *videoViewState) evaluateProjectScript(s *shell.Shell, proj *dollyCatalogEntry, dark bool) {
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

func (st *videoViewState) beginExportLocked(kind string) (context.Context, uint64, *kitcore.TaskGroup) {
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

func (st *videoViewState) exportPosterFrame(s *shell.Shell, proj *dollyCatalogEntry, dark bool) {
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

func (st *videoViewState) exportFramePNG(s *shell.Shell, proj *dollyCatalogEntry, dark bool) {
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

func (st *videoViewState) exportVideoMP4(s *shell.Shell, proj *dollyCatalogEntry, dark bool) {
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

func scanDollyProjectAssetFiles(dir string) []dollyProjectAssetFile {
	if dir == "" || strings.HasPrefix(dir, "~") {
		return nil
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil
	}
	var out []dollyProjectAssetFile
	var mu sync.Mutex
	_ = vfs.Walk(dir, vfs.WalkOptions{
		MaxDepth:    3,
		IncludeDirs: false,
		ExcludeDirs: []string{".git", "node_modules", "dist"},
		Concurrency: 2,
	}, func(e vfs.WalkEntry) bool {
		if e.Kind != vfs.EntryFile {
			return true
		}
		mu.Lock()
		defer mu.Unlock()
		if len(out) >= 120 {
			return false
		}
		out = append(out, dollyProjectAssetFile{
			Path:  e.RelPath,
			Name:  e.Name,
			Kind:  classifyDollyAssetKind(e.Name),
			Bytes: e.Size,
		})
		return true
	})
	slices.SortFunc(out, func(a, b dollyProjectAssetFile) int {
		return strings.Compare(a.Path, b.Path)
	})
	return out
}

func classifyDollyAssetKind(name string) string {
	lower := strings.ToLower(name)
	if lower == "dolly.json" || lower == "manifest.json" || lower == "package.json" {
		return "Manifest"
	}
	switch strings.ToLower(filepath.Ext(lower)) {
	case ".js", ".mjs", ".ts", ".tsx":
		return "Script"
	case ".json":
		return "Spec"
	case ".wav", ".mp3", ".ogg", ".flac", ".m4a":
		return "Audio"
	case ".png", ".jpg", ".jpeg", ".svg", ".webp", ".mp4", ".mov":
		return "Asset"
	default:
		return "Other"
	}
}

func ensureProjectFilesPopulated(entry *dollyCatalogEntry) {
	if entry == nil {
		return
	}
	if len(entry.Keyframes) == 0 {
		entry.Keyframes = defaultDollyKeyframes(entry.DurationSecs)
	}
	if len(entry.Files) > 0 {
		return
	}
	if scanned := scanDollyProjectAssetFiles(entry.Root); len(scanned) > 0 {
		entry.Files = scanned
		return
	}
	manifestJSON := fmt.Sprintf("{\n  \"name\": %q,\n  \"width\": %d,\n  \"height\": %d,\n  \"fps\": %d,\n  \"duration\": %.1f\n}\n",
		entry.Name, entry.Width, entry.Height, entry.FPS, entry.DurationSecs)
	introScript := defaultDollyScriptSource(entry.Name + " · Intro")
	outroScript := defaultDollyScriptSource(entry.Name + " · Outro")
	entry.FileSources = map[string]string{
		"dolly.json":      manifestJSON,
		"scenes/intro.js": introScript,
		"scenes/main.js":  entry.Script,
		"scenes/outro.js": outroScript,
	}
	entry.Files = []dollyProjectAssetFile{
		{Path: "dolly.json", Name: "dolly.json", Kind: "Manifest", Bytes: int64(len(manifestJSON))},
		{Path: "scenes/intro.js", Name: "intro.js", Kind: "Script", Bytes: int64(len(introScript))},
		{Path: "scenes/main.js", Name: "main.js", Kind: "Script", Bytes: int64(len(entry.Script))},
		{Path: "scenes/outro.js", Name: "outro.js", Kind: "Script", Bytes: int64(len(outroScript))},
		{Path: "audio/synth-pulse.wav", Name: "synth-pulse.wav", Kind: "Audio", Bytes: 128400},
	}
}

func defaultDollyKeyframes(dur float64) []dollyKeyframeItem {
	mid := math.Round(dur*0.35*10) / 10
	end := math.Round(dur*0.80*10) / 10
	return []dollyKeyframeItem{
		{ID: "kf-1", Track: "camera.zoom", TimeSecs: 0.0, Value: 1.00},
		{ID: "kf-2", Track: "camera.zoom", TimeSecs: mid, Value: 1.12},
		{ID: "kf-3", Track: "camera.zoom", TimeSecs: end, Value: 1.00},
	}
}

func formatVideoBytes(b int64) string {
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	}
	if b < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(b)/1024.0)
	}
	return fmt.Sprintf("%.1f MB", float64(b)/(1024.0*1024.0))
}

func flattenDollyOutline(node *dolly.DollyNode, depth int) []dollyOutlineRow {
	if node == nil {
		return nil
	}
	id := node.ID
	if id == "" {
		id = fmt.Sprintf("node-%d", depth)
	}
	kind := node.Kind
	if kind == "" {
		kind = "node"
	}
	var x, y, w, h, rot float64
	op := 1.0
	if node.X != nil && node.X.Static != nil {
		x = *node.X.Static
	}
	if node.Y != nil && node.Y.Static != nil {
		y = *node.Y.Static
	}
	if node.Width != nil {
		w = *node.Width
	}
	if node.Height != nil {
		h = *node.Height
	}
	if node.Opacity != nil && node.Opacity.Static != nil {
		op = *node.Opacity.Static
	}
	if node.Rotation != nil && node.Rotation.Static != nil {
		rot = *node.Rotation.Static
	}
	fillHex := ""
	if node.Fill != nil {
		fillHex = node.Fill.Color
	}
	summary := node.Label
	if summary == "" {
		summary = node.Text
	}
	if runes := []rune(summary); len(runes) > 14 {
		summary = string(runes[:14]) + "…"
	}
	rows := []dollyOutlineRow{{
		ID:       id,
		Kind:     kind,
		Depth:    depth,
		X:        x,
		Y:        y,
		W:        w,
		H:        h,
		Opacity:  op,
		Rotation: rot,
		FillHex:  fillHex,
		Summary:  summary,
		NodePtr:  node,
	}}
	for i := range node.Children {
		rows = append(rows, flattenDollyOutline(&node.Children[i], depth+1)...)
	}
	return rows
}

func formatDollyDuration(secs float64) string {
	if secs <= 0 || math.IsNaN(secs) || math.IsInf(secs, 0) {
		return "--:--"
	}
	total := int(math.Round(secs))
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}

func formatTimecode(secs float64, fps int) string {
	if secs < 0 || math.IsNaN(secs) {
		secs = 0
	}
	if fps <= 0 {
		fps = 60
	}
	totalFrames := int(math.Round(secs * float64(fps)))
	frame := totalFrames % fps
	whole := totalFrames / fps
	return fmt.Sprintf("%02d:%02d.%02d", whole/60, whole%60, frame)
}

func defaultDollyScenes(dur float64) []dollySceneTrackItem {
	s1 := math.Round(dur*0.25*10) / 10
	s2 := math.Round(dur*0.50*10) / 10
	s3 := math.Max(1.0, math.Round((dur-s1-s2)*10)/10)
	return []dollySceneTrackItem{
		{ID: "sc-intro", Label: "Intro", File: "scenes/intro.js", StartSecs: 0, DurationSecs: s1},
		{ID: "sc-main", Label: "Main Stage", File: "scenes/main.js", StartSecs: s1, DurationSecs: s2},
		{ID: "sc-outro", Label: "Outro", File: "scenes/outro.js", StartSecs: s1 + s2, DurationSecs: s3},
	}
}

func defaultDollyScriptSource(name string) string {
	return fmt.Sprintf(`// Dolly Scene Script — %s
function scene(t) {
  const p = dolly.ease("cubicOut", Math.min(1, t / 2.0));
  return {
    width: 640,
    height: 360,
    duration: 3.0,
    background: "#161412",
    root: {
      kind: "node",
      id: "root",
      children: [
        {
          kind: "rect",
          id: "hero-card",
          x: 60 + p * 80,
          y: 90,
          width: 440,
          height: 180,
          radius: 18,
          fill: "#2A2438",
          stroke: "#7C5CFF",
          strokeWidth: 2,
          label: "%s"
        }
      ]
    }
  };
}
`, name, name)
}

// defaultDollyCatalog populates the 12 canonical Dolly showcase projects matching
// /tmp/vv-vdp-baseline/video-light.png 1:1, each backed by a real DollySceneSpec rendered via kit/dolly.PaintFrame.
func defaultDollyCatalog() []*dollyCatalogEntry {
	audio := []dollyAudioTrackItem{{ID: "bgm", Label: "Synth Pulse · 120 BPM", Gain: 0.78}}
	return []*dollyCatalogEntry{
		{
			ID: "P932-asset-code", Name: "P932-asset-code", Root: "~/dolly/P932-asset-code",
			Blurb: "motion-craft's P932 (code as an asset), ported scene for scene",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 548, PosterTime: 1.4,
			Spec: buildPosterSpecNodeGraph("P932-asset-code"), Script: defaultDollyScriptSource("P932-asset-code"),
			Scenes: defaultDollyScenes(548), AudioTracks: audio,
		},
		{
			ID: "P001-basic", Name: "P001-basic", Root: "~/dolly/P001-basic",
			Blurb: "the purple stage (紫光舞台样片), the channel's look, its scenes, the paper and grain shader...",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 162, PosterTime: 1.2,
			Spec: buildPosterSpecPurpleStage("1,284,930", "总播放量 · 最近 30 天", "+38% 同比上升"), Script: defaultDollyScriptSource("P001-basic"),
			Scenes: defaultDollyScenes(162), AudioTracks: audio,
		},
		{
			ID: "P002-llm", Name: "P002-llm", Root: "~/dolly/P002-llm",
			Blurb: "大模型 B-roll, diagrams under glass, six shader backgrounds, bloom, a moving camera",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 155, PosterTime: 1.1,
			Spec: buildPosterSpecLLMGrid(), Script: defaultDollyScriptSource("P002-llm"),
			Scenes: defaultDollyScenes(155), AudioTracks: audio,
		},
		{
			ID: "P003-raven", Name: "P003-raven", Root: "~/dolly/P003-raven",
			Blurb: "Raven tells how it was made, one commit at a time",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 128, PosterTime: 0.9,
			Spec: buildPosterSpecPaperStory("#F6F1E3", "#2A2622", "#8FB6D9", "I'll fly a long way for an answer,", "Deep research"), Script: defaultDollyScriptSource("P003-raven"),
			Scenes: defaultDollyScenes(128), AudioTracks: audio,
		},
		{
			ID: "P004-cherry", Name: "P004-cherry", Root: "~/dolly/P004-cherry",
			Blurb: "Cherry Studio, the story of the repo",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 133, PosterTime: 1.0,
			Spec: buildPosterSpecCherryRepo(), Script: defaultDollyScriptSource("P004-cherry"),
			Scenes: defaultDollyScenes(133), AudioTracks: audio,
		},
		{
			ID: "P005-lobehub", Name: "P005-lobehub", Root: "~/dolly/P005-lobehub",
			Blurb: "LobeHub · 一颗脑袋的脑洞",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 125, PosterTime: 1.0,
			Spec: buildPosterSpecPaperStory("#F4EFE3", "#36406B", "#D8894C", "2024年8月21日，我戴上学士帽，", "知识库"), Script: defaultDollyScriptSource("P005-lobehub"),
			Scenes: defaultDollyScenes(125), AudioTracks: audio,
		},
		{
			ID: "P006-cc-switch", Name: "P006-cc-switch", Root: "~/dolly/P006-cc-switch",
			Blurb: "CC Switch · 从一个开关，到一整面墙",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 127, PosterTime: 1.0,
			Spec: buildPosterSpecMCPSwitch(), Script: defaultDollyScriptSource("P006-cc-switch"),
			Scenes: defaultDollyScenes(127), AudioTracks: audio,
		},
		{
			ID: "P007-maka", Name: "P007-maka", Root: "~/dolly/P007-maka",
			Blurb: "Apache Maka, a ten-second sample",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 10, PosterTime: 0.6,
			Spec: buildPosterSpecPaperStory("#F7F3E9", "#78A9E6", "#A4C7F0", "2026年5月19日，我写下", "Apache Maka"), Script: defaultDollyScriptSource("P007-maka"),
			Scenes: defaultDollyScenes(10), AudioTracks: audio,
		},
		{
			ID: "P008-raven-promo-v3", Name: "P008-raven-promo-v3", Root: "~/dolly/P008-raven-promo-v3",
			Blurb: "the Raven 0.2.0 trailer, native",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 63, PosterTime: 0.8,
			Spec: buildPosterSpecPromoDeck(), Script: defaultDollyScriptSource("P008-raven-promo-v3"),
			Scenes: defaultDollyScenes(63), AudioTracks: audio,
		},
		{
			ID: "P009-showcase", Name: "P009-showcase", Root: "~/dolly/P009-showcase",
			Blurb: "every part of @dolly/graphics/2d in one project",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 28, PosterTime: 0.7,
			Spec: buildPosterSpecTaffyShowcase(), Script: defaultDollyScriptSource("P009-showcase"),
			Scenes: defaultDollyScenes(28), AudioTracks: audio,
		},
		{
			ID: "P010-video-wall", Name: "P010-video-wall", Root: "~/dolly/P010-video-wall",
			Blurb: "a wall of playing videos in depth around a title, video() on Canvas nodes",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 10, PosterTime: 0.5,
			Spec: buildPosterSpecVideoWall(), Script: defaultDollyScriptSource("P010-video-wall"),
			Scenes: defaultDollyScenes(10), AudioTracks: audio,
		},
		{
			ID: "P011-dolly-reel/ai", Name: "P011-dolly-reel/ai", Root: "~/dolly/P011-dolly-reel/ai",
			Blurb: "everything Dolly does, cut fast to 150 BPM, as a reel and as an AI lesson",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 45, PosterTime: 1.0,
			Spec: buildPosterSpecWordVectors(), Script: defaultDollyScriptSource("P011-dolly-reel/ai"),
			Scenes: defaultDollyScenes(45), AudioTracks: audio,
		},
	}
}

func paintHex(c string) *dolly.DollyPaint { return &dolly.DollyPaint{Color: c} }

func buildPosterSpecNodeGraph(title string) *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#0D0D0F",
		Root: dolly.DollyNode{
			Kind: "node", ID: "root",
			Children: []dolly.DollyNode{
				{Kind: "rect", ID: "trigger", X: dolly.StaticNum(26), Y: dolly.StaticNum(32), Width: new(float64(180)), Height: new(float64(58)), Radius: dolly.StaticNum(10), Fill: paintHex("#1A1714"), Stroke: paintHex("#D97736"), StrokeWidth: dolly.StaticNum(2)},
				{Kind: "txt", ID: "t-trigger", X: dolly.StaticNum(42), Y: dolly.StaticNum(52), FontSize: dolly.StaticNum(14), Fill: paintHex("#F5A25D"), Text: "ON update"},
				{Kind: "rect", ID: "if-grounded", X: dolly.StaticNum(26), Y: dolly.StaticNum(122), Width: new(float64(170)), Height: new(float64(64)), Radius: dolly.StaticNum(10), Fill: paintHex("#181614"), Stroke: paintHex("#B96A2E"), StrokeWidth: dolly.StaticNum(1.8)},
				{Kind: "txt", ID: "t-if1", X: dolly.StaticNum(40), Y: dolly.StaticNum(145), FontSize: dolly.StaticNum(13), Fill: paintHex("#E7E2D8"), Text: "IF grounded"},
				{Kind: "rect", ID: "if-speed", X: dolly.StaticNum(220), Y: dolly.StaticNum(122), Width: new(float64(170)), Height: new(float64(64)), Radius: dolly.StaticNum(10), Fill: paintHex("#181614"), Stroke: paintHex("#B96A2E"), StrokeWidth: dolly.StaticNum(1.8)},
				{Kind: "txt", ID: "t-if2", X: dolly.StaticNum(234), Y: dolly.StaticNum(145), FontSize: dolly.StaticNum(13), Fill: paintHex("#E7E2D8"), Text: "IF speed > 0.1"},
				{Kind: "rect", ID: "if-walk", X: dolly.StaticNum(414), Y: dolly.StaticNum(122), Width: new(float64(190)), Height: new(float64(64)), Radius: dolly.StaticNum(10), Fill: paintHex("#181614"), Stroke: paintHex("#B96A2E"), StrokeWidth: dolly.StaticNum(1.8)},
				{Kind: "txt", ID: "t-if3", X: dolly.StaticNum(428), Y: dolly.StaticNum(145), FontSize: dolly.StaticNum(13), Fill: paintHex("#E7E2D8"), Text: "IF was_walking"},
				{Kind: "line", ID: "edge-1", X1: dolly.StaticNum(110), Y1: dolly.StaticNum(90), X2: dolly.StaticNum(110), Y2: dolly.StaticNum(122), Stroke: paintHex("#8A6238"), StrokeWidth: dolly.StaticNum(2)},
				{Kind: "line", ID: "edge-2", X1: dolly.StaticNum(305), Y1: dolly.StaticNum(186), X2: dolly.StaticNum(305), Y2: dolly.StaticNum(228), Stroke: paintHex("#8A6238"), StrokeWidth: dolly.StaticNum(2)},
				{Kind: "rect", ID: "anim-walk", X: dolly.StaticNum(110), Y: dolly.StaticNum(228), Width: new(float64(210)), Height: new(float64(64)), Radius: dolly.StaticNum(10), Fill: paintHex("#1A1917"), Stroke: paintHex("#D97736"), StrokeWidth: dolly.StaticNum(2)},
				{Kind: "txt", ID: "t-anim", X: dolly.StaticNum(126), Y: dolly.StaticNum(251), FontSize: dolly.StaticNum(13), Fill: paintHex("#F5C07A"), Text: "ANIMATION " + title},
				{Kind: "rect", ID: "set-param", X: dolly.StaticNum(346), Y: dolly.StaticNum(228), Width: new(float64(190)), Height: new(float64(64)), Radius: dolly.StaticNum(10), Fill: paintHex("#1A1917"), Stroke: paintHex("#A05B2C"), StrokeWidth: dolly.StaticNum(1.8)},
				{Kind: "txt", ID: "t-set", X: dolly.StaticNum(362), Y: dolly.StaticNum(251), FontSize: dolly.StaticNum(13), Fill: paintHex("#E7E2D8"), Text: "SET PARAM idle"},
			},
		},
	}
}

func buildPosterSpecPurpleStage(metric, subtitle, badge string) *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#0D0B18",
		Root: dolly.DollyNode{
			Kind: "node", ID: "purple-root",
			Children: []dolly.DollyNode{
				{Kind: "circle", ID: "glow-outer", CX: dolly.StaticNum(320), CY: dolly.StaticNum(320), Radius: dolly.StaticNum(230), Fill: paintHex("#4D3599"), Opacity: dolly.StaticNum(0.45)},
				{Kind: "circle", ID: "glow-inner", CX: dolly.StaticNum(320), CY: dolly.StaticNum(290), Radius: dolly.StaticNum(145), Fill: paintHex("#7B5CE8"), Opacity: dolly.StaticNum(0.55)},
				{Kind: "txt", ID: "sub", X: dolly.StaticNum(220), Y: dolly.StaticNum(112), FontSize: dolly.StaticNum(16), Fill: paintHex("#B9B2D9"), Text: subtitle},
				{Kind: "txt", ID: "metric", X: dolly.StaticNum(138), Y: dolly.StaticNum(154), FontSize: dolly.StaticNum(58), Fill: paintHex("#F8F7FC"), Text: metric},
				{Kind: "rect", ID: "pill", X: dolly.StaticNum(238), Y: dolly.StaticNum(236), Width: new(float64(164)), Height: new(float64(32)), Radius: dolly.StaticNum(16), Fill: paintHex("#3E2B7A"), Stroke: paintHex("#9A7FFF"), StrokeWidth: dolly.StaticNum(1.5)},
				{Kind: "txt", ID: "pill-txt", X: dolly.StaticNum(264), Y: dolly.StaticNum(244), FontSize: dolly.StaticNum(13), Fill: paintHex("#EAE4FF"), Text: badge},
			},
		},
	}
}

func buildPosterSpecLLMGrid() *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#121024",
		Root: dolly.DollyNode{
			Kind: "node", ID: "llm-root",
			Children: []dolly.DollyNode{
				{Kind: "line", ID: "h1", X1: dolly.StaticNum(0), Y1: dolly.StaticNum(245), X2: dolly.StaticNum(640), Y2: dolly.StaticNum(245), Stroke: paintHex("#3D376B"), StrokeWidth: dolly.StaticNum(1.2)},
				{Kind: "line", ID: "h2", X1: dolly.StaticNum(0), Y1: dolly.StaticNum(285), X2: dolly.StaticNum(640), Y2: dolly.StaticNum(285), Stroke: paintHex("#3D376B"), StrokeWidth: dolly.StaticNum(1.2)},
				{Kind: "line", ID: "h3", X1: dolly.StaticNum(0), Y1: dolly.StaticNum(325), X2: dolly.StaticNum(640), Y2: dolly.StaticNum(325), Stroke: paintHex("#3D376B"), StrokeWidth: dolly.StaticNum(1.2)},
				{Kind: "line", ID: "v1", X1: dolly.StaticNum(120), Y1: dolly.StaticNum(220), X2: dolly.StaticNum(40), Y2: dolly.StaticNum(360), Stroke: paintHex("#494280"), StrokeWidth: dolly.StaticNum(1.2)},
				{Kind: "line", ID: "v2", X1: dolly.StaticNum(320), Y1: dolly.StaticNum(220), X2: dolly.StaticNum(320), Y2: dolly.StaticNum(360), Stroke: paintHex("#494280"), StrokeWidth: dolly.StaticNum(1.2)},
				{Kind: "line", ID: "v3", X1: dolly.StaticNum(520), Y1: dolly.StaticNum(220), X2: dolly.StaticNum(600), Y2: dolly.StaticNum(360), Stroke: paintHex("#494280"), StrokeWidth: dolly.StaticNum(1.2)},
				{Kind: "rect", ID: "glass-card", X: dolly.StaticNum(175), Y: dolly.StaticNum(92), Width: new(float64(290)), Height: new(float64(144)), Radius: dolly.StaticNum(14), Fill: paintHex("#211D3B"), Stroke: paintHex("#7269B8"), StrokeWidth: dolly.StaticNum(1.8)},
				{Kind: "txt", ID: "label", X: dolly.StaticNum(202), Y: dolly.StaticNum(126), FontSize: dolly.StaticNum(14), Fill: paintHex("#9E96D1"), Text: "输入"},
				{Kind: "txt", ID: "prompt", X: dolly.StaticNum(202), Y: dolly.StaticNum(164), FontSize: dolly.StaticNum(20), Fill: paintHex("#F5F4FC"), Text: "天空为什么是蓝色的？|"},
			},
		},
	}
}

func buildPosterSpecPaperStory(bg, primary, secondary, line1, badge string) *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: bg,
		Root: dolly.DollyNode{
			Kind: "node", ID: "story-root",
			Children: []dolly.DollyNode{
				{Kind: "line", ID: "rule-1", X1: dolly.StaticNum(0), Y1: dolly.StaticNum(110), X2: dolly.StaticNum(640), Y2: dolly.StaticNum(110), Stroke: paintHex("#E0D9C8"), StrokeWidth: dolly.StaticNum(1)},
				{Kind: "line", ID: "rule-2", X1: dolly.StaticNum(0), Y1: dolly.StaticNum(175), X2: dolly.StaticNum(640), Y2: dolly.StaticNum(175), Stroke: paintHex("#E0D9C8"), StrokeWidth: dolly.StaticNum(1)},
				{Kind: "line", ID: "rule-3", X1: dolly.StaticNum(0), Y1: dolly.StaticNum(240), X2: dolly.StaticNum(640), Y2: dolly.StaticNum(240), Stroke: paintHex("#E0D9C8"), StrokeWidth: dolly.StaticNum(1)},
				{Kind: "circle", ID: "hero-shape", CX: dolly.StaticNum(315), CY: dolly.StaticNum(190), Radius: dolly.StaticNum(62), Fill: paintHex(primary)},
				{Kind: "rect", ID: "accent-bar", X: dolly.StaticNum(520), Y: dolly.StaticNum(180), Width: new(float64(120)), Height: new(float64(180)), Radius: dolly.StaticNum(10), Fill: paintHex(secondary), Opacity: dolly.StaticNum(0.7)},
				{Kind: "txt", ID: "caption", X: dolly.StaticNum(36), Y: dolly.StaticNum(40), FontSize: dolly.StaticNum(18), Fill: paintHex("#3B352E"), Text: line1},
				{Kind: "txt", ID: "badge", X: dolly.StaticNum(470), Y: dolly.StaticNum(36), FontSize: dolly.StaticNum(16), Fill: paintHex("#5E5852"), Text: badge},
			},
		},
	}
}

func buildPosterSpecCherryRepo() *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#F3EFE4",
		Root: dolly.DollyNode{
			Kind: "node", ID: "cherry-root",
			Children: []dolly.DollyNode{
				{Kind: "line", ID: "stem", X1: dolly.StaticNum(320), Y1: dolly.StaticNum(120), X2: dolly.StaticNum(320), Y2: dolly.StaticNum(345), Stroke: paintHex("#74A046"), StrokeWidth: dolly.StaticNum(5)},
				{Kind: "circle", ID: "c1", CX: dolly.StaticNum(320), CY: dolly.StaticNum(110), Radius: dolly.StaticNum(14), Fill: paintHex("#D9534F")},
				{Kind: "circle", ID: "c2", CX: dolly.StaticNum(140), CY: dolly.StaticNum(250), Radius: dolly.StaticNum(12), Fill: paintHex("#E8A338")},
				{Kind: "circle", ID: "c3", CX: dolly.StaticNum(220), CY: dolly.StaticNum(290), Radius: dolly.StaticNum(11), Fill: paintHex("#74A046")},
				{Kind: "circle", ID: "c4", CX: dolly.StaticNum(430), CY: dolly.StaticNum(265), Radius: dolly.StaticNum(13), Fill: paintHex("#D9534F")},
				{Kind: "txt", ID: "header", X: dolly.StaticNum(380), Y: dolly.StaticNum(34), FontSize: dolly.StaticNum(16), Fill: paintHex("#5E5852"), Text: "知识库 · 它会先读你的文件"},
			},
		},
	}
}

func buildPosterSpecMCPSwitch() *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#EFEAD9",
		Root: dolly.DollyNode{
			Kind: "node", ID: "mcp-root",
			Children: []dolly.DollyNode{
				{Kind: "rect", ID: "wall", X: dolly.StaticNum(220), Y: dolly.StaticNum(148), Width: new(float64(150)), Height: new(float64(110)), Radius: dolly.StaticNum(10), Fill: paintHex("#262938"), Stroke: paintHex("#525B7A"), StrokeWidth: dolly.StaticNum(2)},
				{Kind: "txt", ID: "wall-lbl", X: dolly.StaticNum(250), Y: dolly.StaticNum(194), FontSize: dolly.StaticNum(14), Fill: paintHex("#DCE1F5"), Text: "MCP Wall"},
				{Kind: "rect", ID: "lever", X: dolly.StaticNum(130), Y: dolly.StaticNum(210), Width: new(float64(96)), Height: new(float64(28)), Radius: dolly.StaticNum(14), Fill: paintHex("#D67A3A")},
				{Kind: "circle", ID: "knob", CX: dolly.StaticNum(198), CY: dolly.StaticNum(224), Radius: dolly.StaticNum(20), Fill: paintHex("#5BBFB2")},
				{Kind: "txt", ID: "title", X: dolly.StaticNum(34), Y: dolly.StaticNum(34), FontSize: dolly.StaticNum(17), Fill: paintHex("#3B352E"), Text: "MCP 服务器，你加一次，勾"},
				{Kind: "txt", ID: "ver", X: dolly.StaticNum(470), Y: dolly.StaticNum(34), FontSize: dolly.StaticNum(17), Fill: paintHex("#5E5852"), Text: "v3.5.0 · MCP"},
			},
		},
	}
}

func buildPosterSpecPromoDeck() *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#F5F2EB",
		Root: dolly.DollyNode{
			Kind: "node", ID: "promo-root",
			Children: []dolly.DollyNode{
				{Kind: "rect", ID: "sheet", X: dolly.StaticNum(42), Y: dolly.StaticNum(46), Width: new(float64(556)), Height: new(float64(264)), Radius: dolly.StaticNum(12), Fill: paintHex("#FFFFFF"), Stroke: paintHex("#E0DDD6"), StrokeWidth: dolly.StaticNum(1.5)},
				{Kind: "txt", ID: "heading", X: dolly.StaticNum(72), Y: dolly.StaticNum(82), FontSize: dolly.StaticNum(22), Fill: paintHex("#1C1917"), Text: "AI coding products"},
				{Kind: "rect", ID: "bar1", X: dolly.StaticNum(72), Y: dolly.StaticNum(156), Width: new(float64(220)), Height: new(float64(16)), Radius: dolly.StaticNum(4), Fill: paintHex("#D8B86A")},
				{Kind: "rect", ID: "bar2", X: dolly.StaticNum(72), Y: dolly.StaticNum(192), Width: new(float64(170)), Height: new(float64(16)), Radius: dolly.StaticNum(4), Fill: paintHex("#9AB58E")},
				{Kind: "rect", ID: "caption-pill", X: dolly.StaticNum(214), Y: dolly.StaticNum(302), Width: new(float64(212)), Height: new(float64(30)), Radius: dolly.StaticNum(8), Fill: paintHex("#22201D")},
				{Kind: "txt", ID: "caption-txt", X: dolly.StaticNum(242), Y: dolly.StaticNum(309), FontSize: dolly.StaticNum(13), Fill: paintHex("#F5F2EB"), Text: "Every claim is cited"},
			},
		},
	}
}

func buildPosterSpecTaffyShowcase() *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#14151A",
		Root: dolly.DollyNode{
			Kind: "node", ID: "taffy-root",
			Children: []dolly.DollyNode{
				{Kind: "txt", ID: "heading", X: dolly.StaticNum(196), Y: dolly.StaticNum(60), FontSize: dolly.StaticNum(24), Fill: paintHex("#F2F3F7"), Text: "Laid out in Swift, by Taffy"},
				{Kind: "rect", ID: "c1", X: dolly.StaticNum(58), Y: dolly.StaticNum(124), Width: new(float64(164)), Height: new(float64(122)), Radius: dolly.StaticNum(12), Fill: paintHex("#1F222B"), Stroke: paintHex("#363B4B"), StrokeWidth: dolly.StaticNum(1.5)},
				{Kind: "txt", ID: "t-c1", X: dolly.StaticNum(78), Y: dolly.StaticNum(172), FontSize: dolly.StaticNum(16), Fill: paintHex("#E7E9F0"), Text: "Nodes"},
				{Kind: "rect", ID: "c2", X: dolly.StaticNum(238), Y: dolly.StaticNum(124), Width: new(float64(164)), Height: new(float64(122)), Radius: dolly.StaticNum(12), Fill: paintHex("#1F222B"), Stroke: paintHex("#363B4B"), StrokeWidth: dolly.StaticNum(1.5)},
				{Kind: "txt", ID: "t-c2", X: dolly.StaticNum(258), Y: dolly.StaticNum(172), FontSize: dolly.StaticNum(16), Fill: paintHex("#E7E9F0"), Text: "Layout"},
				{Kind: "rect", ID: "c3", X: dolly.StaticNum(418), Y: dolly.StaticNum(124), Width: new(float64(164)), Height: new(float64(122)), Radius: dolly.StaticNum(12), Fill: paintHex("#1F222B"), Stroke: paintHex("#363B4B"), StrokeWidth: dolly.StaticNum(1.5)},
				{Kind: "txt", ID: "t-c3", X: dolly.StaticNum(438), Y: dolly.StaticNum(172), FontSize: dolly.StaticNum(16), Fill: paintHex("#E7E9F0"), Text: "Timelines"},
				{Kind: "rect", ID: "prog", X: dolly.StaticNum(116), Y: dolly.StaticNum(286), Width: new(float64(340)), Height: new(float64(8)), Radius: dolly.StaticNum(4), Fill: paintHex("#E07E3E")},
			},
		},
	}
}

func buildPosterSpecVideoWall() *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#151126",
		Root: dolly.DollyNode{
			Kind: "node", ID: "wall-root",
			Children: []dolly.DollyNode{
				{Kind: "rect", ID: "tile-1", X: dolly.StaticNum(40), Y: dolly.StaticNum(40), Width: new(float64(148)), Height: new(float64(96)), Radius: dolly.StaticNum(10), Fill: paintHex("#2B2347"), Stroke: paintHex("#5B4E8A"), StrokeWidth: dolly.StaticNum(1.2)},
				{Kind: "rect", ID: "tile-2", X: dolly.StaticNum(228), Y: dolly.StaticNum(34), Width: new(float64(184)), Height: new(float64(126)), Radius: dolly.StaticNum(10), Fill: paintHex("#ECEAE4"), Stroke: paintHex("#9A8CD1"), StrokeWidth: dolly.StaticNum(1.5)},
				{Kind: "rect", ID: "tile-3", X: dolly.StaticNum(454), Y: dolly.StaticNum(44), Width: new(float64(146)), Height: new(float64(96)), Radius: dolly.StaticNum(10), Fill: paintHex("#252042"), Stroke: paintHex("#5B4E8A"), StrokeWidth: dolly.StaticNum(1.2)},
				{Kind: "txt", ID: "sub", X: dolly.StaticNum(220), Y: dolly.StaticNum(184), FontSize: dolly.StaticNum(16), Fill: paintHex("#D7D0F0"), Text: "Every card is a video"},
				{Kind: "txt", ID: "title", X: dolly.StaticNum(66), Y: dolly.StaticNum(214), FontSize: dolly.StaticNum(44), Fill: paintHex("#B9A4FF"), Text: "HARDWARE DECODED"},
			},
		},
	}
}

func buildPosterSpecWordVectors() *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#08080A",
		Root: dolly.DollyNode{
			Kind: "node", ID: "vec-root",
			Children: []dolly.DollyNode{
				{Kind: "line", ID: "v-1", X1: dolly.StaticNum(248), Y1: dolly.StaticNum(162), X2: dolly.StaticNum(302), Y2: dolly.StaticNum(84), Stroke: paintHex("#8254D1"), StrokeWidth: dolly.StaticNum(1.5)},
				{Kind: "line", ID: "v-2", X1: dolly.StaticNum(248), Y1: dolly.StaticNum(162), X2: dolly.StaticNum(368), Y2: dolly.StaticNum(224), Stroke: paintHex("#D97A36"), StrokeWidth: dolly.StaticNum(1.5)},
				{Kind: "circle", ID: "n-queen", CX: dolly.StaticNum(302), CY: dolly.StaticNum(84), Radius: dolly.StaticNum(16), Fill: paintHex("#D94A8C")},
				{Kind: "circle", ID: "n-king", CX: dolly.StaticNum(248), CY: dolly.StaticNum(162), Radius: dolly.StaticNum(18), Fill: paintHex("#E06D3E")},
				{Kind: "circle", ID: "n-man", CX: dolly.StaticNum(212), CY: dolly.StaticNum(216), Radius: dolly.StaticNum(15), Fill: paintHex("#E8A338")},
				{Kind: "circle", ID: "n-woman", CX: dolly.StaticNum(368), CY: dolly.StaticNum(224), Radius: dolly.StaticNum(17), Fill: paintHex("#C95C9E")},
				{Kind: "circle", ID: "n-peer", CX: dolly.StaticNum(418), CY: dolly.StaticNum(202), Radius: dolly.StaticNum(14), Fill: paintHex("#D98C36")},
				{Kind: "txt", ID: "lbl", X: dolly.StaticNum(24), Y: dolly.StaticNum(316), FontSize: dolly.StaticNum(18), Fill: paintHex("#C9C6BE"), Text: "词向量"},
			},
		},
	}
}
