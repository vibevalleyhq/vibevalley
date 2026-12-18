package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// NoteType represents the four consolidated note primitives (doc, base, canvas, media).
type NoteType string

const (
	NoteTypeDoc    NoteType = "doc"
	NoteTypeBase   NoteType = "base"
	NoteTypeCanvas NoteType = "canvas"
	NoteTypeMedia  NoteType = "media"
)

var AllNoteTypes = []NoteType{
	NoteTypeDoc,
	NoteTypeBase,
	NoteTypeCanvas,
	NoteTypeMedia,
}

func ParseNoteType(s string) (NoteType, bool) {
	return ParseWireEnum(s, AllNoteTypes)
}

func (t *NoteType) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "NoteType", ParseNoteType, t)
}

// NoteTypeSpec is the static directory layout specification for one of the 4 NoteType primitives.
type NoteTypeSpec struct {
	NoteType     NoteType `json:"noteType"`
	Slug         string   `json:"slug"`
	EntryPath    string   `json:"entryPath"`
	EntryMime    string   `json:"entryMime"`
	DefaultDirs  []string `json:"defaultDirs"`
	ExportSuffix string   `json:"exportSuffix"`
}

var allNoteTypeSpecs = []NoteTypeSpec{
	{
		NoteType:     NoteTypeDoc,
		Slug:         "doc",
		EntryPath:    "structure/doc.json",
		EntryMime:    "application/json",
		DefaultDirs:  []string{"structure", "asset"},
		ExportSuffix: ".md",
	},
	{
		NoteType:     NoteTypeBase,
		Slug:         "base",
		EntryPath:    "structure/base.json",
		EntryMime:    "application/json",
		DefaultDirs:  []string{"structure", "asset"},
		ExportSuffix: ".base.json",
	},
	{
		NoteType:     NoteTypeCanvas,
		Slug:         "canvas",
		EntryPath:    "structure/board.json",
		EntryMime:    "application/json",
		DefaultDirs:  []string{"structure", "asset"},
		ExportSuffix: ".canvas.json",
	},
	{
		NoteType:     NoteTypeMedia,
		Slug:         "media",
		EntryPath:    "structure/media.json",
		EntryMime:    "application/json",
		DefaultDirs:  []string{"structure", "asset", "asset/audio", "asset/video", "asset/image"},
		ExportSuffix: ".media.json",
	},
}

// AllNoteTypeSpecs returns all 4 canonical note type specifications in AllNoteTypes order.
func AllNoteTypeSpecs() []NoteTypeSpec {
	out := make([]NoteTypeSpec, len(allNoteTypeSpecs))
	for i, s := range allNoteTypeSpecs {
		s.DefaultDirs = append([]string(nil), s.DefaultDirs...)
		out[i] = s
	}
	return out
}

// TypeSpec returns the canonical directory specification for noteType.
func TypeSpec(noteType NoteType) NoteTypeSpec {
	switch noteType {
	case NoteTypeDoc:
		return allNoteTypeSpecs[0]
	case NoteTypeBase:
		return allNoteTypeSpecs[1]
	case NoteTypeCanvas:
		return allNoteTypeSpecs[2]
	case NoteTypeMedia:
		return allNoteTypeSpecs[3]
	default:
		return allNoteTypeSpecs[0]
	}
}

type NoteFileEncoding string

const (
	NoteFileEncodingUtf8   NoteFileEncoding = "utf8"
	NoteFileEncodingBase64 NoteFileEncoding = "base64"
)

var AllNoteFileEncodings = []NoteFileEncoding{
	NoteFileEncodingUtf8,
	NoteFileEncodingBase64,
}

func ParseNoteFileEncoding(s string) (NoteFileEncoding, bool) {
	return ParseWireEnum(s, AllNoteFileEncodings)
}

func (e *NoteFileEncoding) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "NoteFileEncoding", ParseNoteFileEncoding, e)
}

type NoteCard struct {
	ID       NoteId   `json:"id"`
	Title    string   `json:"title"`
	NoteType NoteType `json:"noteType"`
	Version  int64    `json:"version"`
	Note     string   `json:"note"`
}

type NoteVersion struct {
	Version int64  `json:"version"`
	Size    int64  `json:"size"`
	Note    string `json:"note"`
	By      string `json:"by"`
	ByName  string `json:"byName"`
	At      int64  `json:"at"`
}

type NoteCover struct {
	Path      string    `json:"path"`
	Url       string    `json:"url"`
	Mime      string    `json:"mime"`
	Seq       int64     `json:"seq"`
	Width     *uint32   `json:"width,omitempty"`
	Height    *uint32   `json:"height,omitempty"`
	AssetPath *string   `json:"assetPath,omitempty"`
	FocalY    *JsNumber `json:"focalY,omitempty"`
	Source    *string   `json:"source,omitempty"`
	Prompt    *string   `json:"prompt,omitempty"`
	UpdatedAt int64     `json:"updatedAt"`
}

type NoteCoverSetRequest struct {
	ID        NoteId    `json:"id"`
	Seq       *int64    `json:"seq,omitempty"`
	Mime      *string   `json:"mime,omitempty"`
	Data      *string   `json:"data,omitempty"`
	Width     *uint32   `json:"width,omitempty"`
	Height    *uint32   `json:"height,omitempty"`
	AssetPath *string   `json:"assetPath,omitempty"`
	FocalY    *JsNumber `json:"focalY,omitempty"`
	Source    *string   `json:"source,omitempty"`
	Prompt    *string   `json:"prompt,omitempty"`
	Clear     *bool     `json:"clear,omitempty"`
}

type NoteAssetImportRequest struct {
	ID               NoteId    `json:"id"`
	SourcePath       *string   `json:"sourcePath,omitempty"`
	AttachmentId     *string   `json:"attachmentId,omitempty"`
	MediaJobId       *string   `json:"mediaJobId,omitempty"`
	Url              *string   `json:"url,omitempty"`
	TargetPath       *string   `json:"targetPath,omitempty"`
	AppendMediaBlock *bool     `json:"appendMediaBlock,omitempty"`
	AfterBlockId     *string   `json:"afterBlockId,omitempty"`
	SetAsCover       *bool     `json:"setAsCover,omitempty"`
	FocalY           *JsNumber `json:"focalY,omitempty"`
	Source           *string   `json:"source,omitempty"`
	Prompt           *string   `json:"prompt,omitempty"`
	Caption          *string   `json:"caption,omitempty"`
	Origin           *string   `json:"origin,omitempty"`
}

type NoteAssetImportResult struct {
	Note            Note         `json:"note"`
	AssetPath       string       `json:"assetPath"`
	File            NoteFileMeta `json:"file"`
	Cover           *NoteCover   `json:"cover,omitempty"`
	AppendedBlockId *string      `json:"appendedBlockId,omitempty"`
}

type NoteExportPreset string

const (
	NoteExportPresetDoc    NoteExportPreset = "doc"
	NoteExportPresetSlides NoteExportPreset = "slides"
)

var AllNoteExportPresets = []NoteExportPreset{
	NoteExportPresetDoc,
	NoteExportPresetSlides,
}

func ParseNoteExportPreset(s string) (NoteExportPreset, bool) {
	return ParseWireEnum(s, AllNoteExportPresets)
}

func (p *NoteExportPreset) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "NoteExportPreset", ParseNoteExportPreset, p)
}

type NoteExportHtmlRequest struct {
	ID                  NoteId            `json:"id"`
	Version             *int64            `json:"version,omitempty"`
	Preset              *NoteExportPreset `json:"preset,omitempty"`
	IncludeSpeakerNotes *bool             `json:"includeSpeakerNotes,omitempty"`
	Print               *bool             `json:"print,omitempty"`
}

type NoteExportHtmlResult struct {
	Path     string `json:"path"`
	Url      string `json:"url"`
	Filename string `json:"filename"`
	Bytes    uint64 `json:"bytes"`
}

type NotePreviewOutlineItem struct {
	Depth   uint32 `json:"depth"`
	Text    string `json:"text"`
	Kind    string `json:"kind"`
	Checked *bool  `json:"checked,omitempty"`
}

type NotePreviewSwatch struct {
	Name  string  `json:"name"`
	Light string  `json:"light"`
	Dark  *string `json:"dark,omitempty"`
}

type NotePreviewKpi struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type NotePreviewMinimapShape struct {
	X     JsNumber `json:"x"`
	Y     JsNumber `json:"y"`
	W     JsNumber `json:"w"`
	H     JsNumber `json:"h"`
	Kind  string   `json:"kind"`
	Label *string  `json:"label,omitempty"`
}

type NotePreviewTag string

const (
	NotePreviewTagDoc    NotePreviewTag = "doc"
	NotePreviewTagBase   NotePreviewTag = "base"
	NotePreviewTagCanvas NotePreviewTag = "canvas"
	NotePreviewTagMedia  NotePreviewTag = "media"
)

type NotePreviewDoc struct {
	Heading    *string                  `json:"heading,omitempty"`
	Excerpt    string                   `json:"excerpt"`
	BlockCount uint32                   `json:"blockCount"`
	SlideCount uint32                   `json:"slideCount"`
	Outline    []NotePreviewOutlineItem `json:"outline"`
}

type NotePreviewBase struct {
	SheetName *string    `json:"sheetName,omitempty"`
	Columns   []string   `json:"columns"`
	Rows      [][]string `json:"rows"`
	TotalRows uint32     `json:"totalRows"`
	TotalCols uint32     `json:"totalCols"`
}

type NotePreviewCanvas struct {
	Shapes    []NotePreviewMinimapShape `json:"shapes"`
	NodeCount uint32                    `json:"nodeCount"`
	Theme     *string                   `json:"theme,omitempty"`
}

type NotePreviewMedia struct {
	MediaKind   string    `json:"mediaKind"`
	Caption     *string   `json:"caption,omitempty"`
	DurationSec *JsNumber `json:"durationSec,omitempty"`
	FrameAsset  *string   `json:"frameAsset,omitempty"`
	FramePath   *string   `json:"framePath,omitempty"`
}

// NotePreview is internally tagged by "_tag" (doc | base | canvas | media).
type NotePreview struct {
	Tag    NotePreviewTag
	Doc    *NotePreviewDoc
	Base   *NotePreviewBase
	Canvas *NotePreviewCanvas
	Media  *NotePreviewMedia
}

func (p NotePreview) MarshalJSON() ([]byte, error) {
	switch p.Tag {
	case NotePreviewTagDoc:
		if p.Doc == nil {
			return nil, errors.New("NotePreview(doc): nil payload")
		}
		cp := *p.Doc
		cp.Outline = NonNilSlice(cp.Outline)
		return MarshalTaggedValue("_tag", p.Tag, cp)
	case NotePreviewTagBase:
		if p.Base == nil {
			return nil, errors.New("NotePreview(base): nil payload")
		}
		cp := *p.Base
		cp.Columns = NonNilSlice(cp.Columns)
		rows := NonNilSlice(cp.Rows)
		cp.Rows = make([][]string, len(rows))
		for i, r := range rows {
			cp.Rows[i] = NonNilSlice(r)
		}
		return MarshalTaggedValue("_tag", p.Tag, cp)
	case NotePreviewTagCanvas:
		if p.Canvas == nil {
			return nil, errors.New("NotePreview(canvas): nil payload")
		}
		cp := *p.Canvas
		cp.Shapes = NonNilSlice(cp.Shapes)
		return MarshalTaggedValue("_tag", p.Tag, cp)
	case NotePreviewTagMedia:
		return MarshalTagged("NotePreview", "_tag", p.Tag, p.Media)
	default:
		return nil, fmt.Errorf("NotePreview: invalid _tag %q", p.Tag)
	}
}

func (p *NotePreview) UnmarshalJSON(data []byte) error {
	var hdr struct {
		Tag NotePreviewTag `json:"_tag"`
	}
	if err := json.Unmarshal(data, &hdr); err != nil {
		return err
	}
	*p = NotePreview{Tag: hdr.Tag}
	switch hdr.Tag {
	case NotePreviewTagDoc:
		return UnmarshalTagged(data, &p.Doc)
	case NotePreviewTagBase:
		return UnmarshalTagged(data, &p.Base)
	case NotePreviewTagCanvas:
		return UnmarshalTagged(data, &p.Canvas)
	case NotePreviewTagMedia:
		return UnmarshalTagged(data, &p.Media)
	default:
		return fmt.Errorf("NotePreview: invalid _tag %q", hdr.Tag)
	}
}

type Note struct {
	ID        NoteId        `json:"id"`
	Title     string        `json:"title"`
	NoteType  NoteType      `json:"noteType"`
	ParentId  *NoteId       `json:"parentId,omitempty"`
	SortOrder int64         `json:"sortOrder"`
	InTree    *bool         `json:"inTree,omitempty"`
	By        string        `json:"by"`
	ByName    string        `json:"byName"`
	Version   int64         `json:"version"`
	Seq       int64         `json:"seq"`
	Versions  []NoteVersion `json:"versions"`
	At        int64         `json:"at"`
	Updated   int64         `json:"updated"`
	Preview   *NotePreview  `json:"preview,omitempty"`
	Cover     *NoteCover    `json:"cover,omitempty"`
}

func (n Note) MarshalJSON() ([]byte, error) {
	type alias Note
	cp := alias(n)
	cp.Versions = NonNilSlice(cp.Versions)
	return json.Marshal(cp)
}

type NoteFileMeta struct {
	Path      string `json:"path"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	Hash      string `json:"hash"`
	UpdatedAt int64  `json:"updatedAt"`
}

type NoteFileListRequest struct {
	ID     NoteId  `json:"id"`
	Prefix *string `json:"prefix,omitempty"`
}

type NoteFileListResult struct {
	NoteId NoteId         `json:"noteId"`
	Seq    int64          `json:"seq"`
	Files  []NoteFileMeta `json:"files"`
}

func (r NoteFileListResult) MarshalJSON() ([]byte, error) {
	type alias NoteFileListResult
	r.Files = NonNilSlice(r.Files)
	return json.Marshal(alias(r))
}

type NoteFileGetRequest struct {
	ID      NoteId `json:"id"`
	Path    string `json:"path"`
	Version *int64 `json:"version,omitempty"`
}

type NoteFileContent struct {
	NoteId    NoteId           `json:"noteId"`
	Path      string           `json:"path"`
	Mime      string           `json:"mime"`
	Encoding  NoteFileEncoding `json:"encoding"`
	Content   string           `json:"content"`
	Size      int64            `json:"size"`
	Hash      string           `json:"hash"`
	UpdatedAt int64            `json:"updatedAt"`
}

type NoteFileWriteItem struct {
	Path         string            `json:"path"`
	Content      string            `json:"content"`
	Encoding     *NoteFileEncoding `json:"encoding,omitempty"`
	Mime         *string           `json:"mime,omitempty"`
	ExpectedHash *string           `json:"expectedHash,omitempty"`
}

type NoteFileWriteRequest struct {
	ID       NoteId              `json:"id"`
	Files    []NoteFileWriteItem `json:"files"`
	Origin   *string             `json:"origin,omitempty"`
	Summary  *string             `json:"summary,omitempty"`
	Announce *bool               `json:"announce,omitempty"`
}

func (r NoteFileWriteRequest) MarshalJSON() ([]byte, error) {
	type alias NoteFileWriteRequest
	cp := alias(r)
	cp.Files = NonNilSlice(cp.Files)
	return json.Marshal(cp)
}

type NoteFileWriteResult struct {
	NoteId      NoteId         `json:"noteId"`
	Seq         int64          `json:"seq"`
	Files       []NoteFileMeta `json:"files"`
	Frontiers   *string        `json:"frontiers,omitempty"`
	Suggestions *[]Suggestion  `json:"suggestions,omitempty"`
}

func (r NoteFileWriteResult) MarshalJSON() ([]byte, error) {
	type alias NoteFileWriteResult
	cp := alias(r)
	cp.Files = NonNilSlice(cp.Files)
	return json.Marshal(cp)
}

type NoteFileDeleteRequest struct {
	ID      NoteId  `json:"id"`
	Path    string  `json:"path"`
	Origin  *string `json:"origin,omitempty"`
	Summary *string `json:"summary,omitempty"`
}

type NoteFileDeleteResult struct {
	NoteId    NoteId  `json:"noteId"`
	Seq       int64   `json:"seq"`
	Path      string  `json:"path"`
	Frontiers *string `json:"frontiers,omitempty"`
}

type NoteTypeInfo struct {
	Type       NoteType `json:"type"`
	Title      string   `json:"title"`
	Summary    string   `json:"summary"`
	Entry      string   `json:"entry"`
	References []string `json:"references"`
}

func (i NoteTypeInfo) MarshalJSON() ([]byte, error) {
	type alias NoteTypeInfo
	cp := alias(i)
	cp.References = NonNilSlice(cp.References)
	return json.Marshal(cp)
}

type NoteTypeReadRequest struct {
	Type      NoteType `json:"type"`
	Reference *string  `json:"reference,omitempty"`
}

// NoteTypeGuide always serializes `reference` (null when absent) per Rust #[serialize_always].
type NoteTypeGuide struct {
	Type       NoteType `json:"type"`
	Title      string   `json:"title"`
	Reference  *string  `json:"reference"`
	Content    string   `json:"content"`
	References []string `json:"references"`
}

func (g NoteTypeGuide) MarshalJSON() ([]byte, error) {
	type alias NoteTypeGuide
	cp := alias(g)
	cp.References = NonNilSlice(cp.References)
	return json.Marshal(cp)
}

type NoteViewContext struct {
	NoteId         NoteId    `json:"noteId"`
	NoteType       NoteType  `json:"noteType"`
	Title          string    `json:"title"`
	Seq            *int64    `json:"seq,omitempty"`
	Version        *int64    `json:"version,omitempty"`
	ActivePath     *string   `json:"activePath,omitempty"`
	SlideId        *string   `json:"slideId,omitempty"`
	SlideIndex     *int64    `json:"slideIndex,omitempty"`
	Time           *JsNumber `json:"time,omitempty"`
	ActiveArtboard *string   `json:"activeArtboard,omitempty"`
	ActiveDataset  *string   `json:"activeDataset,omitempty"`
	ActiveTab      *string   `json:"activeTab,omitempty"`
	SelectedIds    *[]string `json:"selectedIds,omitempty"`
	Summary        *string   `json:"summary,omitempty"`
}

type NoteRequest struct {
	Title     string               `json:"title"`
	NoteType  NoteType             `json:"noteType"`
	ParentId  *NoteId              `json:"parentId,omitempty"`
	SortOrder *int64               `json:"sortOrder,omitempty"`
	InTree    *bool                `json:"inTree,omitempty"`
	Content   *string              `json:"content,omitempty"`
	Markdown  *string              `json:"markdown,omitempty"`
	Files     *[]NoteFileWriteItem `json:"files,omitempty"`
	Announce  *bool                `json:"announce,omitempty"`
	Note      *string              `json:"note,omitempty"`
	Channel   *string              `json:"channel,omitempty"`
	Issue     *string              `json:"issue,omitempty"`
}

type NoteVersionRequest struct {
	ID      NoteId  `json:"id"`
	Content *string `json:"content,omitempty"`
	Note    *string `json:"note,omitempty"`
}

type NoteUpdateRequest struct {
	ID        NoteId  `json:"id"`
	Title     *string `json:"title,omitempty"`
	ParentId  *string `json:"parentId,omitempty"`
	SortOrder *int64  `json:"sortOrder,omitempty"`
	InTree    *bool   `json:"inTree,omitempty"`
	Issue     *string `json:"issue,omitempty"`
}

type NoteListRequest struct {
	Channel  *string   `json:"channel,omitempty"`
	Issue    *string   `json:"issue,omitempty"`
	NoteType *NoteType `json:"noteType,omitempty"`
	ParentId *NoteId   `json:"parentId,omitempty"`
}

type NoteReadRequest struct {
	ID      NoteId `json:"id"`
	Version *int64 `json:"version,omitempty"`
}

type NoteContent struct {
	Version int64  `json:"version"`
	Content string `json:"content"`
}

type NoteGetInput struct {
	ID NoteId `json:"id"`
}

type NoteDeleteInput struct {
	ID NoteId `json:"id"`
}

type NoteFollowPayload struct {
	ID    NoteId `json:"id"`
	After int64  `json:"after"`
}

type NoteEventTag string

const (
	NoteEventTagFiles NoteEventTag = "Files"
	NoteEventTagReset NoteEventTag = "Reset"
)

type NoteEventFiles struct {
	Seq       int64          `json:"seq"`
	Files     []NoteFileMeta `json:"files"`
	Deleted   []string       `json:"deleted"`
	Origin    *string        `json:"origin,omitempty"`
	Frontiers *string        `json:"frontiers,omitempty"`
}

// NoteEvent is internally tagged by "_tag" (Files | Reset).
type NoteEvent struct {
	Tag   NoteEventTag
	Files *NoteEventFiles
}

func (f NoteEventFiles) MarshalJSON() ([]byte, error) {
	type alias NoteEventFiles
	f.Files = NonNilSlice(f.Files)
	f.Deleted = NonNilSlice(f.Deleted)
	return json.Marshal(alias(f))
}

func (e NoteEvent) MarshalJSON() ([]byte, error) {
	switch e.Tag {
	case NoteEventTagFiles:
		return MarshalTagged("NoteEvent", "_tag", e.Tag, e.Files)
	case NoteEventTagReset:
		return MarshalTagOnly("_tag", e.Tag)
	default:
		return nil, fmt.Errorf("NoteEvent: invalid _tag %q", e.Tag)
	}
}

func (e *NoteEvent) UnmarshalJSON(data []byte) error {
	tag, err := UnmarshalUnderscoreTag[NoteEventTag](data)
	if err != nil {
		return err
	}
	*e = NoteEvent{Tag: tag}
	switch tag {
	case NoteEventTagFiles:
		return UnmarshalTagged(data, &e.Files)
	case NoteEventTagReset:
		return nil
	default:
		return fmt.Errorf("NoteEvent: invalid _tag %q", tag)
	}
}

// ---------------------------------------------------------------------------
// Suggestions
// ---------------------------------------------------------------------------

type SuggestionStatus string

const (
	SuggestionStatusOpen     SuggestionStatus = "open"
	SuggestionStatusAccepted SuggestionStatus = "accepted"
	SuggestionStatusRejected SuggestionStatus = "rejected"
)

var AllSuggestionStatuses = []SuggestionStatus{
	SuggestionStatusOpen,
	SuggestionStatusAccepted,
	SuggestionStatusRejected,
}

func ParseSuggestionStatus(s string) (SuggestionStatus, bool) {
	return ParseWireEnum(s, AllSuggestionStatuses)
}

func (s *SuggestionStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SuggestionStatus", ParseSuggestionStatus, s)
}

type SuggestionChange struct {
	Content *string `json:"content,omitempty"`
	Patch   *string `json:"patch,omitempty"`
	Target  *string `json:"target,omitempty"`
	Delete  *bool   `json:"delete,omitempty"`
	Summary *string `json:"summary,omitempty"`
}

type Suggestion struct {
	ID          SuggestionId     `json:"id"`
	NoteId      NoteId           `json:"noteId"`
	Path        string           `json:"path"`
	Author      string           `json:"author"`
	BaseRev     int64            `json:"baseRev"`
	BaseHash    *string          `json:"baseHash,omitempty"`
	Change      SuggestionChange `json:"change"`
	Status      SuggestionStatus `json:"status"`
	CreatedAt   int64            `json:"createdAt"`
	ResolvedAt  *int64           `json:"resolvedAt,omitempty"`
	ResolvedBy  *string          `json:"resolvedBy,omitempty"`
	CursorStart *string          `json:"cursorStart,omitempty"`
	CursorEnd   *string          `json:"cursorEnd,omitempty"`
	StartOffset *uint32          `json:"startOffset,omitempty"`
	EndOffset   *uint32          `json:"endOffset,omitempty"`
}

type SuggestionCreate struct {
	Path        string           `json:"path"`
	BaseRev     int64            `json:"baseRev"`
	BaseHash    *string          `json:"baseHash,omitempty"`
	Change      SuggestionChange `json:"change"`
	CursorStart *string          `json:"cursorStart,omitempty"`
	CursorEnd   *string          `json:"cursorEnd,omitempty"`
	StartOffset *uint32          `json:"startOffset,omitempty"`
	EndOffset   *uint32          `json:"endOffset,omitempty"`
}

type SuggestionEventKind string

const (
	SuggestionEventKindSuggestions SuggestionEventKind = "Suggestions"
)

var AllSuggestionEventKinds = []SuggestionEventKind{
	SuggestionEventKindSuggestions,
}

func ParseSuggestionEventKind(s string) (SuggestionEventKind, bool) {
	if SuggestionEventKind(s) == SuggestionEventKindSuggestions {
		return SuggestionEventKindSuggestions, true
	}
	return "", false
}

func (k *SuggestionEventKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SuggestionEventKind", ParseSuggestionEventKind, k)
}

type SuggestionEvent struct {
	Tag         SuggestionEventKind `json:"_tag"`
	Suggestions []Suggestion        `json:"suggestions"`
}

func (e SuggestionEvent) MarshalJSON() ([]byte, error) {
	type alias SuggestionEvent
	e.Suggestions = NonNilSlice(e.Suggestions)
	return json.Marshal(alias(e))
}

type NoteSuggestionListInput struct {
	ID NoteId `json:"id"`
}

type NoteSuggestionCreateInput struct {
	ID          NoteId           `json:"id"`
	Path        string           `json:"path"`
	BaseRev     int64            `json:"baseRev"`
	BaseHash    *string          `json:"baseHash,omitempty"`
	Change      SuggestionChange `json:"change"`
	CursorStart *string          `json:"cursorStart,omitempty"`
	CursorEnd   *string          `json:"cursorEnd,omitempty"`
	StartOffset *uint32          `json:"startOffset,omitempty"`
	EndOffset   *uint32          `json:"endOffset,omitempty"`
}

type NoteSuggestionAcceptInput struct {
	ID         NoteId       `json:"id"`
	Suggestion SuggestionId `json:"suggestion"`
}

type NoteSuggestionFollowPayload struct {
	ID NoteId `json:"id"`
}

// ---------------------------------------------------------------------------
// Presence, History & Collab
// ---------------------------------------------------------------------------

type NotePresenceKind string

const (
	NotePresenceKindCursor    NotePresenceKind = "cursor"
	NotePresenceKindSelection NotePresenceKind = "selection"
	NotePresenceKindHighlight NotePresenceKind = "highlight"
	NotePresenceKindViewport  NotePresenceKind = "viewport"
)

var AllNotePresenceKinds = []NotePresenceKind{
	NotePresenceKindCursor,
	NotePresenceKindSelection,
	NotePresenceKindHighlight,
	NotePresenceKindViewport,
}

func ParseNotePresenceKind(s string) (NotePresenceKind, bool) {
	return ParseWireEnum(s, AllNotePresenceKinds)
}

func (k *NotePresenceKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "NotePresenceKind", ParseNotePresenceKind, k)
}

// NoteCommentId uniquely identifies an inline note comment or reply.
type NoteCommentId = string

// NoteCommentStatus enumerates open vs resolved inline comment thread states.
type NoteCommentStatus string

const (
	NoteCommentStatusOpen     NoteCommentStatus = "open"
	NoteCommentStatusResolved NoteCommentStatus = "resolved"
)

var AllNoteCommentStatuses = []NoteCommentStatus{
	NoteCommentStatusOpen,
	NoteCommentStatusResolved,
}

func ParseNoteCommentStatus(s string) (NoteCommentStatus, bool) {
	return ParseWireEnum(s, AllNoteCommentStatuses)
}

func (s *NoteCommentStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "NoteCommentStatus", ParseNoteCommentStatus, s)
}

// NoteCommentReply is one threaded reply inside an inline NoteCommentThread.
type NoteCommentReply struct {
	ID         NoteCommentId `json:"id"`
	AuthorId   string        `json:"authorId"`
	AuthorName string        `json:"authorName"`
	AuthorKind ActorRefKind  `json:"authorKind"`
	Body       string        `json:"body"`
	Mentions   []ActorRef    `json:"mentions"`
	CreatedAt  int64         `json:"createdAt"`
}

func (r NoteCommentReply) MarshalJSON() ([]byte, error) {
	type alias NoteCommentReply
	r.Mentions = NonNilSlice(r.Mentions)
	return json.Marshal(alias(r))
}

// NoteCommentThread represents a persistent inline text comment anchored to a DocBlock
// character span via CRDT cursors, together with its discussion replies and resolution state.
type NoteCommentThread struct {
	ID          NoteCommentId      `json:"id"`
	NoteId      NoteId             `json:"noteId"`
	BlockId     string             `json:"blockId"`
	Quote       string             `json:"quote"`
	CursorStart *string            `json:"cursorStart,omitempty"`
	CursorEnd   *string            `json:"cursorEnd,omitempty"`
	StartOffset uint32             `json:"startOffset"`
	EndOffset   uint32             `json:"endOffset"`
	Orphaned    bool               `json:"orphaned"`
	AuthorId    string             `json:"authorId"`
	AuthorName  string             `json:"authorName"`
	AuthorKind  ActorRefKind       `json:"authorKind"`
	Body        string             `json:"body"`
	Mentions    []ActorRef         `json:"mentions"`
	Status      NoteCommentStatus  `json:"status"`
	CreatedAt   int64              `json:"createdAt"`
	UpdatedAt   int64              `json:"updatedAt"`
	ResolvedAt  *int64             `json:"resolvedAt,omitempty"`
	ResolvedBy  *string            `json:"resolvedBy,omitempty"`
	Replies     []NoteCommentReply `json:"replies"`
}

func (t NoteCommentThread) MarshalJSON() ([]byte, error) {
	type alias NoteCommentThread
	t.Mentions = NonNilSlice(t.Mentions)
	t.Replies = NonNilSlice(t.Replies)
	return json.Marshal(alias(t))
}

type NoteCommentListInput struct {
	ID NoteId `json:"id"`
}

type NoteCommentCreateInput struct {
	ID          NoteId        `json:"id"`
	BlockId     string        `json:"blockId"`
	StartOffset uint32        `json:"startOffset"`
	EndOffset   uint32        `json:"endOffset"`
	Quote       string        `json:"quote"`
	Body        string        `json:"body"`
	AuthorId    *string       `json:"authorId,omitempty"`
	AuthorName  *string       `json:"authorName,omitempty"`
	AuthorKind  *ActorRefKind `json:"authorKind,omitempty"`
}

type NoteCommentReplyInput struct {
	ID         NoteId        `json:"id"`
	CommentId  NoteCommentId `json:"commentId"`
	Body       string        `json:"body"`
	AuthorId   *string       `json:"authorId,omitempty"`
	AuthorName *string       `json:"authorName,omitempty"`
	AuthorKind *ActorRefKind `json:"authorKind,omitempty"`
}

type NoteCommentResolveInput struct {
	ID        NoteId        `json:"id"`
	CommentId NoteCommentId `json:"commentId"`
	Resolved  bool          `json:"resolved"`
}

type NoteCommentDeleteInput struct {
	ID        NoteId        `json:"id"`
	CommentId NoteCommentId `json:"commentId"`
}

type MediaAnnotationSeverity string

const (
	MediaAnnotationSeverityP0 MediaAnnotationSeverity = "p0"
	MediaAnnotationSeverityP1 MediaAnnotationSeverity = "p1"
	MediaAnnotationSeverityP2 MediaAnnotationSeverity = "p2"
	MediaAnnotationSeverityUx MediaAnnotationSeverity = "ux"
)

var AllMediaAnnotationSeverities = []MediaAnnotationSeverity{
	MediaAnnotationSeverityP0,
	MediaAnnotationSeverityP1,
	MediaAnnotationSeverityP2,
	MediaAnnotationSeverityUx,
}

func ParseMediaAnnotationSeverity(s string) (MediaAnnotationSeverity, bool) {
	return ParseWireEnum(s, AllMediaAnnotationSeverities)
}

func ParseMediaAnnotationSeverityLoose(raw string) (MediaAnnotationSeverity, bool) {
	return ParseMediaAnnotationSeverity(strings.ToLower(strings.TrimSpace(raw)))
}

func (s *MediaAnnotationSeverity) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaAnnotationSeverity", ParseMediaAnnotationSeverity, s)
}

type MediaAnnotationStatus string

const (
	MediaAnnotationStatusOpen     MediaAnnotationStatus = "open"
	MediaAnnotationStatusResolved MediaAnnotationStatus = "resolved"
)

var AllMediaAnnotationStatuses = []MediaAnnotationStatus{
	MediaAnnotationStatusOpen,
	MediaAnnotationStatusResolved,
}

func ParseMediaAnnotationStatus(s string) (MediaAnnotationStatus, bool) {
	return ParseWireEnum(s, AllMediaAnnotationStatuses)
}

func ParseMediaAnnotationStatusLoose(raw string) (MediaAnnotationStatus, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "open", "todo", "doing", "in_progress":
		return MediaAnnotationStatusOpen, true
	case "resolved", "done", "closed", "fixed":
		return MediaAnnotationStatusResolved, true
	default:
		return "", false
	}
}

func (s *MediaAnnotationStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaAnnotationStatus", ParseMediaAnnotationStatus, s)
}

type MediaAnnotationSide string

const (
	MediaAnnotationSideBefore MediaAnnotationSide = "before"
	MediaAnnotationSideAfter  MediaAnnotationSide = "after"
)

var AllMediaAnnotationSides = []MediaAnnotationSide{
	MediaAnnotationSideBefore,
	MediaAnnotationSideAfter,
}

func ParseMediaAnnotationSide(s string) (MediaAnnotationSide, bool) {
	return ParseWireEnum(s, AllMediaAnnotationSides)
}

func (s *MediaAnnotationSide) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaAnnotationSide", ParseMediaAnnotationSide, s)
}

type MediaAnnotationRect struct {
	X JsNumber `json:"x"`
	Y JsNumber `json:"y"`
	W JsNumber `json:"w"`
	H JsNumber `json:"h"`
}

type MediaAnnotationPoint struct {
	X JsNumber `json:"x"`
	Y JsNumber `json:"y"`
}

type MediaAnnotation struct {
	ID        string                  `json:"id"`
	Number    uint32                  `json:"number"`
	Kind      *MediaAnnotationKind    `json:"kind,omitempty"`
	Rect      MediaAnnotationRect     `json:"rect"`
	To        *MediaAnnotationPoint   `json:"to,omitempty"`
	Side      *MediaAnnotationSide    `json:"side,omitempty"`
	Severity  MediaAnnotationSeverity `json:"severity"`
	Title     string                  `json:"title"`
	Body      *string                 `json:"body,omitempty"`
	Status    MediaAnnotationStatus   `json:"status"`
	IssueId   *IssueId                `json:"issueId,omitempty"`
	BaseRowId *string                 `json:"baseRowId,omitempty"`
	Author    *string                 `json:"author,omitempty"`
	CreatedAt *int64                  `json:"createdAt,omitempty"`
	UpdatedAt *int64                  `json:"updatedAt,omitempty"`
}

type MediaAnnotationSummary struct {
	Total        uint32 `json:"total"`
	Open         uint32 `json:"open"`
	Resolved     uint32 `json:"resolved"`
	P0           uint32 `json:"p0"`
	P1           uint32 `json:"p1"`
	P2           uint32 `json:"p2"`
	Ux           uint32 `json:"ux"`
	LinkedRows   uint32 `json:"linkedRows"`
	LinkedIssues uint32 `json:"linkedIssues"`
}

type BaseAnnotationRef struct {
	NoteId       NoteId  `json:"noteId"`
	BlockId      string  `json:"blockId"`
	AnnotationId string  `json:"annotationId"`
	Number       *uint32 `json:"number,omitempty"`
}

type ReviewSyncDirection string

const (
	ReviewSyncDirectionDocToBase ReviewSyncDirection = "docToBase"
	ReviewSyncDirectionBaseToDoc ReviewSyncDirection = "baseToDoc"
)

var AllReviewSyncDirections = []ReviewSyncDirection{
	ReviewSyncDirectionDocToBase,
	ReviewSyncDirectionBaseToDoc,
}

func ParseReviewSyncDirection(s string) (ReviewSyncDirection, bool) {
	return ParseWireEnum(s, AllReviewSyncDirections)
}

func (d *ReviewSyncDirection) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ReviewSyncDirection", ParseReviewSyncDirection, d)
}

type NoteAnnotationUpsertRequest struct {
	ID          NoteId          `json:"id"`
	BlockId     *string         `json:"blockId,omitempty"`
	Annotation  MediaAnnotation `json:"annotation"`
	BaseNoteId  *NoteId         `json:"baseNoteId,omitempty"`
	BaseSheetId *string         `json:"baseSheetId,omitempty"`
	Origin      *string         `json:"origin,omitempty"`
}

type NoteAnnotationDeleteRequest struct {
	ID           NoteId  `json:"id"`
	BlockId      *string `json:"blockId,omitempty"`
	AnnotationId string  `json:"annotationId"`
	BaseNoteId   *NoteId `json:"baseNoteId,omitempty"`
	BaseSheetId  *string `json:"baseSheetId,omitempty"`
	Origin       *string `json:"origin,omitempty"`
}

type NoteAnnotationMutationResult struct {
	NoteId           NoteId                 `json:"noteId"`
	BlockId          *string                `json:"blockId,omitempty"`
	Annotations      []MediaAnnotation      `json:"annotations"`
	Summary          MediaAnnotationSummary `json:"summary"`
	SyncedBaseNoteId *NoteId                `json:"syncedBaseNoteId,omitempty"`
	SyncedBaseRowId  *string                `json:"syncedBaseRowId,omitempty"`
}

func (r NoteAnnotationMutationResult) MarshalJSON() ([]byte, error) {
	type alias NoteAnnotationMutationResult
	cp := alias(r)
	cp.Annotations = NonNilSlice(cp.Annotations)
	return json.Marshal(cp)
}

type NoteReviewSyncRequest struct {
	ID             NoteId               `json:"id"`
	BaseNoteId     *NoteId              `json:"baseNoteId,omitempty"`
	SheetId        *string              `json:"sheetId,omitempty"`
	SpawnIssueRepo *string              `json:"spawnIssueRepo,omitempty"`
	Direction      *ReviewSyncDirection `json:"direction,omitempty"`
	Origin         *string              `json:"origin,omitempty"`
}

type NoteReviewSyncResult struct {
	DocNoteId          NoteId                 `json:"docNoteId"`
	BaseNoteId         NoteId                 `json:"baseNoteId"`
	SheetId            string                 `json:"sheetId"`
	CreatedBase        bool                   `json:"createdBase"`
	LinkedCount        uint32                 `json:"linkedCount"`
	UpdatedAnnotations uint32                 `json:"updatedAnnotations"`
	UpdatedRows        uint32                 `json:"updatedRows"`
	Summary            MediaAnnotationSummary `json:"summary"`
	BaseSnapshot       BaseViewSnapshot       `json:"baseSnapshot"`
}

type SvgArtifactStep struct {
	Step       uint32    `json:"step"`
	Title      string    `json:"title"`
	Summary    *string   `json:"summary,omitempty"`
	FocusNodes *[]string `json:"focusNodes,omitempty"`
}

type SvgNodeAnnotation struct {
	NodeId         string  `json:"nodeId"`
	Title          string  `json:"title"`
	Detail         string  `json:"detail"`
	Badge          *string `json:"badge,omitempty"`
	Link           *string `json:"link,omitempty"`
	StatePatchJson *string `json:"statePatchJson,omitempty"`
}

type EmbedKind string

const (
	EmbedKindYoutube  EmbedKind = "youtube"
	EmbedKindBilibili EmbedKind = "bilibili"
	EmbedKindTwitter  EmbedKind = "twitter"
	EmbedKindGithub   EmbedKind = "github"
	EmbedKindFigma    EmbedKind = "figma"
	EmbedKindWeb      EmbedKind = "web"
)

var AllEmbedKinds = []EmbedKind{
	EmbedKindYoutube,
	EmbedKindBilibili,
	EmbedKindTwitter,
	EmbedKindGithub,
	EmbedKindFigma,
	EmbedKindWeb,
}

func ParseEmbedKind(s string) (EmbedKind, bool) {
	return ParseWireEnum(s, AllEmbedKinds)
}

func (k *EmbedKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "EmbedKind", ParseEmbedKind, k)
}

type EmbedDisplayMode string

const (
	EmbedDisplayModeCard   EmbedDisplayMode = "card"
	EmbedDisplayModePlayer EmbedDisplayMode = "player"
)

var AllEmbedDisplayModes = []EmbedDisplayMode{
	EmbedDisplayModeCard,
	EmbedDisplayModePlayer,
}

func ParseEmbedDisplayMode(s string) (EmbedDisplayMode, bool) {
	return ParseWireEnum(s, AllEmbedDisplayModes)
}

func (m *EmbedDisplayMode) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "EmbedDisplayMode", ParseEmbedDisplayMode, m)
}

type EmbedMeta struct {
	Provider     EmbedKind `json:"provider"`
	CanonicalUrl string    `json:"canonicalUrl"`
	EmbedUrl     *string   `json:"embedUrl,omitempty"`
	Title        *string   `json:"title,omitempty"`
	Description  *string   `json:"description,omitempty"`
	AuthorName   *string   `json:"authorName,omitempty"`
	AuthorHandle *string   `json:"authorHandle,omitempty"`
	AvatarUrl    *string   `json:"avatarUrl,omitempty"`
	SiteName     *string   `json:"siteName,omitempty"`
	ThumbnailUrl *string   `json:"thumbnailUrl,omitempty"`
	FaviconUrl   *string   `json:"faviconUrl,omitempty"`
	PublishedAt  *string   `json:"publishedAt,omitempty"`
	DurationSecs *uint32   `json:"durationSecs,omitempty"`
	StartSecs    *uint32   `json:"startSecs,omitempty"`
	PageNum      *uint32   `json:"pageNum,omitempty"`
	Bvid         *string   `json:"bvid,omitempty"`
	StatsLabel   *string   `json:"statsLabel,omitempty"`
}

type NoteEmbedUnfurlRequest struct {
	Url string `json:"url"`
}

// ============================================================================
// Block Doc Projection & Blocks
// ============================================================================

type CalloutTone string

const (
	CalloutToneInfo   CalloutTone = "info"
	CalloutToneTip    CalloutTone = "tip"
	CalloutToneWarn   CalloutTone = "warn"
	CalloutToneDanger CalloutTone = "danger"
	CalloutToneNote   CalloutTone = "note"
)

var AllCalloutTones = []CalloutTone{
	CalloutToneInfo,
	CalloutToneTip,
	CalloutToneWarn,
	CalloutToneDanger,
	CalloutToneNote,
}

func ParseCalloutTone(s string) (CalloutTone, bool) {
	return ParseWireEnum(s, AllCalloutTones)
}

func (t *CalloutTone) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "CalloutTone", ParseCalloutTone, t)
}

type KpiTone string

const (
	KpiToneInfo KpiTone = "info"
	KpiToneOk   KpiTone = "ok"
	KpiToneWarn KpiTone = "warn"
	KpiToneBad  KpiTone = "bad"
)

var AllKpiTones = []KpiTone{
	KpiToneInfo,
	KpiToneOk,
	KpiToneWarn,
	KpiToneBad,
}

func ParseKpiTone(s string) (KpiTone, bool) {
	return ParseWireEnum(s, AllKpiTones)
}

func (t *KpiTone) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "KpiTone", ParseKpiTone, t)
}
