// Package vfs provides fast .gitignore-aware parallel directory walking,
// fuzzy file indexing, parallel literal/regex content search, safe bounded
// file loading, language-aware LOC counting, and cross-platform directory
// watching (purego macOS FSEvents + fsnotify on Linux/Windows).
//
// Zero internal/* dependencies. Compiles with CGO_ENABLED=0 on darwin, linux,
// and windows.
package vfs

import "fmt"

// ErrorKind classifies filesystem, watcher, and search pattern errors.
type ErrorKind uint8

const (
	ErrIO ErrorKind = iota
	ErrWatch
	ErrPattern
)

// Error represents a kit/vfs operation failure.
type Error struct {
	Kind  ErrorKind
	Msg   string
	Cause error
}

func (e *Error) Error() string {
	switch e.Kind {
	case ErrIO:
		return fmt.Sprintf("io: %s", e.Msg)
	case ErrWatch:
		return fmt.Sprintf("watch: %s", e.Msg)
	case ErrPattern:
		return fmt.Sprintf("invalid search pattern: %s", e.Msg)
	default:
		return e.Msg
	}
}

func (e *Error) Unwrap() error { return e.Cause }

func ioErr(path string, err any) error {
	var cause error
	if ce, ok := err.(error); ok {
		cause = ce
	}
	return &Error{Kind: ErrIO, Msg: fmt.Sprintf("%s: %v", path, err), Cause: cause}
}

func watchErr(err any) error {
	var cause error
	if ce, ok := err.(error); ok {
		cause = ce
	}
	return &Error{Kind: ErrWatch, Msg: fmt.Sprintf("%v", err), Cause: cause}
}

func patternErr(err error) error {
	return &Error{Kind: ErrPattern, Msg: err.Error(), Cause: err}
}

// EntryKind classifies a directory entry.
type EntryKind uint8

const (
	EntryDir EntryKind = iota
	EntryFile
	EntrySymlink
)

// Entry represents a single child entry returned by ListDir.
type Entry struct {
	Path    string
	Name    string
	Kind    EntryKind
	Ignored bool
	Hidden  bool
}

// FsChangeKind classifies a filesystem change event.
type FsChangeKind uint8

const (
	ChangeCreated FsChangeKind = iota
	ChangeModified
	ChangeRemoved
)

// FsChange represents one coalesced filesystem change delivered by Watcher.
type FsChange struct {
	Path string
	Kind FsChangeKind
}

// FuzzyMatch is a single ranked result from FileIndex.Query.
type FuzzyMatch struct {
	// Path is relative to the index root, '/'-separated.
	Path  string
	Score uint32
	// Indices are rune (character) indices in Path that matched.
	Indices []uint32
}

// ByteRange is a half-open [Start, End) byte range within a line.
type ByteRange struct {
	Start int
	End   int
}

// ContextLine holds a surrounding line before or after a SearchHit.
type ContextLine struct {
	LineNo uint32
	Line   string
}

// SearchOptions configures content search behavior.
type SearchOptions struct {
	Regex         bool
	CaseSensitive bool
	WholeWord     bool
	// MaxResults stops after this many matching lines (0 = unlimited).
	MaxResults int
	// ContextLines sets symmetric before/after context lines when > 0.
	ContextLines  int
	BeforeContext int
	AfterContext  int
	// MaxFileSize skips files larger than this byte threshold (0 = unlimited).
	MaxFileSize int64
	// MaxDepth limits directory traversal depth (0 = unlimited).
	MaxDepth int
}

// SearchHit represents one matching line from Search.
type SearchHit struct {
	Path   string
	LineNo uint32
	Line   string
	Ranges []ByteRange
	Before []ContextLine
	After  []ContextLine
}

// FileContentKind classifies a loaded file's content.
type FileContentKind uint8

const (
	ContentText FileContentKind = iota
	ContentImage
	ContentBinary
	ContentTooLarge
)

// Language identifies a canonical syntax-highlighting language name.
type Language string

// FileContent is the classified result of LoadFile.
type FileContent struct {
	Kind     FileContentKind
	Text     string
	Language Language
	Path     string
	Size     uint64
}

// HighlightKind identifies a syntax token category.
type HighlightKind uint8

const (
	HighlightKeyword HighlightKind = iota
	HighlightFunction
	HighlightType
	HighlightVariable
	HighlightProperty
	HighlightConstant
	HighlightString
	HighlightNumber
	HighlightComment
	HighlightOperator
	HighlightPunctuation
	HighlightAttribute
	HighlightTag
	HighlightHeading
	HighlightEmphasis
	HighlightLink
)

// HighlightSpan maps a byte range on a line to a HighlightKind.
type HighlightSpan struct {
	Range ByteRange
	Kind  HighlightKind
}

// LocStat summarizes file and line counts for a single programming language.
type LocStat struct {
	Name     string
	Files    int
	Code     int
	Comments int
	Blanks   int
}
