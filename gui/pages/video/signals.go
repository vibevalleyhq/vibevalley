package video

import (
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/state"
)

// VideoDomainMask selects which fine-grained `/video` reactive domains should invalidate.
type VideoDomainMask uint8

const (
	VideoDomainCatalog VideoDomainMask = 1 << iota
	VideoDomainChrome
	VideoDomainDoc
	VideoDomainInspector
	VideoDomainTimeline
	VideoDomainAll = VideoDomainCatalog | VideoDomainChrome | VideoDomainDoc | VideoDomainInspector | VideoDomainTimeline
)

// StudioLayout is a pure L2 value struct governing Studio 3-pane and Theater Mode transitions.
type StudioLayout struct {
	LeftPaneOpen       bool
	InspectorOpen      bool
	TheaterMode        bool
	InspectorTab       string // "inspector" | "code" | "activity"
	savedLeftOpen      bool
	savedInspectorOpen bool
}

func defaultStudioLayout() StudioLayout {
	return StudioLayout{
		LeftPaneOpen:  false,
		InspectorOpen: true,
		InspectorTab:  "inspector",
	}
}

// ToggleTheater enters distraction-free full-stage mode or restores saved side panes on exit.
func (l *StudioLayout) ToggleTheater() {
	if !l.TheaterMode {
		l.savedLeftOpen = l.LeftPaneOpen
		l.savedInspectorOpen = l.InspectorOpen
		l.TheaterMode = true
		l.LeftPaneOpen = false
		l.InspectorOpen = false
		return
	}
	l.TheaterMode = false
	l.LeftPaneOpen = l.savedLeftOpen
	l.InspectorOpen = l.savedInspectorOpen
}

// ToggleLeftPane toggles the left project-files drawer and exits Theater Mode when opened.
func (l *StudioLayout) ToggleLeftPane() {
	l.LeftPaneOpen = !l.LeftPaneOpen
	if l.LeftPaneOpen {
		l.TheaterMode = false
	}
}

// ToggleInspector toggles the right inspector pane and exits Theater Mode when opened.
func (l *StudioLayout) ToggleInspector() {
	l.InspectorOpen = !l.InspectorOpen
	if l.InspectorOpen {
		l.TheaterMode = false
	}
}

// OpenTab opens the right inspector on tab ("inspector" | "code" | "activity").
func (l *StudioLayout) OpenTab(tab string) {
	l.InspectorOpen = true
	l.TheaterMode = false
	l.InspectorTab = tab
}

func (st *Page) ensureSignals() {
	st.mu.Lock()
	if st.rev == nil {
		st.rev = myui.NewSignal(uint64(0))
	}
	if st.catalogRev == nil {
		st.catalogRev = myui.NewSignal(uint64(0))
	}
	if st.chromeRev == nil {
		st.chromeRev = myui.NewSignal(uint64(0))
	}
	if st.docRev == nil {
		st.docRev = myui.NewSignal(uint64(0))
	}
	if st.inspectorRev == nil {
		st.inspectorRev = myui.NewSignal(uint64(0))
	}
	if st.timelineRev == nil {
		st.timelineRev = myui.NewSignal(uint64(0))
	}
	if st.ExportMenuOpen == nil {
		st.ExportMenuOpen = myui.NewSignal(false)
	}
	if st.NewDialogOpen == nil {
		st.NewDialogOpen = myui.NewSignal(false)
	}
	if st.OpenFolderOpen == nil {
		st.OpenFolderOpen = myui.NewSignal(false)
	}
	if st.ExportJobSig == nil {
		st.ExportJobSig = myui.NewSignal(st.exportJob)
	}
	st.mu.Unlock()
}

func (st *Page) trackDomains(s *shell.Shell, mask VideoDomainMask) {
	st.ensureSignals()
	if s != nil {
		s.TrackRev()
	}
	if mask == VideoDomainAll {
		shell.TrackLocal(st.rev)
		return
	}
	if mask&VideoDomainCatalog != 0 {
		shell.TrackLocal(st.catalogRev)
	}
	if mask&VideoDomainChrome != 0 {
		shell.TrackLocal(st.chromeRev)
	}
	if mask&VideoDomainDoc != 0 {
		shell.TrackLocal(st.docRev)
	}
	if mask&VideoDomainInspector != 0 {
		shell.TrackLocal(st.inspectorRev)
	}
	if mask&VideoDomainTimeline != 0 {
		shell.TrackLocal(st.timelineRev)
	}
}

func (st *Page) bumpDomains(s *shell.Shell, mask VideoDomainMask) {
	st.ensureSignals()
	st.mu.Lock()
	job := st.exportJob
	st.mu.Unlock()
	if st.ExportJobSig.Peek() != job {
		st.ExportJobSig.Set(job)
	}
	sigs := make([]*myui.Signal[uint64], 0, 6)
	sigs = append(sigs, st.rev)
	if mask&VideoDomainCatalog != 0 {
		sigs = append(sigs, st.catalogRev)
	}
	if mask&VideoDomainChrome != 0 {
		sigs = append(sigs, st.chromeRev)
	}
	if mask&VideoDomainDoc != 0 {
		sigs = append(sigs, st.docRev)
	}
	if mask&VideoDomainInspector != 0 {
		sigs = append(sigs, st.inspectorRev)
	}
	if mask&VideoDomainTimeline != 0 {
		sigs = append(sigs, st.timelineRev)
	}
	s.BumpLocal(sigs...)
}

func (st *Page) bump(s *shell.Shell) {
	st.bumpDomains(s, VideoDomainAll)
}

func (st *Page) publishExportJobOnUI(job state.AsyncJob) {
	st.ensureSignals()
	if st.ExportJobSig.Peek() != job {
		st.ExportJobSig.Set(job)
	}
}

func (st *Page) publishExportJobFromBackground(s *shell.Shell, job state.AsyncJob) {
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		s.Host.Update(func() {
			st.publishExportJobOnUI(job)
			s.Host.Invalidate()
		})
	}
}
