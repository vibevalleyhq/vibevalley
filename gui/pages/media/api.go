package media

import (
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/protocol"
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

// Page owns UI state for the Media Library route on the MyGo main thread.
type Page struct {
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
}

// New constructs a Media Library page with default grid view and empty filters.
func New() *Page {
	return newPage()
}
