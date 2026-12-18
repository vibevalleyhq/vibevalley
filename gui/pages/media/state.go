// Package media implements the desktop Media Library page (grid/list gallery,
// generation studio, inspector, and media lifecycle actions).
package media

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// FilterKind filters media library jobs by modality.
type FilterKind string

const (
	FilterAll           FilterKind = "all"
	FilterImage         FilterKind = "image"
	FilterAudio         FilterKind = "audio"
	FilterSpeech        FilterKind = "speech"
	FilterUnderstanding FilterKind = "understanding"
)

// ViewMode selects gallery card grid vs. compact list layout.
type ViewMode string

const (
	ViewGrid ViewMode = "grid"
	ViewList ViewMode = "list"
)

// Page owns UI state for the Media Library route.
type Page struct {
	mu             sync.Mutex
	rev            *myui.Signal[uint64]
	Mode           ViewMode
	Filter         FilterKind
	Search         *myui.Signal[string]
	SelectedJobID  string
	StudioOpen     bool
	studioKind     *myui.Signal[string]
	instruction    *myui.Signal[string]
	busy           *myui.Signal[bool]
	library        []protocol.LibraryItem
	libraryRequest int
	previewPaths   map[string]*myui.Signal[string]
	libraryFailed  bool
	removed        *protocol.Attachment
	failed         bool
	PromptInput    *myui.Signal[string]
	VoiceInput     *myui.Signal[string]
	PathInput      *myui.Signal[string]
	LastStatus     string
	LastJobSeq     int64

	// activePlayer holds the currently opened native audio/video preview player in Inspector.
	activePlayerPath string
	activePlayer     *myui.VideoPlayer
	activePlayerErr  bool

	// Cross-page callback wired by Workbench to open images in the in-app Paper Lightbox.
	OnOpenImageLightbox func(s *shell.Shell, filePath, title string)
}

// Close releases any active native media preview player owned by the page.
func (pg *Page) Close() {
	if pg == nil {
		return
	}
	pg.mu.Lock()
	old := pg.activePlayer
	pg.activePlayer = nil
	pg.activePlayerPath = ""
	pg.activePlayerErr = false
	pg.mu.Unlock()
	if old != nil {
		old.Close()
	}
}

// New constructs a Media Library page with default grid view and empty filters.
func New() *Page {
	return &Page{
		rev:         myui.NewSignal(uint64(0)),
		studioKind:  myui.NewSignal("image"),
		instruction: myui.NewSignal(""),
		busy:        myui.NewSignal(false),
		Mode:        ViewGrid,
		Filter:      FilterAll,
		Search:      myui.NewSignal(""),
		PromptInput: myui.NewSignal(""),
		VoiceInput:  myui.NewSignal("6c3152b1-1d4f-4e49-ade3-09f447712fec"),
		PathInput:   myui.NewSignal(""),
	}
}

func (pg *Page) markViewDirty(s *shell.Shell) {
	if pg.rev != nil {
		pg.rev.Set(pg.rev.Peek() + 1)
	}
	if s != nil {
		s.MarkDirty()
	}
}

func (pg *Page) nextID(prefix string) string {
	pg.mu.Lock()
	pg.LastJobSeq++
	seq := pg.LastJobSeq
	pg.mu.Unlock()
	return fmt.Sprintf("%s-%d-%d", prefix, time.Now().UnixMilli(), seq)
}

// jobViewRow normalizes all 4 MediaJob union variants into a flat UI view model.
type jobViewRow struct {
	ID                                string
	Category                          FilterKind
	KindLabel                         string
	KindIcon                          string
	Prompt                            string
	Model                             string
	Connection                        string
	Phase                             string
	PhaseText                         string
	Problem                           string
	Source                            string
	DetailSummary                     string
	Attachment                        *protocol.Attachment
	InLibrary                         bool
	CanRelease, CanResume, CanCleanup bool
	CanCancel                         bool
	CanRetryDownload                  bool
	CreatedAt                         int64
	UpdatedAt                         int64
}

func flattenJob(job protocol.MediaJob) (jobViewRow, bool) {
	switch {
	case job.Image != nil:
		j := job.Image
		detail := locales.MediaImage()
		if j.Attachment != nil && j.Attachment.Name != "" {
			detail = j.Attachment.Name
		}
		return jobViewRow{
			ID:               j.Id,
			Category:         FilterImage,
			KindLabel:        locales.MediaImage(),
			KindIcon:         "image",
			Prompt:           j.Prompt,
			Model:            j.Model,
			Connection:       j.Connection,
			Phase:            string(j.Phase),
			PhaseText:        j.PhaseText,
			Problem:          j.Problem,
			Source:           string(j.Source.Kind),
			DetailSummary:    detail,
			Attachment:       j.Attachment,
			CanCancel:        j.CanCancel,
			CanRetryDownload: j.CanRetryDownload,
			CreatedAt:        j.CreatedAt,
			UpdatedAt:        j.UpdatedAt,
		}, true
	case job.Audio != nil:
		j := job.Audio
		detail := locales.MediaAudio() + " (" + string(j.Kind) + ")"
		if j.Format != nil {
			detail += " · " + string(*j.Format)
		}
		if j.Result != nil && j.Result.Text != "" {
			detail = j.Result.Text
		}
		return jobViewRow{
			ID:               j.Id,
			Category:         FilterAudio,
			KindLabel:        locales.MediaAudio(),
			KindIcon:         "audio",
			Prompt:           j.Prompt,
			Model:            j.Model,
			Connection:       j.Connection,
			Phase:            string(j.Phase),
			PhaseText:        j.PhaseText,
			Problem:          j.Problem,
			Source:           string(j.Source.Kind),
			DetailSummary:    detail,
			Attachment:       j.Attachment,
			CanRelease:       j.CanRelease,
			CanResume:        j.CanResume,
			CanCleanup:       j.CanCleanup,
			CanCancel:        j.CanCancel,
			CanRetryDownload: j.CanRetryDownload,
			CreatedAt:        j.CreatedAt,
			UpdatedAt:        j.UpdatedAt,
		}, true
	case job.Speech != nil:
		j := job.Speech
		detail := locales.MediaVoiceFormat(j.Voice, string(j.Format))
		return jobViewRow{
			ID:               j.Id,
			Category:         FilterSpeech,
			KindLabel:        locales.MediaSpeech(),
			KindIcon:         "audio",
			Prompt:           j.Prompt,
			Model:            j.Model,
			Connection:       j.Connection,
			Phase:            string(j.Phase),
			PhaseText:        j.PhaseText,
			Problem:          j.Problem,
			Source:           string(j.Source.Kind),
			DetailSummary:    detail,
			Attachment:       j.Attachment,
			CanRelease:       j.CanRelease,
			CanResume:        j.CanResume != nil && *j.CanResume,
			CanCancel:        j.CanCancel,
			CanRetryDownload: j.CanRetryDownload,
			CreatedAt:        j.CreatedAt,
			UpdatedAt:        j.UpdatedAt,
		}, true
	case job.Understanding != nil:
		j := job.Understanding
		detail := locales.MediaInputCleanup(strconv.Itoa(len(j.Inputs)), string(j.Cleanup))
		if j.Result != nil && j.Result.Text != "" {
			detail = j.Result.Text
		}
		return jobViewRow{
			ID:               j.Id,
			Category:         FilterUnderstanding,
			KindLabel:        locales.MediaUnderstand(),
			KindIcon:         "understand",
			Prompt:           j.Prompt,
			Model:            j.Model,
			Connection:       j.Connection,
			Phase:            string(j.Phase),
			PhaseText:        j.PhaseText,
			Problem:          j.Problem,
			Source:           string(j.Source.Kind),
			DetailSummary:    detail,
			CanCleanup:       j.CanCleanup,
			CanCancel:        j.CanCancel,
			CanRetryDownload: false,
			CreatedAt:        j.CreatedAt,
			UpdatedAt:        j.UpdatedAt,
		}, true
	default:
		return jobViewRow{}, false
	}
}

func (pg *Page) snapshotRows(s *shell.Shell) (ViewMode, []jobViewRow, *jobViewRow) {
	ops := s.Bridge.Ops()
	var rawJobs []protocol.MediaJob
	if ops.Media != nil {
		rawJobs = *ops.Media
	}
	allRows := make([]jobViewRow, 0, len(rawJobs))
	for _, j := range rawJobs {
		if row, ok := flattenJob(j); ok {
			allRows = append(allRows, row)
		}
	}
	pg.mu.Lock()
	allRows = includeLibrary(allRows, pg.library)
	mode := pg.Mode
	filter := pg.Filter
	query := strings.ToLower(strings.TrimSpace(pg.Search.Get()))
	selectedID := pg.SelectedJobID
	pg.mu.Unlock()
	filtered := make([]jobViewRow, 0, len(allRows))
	for _, r := range allRows {
		if filter != FilterAll && r.Category != filter && (filter != FilterAudio || r.Attachment == nil || !strings.HasPrefix(r.Attachment.Type, "audio/")) {
			continue
		}
		if query != "" {
			hay := strings.ToLower(r.ID + " " + r.Prompt + " " + r.Model + " " + r.KindLabel + " " + r.Phase)
			if !strings.Contains(hay, query) {
				continue
			}
		}
		filtered = append(filtered, r)
	}
	var selectedRow *jobViewRow
	for i := range filtered {
		if filtered[i].ID == selectedID {
			selectedRow = &filtered[i]
			break
		}
	}
	if selectedRow == nil && len(filtered) > 0 {
		selectedRow = &filtered[0]
		pg.mu.Lock()
		pg.SelectedJobID = selectedRow.ID
		pg.mu.Unlock()
	}
	return mode, filtered, selectedRow
}

// statusBadge maps all 11 media job states (8 MediaPhase + 3 MediaUnderstandingPhase)
// to canonical labels and semantic TagTones.
func statusBadge(phase string) (string, design.TagTone) {
	switch strings.ToLower(strings.TrimSpace(phase)) {
	case string(protocol.MediaUnderstandingPhaseAuthorized):
		return "Authorized", design.TagToneInfo
	case string(protocol.MediaPhaseQueued):
		return "Queued", design.TagToneNeutral
	case string(protocol.MediaUnderstandingPhaseUploading):
		return "Uploading", design.TagToneInfo
	case string(protocol.MediaPhaseGenerating):
		return "Generating", design.TagToneWait
	case string(protocol.MediaPhaseDownloading):
		return "Downloading", design.TagToneInfo
	case string(protocol.MediaPhaseReady):
		return "Ready", design.TagToneOk
	case string(protocol.MediaUnderstandingPhaseIncomplete):
		return "Incomplete", design.TagToneWait
	case string(protocol.MediaPhaseFailed):
		return "Failed", design.TagToneBad
	case string(protocol.MediaPhaseDownloadFailed):
		return "Download Failed", design.TagToneBad
	case string(protocol.MediaPhaseCanceled):
		return "Canceled", design.TagToneNeutral
	case string(protocol.MediaPhaseUnknown):
		return "Unknown", design.TagToneWait
	default:
		return "Unknown", design.TagToneWait
	}
}

func statusDisplay(canonical string) string {
	switch canonical {
	case "Authorized":
		return locales.MediaStatusAuthorized()
	case "Queued":
		return locales.MediaStatusQueued()
	case "Uploading":
		return locales.MediaStatusUploading()
	case "Generating":
		return locales.MediaStatusGenerating()
	case "Downloading":
		return locales.MediaStatusDownloading()
	case "Ready":
		return locales.MediaStatusReady()
	case "Incomplete":
		return locales.MediaStatusIncomplete()
	case "Failed":
		return locales.MediaStatusFailed()
	case "Download Failed":
		return locales.MediaStatusDownloadFailed()
	case "Canceled":
		return locales.MediaStatusCanceled()
	default:
		return locales.MediaStatusUnknown()
	}
}

func cardAccent(p design.Palette, cat FilterKind) style.Color {
	switch cat {
	case FilterImage:
		return p.OkSoft
	case FilterAudio:
		return p.WarnSoft
	case FilterSpeech:
		return p.InfoSoft
	default:
		return p.VioletSoft
	}
}
