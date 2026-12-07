package protocol

import (
	"encoding/json"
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
	switch NoteType(s) {
	case NoteTypeDoc, NoteTypeBase, NoteTypeCanvas, NoteTypeMedia:
		return NoteType(s), true
	default:
		return "", false
	}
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
	switch NoteFileEncoding(s) {
	case NoteFileEncodingUtf8, NoteFileEncodingBase64:
		return NoteFileEncoding(s), true
	default:
		return "", false
	}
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
	switch NoteExportPreset(s) {
	case NoteExportPresetDoc, NoteExportPresetSlides:
		return NoteExportPreset(s), true
	default:
		return "", false
	}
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
			return nil, fmt.Errorf("NotePreview(doc): nil payload")
		}
		return json.Marshal(struct {
			Tag        NotePreviewTag           `json:"_tag"`
			Heading    *string                  `json:"heading,omitempty"`
			Excerpt    string                   `json:"excerpt"`
			BlockCount uint32                   `json:"blockCount"`
			SlideCount uint32                   `json:"slideCount"`
			Outline    []NotePreviewOutlineItem `json:"outline"`
		}{
			Tag:        p.Tag,
			Heading:    p.Doc.Heading,
			Excerpt:    p.Doc.Excerpt,
			BlockCount: p.Doc.BlockCount,
			SlideCount: p.Doc.SlideCount,
			Outline:    NonNilSlice(p.Doc.Outline),
		})
	case NotePreviewTagBase:
		if p.Base == nil {
			return nil, fmt.Errorf("NotePreview(base): nil payload")
		}
		rows := NonNilSlice(p.Base.Rows)
		normRows := make([][]string, len(rows))
		for i, r := range rows {
			normRows[i] = NonNilSlice(r)
		}
		return json.Marshal(struct {
			Tag       NotePreviewTag `json:"_tag"`
			SheetName *string        `json:"sheetName,omitempty"`
			Columns   []string       `json:"columns"`
			Rows      [][]string     `json:"rows"`
			TotalRows uint32         `json:"totalRows"`
			TotalCols uint32         `json:"totalCols"`
		}{
			Tag:       p.Tag,
			SheetName: p.Base.SheetName,
			Columns:   NonNilSlice(p.Base.Columns),
			Rows:      normRows,
			TotalRows: p.Base.TotalRows,
			TotalCols: p.Base.TotalCols,
		})
	case NotePreviewTagCanvas:
		if p.Canvas == nil {
			return nil, fmt.Errorf("NotePreview(canvas): nil payload")
		}
		return json.Marshal(struct {
			Tag       NotePreviewTag            `json:"_tag"`
			Shapes    []NotePreviewMinimapShape `json:"shapes"`
			NodeCount uint32                    `json:"nodeCount"`
			Theme     *string                   `json:"theme,omitempty"`
		}{
			Tag:       p.Tag,
			Shapes:    NonNilSlice(p.Canvas.Shapes),
			NodeCount: p.Canvas.NodeCount,
			Theme:     p.Canvas.Theme,
		})
	case NotePreviewTagMedia:
		if p.Media == nil {
			return nil, fmt.Errorf("NotePreview(media): nil payload")
		}
		return json.Marshal(struct {
			Tag         NotePreviewTag `json:"_tag"`
			MediaKind   string         `json:"mediaKind"`
			Caption     *string        `json:"caption,omitempty"`
			DurationSec *JsNumber      `json:"durationSec,omitempty"`
			FrameAsset  *string        `json:"frameAsset,omitempty"`
			FramePath   *string        `json:"framePath,omitempty"`
		}{
			Tag:         p.Tag,
			MediaKind:   p.Media.MediaKind,
			Caption:     p.Media.Caption,
			DurationSec: p.Media.DurationSec,
			FrameAsset:  p.Media.FrameAsset,
			FramePath:   p.Media.FramePath,
		})
	default:
		return nil, fmt.Errorf("NotePreview: invalid _tag %q", p.Tag)
	}
}

func (p *NotePreview) UnmarshalJSON(data []byte) error {
	var tag struct {
		Tag NotePreviewTag `json:"_tag"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Tag {
	case NotePreviewTagDoc:
		var v NotePreviewDoc
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*p = NotePreview{Tag: tag.Tag, Doc: &v}
		return nil
	case NotePreviewTagBase:
		var v NotePreviewBase
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*p = NotePreview{Tag: tag.Tag, Base: &v}
		return nil
	case NotePreviewTagCanvas:
		var v NotePreviewCanvas
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*p = NotePreview{Tag: tag.Tag, Canvas: &v}
		return nil
	case NotePreviewTagMedia:
		var v NotePreviewMedia
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*p = NotePreview{Tag: tag.Tag, Media: &v}
		return nil
	default:
		return fmt.Errorf("NotePreview: invalid _tag %q", tag.Tag)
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
	return json.Marshal(struct {
		NoteId NoteId         `json:"noteId"`
		Seq    int64          `json:"seq"`
		Files  []NoteFileMeta `json:"files"`
	}{NoteId: r.NoteId, Seq: r.Seq, Files: NonNilSlice(r.Files)})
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

func (e NoteEvent) MarshalJSON() ([]byte, error) {
	switch e.Tag {
	case NoteEventTagFiles:
		if e.Files == nil {
			return nil, fmt.Errorf("NoteEvent(Files): nil payload")
		}
		return json.Marshal(struct {
			Tag       NoteEventTag   `json:"_tag"`
			Seq       int64          `json:"seq"`
			Files     []NoteFileMeta `json:"files"`
			Deleted   []string       `json:"deleted"`
			Origin    *string        `json:"origin,omitempty"`
			Frontiers *string        `json:"frontiers,omitempty"`
		}{
			Tag:       e.Tag,
			Seq:       e.Files.Seq,
			Files:     NonNilSlice(e.Files.Files),
			Deleted:   NonNilSlice(e.Files.Deleted),
			Origin:    e.Files.Origin,
			Frontiers: e.Files.Frontiers,
		})
	case NoteEventTagReset:
		return json.Marshal(struct {
			Tag NoteEventTag `json:"_tag"`
		}{Tag: e.Tag})
	default:
		return nil, fmt.Errorf("NoteEvent: invalid _tag %q", e.Tag)
	}
}

func (e *NoteEvent) UnmarshalJSON(data []byte) error {
	var tag struct {
		Tag NoteEventTag `json:"_tag"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Tag {
	case NoteEventTagFiles:
		var v NoteEventFiles
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*e = NoteEvent{Tag: tag.Tag, Files: &v}
		return nil
	case NoteEventTagReset:
		*e = NoteEvent{Tag: tag.Tag}
		return nil
	default:
		return fmt.Errorf("NoteEvent: invalid _tag %q", tag.Tag)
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
	switch SuggestionStatus(s) {
	case SuggestionStatusOpen, SuggestionStatusAccepted, SuggestionStatusRejected:
		return SuggestionStatus(s), true
	default:
		return "", false
	}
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
	return json.Marshal(struct {
		Tag         SuggestionEventKind `json:"_tag"`
		Suggestions []Suggestion        `json:"suggestions"`
	}{Tag: e.Tag, Suggestions: NonNilSlice(e.Suggestions)})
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
	switch NotePresenceKind(s) {
	case NotePresenceKindCursor, NotePresenceKindSelection, NotePresenceKindHighlight, NotePresenceKindViewport:
		return NotePresenceKind(s), true
	default:
		return "", false
	}
}

func (k *NotePresenceKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "NotePresenceKind", ParseNotePresenceKind, k)
}

type CanvasGuidanceKind string

const (
	CanvasGuidanceKindFocus     CanvasGuidanceKind = "focus"
	CanvasGuidanceKindHighlight CanvasGuidanceKind = "highlight"
)

var AllCanvasGuidanceKinds = []CanvasGuidanceKind{
	CanvasGuidanceKindFocus,
	CanvasGuidanceKindHighlight,
}

func ParseCanvasGuidanceKind(s string) (CanvasGuidanceKind, bool) {
	switch CanvasGuidanceKind(s) {
	case CanvasGuidanceKindFocus, CanvasGuidanceKindHighlight:
		return CanvasGuidanceKind(s), true
	default:
		return "", false
	}
}

func (k *CanvasGuidanceKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "CanvasGuidanceKind", ParseCanvasGuidanceKind, k)
}

type ViewportRect struct {
	X    JsNumber  `json:"x"`
	Y    JsNumber  `json:"y"`
	W    JsNumber  `json:"w"`
	H    JsNumber  `json:"h"`
	Zoom *JsNumber `json:"zoom,omitempty"`
}

type CanvasGuidance struct {
	Kind       CanvasGuidanceKind `json:"kind"`
	ElementIds []string           `json:"elementIds"`
	FitAll     *bool              `json:"fitAll,omitempty"`
	Zoom       *JsNumber          `json:"zoom,omitempty"`
	DimOthers  *bool              `json:"dimOthers,omitempty"`
	Clear      *bool              `json:"clear,omitempty"`
}

func (g CanvasGuidance) MarshalJSON() ([]byte, error) {
	type alias CanvasGuidance
	cp := alias(g)
	cp.ElementIds = NonNilSlice(cp.ElementIds)
	return json.Marshal(cp)
}

type NotePresence struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Color       *string          `json:"color,omitempty"`
	Avatar      *string          `json:"avatar,omitempty"`
	Kind        NotePresenceKind `json:"kind"`
	X           *JsNumber        `json:"x,omitempty"`
	Y           *JsNumber        `json:"y,omitempty"`
	W           *JsNumber        `json:"w,omitempty"`
	H           *JsNumber        `json:"h,omitempty"`
	Status      *string          `json:"status,omitempty"`
	NodeId      *string          `json:"nodeId,omitempty"`
	Offset      *uint32          `json:"offset,omitempty"`
	EndOffset   *uint32          `json:"endOffset,omitempty"`
	Selector    *string          `json:"selector,omitempty"`
	SelectedIds *[]string        `json:"selectedIds,omitempty"`
	Guidance    *CanvasGuidance  `json:"guidance,omitempty"`
	Path        *string          `json:"path,omitempty"`
	Viewport    *ViewportRect    `json:"viewport,omitempty"`
	SessionId   *SessionId       `json:"sessionId,omitempty"`
	UpdatedAt   int64            `json:"updatedAt"`
}

type NotePresenceUpdateRequest struct {
	ID       NoteId        `json:"id"`
	Presence *NotePresence `json:"presence,omitempty"`
	PeerId   *string       `json:"peerId,omitempty"`
}

type NotePresenceFollowRequest struct {
	ID NoteId `json:"id"`
}

type NotePresenceEventTag string

const (
	NotePresenceEventTagSnapshot NotePresenceEventTag = "Snapshot"
	NotePresenceEventTagUpsert   NotePresenceEventTag = "Upsert"
	NotePresenceEventTagRemove   NotePresenceEventTag = "Remove"
)

type NotePresenceEvent struct {
	Tag    NotePresenceEventTag
	Peers  []NotePresence // Snapshot
	Peer   *NotePresence  // Upsert
	PeerId string         // Remove
}

func (e NotePresenceEvent) MarshalJSON() ([]byte, error) {
	switch e.Tag {
	case NotePresenceEventTagSnapshot:
		return json.Marshal(struct {
			Tag   NotePresenceEventTag `json:"_tag"`
			Peers []NotePresence       `json:"peers"`
		}{Tag: e.Tag, Peers: NonNilSlice(e.Peers)})
	case NotePresenceEventTagUpsert:
		if e.Peer == nil {
			return nil, fmt.Errorf("NotePresenceEvent(Upsert): nil Peer")
		}
		return json.Marshal(struct {
			Tag  NotePresenceEventTag `json:"_tag"`
			Peer NotePresence         `json:"peer"`
		}{Tag: e.Tag, Peer: *e.Peer})
	case NotePresenceEventTagRemove:
		return json.Marshal(struct {
			Tag    NotePresenceEventTag `json:"_tag"`
			PeerId string               `json:"peerId"`
		}{Tag: e.Tag, PeerId: e.PeerId})
	default:
		return nil, fmt.Errorf("NotePresenceEvent: invalid _tag %q", e.Tag)
	}
}

func (e *NotePresenceEvent) UnmarshalJSON(data []byte) error {
	var tag struct {
		Tag NotePresenceEventTag `json:"_tag"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Tag {
	case NotePresenceEventTagSnapshot:
		var v struct {
			Peers []NotePresence `json:"peers"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*e = NotePresenceEvent{Tag: tag.Tag, Peers: v.Peers}
		return nil
	case NotePresenceEventTagUpsert:
		var v struct {
			Peer NotePresence `json:"peer"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*e = NotePresenceEvent{Tag: tag.Tag, Peer: &v.Peer}
		return nil
	case NotePresenceEventTagRemove:
		var v struct {
			PeerId string `json:"peerId"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*e = NotePresenceEvent{Tag: tag.Tag, PeerId: v.PeerId}
		return nil
	default:
		return fmt.Errorf("NotePresenceEvent: invalid _tag %q", tag.Tag)
	}
}

type NoteHistoryEntry struct {
	Frontiers string     `json:"frontiers"`
	Author    string     `json:"author"`
	Agent     *string    `json:"agent,omitempty"`
	SessionId *SessionId `json:"sessionId,omitempty"`
	Turn      *int64     `json:"turn,omitempty"`
	Origin    string     `json:"origin"`
	Summary   *string    `json:"summary,omitempty"`
	At        int64      `json:"at"`
}

type NoteHistoryListRequest struct {
	ID    NoteId `json:"id"`
	Limit *int64 `json:"limit,omitempty"`
}

type NoteHistoryPreviewRequest struct {
	ID        NoteId `json:"id"`
	Frontiers string `json:"frontiers"`
}

type NoteHistoryPreviewResult struct {
	NoteId    NoteId            `json:"noteId"`
	NoteType  NoteType          `json:"noteType"`
	Frontiers string            `json:"frontiers"`
	Entry     *NoteHistoryEntry `json:"entry,omitempty"`
	Files     []NoteFileContent `json:"files"`
}

func (r NoteHistoryPreviewResult) MarshalJSON() ([]byte, error) {
	type alias NoteHistoryPreviewResult
	cp := alias(r)
	cp.Files = NonNilSlice(cp.Files)
	return json.Marshal(cp)
}

type NoteHistoryRestoreRequest struct {
	ID        NoteId  `json:"id"`
	Frontiers string  `json:"frontiers"`
	Note      *string `json:"note,omitempty"`
}

type NoteHistoryForkRequest struct {
	ID        NoteId  `json:"id"`
	Frontiers string  `json:"frontiers"`
	Title     *string `json:"title,omitempty"`
	Channel   *string `json:"channel,omitempty"`
}

type NoteHistoryUndoOriginRequest struct {
	ID     NoteId `json:"id"`
	Origin string `json:"origin"`
}

type NoteHistoryCompactRequest struct {
	ID NoteId `json:"id"`
}

type NoteCollabExportRequest struct {
	ID            NoteId  `json:"id"`
	VersionVector *string `json:"versionVector,omitempty"`
}

type NoteCollabExportResult struct {
	NoteId        NoteId `json:"noteId"`
	Seq           int64  `json:"seq"`
	VersionVector string `json:"versionVector"`
	Frontiers     string `json:"frontiers"`
	Snapshot      bool   `json:"snapshot"`
	Update        string `json:"update"`
}

type NoteCollabImportRequest struct {
	ID                  NoteId  `json:"id"`
	Update              string  `json:"update"`
	ClientVersionVector *string `json:"clientVersionVector,omitempty"`
	Origin              *string `json:"origin,omitempty"`
	Summary             *string `json:"summary,omitempty"`
}

type NoteCollabImportResult struct {
	NoteId         NoteId         `json:"noteId"`
	Seq            int64          `json:"seq"`
	VersionVector  string         `json:"versionVector"`
	Frontiers      string         `json:"frontiers"`
	Files          []NoteFileMeta `json:"files"`
	Deleted        []string       `json:"deleted"`
	ServerUpdate   *string        `json:"serverUpdate,omitempty"`
	ServerSnapshot *bool          `json:"serverSnapshot,omitempty"`
}

func (r NoteCollabImportResult) MarshalJSON() ([]byte, error) {
	type alias NoteCollabImportResult
	cp := alias(r)
	cp.Files = NonNilSlice(cp.Files)
	cp.Deleted = NonNilSlice(cp.Deleted)
	return json.Marshal(cp)
}

// ============================================================================
// Page Tree & Unified Cross-System Entity Links
// ============================================================================

type EntityKind string

const (
	EntityKindChannel EntityKind = "channel"
	EntityKindMessage EntityKind = "message"
	EntityKindIssue   EntityKind = "issue"
	EntityKindProject EntityKind = "project"
	EntityKindNote    EntityKind = "note"
	EntityKindSession EntityKind = "session"
	EntityKindPull    EntityKind = "pull"
)

var AllEntityKinds = []EntityKind{
	EntityKindChannel,
	EntityKindMessage,
	EntityKindIssue,
	EntityKindProject,
	EntityKindNote,
	EntityKindSession,
	EntityKindPull,
}

func ParseEntityKind(s string) (EntityKind, bool) {
	switch EntityKind(s) {
	case EntityKindChannel, EntityKindMessage, EntityKindIssue, EntityKindProject, EntityKindNote, EntityKindSession, EntityKindPull:
		return EntityKind(s), true
	default:
		return "", false
	}
}

// ParseEntityKindAlias parses canonical names and legacy aliases ("talk" -> channel, "repo" -> project).
func ParseEntityKindAlias(raw string) (EntityKind, bool) {
	switch strings.TrimSpace(raw) {
	case "channel", "talk":
		return EntityKindChannel, true
	case "message":
		return EntityKindMessage, true
	case "issue":
		return EntityKindIssue, true
	case "project", "repo":
		return EntityKindProject, true
	case "note":
		return EntityKindNote, true
	case "session":
		return EntityKindSession, true
	case "pull":
		return EntityKindPull, true
	default:
		return "", false
	}
}

func (k *EntityKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "EntityKind", ParseEntityKind, k)
}

type RelationKind string

const (
	RelationKindLink           RelationKind = "link"
	RelationKindEmbed          RelationKind = "embed"
	RelationKindMentions       RelationKind = "mentions"
	RelationKindPrimaryThread  RelationKind = "primary_thread"
	RelationKindDiscusses      RelationKind = "discusses"
	RelationKindPrimaryProject RelationKind = "primary_project"
	RelationKindInProject      RelationKind = "in_project"
	RelationKindRelated        RelationKind = "related"
	RelationKindDuplicate      RelationKind = "duplicate"
)

var AllRelationKinds = []RelationKind{
	RelationKindLink,
	RelationKindEmbed,
	RelationKindMentions,
	RelationKindPrimaryThread,
	RelationKindDiscusses,
	RelationKindPrimaryProject,
	RelationKindInProject,
	RelationKindRelated,
	RelationKindDuplicate,
}

func ParseRelationKind(s string) (RelationKind, bool) {
	switch RelationKind(s) {
	case RelationKindLink,
		RelationKindEmbed,
		RelationKindMentions,
		RelationKindPrimaryThread,
		RelationKindDiscusses,
		RelationKindPrimaryProject,
		RelationKindInProject,
		RelationKindRelated,
		RelationKindDuplicate:
		return RelationKind(s), true
	default:
		return "", false
	}
}

func (k *RelationKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "RelationKind", ParseRelationKind, k)
}

func (k RelationKind) IsSystemSlot() bool {
	return k == RelationKindPrimaryThread || k == RelationKindPrimaryProject
}

func (k RelationKind) IsPrimarySlot() bool {
	return k == RelationKindPrimaryThread || k == RelationKindPrimaryProject
}

func (k RelationKind) IsSymmetric() bool {
	return k == RelationKindRelated
}

type LinkOrigin string

const (
	LinkOriginParsed   LinkOrigin = "parsed"
	LinkOriginExplicit LinkOrigin = "explicit"
	LinkOriginAgent    LinkOrigin = "agent"
)

var AllLinkOrigins = []LinkOrigin{
	LinkOriginParsed,
	LinkOriginExplicit,
	LinkOriginAgent,
}

func ParseLinkOrigin(s string) (LinkOrigin, bool) {
	switch LinkOrigin(s) {
	case LinkOriginParsed, LinkOriginExplicit, LinkOriginAgent:
		return LinkOrigin(s), true
	default:
		return "", false
	}
}

func (o *LinkOrigin) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "LinkOrigin", ParseLinkOrigin, o)
}

// EntityRef is an internally tagged entity reference: { "kind": "<EntityKind>", "id": "<string>" }.
type EntityRef struct {
	Kind EntityKind `json:"kind"`
	ID   string     `json:"id"`
}

func EntityRefFromParts(kind EntityKind, id string) EntityRef {
	return EntityRef{Kind: kind, ID: id}
}

func (r EntityRef) EntityKind() EntityKind { return r.Kind }

func (r EntityRef) MarshalJSON() ([]byte, error) {
	if _, ok := ParseEntityKind(string(r.Kind)); !ok {
		return nil, fmt.Errorf("EntityRef: invalid kind %q", r.Kind)
	}
	return json.Marshal(struct {
		Kind EntityKind `json:"kind"`
		ID   string     `json:"id"`
	}{Kind: r.Kind, ID: r.ID})
}

func (r *EntityRef) UnmarshalJSON(data []byte) error {
	var raw struct {
		Kind EntityKind `json:"kind"`
		ID   string     `json:"id"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if _, ok := ParseEntityKind(string(raw.Kind)); !ok {
		return fmt.Errorf("EntityRef: invalid kind %q", raw.Kind)
	}
	*r = EntityRef{Kind: raw.Kind, ID: raw.ID}
	return nil
}

type NoteLinkRef struct {
	Kind     EntityKind   `json:"kind"`
	ID       string       `json:"id"`
	Relation RelationKind `json:"relation"`
	Title    *string      `json:"title,omitempty"`
}

type WikiSegmentKind string

const (
	WikiSegmentKindText WikiSegmentKind = "text"
	WikiSegmentKindWiki WikiSegmentKind = "wiki"
)

type WikiSegmentWiki struct {
	Raw    string       `json:"raw"`
	Target string       `json:"target"`
	Alias  *string      `json:"alias,omitempty"`
	Embed  bool         `json:"embed"`
	Link   *NoteLinkRef `json:"link,omitempty"`
}

// WikiSegment is internally tagged by "kind" (text | wiki).
type WikiSegment struct {
	Kind WikiSegmentKind
	Text string
	Wiki *WikiSegmentWiki
}

func (s WikiSegment) MarshalJSON() ([]byte, error) {
	switch s.Kind {
	case WikiSegmentKindText:
		return json.Marshal(struct {
			Kind WikiSegmentKind `json:"kind"`
			Text string          `json:"text"`
		}{Kind: s.Kind, Text: s.Text})
	case WikiSegmentKindWiki:
		if s.Wiki == nil {
			return nil, fmt.Errorf("WikiSegment(wiki): nil payload")
		}
		return json.Marshal(struct {
			Kind   WikiSegmentKind `json:"kind"`
			Raw    string          `json:"raw"`
			Target string          `json:"target"`
			Alias  *string         `json:"alias,omitempty"`
			Embed  bool            `json:"embed"`
			Link   *NoteLinkRef    `json:"link,omitempty"`
		}{
			Kind:   s.Kind,
			Raw:    s.Wiki.Raw,
			Target: s.Wiki.Target,
			Alias:  s.Wiki.Alias,
			Embed:  s.Wiki.Embed,
			Link:   s.Wiki.Link,
		})
	default:
		return nil, fmt.Errorf("WikiSegment: invalid kind %q", s.Kind)
	}
}

func (s *WikiSegment) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind WikiSegmentKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Kind {
	case WikiSegmentKindText:
		var v struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*s = WikiSegment{Kind: tag.Kind, Text: v.Text}
		return nil
	case WikiSegmentKindWiki:
		var v WikiSegmentWiki
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*s = WikiSegment{Kind: tag.Kind, Wiki: &v}
		return nil
	default:
		return fmt.Errorf("WikiSegment: invalid kind %q", tag.Kind)
	}
}

type NoteTreeMoveRequest struct {
	ID        NoteId  `json:"id"`
	ParentId  *NoteId `json:"parentId,omitempty"`
	SortOrder int64   `json:"sortOrder"`
}

type EntityLink struct {
	ID         string       `json:"id"`
	SourceKind EntityKind   `json:"sourceKind"`
	SourceId   string       `json:"sourceId"`
	Kind       RelationKind `json:"kind"`
	TargetKind EntityKind   `json:"targetKind"`
	TargetId   string       `json:"targetId"`
	Origin     LinkOrigin   `json:"origin"`
	Reason     *string      `json:"reason,omitempty"`
	CreatedBy  string       `json:"createdBy"`
	Title      *string      `json:"title,omitempty"`
	NoteType   *NoteType    `json:"noteType,omitempty"`
	CreatedAt  int64        `json:"createdAt"`
}

type EntityLinkListRequest struct {
	EntityKind EntityKind    `json:"entityKind"`
	EntityId   string        `json:"entityId"`
	Kind       *RelationKind `json:"kind,omitempty"`
	Origin     *LinkOrigin   `json:"origin,omitempty"`
}

type EntityLinkListResult struct {
	Outgoing  []EntityLink `json:"outgoing"`
	Backlinks []EntityLink `json:"backlinks"`
}

func (r EntityLinkListResult) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Outgoing  []EntityLink `json:"outgoing"`
		Backlinks []EntityLink `json:"backlinks"`
	}{Outgoing: NonNilSlice(r.Outgoing), Backlinks: NonNilSlice(r.Backlinks)})
}

type EntityLinkUpsertRequest struct {
	Source EntityRef    `json:"source"`
	Kind   RelationKind `json:"kind"`
	Target EntityRef    `json:"target"`
	Origin *LinkOrigin  `json:"origin,omitempty"`
	Reason *string      `json:"reason,omitempty"`
}

type EntityLinkDeleteRequest struct {
	Source EntityRef    `json:"source"`
	Kind   RelationKind `json:"kind"`
	Target EntityRef    `json:"target"`
}

// ============================================================================
// Non-Destructive Image Annotation Layer & Review Checklist Linkage
// ============================================================================

type MediaAnnotationKind string

const (
	MediaAnnotationKindPin     MediaAnnotationKind = "pin"
	MediaAnnotationKindRect    MediaAnnotationKind = "rect"
	MediaAnnotationKindArrow   MediaAnnotationKind = "arrow"
	MediaAnnotationKindCallout MediaAnnotationKind = "callout"
)

var AllMediaAnnotationKinds = []MediaAnnotationKind{
	MediaAnnotationKindPin,
	MediaAnnotationKindRect,
	MediaAnnotationKindArrow,
	MediaAnnotationKindCallout,
}

func ParseMediaAnnotationKind(s string) (MediaAnnotationKind, bool) {
	switch MediaAnnotationKind(s) {
	case MediaAnnotationKindPin, MediaAnnotationKindRect, MediaAnnotationKindArrow, MediaAnnotationKindCallout:
		return MediaAnnotationKind(s), true
	default:
		return "", false
	}
}

func (k *MediaAnnotationKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaAnnotationKind", ParseMediaAnnotationKind, k)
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
	switch MediaAnnotationSeverity(s) {
	case MediaAnnotationSeverityP0, MediaAnnotationSeverityP1, MediaAnnotationSeverityP2, MediaAnnotationSeverityUx:
		return MediaAnnotationSeverity(s), true
	default:
		return "", false
	}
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
	switch MediaAnnotationStatus(s) {
	case MediaAnnotationStatusOpen, MediaAnnotationStatusResolved:
		return MediaAnnotationStatus(s), true
	default:
		return "", false
	}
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
	switch MediaAnnotationSide(s) {
	case MediaAnnotationSideBefore, MediaAnnotationSideAfter:
		return MediaAnnotationSide(s), true
	default:
		return "", false
	}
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
	switch ReviewSyncDirection(s) {
	case ReviewSyncDirectionDocToBase, ReviewSyncDirectionBaseToDoc:
		return ReviewSyncDirection(s), true
	default:
		return "", false
	}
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
	switch EmbedKind(s) {
	case EmbedKindYoutube, EmbedKindBilibili, EmbedKindTwitter, EmbedKindGithub, EmbedKindFigma, EmbedKindWeb:
		return EmbedKind(s), true
	default:
		return "", false
	}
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
	switch EmbedDisplayMode(s) {
	case EmbedDisplayModeCard, EmbedDisplayModePlayer:
		return EmbedDisplayMode(s), true
	default:
		return "", false
	}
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
	switch CalloutTone(s) {
	case CalloutToneInfo, CalloutToneTip, CalloutToneWarn, CalloutToneDanger, CalloutToneNote:
		return CalloutTone(s), true
	default:
		return "", false
	}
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
	switch KpiTone(s) {
	case KpiToneInfo, KpiToneOk, KpiToneWarn, KpiToneBad:
		return KpiTone(s), true
	default:
		return "", false
	}
}

func (t *KpiTone) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "KpiTone", ParseKpiTone, t)
}

type ChartKind string

const (
	ChartKindBar  ChartKind = "bar"
	ChartKindLine ChartKind = "line"
	ChartKindArea ChartKind = "area"
)

var AllChartKinds = []ChartKind{
	ChartKindBar,
	ChartKindLine,
	ChartKindArea,
}

func ParseChartKind(s string) (ChartKind, bool) {
	switch ChartKind(s) {
	case ChartKindBar, ChartKindLine, ChartKindArea:
		return ChartKind(s), true
	default:
		return "", false
	}
}

func (k *ChartKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ChartKind", ParseChartKind, k)
}

type ColumnAlign string

const (
	ColumnAlignLeft   ColumnAlign = "left"
	ColumnAlignCenter ColumnAlign = "center"
	ColumnAlignRight  ColumnAlign = "right"
)

var AllColumnAligns = []ColumnAlign{
	ColumnAlignLeft,
	ColumnAlignCenter,
	ColumnAlignRight,
}

func ParseColumnAlign(s string) (ColumnAlign, bool) {
	switch ColumnAlign(s) {
	case ColumnAlignLeft, ColumnAlignCenter, ColumnAlignRight:
		return ColumnAlign(s), true
	default:
		return "", false
	}
}

func (a *ColumnAlign) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ColumnAlign", ParseColumnAlign, a)
}

type MediaKind string

const (
	MediaKindImage MediaKind = "image"
	MediaKindAudio MediaKind = "audio"
	MediaKindVideo MediaKind = "video"
)

var AllMediaKinds = []MediaKind{
	MediaKindImage,
	MediaKindAudio,
	MediaKindVideo,
}

func ParseMediaKind(s string) (MediaKind, bool) {
	switch MediaKind(s) {
	case MediaKindImage, MediaKindAudio, MediaKindVideo:
		return MediaKind(s), true
	default:
		return "", false
	}
}

func (k *MediaKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaKind", ParseMediaKind, k)
}

// DocVocabularyMarkdown returns the closed vocabularies of doc block fields as a Markdown table.
func DocVocabularyMarkdown() string {
	var b strings.Builder
	b.WriteString("| Field | Allowed values |\n|---|---|\n")
	writeRow := func(field string, values []string) {
		b.WriteString("| ")
		b.WriteString(field)
		b.WriteString(" | ")
		for i, v := range values {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteByte('`')
			b.WriteString(v)
			b.WriteByte('`')
		}
		b.WriteString(" |\n")
	}
	toStrings := func(in []CalloutTone) []string {
		out := make([]string, len(in))
		for i, v := range in {
			out[i] = string(v)
		}
		return out
	}
	writeRow("`callout.tone`", toStrings(AllCalloutTones))
	kpiVals := make([]string, len(AllKpiTones))
	for i, v := range AllKpiTones {
		kpiVals[i] = string(v)
	}
	writeRow("`kpi.items[].tone`", kpiVals)
	chartVals := make([]string, len(AllChartKinds))
	for i, v := range AllChartKinds {
		chartVals[i] = string(v)
	}
	writeRow("`chart.kind`", chartVals)
	alignVals := make([]string, len(AllColumnAligns))
	for i, v := range AllColumnAligns {
		alignVals[i] = string(v)
	}
	writeRow("`table.alignments[]`", alignVals)
	mediaVals := make([]string, len(AllMediaKinds))
	for i, v := range AllMediaKinds {
		mediaVals[i] = string(v)
	}
	writeRow("`media.mediaKind`", mediaVals)
	issueVals := make([]string, len(AllIssueStatuses))
	for i, v := range AllIssueStatuses {
		issueVals[i] = string(v)
	}
	writeRow("`issueList.status`", issueVals)
	return b.String()
}

type DocKpiItem struct {
	Label string   `json:"label"`
	Value string   `json:"value"`
	Delta *string  `json:"delta,omitempty"`
	Tone  *KpiTone `json:"tone,omitempty"`
}

type DocChartSeries struct {
	Name string     `json:"name"`
	Data []JsNumber `json:"data"`
}

func (s DocChartSeries) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Name string     `json:"name"`
		Data []JsNumber `json:"data"`
	}{Name: s.Name, Data: NonNilSlice(s.Data)})
}

type BlockKindType string

const (
	BlockKindTypeProse       BlockKindType = "prose"
	BlockKindTypeHeading     BlockKindType = "heading"
	BlockKindTypeBulleted    BlockKindType = "bulleted"
	BlockKindTypeNumbered    BlockKindType = "numbered"
	BlockKindTypeTodo        BlockKindType = "todo"
	BlockKindTypeCallout     BlockKindType = "callout"
	BlockKindTypeCode        BlockKindType = "code"
	BlockKindTypeKpi         BlockKindType = "kpi"
	BlockKindTypeChart       BlockKindType = "chart"
	BlockKindTypeDiagram     BlockKindType = "diagram"
	BlockKindTypeCompare     BlockKindType = "compare"
	BlockKindTypeMedia       BlockKindType = "media"
	BlockKindTypePreview     BlockKindType = "preview"
	BlockKindTypeBaseEmbed   BlockKindType = "baseEmbed"
	BlockKindTypeIssueCard   BlockKindType = "issueCard"
	BlockKindTypeIssueList   BlockKindType = "issueList"
	BlockKindTypeColumns     BlockKindType = "columns"
	BlockKindTypeColumn      BlockKindType = "column"
	BlockKindTypePageBreak   BlockKindType = "pageBreak"
	BlockKindTypeDivider     BlockKindType = "divider"
	BlockKindTypeQuote       BlockKindType = "quote"
	BlockKindTypeToggle      BlockKindType = "toggle"
	BlockKindTypeTable       BlockKindType = "table"
	BlockKindTypeBookmark    BlockKindType = "bookmark"
	BlockKindTypeToc         BlockKindType = "toc"
	BlockKindTypeMath        BlockKindType = "math"
	BlockKindTypeSvgArtifact BlockKindType = "svgArtifact"
	BlockKindTypeEmbed       BlockKindType = "embed"
	BlockKindTypeMotionScene BlockKindType = "motionScene"
	BlockKindTypeWidget      BlockKindType = "widget"
)

type BlockText struct {
	Text string `json:"text"`
}

type BlockHeading struct {
	Level uint8  `json:"level"`
	Text  string `json:"text"`
}

type BlockTodo struct {
	Checked bool   `json:"checked"`
	Text    string `json:"text"`
}

type BlockCallout struct {
	Tone  CalloutTone `json:"tone"`
	Title *string     `json:"title,omitempty"`
	Text  string      `json:"text"`
}

type BlockCode struct {
	Language *string `json:"language,omitempty"`
	Code     string  `json:"code"`
}

type BlockKpi struct {
	Items []DocKpiItem `json:"items"`
}

type BlockChart struct {
	Title  *string          `json:"title,omitempty"`
	Kind   ChartKind        `json:"kind"`
	Labels []string         `json:"labels"`
	Series []DocChartSeries `json:"series"`
}

type BlockDiagram struct {
	Title  *string `json:"title,omitempty"`
	Source string  `json:"source"`
}

type BlockCompare struct {
	Title       *string            `json:"title,omitempty"`
	BeforeLabel string             `json:"beforeLabel"`
	AfterLabel  string             `json:"afterLabel"`
	BeforeAsset string             `json:"beforeAsset"`
	AfterAsset  string             `json:"afterAsset"`
	Annotations *[]MediaAnnotation `json:"annotations,omitempty"`
}

type BlockMedia struct {
	MediaKind   MediaKind          `json:"mediaKind"`
	Src         string             `json:"src"`
	Caption     *string            `json:"caption,omitempty"`
	Annotations *[]MediaAnnotation `json:"annotations,omitempty"`
}

type BlockPreview struct {
	Entry  string  `json:"entry"`
	Height *uint32 `json:"height,omitempty"`
	Title  *string `json:"title,omitempty"`
}

type BlockBaseEmbed struct {
	NoteId  NoteId  `json:"noteId"`
	SheetId *string `json:"sheetId,omitempty"`
	ViewId  *string `json:"viewId,omitempty"`
}

type BlockIssueCard struct {
	IssueId IssueId `json:"issueId"`
}

type BlockIssueList struct {
	Repo   *string      `json:"repo,omitempty"`
	Status *IssueStatus `json:"status,omitempty"`
	Tag    *string      `json:"tag,omitempty"`
	Limit  *uint32      `json:"limit,omitempty"`
}

type BlockColumn struct {
	WidthRatio *JsNumber `json:"widthRatio,omitempty"`
}

type BlockPageBreak struct {
	Title        *string `json:"title,omitempty"`
	SpeakerNotes *string `json:"speakerNotes,omitempty"`
}

type BlockQuote struct {
	Text        string  `json:"text"`
	Attribution *string `json:"attribution,omitempty"`
}

type BlockToggle struct {
	Title string `json:"title"`
}

type BlockTable struct {
	Headers      []string       `json:"headers"`
	Rows         [][]string     `json:"rows"`
	Alignments   *[]ColumnAlign `json:"alignments,omitempty"`
	ColumnWidths *[]uint32      `json:"columnWidths,omitempty"`
	RowHeights   *[]uint32      `json:"rowHeights,omitempty"`
}

type BlockBookmark struct {
	Url         string  `json:"url"`
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
}

type BlockToc struct {
	MaxLevel *uint8 `json:"maxLevel,omitempty"`
}

type BlockMath struct {
	Expression string `json:"expression"`
	Display    *bool  `json:"display,omitempty"`
}

type BlockSvgArtifact struct {
	Title       *string              `json:"title,omitempty"`
	SvgMarkup   string               `json:"svgMarkup"`
	Steps       *[]SvgArtifactStep   `json:"steps,omitempty"`
	Annotations *[]SvgNodeAnnotation `json:"annotations,omitempty"`
	WidgetSpec  *string              `json:"widgetSpec,omitempty"`
}

type BlockEmbed struct {
	Url     string            `json:"url"`
	Mode    *EmbedDisplayMode `json:"mode,omitempty"`
	Meta    *EmbedMeta        `json:"meta,omitempty"`
	Caption *string           `json:"caption,omitempty"`
}

type BlockMotionScene struct {
	Title          *string   `json:"title,omitempty"`
	Source         string    `json:"source"`
	DurationSecs   *JsNumber `json:"durationSecs,omitempty"`
	PosterTimeSecs *JsNumber `json:"posterTimeSecs,omitempty"`
	Height         *uint32   `json:"height,omitempty"`
	Autoplay       *bool     `json:"autoplay,omitempty"`
	LoopPlayback   *bool     `json:"loopPlayback,omitempty"`
}

type BlockWidget struct {
	WidgetId string                      `json:"widgetId"`
	Title    *string                     `json:"title,omitempty"`
	Source   *string                     `json:"source,omitempty"`
	Props    *map[string]json.RawMessage `json:"props,omitempty"`
	StateKey *string                     `json:"stateKey,omitempty"`
	Height   *uint32                     `json:"height,omitempty"`
}

// BlockKind is internally tagged by "type" (30 doc block variants).
type BlockKind struct {
	Type        BlockKindType
	Prose       *BlockText
	Heading     *BlockHeading
	Bulleted    *BlockText
	Numbered    *BlockText
	Todo        *BlockTodo
	Callout     *BlockCallout
	Code        *BlockCode
	Kpi         *BlockKpi
	Chart       *BlockChart
	Diagram     *BlockDiagram
	Compare     *BlockCompare
	Media       *BlockMedia
	Preview     *BlockPreview
	BaseEmbed   *BlockBaseEmbed
	IssueCard   *BlockIssueCard
	IssueList   *BlockIssueList
	Column      *BlockColumn
	PageBreak   *BlockPageBreak
	Quote       *BlockQuote
	Toggle      *BlockToggle
	Table       *BlockTable
	Bookmark    *BlockBookmark
	Toc         *BlockToc
	Math        *BlockMath
	SvgArtifact *BlockSvgArtifact
	Embed       *BlockEmbed
	MotionScene *BlockMotionScene
	Widget      *BlockWidget
}

// PrimaryText returns the primary editable text field for single-text BlockKinds.
func (k BlockKind) PrimaryText() (string, bool) {
	switch k.Type {
	case BlockKindTypeProse:
		if k.Prose != nil {
			return k.Prose.Text, true
		}
	case BlockKindTypeHeading:
		if k.Heading != nil {
			return k.Heading.Text, true
		}
	case BlockKindTypeBulleted:
		if k.Bulleted != nil {
			return k.Bulleted.Text, true
		}
	case BlockKindTypeNumbered:
		if k.Numbered != nil {
			return k.Numbered.Text, true
		}
	case BlockKindTypeTodo:
		if k.Todo != nil {
			return k.Todo.Text, true
		}
	case BlockKindTypeQuote:
		if k.Quote != nil {
			return k.Quote.Text, true
		}
	case BlockKindTypeCallout:
		if k.Callout != nil {
			return k.Callout.Text, true
		}
	case BlockKindTypeToggle:
		if k.Toggle != nil {
			return k.Toggle.Title, true
		}
	case BlockKindTypeCode:
		if k.Code != nil {
			return k.Code.Code, true
		}
	case BlockKindTypeMath:
		if k.Math != nil {
			return k.Math.Expression, true
		}
	case BlockKindTypeDiagram:
		if k.Diagram != nil {
			return k.Diagram.Source, true
		}
	}
	return "", false
}

// PrimaryTextKey returns the JSON field holding a block's primary text.
func (k BlockKind) PrimaryTextKey() (string, bool) {
	if _, ok := k.PrimaryText(); !ok {
		return "", false
	}
	return PrimaryTextKeyForType(string(k.Type))
}

// PrimaryTextKeyForType returns the primary text JSON key for a block's wire type name.
func PrimaryTextKeyForType(blockType string) (string, bool) {
	switch blockType {
	case "prose", "heading", "bulleted", "numbered", "todo", "quote", "callout":
		return "text", true
	case "toggle":
		return "title", true
	case "code":
		return "code", true
	case "math":
		return "expression", true
	case "diagram":
		return "source", true
	default:
		return "", false
	}
}

// PrimaryTextPtr returns a mutable pointer to the primary editable text field for single-text BlockKinds.
func (k *BlockKind) PrimaryTextPtr() *string {
	switch k.Type {
	case BlockKindTypeProse:
		if k.Prose != nil {
			return &k.Prose.Text
		}
	case BlockKindTypeHeading:
		if k.Heading != nil {
			return &k.Heading.Text
		}
	case BlockKindTypeBulleted:
		if k.Bulleted != nil {
			return &k.Bulleted.Text
		}
	case BlockKindTypeNumbered:
		if k.Numbered != nil {
			return &k.Numbered.Text
		}
	case BlockKindTypeTodo:
		if k.Todo != nil {
			return &k.Todo.Text
		}
	case BlockKindTypeQuote:
		if k.Quote != nil {
			return &k.Quote.Text
		}
	case BlockKindTypeCallout:
		if k.Callout != nil {
			return &k.Callout.Text
		}
	case BlockKindTypeToggle:
		if k.Toggle != nil {
			return &k.Toggle.Title
		}
	case BlockKindTypeCode:
		if k.Code != nil {
			return &k.Code.Code
		}
	case BlockKindTypeMath:
		if k.Math != nil {
			return &k.Math.Expression
		}
	case BlockKindTypeDiagram:
		if k.Diagram != nil {
			return &k.Diagram.Source
		}
	}
	return nil
}

func (k BlockKind) MarshalJSON() ([]byte, error) {
	switch k.Type {
	case BlockKindTypeProse:
		if k.Prose == nil {
			return nil, fmt.Errorf("BlockKind(prose): nil payload")
		}
		return json.Marshal(struct {
			Type BlockKindType `json:"type"`
			Text string        `json:"text"`
		}{Type: k.Type, Text: k.Prose.Text})
	case BlockKindTypeHeading:
		if k.Heading == nil {
			return nil, fmt.Errorf("BlockKind(heading): nil payload")
		}
		return json.Marshal(struct {
			Type  BlockKindType `json:"type"`
			Level uint8         `json:"level"`
			Text  string        `json:"text"`
		}{Type: k.Type, Level: k.Heading.Level, Text: k.Heading.Text})
	case BlockKindTypeBulleted:
		if k.Bulleted == nil {
			return nil, fmt.Errorf("BlockKind(bulleted): nil payload")
		}
		return json.Marshal(struct {
			Type BlockKindType `json:"type"`
			Text string        `json:"text"`
		}{Type: k.Type, Text: k.Bulleted.Text})
	case BlockKindTypeNumbered:
		if k.Numbered == nil {
			return nil, fmt.Errorf("BlockKind(numbered): nil payload")
		}
		return json.Marshal(struct {
			Type BlockKindType `json:"type"`
			Text string        `json:"text"`
		}{Type: k.Type, Text: k.Numbered.Text})
	case BlockKindTypeTodo:
		if k.Todo == nil {
			return nil, fmt.Errorf("BlockKind(todo): nil payload")
		}
		return json.Marshal(struct {
			Type    BlockKindType `json:"type"`
			Checked bool          `json:"checked"`
			Text    string        `json:"text"`
		}{Type: k.Type, Checked: k.Todo.Checked, Text: k.Todo.Text})
	case BlockKindTypeCallout:
		if k.Callout == nil {
			return nil, fmt.Errorf("BlockKind(callout): nil payload")
		}
		return json.Marshal(struct {
			Type  BlockKindType `json:"type"`
			Tone  CalloutTone   `json:"tone"`
			Title *string       `json:"title,omitempty"`
			Text  string        `json:"text"`
		}{Type: k.Type, Tone: k.Callout.Tone, Title: k.Callout.Title, Text: k.Callout.Text})
	case BlockKindTypeCode:
		if k.Code == nil {
			return nil, fmt.Errorf("BlockKind(code): nil payload")
		}
		return json.Marshal(struct {
			Type     BlockKindType `json:"type"`
			Language *string       `json:"language,omitempty"`
			Code     string        `json:"code"`
		}{Type: k.Type, Language: k.Code.Language, Code: k.Code.Code})
	case BlockKindTypeKpi:
		if k.Kpi == nil {
			return nil, fmt.Errorf("BlockKind(kpi): nil payload")
		}
		return json.Marshal(struct {
			Type  BlockKindType `json:"type"`
			Items []DocKpiItem  `json:"items"`
		}{Type: k.Type, Items: NonNilSlice(k.Kpi.Items)})
	case BlockKindTypeChart:
		if k.Chart == nil {
			return nil, fmt.Errorf("BlockKind(chart): nil payload")
		}
		return json.Marshal(struct {
			Type   BlockKindType    `json:"type"`
			Title  *string          `json:"title,omitempty"`
			Kind   ChartKind        `json:"kind"`
			Labels []string         `json:"labels"`
			Series []DocChartSeries `json:"series"`
		}{Type: k.Type, Title: k.Chart.Title, Kind: k.Chart.Kind, Labels: NonNilSlice(k.Chart.Labels), Series: NonNilSlice(k.Chart.Series)})
	case BlockKindTypeDiagram:
		if k.Diagram == nil {
			return nil, fmt.Errorf("BlockKind(diagram): nil payload")
		}
		return json.Marshal(struct {
			Type   BlockKindType `json:"type"`
			Title  *string       `json:"title,omitempty"`
			Source string        `json:"source"`
		}{Type: k.Type, Title: k.Diagram.Title, Source: k.Diagram.Source})
	case BlockKindTypeCompare:
		if k.Compare == nil {
			return nil, fmt.Errorf("BlockKind(compare): nil payload")
		}
		return json.Marshal(struct {
			Type        BlockKindType      `json:"type"`
			Title       *string            `json:"title,omitempty"`
			BeforeLabel string             `json:"beforeLabel"`
			AfterLabel  string             `json:"afterLabel"`
			BeforeAsset string             `json:"beforeAsset"`
			AfterAsset  string             `json:"afterAsset"`
			Annotations *[]MediaAnnotation `json:"annotations,omitempty"`
		}{
			Type:        k.Type,
			Title:       k.Compare.Title,
			BeforeLabel: k.Compare.BeforeLabel,
			AfterLabel:  k.Compare.AfterLabel,
			BeforeAsset: k.Compare.BeforeAsset,
			AfterAsset:  k.Compare.AfterAsset,
			Annotations: k.Compare.Annotations,
		})
	case BlockKindTypeMedia:
		if k.Media == nil {
			return nil, fmt.Errorf("BlockKind(media): nil payload")
		}
		return json.Marshal(struct {
			Type        BlockKindType      `json:"type"`
			MediaKind   MediaKind          `json:"mediaKind"`
			Src         string             `json:"src"`
			Caption     *string            `json:"caption,omitempty"`
			Annotations *[]MediaAnnotation `json:"annotations,omitempty"`
		}{Type: k.Type, MediaKind: k.Media.MediaKind, Src: k.Media.Src, Caption: k.Media.Caption, Annotations: k.Media.Annotations})
	case BlockKindTypePreview:
		if k.Preview == nil {
			return nil, fmt.Errorf("BlockKind(preview): nil payload")
		}
		return json.Marshal(struct {
			Type   BlockKindType `json:"type"`
			Entry  string        `json:"entry"`
			Height *uint32       `json:"height,omitempty"`
			Title  *string       `json:"title,omitempty"`
		}{Type: k.Type, Entry: k.Preview.Entry, Height: k.Preview.Height, Title: k.Preview.Title})
	case BlockKindTypeBaseEmbed:
		if k.BaseEmbed == nil {
			return nil, fmt.Errorf("BlockKind(baseEmbed): nil payload")
		}
		return json.Marshal(struct {
			Type    BlockKindType `json:"type"`
			NoteId  NoteId        `json:"noteId"`
			SheetId *string       `json:"sheetId,omitempty"`
			ViewId  *string       `json:"viewId,omitempty"`
		}{Type: k.Type, NoteId: k.BaseEmbed.NoteId, SheetId: k.BaseEmbed.SheetId, ViewId: k.BaseEmbed.ViewId})
	case BlockKindTypeIssueCard:
		if k.IssueCard == nil {
			return nil, fmt.Errorf("BlockKind(issueCard): nil payload")
		}
		return json.Marshal(struct {
			Type    BlockKindType `json:"type"`
			IssueId IssueId       `json:"issueId"`
		}{Type: k.Type, IssueId: k.IssueCard.IssueId})
	case BlockKindTypeIssueList:
		il := BlockIssueList{}
		if k.IssueList != nil {
			il = *k.IssueList
		}
		return json.Marshal(struct {
			Type   BlockKindType `json:"type"`
			Repo   *string       `json:"repo,omitempty"`
			Status *IssueStatus  `json:"status,omitempty"`
			Tag    *string       `json:"tag,omitempty"`
			Limit  *uint32       `json:"limit,omitempty"`
		}{Type: k.Type, Repo: il.Repo, Status: il.Status, Tag: il.Tag, Limit: il.Limit})
	case BlockKindTypeColumns, BlockKindTypeDivider:
		return json.Marshal(struct {
			Type BlockKindType `json:"type"`
		}{Type: k.Type})
	case BlockKindTypeColumn:
		var wr *JsNumber
		if k.Column != nil {
			wr = k.Column.WidthRatio
		}
		return json.Marshal(struct {
			Type       BlockKindType `json:"type"`
			WidthRatio *JsNumber     `json:"widthRatio,omitempty"`
		}{Type: k.Type, WidthRatio: wr})
	case BlockKindTypePageBreak:
		pb := BlockPageBreak{}
		if k.PageBreak != nil {
			pb = *k.PageBreak
		}
		return json.Marshal(struct {
			Type         BlockKindType `json:"type"`
			Title        *string       `json:"title,omitempty"`
			SpeakerNotes *string       `json:"speakerNotes,omitempty"`
		}{Type: k.Type, Title: pb.Title, SpeakerNotes: pb.SpeakerNotes})
	case BlockKindTypeQuote:
		if k.Quote == nil {
			return nil, fmt.Errorf("BlockKind(quote): nil payload")
		}
		return json.Marshal(struct {
			Type        BlockKindType `json:"type"`
			Text        string        `json:"text"`
			Attribution *string       `json:"attribution,omitempty"`
		}{Type: k.Type, Text: k.Quote.Text, Attribution: k.Quote.Attribution})
	case BlockKindTypeToggle:
		if k.Toggle == nil {
			return nil, fmt.Errorf("BlockKind(toggle): nil payload")
		}
		return json.Marshal(struct {
			Type  BlockKindType `json:"type"`
			Title string        `json:"title"`
		}{Type: k.Type, Title: k.Toggle.Title})
	case BlockKindTypeTable:
		if k.Table == nil {
			return nil, fmt.Errorf("BlockKind(table): nil payload")
		}
		rows := NonNilSlice(k.Table.Rows)
		normRows := make([][]string, len(rows))
		for i, r := range rows {
			normRows[i] = NonNilSlice(r)
		}
		return json.Marshal(struct {
			Type         BlockKindType  `json:"type"`
			Headers      []string       `json:"headers"`
			Rows         [][]string     `json:"rows"`
			Alignments   *[]ColumnAlign `json:"alignments,omitempty"`
			ColumnWidths *[]uint32      `json:"columnWidths,omitempty"`
			RowHeights   *[]uint32      `json:"rowHeights,omitempty"`
		}{
			Type:         k.Type,
			Headers:      NonNilSlice(k.Table.Headers),
			Rows:         normRows,
			Alignments:   k.Table.Alignments,
			ColumnWidths: k.Table.ColumnWidths,
			RowHeights:   k.Table.RowHeights,
		})
	case BlockKindTypeBookmark:
		if k.Bookmark == nil {
			return nil, fmt.Errorf("BlockKind(bookmark): nil payload")
		}
		return json.Marshal(struct {
			Type        BlockKindType `json:"type"`
			Url         string        `json:"url"`
			Title       *string       `json:"title,omitempty"`
			Description *string       `json:"description,omitempty"`
		}{Type: k.Type, Url: k.Bookmark.Url, Title: k.Bookmark.Title, Description: k.Bookmark.Description})
	case BlockKindTypeToc:
		var ml *uint8
		if k.Toc != nil {
			ml = k.Toc.MaxLevel
		}
		return json.Marshal(struct {
			Type     BlockKindType `json:"type"`
			MaxLevel *uint8        `json:"maxLevel,omitempty"`
		}{Type: k.Type, MaxLevel: ml})
	case BlockKindTypeMath:
		if k.Math == nil {
			return nil, fmt.Errorf("BlockKind(math): nil payload")
		}
		return json.Marshal(struct {
			Type       BlockKindType `json:"type"`
			Expression string        `json:"expression"`
			Display    *bool         `json:"display,omitempty"`
		}{Type: k.Type, Expression: k.Math.Expression, Display: k.Math.Display})
	case BlockKindTypeSvgArtifact:
		if k.SvgArtifact == nil {
			return nil, fmt.Errorf("BlockKind(svgArtifact): nil payload")
		}
		return json.Marshal(struct {
			Type        BlockKindType        `json:"type"`
			Title       *string              `json:"title,omitempty"`
			SvgMarkup   string               `json:"svgMarkup"`
			Steps       *[]SvgArtifactStep   `json:"steps,omitempty"`
			Annotations *[]SvgNodeAnnotation `json:"annotations,omitempty"`
			WidgetSpec  *string              `json:"widgetSpec,omitempty"`
		}{
			Type:        k.Type,
			Title:       k.SvgArtifact.Title,
			SvgMarkup:   k.SvgArtifact.SvgMarkup,
			Steps:       k.SvgArtifact.Steps,
			Annotations: k.SvgArtifact.Annotations,
			WidgetSpec:  k.SvgArtifact.WidgetSpec,
		})
	case BlockKindTypeEmbed:
		if k.Embed == nil {
			return nil, fmt.Errorf("BlockKind(embed): nil payload")
		}
		return json.Marshal(struct {
			Type    BlockKindType     `json:"type"`
			Url     string            `json:"url"`
			Mode    *EmbedDisplayMode `json:"mode,omitempty"`
			Meta    *EmbedMeta        `json:"meta,omitempty"`
			Caption *string           `json:"caption,omitempty"`
		}{Type: k.Type, Url: k.Embed.Url, Mode: k.Embed.Mode, Meta: k.Embed.Meta, Caption: k.Embed.Caption})
	case BlockKindTypeMotionScene:
		if k.MotionScene == nil {
			return nil, fmt.Errorf("BlockKind(motionScene): nil payload")
		}
		return json.Marshal(struct {
			Type           BlockKindType `json:"type"`
			Title          *string       `json:"title,omitempty"`
			Source         string        `json:"source"`
			DurationSecs   *JsNumber     `json:"durationSecs,omitempty"`
			PosterTimeSecs *JsNumber     `json:"posterTimeSecs,omitempty"`
			Height         *uint32       `json:"height,omitempty"`
			Autoplay       *bool         `json:"autoplay,omitempty"`
			LoopPlayback   *bool         `json:"loopPlayback,omitempty"`
		}{
			Type:           k.Type,
			Title:          k.MotionScene.Title,
			Source:         k.MotionScene.Source,
			DurationSecs:   k.MotionScene.DurationSecs,
			PosterTimeSecs: k.MotionScene.PosterTimeSecs,
			Height:         k.MotionScene.Height,
			Autoplay:       k.MotionScene.Autoplay,
			LoopPlayback:   k.MotionScene.LoopPlayback,
		})
	case BlockKindTypeWidget:
		if k.Widget == nil {
			return nil, fmt.Errorf("BlockKind(widget): nil payload")
		}
		return json.Marshal(struct {
			Type     BlockKindType               `json:"type"`
			WidgetId string                      `json:"widgetId"`
			Title    *string                     `json:"title,omitempty"`
			Source   *string                     `json:"source,omitempty"`
			Props    *map[string]json.RawMessage `json:"props,omitempty"`
			StateKey *string                     `json:"stateKey,omitempty"`
			Height   *uint32                     `json:"height,omitempty"`
		}{
			Type:     k.Type,
			WidgetId: k.Widget.WidgetId,
			Title:    k.Widget.Title,
			Source:   k.Widget.Source,
			Props:    k.Widget.Props,
			StateKey: k.Widget.StateKey,
			Height:   k.Widget.Height,
		})
	default:
		return nil, fmt.Errorf("BlockKind: invalid type %q", k.Type)
	}
}

func (k *BlockKind) UnmarshalJSON(data []byte) error {
	var tag struct {
		Type BlockKindType `json:"type"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Type {
	case BlockKindTypeProse:
		var v BlockText
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Prose: &v}
		return nil
	case BlockKindTypeHeading:
		var v BlockHeading
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Heading: &v}
		return nil
	case BlockKindTypeBulleted:
		var v BlockText
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Bulleted: &v}
		return nil
	case BlockKindTypeNumbered:
		var v BlockText
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Numbered: &v}
		return nil
	case BlockKindTypeTodo:
		var v BlockTodo
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Todo: &v}
		return nil
	case BlockKindTypeCallout:
		var v BlockCallout
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Callout: &v}
		return nil
	case BlockKindTypeCode:
		var v BlockCode
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Code: &v}
		return nil
	case BlockKindTypeKpi:
		var v BlockKpi
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Kpi: &v}
		return nil
	case BlockKindTypeChart:
		var v BlockChart
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Chart: &v}
		return nil
	case BlockKindTypeDiagram:
		var v BlockDiagram
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Diagram: &v}
		return nil
	case BlockKindTypeCompare:
		var v BlockCompare
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Compare: &v}
		return nil
	case BlockKindTypeMedia:
		var v BlockMedia
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Media: &v}
		return nil
	case BlockKindTypePreview:
		var v BlockPreview
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Preview: &v}
		return nil
	case BlockKindTypeBaseEmbed:
		var v BlockBaseEmbed
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, BaseEmbed: &v}
		return nil
	case BlockKindTypeIssueCard:
		var v BlockIssueCard
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, IssueCard: &v}
		return nil
	case BlockKindTypeIssueList:
		var v BlockIssueList
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, IssueList: &v}
		return nil
	case BlockKindTypeColumns, BlockKindTypeDivider:
		*k = BlockKind{Type: tag.Type}
		return nil
	case BlockKindTypeColumn:
		var v BlockColumn
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Column: &v}
		return nil
	case BlockKindTypePageBreak:
		var v BlockPageBreak
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, PageBreak: &v}
		return nil
	case BlockKindTypeQuote:
		var v BlockQuote
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Quote: &v}
		return nil
	case BlockKindTypeToggle:
		var v BlockToggle
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Toggle: &v}
		return nil
	case BlockKindTypeTable:
		var v BlockTable
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Table: &v}
		return nil
	case BlockKindTypeBookmark:
		var v BlockBookmark
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Bookmark: &v}
		return nil
	case BlockKindTypeToc:
		var v BlockToc
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Toc: &v}
		return nil
	case BlockKindTypeMath:
		var v BlockMath
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Math: &v}
		return nil
	case BlockKindTypeSvgArtifact:
		var v BlockSvgArtifact
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, SvgArtifact: &v}
		return nil
	case BlockKindTypeEmbed:
		var v BlockEmbed
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Embed: &v}
		return nil
	case BlockKindTypeMotionScene:
		var v BlockMotionScene
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, MotionScene: &v}
		return nil
	case BlockKindTypeWidget:
		var v BlockWidget
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Widget: &v}
		return nil
	default:
		return fmt.Errorf("BlockKind: invalid type %q", tag.Type)
	}
}

// DocBlock flattens Kind into the same JSON object as id, collapsed, and children.
type DocBlock struct {
	ID        string      `json:"id"`
	Kind      BlockKind   `json:"-"`
	Collapsed *bool       `json:"collapsed,omitempty"`
	Children  *[]DocBlock `json:"children,omitempty"`
}

func (b DocBlock) MarshalJSON() ([]byte, error) {
	headBytes, err := json.Marshal(struct {
		ID        string      `json:"id"`
		Collapsed *bool       `json:"collapsed,omitempty"`
		Children  *[]DocBlock `json:"children,omitempty"`
	}{ID: b.ID, Collapsed: b.Collapsed, Children: b.Children})
	if err != nil {
		return nil, err
	}
	kindBytes, err := json.Marshal(b.Kind)
	if err != nil {
		return nil, err
	}
	return mergeJSONObjects(headBytes, kindBytes)
}

func (b *DocBlock) UnmarshalJSON(data []byte) error {
	var head struct {
		ID        string      `json:"id"`
		Collapsed *bool       `json:"collapsed,omitempty"`
		Children  *[]DocBlock `json:"children,omitempty"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return err
	}
	var kind BlockKind
	if err := json.Unmarshal(data, &kind); err != nil {
		return err
	}
	*b = DocBlock{
		ID:        head.ID,
		Kind:      kind,
		Collapsed: head.Collapsed,
		Children:  head.Children,
	}
	return nil
}

type DocMutationOpType string

const (
	DocMutationOpInsertBlock DocMutationOpType = "insertBlock"
	DocMutationOpUpdateBlock DocMutationOpType = "updateBlock"
	DocMutationOpMoveBlock   DocMutationOpType = "moveBlock"
	DocMutationOpDeleteBlock DocMutationOpType = "deleteBlock"
	DocMutationOpTextDiff    DocMutationOpType = "textDiff"
)

type DocMutationInsertBlock struct {
	Block        DocBlock `json:"block"`
	ParentId     *string  `json:"parentId,omitempty"`
	AfterBlockId *string  `json:"afterBlockId,omitempty"`
}

type DocMutationUpdateBlock struct {
	Block DocBlock `json:"block"`
}

type DocMutationMoveBlock struct {
	BlockId      string  `json:"blockId"`
	ParentId     *string `json:"parentId,omitempty"`
	AfterBlockId *string `json:"afterBlockId,omitempty"`
}

type DocMutationDeleteBlock struct {
	BlockId string `json:"blockId"`
}

type DocMutationTextDiff struct {
	BlockId     string `json:"blockId"`
	Offset      uint32 `json:"offset"`
	DeleteCount uint32 `json:"deleteCount"`
	Insert      string `json:"insert"`
}

// DocMutationOp is internally tagged by "op" (insertBlock | updateBlock | moveBlock | deleteBlock | textDiff).
type DocMutationOp struct {
	Op          DocMutationOpType
	InsertBlock *DocMutationInsertBlock
	UpdateBlock *DocMutationUpdateBlock
	MoveBlock   *DocMutationMoveBlock
	DeleteBlock *DocMutationDeleteBlock
	TextDiff    *DocMutationTextDiff
}

func (op DocMutationOp) MarshalJSON() ([]byte, error) {
	switch op.Op {
	case DocMutationOpInsertBlock:
		if op.InsertBlock == nil {
			return nil, fmt.Errorf("DocMutationOp(insertBlock): nil payload")
		}
		return json.Marshal(struct {
			Op           DocMutationOpType `json:"op"`
			Block        DocBlock          `json:"block"`
			ParentId     *string           `json:"parentId,omitempty"`
			AfterBlockId *string           `json:"afterBlockId,omitempty"`
		}{Op: op.Op, Block: op.InsertBlock.Block, ParentId: op.InsertBlock.ParentId, AfterBlockId: op.InsertBlock.AfterBlockId})
	case DocMutationOpUpdateBlock:
		if op.UpdateBlock == nil {
			return nil, fmt.Errorf("DocMutationOp(updateBlock): nil payload")
		}
		return json.Marshal(struct {
			Op    DocMutationOpType `json:"op"`
			Block DocBlock          `json:"block"`
		}{Op: op.Op, Block: op.UpdateBlock.Block})
	case DocMutationOpMoveBlock:
		if op.MoveBlock == nil {
			return nil, fmt.Errorf("DocMutationOp(moveBlock): nil payload")
		}
		return json.Marshal(struct {
			Op           DocMutationOpType `json:"op"`
			BlockId      string            `json:"blockId"`
			ParentId     *string           `json:"parentId,omitempty"`
			AfterBlockId *string           `json:"afterBlockId,omitempty"`
		}{Op: op.Op, BlockId: op.MoveBlock.BlockId, ParentId: op.MoveBlock.ParentId, AfterBlockId: op.MoveBlock.AfterBlockId})
	case DocMutationOpDeleteBlock:
		if op.DeleteBlock == nil {
			return nil, fmt.Errorf("DocMutationOp(deleteBlock): nil payload")
		}
		return json.Marshal(struct {
			Op      DocMutationOpType `json:"op"`
			BlockId string            `json:"blockId"`
		}{Op: op.Op, BlockId: op.DeleteBlock.BlockId})
	case DocMutationOpTextDiff:
		if op.TextDiff == nil {
			return nil, fmt.Errorf("DocMutationOp(textDiff): nil payload")
		}
		return json.Marshal(struct {
			Op          DocMutationOpType `json:"op"`
			BlockId     string            `json:"blockId"`
			Offset      uint32            `json:"offset"`
			DeleteCount uint32            `json:"deleteCount"`
			Insert      string            `json:"insert"`
		}{
			Op:          op.Op,
			BlockId:     op.TextDiff.BlockId,
			Offset:      op.TextDiff.Offset,
			DeleteCount: op.TextDiff.DeleteCount,
			Insert:      op.TextDiff.Insert,
		})
	default:
		return nil, fmt.Errorf("DocMutationOp: invalid op %q", op.Op)
	}
}

func (op *DocMutationOp) UnmarshalJSON(data []byte) error {
	var tag struct {
		Op DocMutationOpType `json:"op"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Op {
	case DocMutationOpInsertBlock:
		var v DocMutationInsertBlock
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*op = DocMutationOp{Op: tag.Op, InsertBlock: &v}
		return nil
	case DocMutationOpUpdateBlock:
		var v DocMutationUpdateBlock
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*op = DocMutationOp{Op: tag.Op, UpdateBlock: &v}
		return nil
	case DocMutationOpMoveBlock:
		var v DocMutationMoveBlock
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*op = DocMutationOp{Op: tag.Op, MoveBlock: &v}
		return nil
	case DocMutationOpDeleteBlock:
		var v DocMutationDeleteBlock
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*op = DocMutationOp{Op: tag.Op, DeleteBlock: &v}
		return nil
	case DocMutationOpTextDiff:
		var v DocMutationTextDiff
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*op = DocMutationOp{Op: tag.Op, TextDiff: &v}
		return nil
	default:
		return fmt.Errorf("DocMutationOp: invalid op %q", tag.Op)
	}
}

type NoteDocApplyOpsRequest struct {
	ID      NoteId          `json:"id"`
	Ops     []DocMutationOp `json:"ops"`
	Origin  *string         `json:"origin,omitempty"`
	Summary *string         `json:"summary,omitempty"`
}

func (r NoteDocApplyOpsRequest) MarshalJSON() ([]byte, error) {
	type alias NoteDocApplyOpsRequest
	cp := alias(r)
	cp.Ops = NonNilSlice(cp.Ops)
	return json.Marshal(cp)
}

type DocView struct {
	NoteId            NoteId                  `json:"noteId"`
	Title             string                  `json:"title"`
	Blocks            []DocBlock              `json:"blocks"`
	SlideCount        uint32                  `json:"slideCount"`
	WordCount         uint32                  `json:"wordCount"`
	ExtractedLinks    []NoteLinkRef           `json:"extractedLinks"`
	AnnotationSummary *MediaAnnotationSummary `json:"annotationSummary,omitempty"`
	TitleEchoBlockId  *string                 `json:"titleEchoBlockId,omitempty"`
}

func (v DocView) MarshalJSON() ([]byte, error) {
	type alias DocView
	cp := alias(v)
	cp.Blocks = NonNilSlice(cp.Blocks)
	cp.ExtractedLinks = NonNilSlice(cp.ExtractedLinks)
	return json.Marshal(cp)
}

type NoteDocViewRequest struct {
	ID NoteId `json:"id"`
}

type NoteDocAppendBlockRequest struct {
	ID           NoteId   `json:"id"`
	Block        DocBlock `json:"block"`
	AfterBlockId *string  `json:"afterBlockId,omitempty"`
	Origin       *string  `json:"origin,omitempty"`
}

// ============================================================================
// Multi-Agent Collaborative Whiteboard Canvas
// ============================================================================

type CanvasFramePlacement string

const (
	CanvasFramePlacementAuto    CanvasFramePlacement = "auto"
	CanvasFramePlacementRightOf CanvasFramePlacement = "rightOf"
	CanvasFramePlacementBelow   CanvasFramePlacement = "below"
)

var AllCanvasFramePlacements = []CanvasFramePlacement{
	CanvasFramePlacementAuto,
	CanvasFramePlacementRightOf,
	CanvasFramePlacementBelow,
}

func ParseCanvasFramePlacement(s string) (CanvasFramePlacement, bool) {
	switch CanvasFramePlacement(s) {
	case CanvasFramePlacementAuto, CanvasFramePlacementRightOf, CanvasFramePlacementBelow:
		return CanvasFramePlacement(s), true
	default:
		return "", false
	}
}

func (p *CanvasFramePlacement) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "CanvasFramePlacement", ParseCanvasFramePlacement, p)
}

type CanvasFlowDirection string

const (
	CanvasFlowDirectionLr CanvasFlowDirection = "lr"
	CanvasFlowDirectionTb CanvasFlowDirection = "tb"
)

var AllCanvasFlowDirections = []CanvasFlowDirection{
	CanvasFlowDirectionLr,
	CanvasFlowDirectionTb,
}

func ParseCanvasFlowDirection(s string) (CanvasFlowDirection, bool) {
	switch CanvasFlowDirection(s) {
	case CanvasFlowDirectionLr, CanvasFlowDirectionTb:
		return CanvasFlowDirection(s), true
	default:
		return "", false
	}
}

func (d *CanvasFlowDirection) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "CanvasFlowDirection", ParseCanvasFlowDirection, d)
}

type CanvasStickyCategory string

const (
	CanvasStickyCategoryTopic    CanvasStickyCategory = "topic"
	CanvasStickyCategoryDecision CanvasStickyCategory = "decision"
	CanvasStickyCategoryRisk     CanvasStickyCategory = "risk"
	CanvasStickyCategoryTodo     CanvasStickyCategory = "todo"
)

var AllCanvasStickyCategories = []CanvasStickyCategory{
	CanvasStickyCategoryTopic,
	CanvasStickyCategoryDecision,
	CanvasStickyCategoryRisk,
	CanvasStickyCategoryTodo,
}

func ParseCanvasStickyCategory(s string) (CanvasStickyCategory, bool) {
	switch CanvasStickyCategory(s) {
	case CanvasStickyCategoryTopic, CanvasStickyCategoryDecision, CanvasStickyCategoryRisk, CanvasStickyCategoryTodo:
		return CanvasStickyCategory(s), true
	default:
		return "", false
	}
}

func (c *CanvasStickyCategory) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "CanvasStickyCategory", ParseCanvasStickyCategory, c)
}

type WhiteboardMeetingTemplateId string

const (
	WhiteboardMeetingTemplateIdArchitecture WhiteboardMeetingTemplateId = "architecture"
	WhiteboardMeetingTemplateIdKickoff      WhiteboardMeetingTemplateId = "kickoff"
	WhiteboardMeetingTemplateIdBrainstorm   WhiteboardMeetingTemplateId = "brainstorm"
	WhiteboardMeetingTemplateIdRetro        WhiteboardMeetingTemplateId = "retro"
)

var AllWhiteboardMeetingTemplateIds = []WhiteboardMeetingTemplateId{
	WhiteboardMeetingTemplateIdArchitecture,
	WhiteboardMeetingTemplateIdKickoff,
	WhiteboardMeetingTemplateIdBrainstorm,
	WhiteboardMeetingTemplateIdRetro,
}

func ParseWhiteboardMeetingTemplateId(s string) (WhiteboardMeetingTemplateId, bool) {
	switch WhiteboardMeetingTemplateId(s) {
	case WhiteboardMeetingTemplateIdArchitecture,
		WhiteboardMeetingTemplateIdKickoff,
		WhiteboardMeetingTemplateIdBrainstorm,
		WhiteboardMeetingTemplateIdRetro:
		return WhiteboardMeetingTemplateId(s), true
	default:
		return "", false
	}
}

func (id *WhiteboardMeetingTemplateId) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "WhiteboardMeetingTemplateId", ParseWhiteboardMeetingTemplateId, id)
}

type WhiteboardTemplateMode string

const (
	WhiteboardTemplateModeApply    WhiteboardTemplateMode = "apply"
	WhiteboardTemplateModeOrganize WhiteboardTemplateMode = "organize"
)

var AllWhiteboardTemplateModes = []WhiteboardTemplateMode{
	WhiteboardTemplateModeApply,
	WhiteboardTemplateModeOrganize,
}

func ParseWhiteboardTemplateMode(s string) (WhiteboardTemplateMode, bool) {
	switch WhiteboardTemplateMode(s) {
	case WhiteboardTemplateModeApply, WhiteboardTemplateModeOrganize:
		return WhiteboardTemplateMode(s), true
	default:
		return "", false
	}
}

func (m *WhiteboardTemplateMode) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "WhiteboardTemplateMode", ParseWhiteboardTemplateMode, m)
}

type CanvasRect struct {
	X JsNumber `json:"x"`
	Y JsNumber `json:"y"`
	W JsNumber `json:"w"`
	H JsNumber `json:"h"`
}

type CanvasAgentPresence struct {
	ID     *string `json:"id,omitempty"`
	Name   *string `json:"name,omitempty"`
	Avatar *string `json:"avatar,omitempty"`
	Color  *string `json:"color,omitempty"`
	Status *string `json:"status,omitempty"`
}

type NoteCanvasAllocateFrameRequest struct {
	ID            NoteId                `json:"id"`
	Title         string                `json:"title"`
	FrameId       *string               `json:"frameId,omitempty"`
	Width         *JsNumber             `json:"width,omitempty"`
	Height        *JsNumber             `json:"height,omitempty"`
	Fill          *string               `json:"fill,omitempty"`
	Placement     *CanvasFramePlacement `json:"placement,omitempty"`
	NearElementId *string               `json:"nearElementId,omitempty"`
	Agent         *CanvasAgentPresence  `json:"agent,omitempty"`
	Origin        *string               `json:"origin,omitempty"`
	Summary       *string               `json:"summary,omitempty"`
}

type NoteCanvasFrameResult struct {
	NoteId  NoteId     `json:"noteId"`
	Seq     int64      `json:"seq"`
	FrameId string     `json:"frameId"`
	Title   string     `json:"title"`
	Bounds  CanvasRect `json:"bounds"`
}

type CanvasFlowNodeInput struct {
	ID    string    `json:"id"`
	Title string    `json:"title"`
	Body  *string   `json:"body,omitempty"`
	Badge *string   `json:"badge,omitempty"`
	Shape *string   `json:"shape,omitempty"`
	Fill  *string   `json:"fill,omitempty"`
	W     *JsNumber `json:"w,omitempty"`
	H     *JsNumber `json:"h,omitempty"`
}

type CanvasFlowEdgeInput struct {
	ID    *string `json:"id,omitempty"`
	From  string  `json:"from"`
	To    string  `json:"to"`
	Label *string `json:"label,omitempty"`
	Style *string `json:"style,omitempty"`
	Curve *string `json:"curve,omitempty"`
}

type NoteCanvasDrawFlowchartRequest struct {
	ID         NoteId                `json:"id"`
	FrameId    *string               `json:"frameId,omitempty"`
	FrameTitle *string               `json:"frameTitle,omitempty"`
	FrameFill  *string               `json:"frameFill,omitempty"`
	Direction  *CanvasFlowDirection  `json:"direction,omitempty"`
	Nodes      []CanvasFlowNodeInput `json:"nodes"`
	Edges      []CanvasFlowEdgeInput `json:"edges"`
	Agent      *CanvasAgentPresence  `json:"agent,omitempty"`
	Origin     *string               `json:"origin,omitempty"`
	Summary    *string               `json:"summary,omitempty"`
}

func (r NoteCanvasDrawFlowchartRequest) MarshalJSON() ([]byte, error) {
	type alias NoteCanvasDrawFlowchartRequest
	cp := alias(r)
	cp.Nodes = NonNilSlice(cp.Nodes)
	cp.Edges = NonNilSlice(cp.Edges)
	return json.Marshal(cp)
}

type NoteCanvasAddStickyRequest struct {
	ID            NoteId               `json:"id"`
	Category      CanvasStickyCategory `json:"category"`
	Title         string               `json:"title"`
	Body          *string              `json:"body,omitempty"`
	StickyId      *string              `json:"stickyId,omitempty"`
	FrameId       *string              `json:"frameId,omitempty"`
	NearElementId *string              `json:"nearElementId,omitempty"`
	X             *JsNumber            `json:"x,omitempty"`
	Y             *JsNumber            `json:"y,omitempty"`
	W             *JsNumber            `json:"w,omitempty"`
	H             *JsNumber            `json:"h,omitempty"`
	Agent         *CanvasAgentPresence `json:"agent,omitempty"`
	Origin        *string              `json:"origin,omitempty"`
	Summary       *string              `json:"summary,omitempty"`
}

type NoteCanvasPinImageRequest struct {
	ID            NoteId               `json:"id"`
	Uri           string               `json:"uri"`
	AttachmentId  *string              `json:"attachmentId,omitempty"`
	Alt           *string              `json:"alt,omitempty"`
	ElementId     *string              `json:"elementId,omitempty"`
	FrameId       *string              `json:"frameId,omitempty"`
	NearElementId *string              `json:"nearElementId,omitempty"`
	X             *JsNumber            `json:"x,omitempty"`
	Y             *JsNumber            `json:"y,omitempty"`
	W             *JsNumber            `json:"w,omitempty"`
	H             *JsNumber            `json:"h,omitempty"`
	Agent         *CanvasAgentPresence `json:"agent,omitempty"`
	Origin        *string              `json:"origin,omitempty"`
	Summary       *string              `json:"summary,omitempty"`
}

type NoteCanvasMutationResult struct {
	NoteId     NoteId     `json:"noteId"`
	Seq        int64      `json:"seq"`
	FrameId    *string    `json:"frameId,omitempty"`
	CreatedIds []string   `json:"createdIds"`
	Bounds     CanvasRect `json:"bounds"`
}

func (r NoteCanvasMutationResult) MarshalJSON() ([]byte, error) {
	type alias NoteCanvasMutationResult
	cp := alias(r)
	cp.CreatedIds = NonNilSlice(cp.CreatedIds)
	return json.Marshal(cp)
}

type NoteCanvasMeetingWrapUpRequest struct {
	ID           NoteId  `json:"id"`
	DocTitle     *string `json:"docTitle,omitempty"`
	CreateIssues *bool   `json:"createIssues,omitempty"`
	Repo         *string `json:"repo,omitempty"`
	Channel      *string `json:"channel,omitempty"`
}

type NoteCanvasWrapUpIssue struct {
	ID     IssueId `json:"id"`
	Number int64   `json:"number"`
	Title  string  `json:"title"`
}

type NoteCanvasMeetingWrapUpResult struct {
	DocId         NoteId                  `json:"docId"`
	DocTitle      string                  `json:"docTitle"`
	CreatedIssues []NoteCanvasWrapUpIssue `json:"createdIssues"`
}

func (r NoteCanvasMeetingWrapUpResult) MarshalJSON() ([]byte, error) {
	type alias NoteCanvasMeetingWrapUpResult
	cp := alias(r)
	cp.CreatedIssues = NonNilSlice(cp.CreatedIssues)
	return json.Marshal(cp)
}

type NoteCanvasApplyTemplateRequest struct {
	ID       NoteId                      `json:"id"`
	Template WhiteboardMeetingTemplateId `json:"template"`
	Mode     *WhiteboardTemplateMode     `json:"mode,omitempty"`
	Agent    *CanvasAgentPresence        `json:"agent,omitempty"`
	Origin   *string                     `json:"origin,omitempty"`
	Summary  *string                     `json:"summary,omitempty"`
}

type NoteCanvasApplyTemplateResult struct {
	NoteId     NoteId                      `json:"noteId"`
	Seq        int64                       `json:"seq"`
	Template   WhiteboardMeetingTemplateId `json:"template"`
	Mode       WhiteboardTemplateMode      `json:"mode"`
	FrameIds   []string                    `json:"frameIds"`
	CreatedIds []string                    `json:"createdIds"`
	MovedIds   []string                    `json:"movedIds"`
	Bounds     CanvasRect                  `json:"bounds"`
}

func (r NoteCanvasApplyTemplateResult) MarshalJSON() ([]byte, error) {
	type alias NoteCanvasApplyTemplateResult
	cp := alias(r)
	cp.FrameIds = NonNilSlice(cp.FrameIds)
	cp.CreatedIds = NonNilSlice(cp.CreatedIds)
	cp.MovedIds = NonNilSlice(cp.MovedIds)
	return json.Marshal(cp)
}

type CanvasPatchOpKind string

const (
	CanvasPatchOpKindUpsertElement CanvasPatchOpKind = "upsertElement"
	CanvasPatchOpKindDeleteElement CanvasPatchOpKind = "deleteElement"
	CanvasPatchOpKindSetMeta       CanvasPatchOpKind = "setMeta"
)

var AllCanvasPatchOpKinds = []CanvasPatchOpKind{
	CanvasPatchOpKindUpsertElement,
	CanvasPatchOpKindDeleteElement,
	CanvasPatchOpKindSetMeta,
}

func ParseCanvasPatchOpKind(s string) (CanvasPatchOpKind, bool) {
	switch CanvasPatchOpKind(s) {
	case CanvasPatchOpKindUpsertElement, CanvasPatchOpKindDeleteElement, CanvasPatchOpKindSetMeta:
		return CanvasPatchOpKind(s), true
	default:
		return "", false
	}
}

func (k *CanvasPatchOpKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "CanvasPatchOpKind", ParseCanvasPatchOpKind, k)
}

type CanvasPatchEntry struct {
	Op        CanvasPatchOpKind `json:"op"`
	ElementId *string           `json:"elementId,omitempty"`
	ValueJson *string           `json:"valueJson,omitempty"`
}

type NoteCanvasPatchRequest struct {
	ID      NoteId             `json:"id"`
	Ops     []CanvasPatchEntry `json:"ops"`
	Origin  *string            `json:"origin,omitempty"`
	Summary *string            `json:"summary,omitempty"`
}

func (r NoteCanvasPatchRequest) MarshalJSON() ([]byte, error) {
	type alias NoteCanvasPatchRequest
	cp := alias(r)
	cp.Ops = NonNilSlice(cp.Ops)
	return json.Marshal(cp)
}

// ============================================================================
// Multi-Dimensional Database Base
// ============================================================================

type BaseColumnKind string

const (
	BaseColumnKindText        BaseColumnKind = "text"
	BaseColumnKindNumber      BaseColumnKind = "number"
	BaseColumnKindSelect      BaseColumnKind = "select"
	BaseColumnKindMultiSelect BaseColumnKind = "multiSelect"
	BaseColumnKindDate        BaseColumnKind = "date"
	BaseColumnKindCheckbox    BaseColumnKind = "checkbox"
	BaseColumnKindMedia       BaseColumnKind = "media"
	BaseColumnKindIssueRef    BaseColumnKind = "issueRef"
	BaseColumnKindAgentRef    BaseColumnKind = "agentRef"
	BaseColumnKindAgentAction BaseColumnKind = "agentAction"
	BaseColumnKindNoteRef     BaseColumnKind = "noteRef"
	BaseColumnKindFormula     BaseColumnKind = "formula"
	BaseColumnKindRating      BaseColumnKind = "rating"
	BaseColumnKindProgress    BaseColumnKind = "progress"
	BaseColumnKindUrl         BaseColumnKind = "url"
	BaseColumnKindCompare     BaseColumnKind = "compare"
)

var AllBaseColumnKinds = []BaseColumnKind{
	BaseColumnKindText, BaseColumnKindNumber, BaseColumnKindSelect, BaseColumnKindMultiSelect,
	BaseColumnKindDate, BaseColumnKindCheckbox, BaseColumnKindMedia, BaseColumnKindIssueRef,
	BaseColumnKindAgentRef, BaseColumnKindAgentAction, BaseColumnKindNoteRef, BaseColumnKindFormula,
	BaseColumnKindRating, BaseColumnKindProgress, BaseColumnKindUrl, BaseColumnKindCompare,
}

func ParseBaseColumnKind(s string) (BaseColumnKind, bool) {
	switch BaseColumnKind(s) {
	case BaseColumnKindText, BaseColumnKindNumber, BaseColumnKindSelect, BaseColumnKindMultiSelect,
		BaseColumnKindDate, BaseColumnKindCheckbox, BaseColumnKindMedia, BaseColumnKindIssueRef,
		BaseColumnKindAgentRef, BaseColumnKindAgentAction, BaseColumnKindNoteRef, BaseColumnKindFormula,
		BaseColumnKindRating, BaseColumnKindProgress, BaseColumnKindUrl, BaseColumnKindCompare:
		return BaseColumnKind(s), true
	default:
		return "", false
	}
}

func (k *BaseColumnKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseColumnKind", ParseBaseColumnKind, k)
}

type BaseViewKind string

const (
	BaseViewKindTable    BaseViewKind = "table"
	BaseViewKindBoard    BaseViewKind = "board"
	BaseViewKindGallery  BaseViewKind = "gallery"
	BaseViewKindTimeline BaseViewKind = "timeline"
)

var AllBaseViewKinds = []BaseViewKind{
	BaseViewKindTable,
	BaseViewKindBoard,
	BaseViewKindGallery,
	BaseViewKindTimeline,
}

func ParseBaseViewKind(s string) (BaseViewKind, bool) {
	switch BaseViewKind(s) {
	case BaseViewKindTable, BaseViewKindBoard, BaseViewKindGallery, BaseViewKindTimeline:
		return BaseViewKind(s), true
	default:
		return "", false
	}
}

func (k *BaseViewKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseViewKind", ParseBaseViewKind, k)
}

type BaseRowDensity string

const (
	BaseRowDensityCompact     BaseRowDensity = "compact"
	BaseRowDensityDefault     BaseRowDensity = "default"
	BaseRowDensityComfortable BaseRowDensity = "comfortable"
)

var AllBaseRowDensities = []BaseRowDensity{
	BaseRowDensityCompact,
	BaseRowDensityDefault,
	BaseRowDensityComfortable,
}

func ParseBaseRowDensity(s string) (BaseRowDensity, bool) {
	switch BaseRowDensity(s) {
	case BaseRowDensityCompact, BaseRowDensityDefault, BaseRowDensityComfortable:
		return BaseRowDensity(s), true
	default:
		return "", false
	}
}

func (d *BaseRowDensity) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseRowDensity", ParseBaseRowDensity, d)
}

type BaseSummaryOp string

const (
	BaseSummaryOpCount         BaseSummaryOp = "count"
	BaseSummaryOpCountEmpty    BaseSummaryOp = "countEmpty"
	BaseSummaryOpCountFilled   BaseSummaryOp = "countFilled"
	BaseSummaryOpPercentFilled BaseSummaryOp = "percentFilled"
	BaseSummaryOpUnique        BaseSummaryOp = "unique"
	BaseSummaryOpSum           BaseSummaryOp = "sum"
	BaseSummaryOpAvg           BaseSummaryOp = "avg"
	BaseSummaryOpMin           BaseSummaryOp = "min"
	BaseSummaryOpMax           BaseSummaryOp = "max"
)

var AllBaseSummaryOps = []BaseSummaryOp{
	BaseSummaryOpCount, BaseSummaryOpCountEmpty, BaseSummaryOpCountFilled, BaseSummaryOpPercentFilled,
	BaseSummaryOpUnique, BaseSummaryOpSum, BaseSummaryOpAvg, BaseSummaryOpMin, BaseSummaryOpMax,
}

func ParseBaseSummaryOp(s string) (BaseSummaryOp, bool) {
	switch BaseSummaryOp(s) {
	case BaseSummaryOpCount, BaseSummaryOpCountEmpty, BaseSummaryOpCountFilled, BaseSummaryOpPercentFilled,
		BaseSummaryOpUnique, BaseSummaryOpSum, BaseSummaryOpAvg, BaseSummaryOpMin, BaseSummaryOpMax:
		return BaseSummaryOp(s), true
	default:
		return "", false
	}
}

func (o *BaseSummaryOp) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseSummaryOp", ParseBaseSummaryOp, o)
}

type BaseFilterOp string

const (
	BaseFilterOpEq          BaseFilterOp = "eq"
	BaseFilterOpNeq         BaseFilterOp = "neq"
	BaseFilterOpContains    BaseFilterOp = "contains"
	BaseFilterOpNotContains BaseFilterOp = "notContains"
	BaseFilterOpStartsWith  BaseFilterOp = "startsWith"
	BaseFilterOpGt          BaseFilterOp = "gt"
	BaseFilterOpGte         BaseFilterOp = "gte"
	BaseFilterOpLt          BaseFilterOp = "lt"
	BaseFilterOpLte         BaseFilterOp = "lte"
	BaseFilterOpIsAnyOf     BaseFilterOp = "isAnyOf"
	BaseFilterOpIsNoneOf    BaseFilterOp = "isNoneOf"
	BaseFilterOpBefore      BaseFilterOp = "before"
	BaseFilterOpAfter       BaseFilterOp = "after"
	BaseFilterOpIsBetween   BaseFilterOp = "isBetween"
	BaseFilterOpNotEmpty    BaseFilterOp = "notEmpty"
	BaseFilterOpEmpty       BaseFilterOp = "empty"
)

var AllBaseFilterOps = []BaseFilterOp{
	BaseFilterOpEq, BaseFilterOpNeq, BaseFilterOpContains, BaseFilterOpNotContains,
	BaseFilterOpStartsWith, BaseFilterOpGt, BaseFilterOpGte, BaseFilterOpLt,
	BaseFilterOpLte, BaseFilterOpIsAnyOf, BaseFilterOpIsNoneOf, BaseFilterOpBefore,
	BaseFilterOpAfter, BaseFilterOpIsBetween, BaseFilterOpNotEmpty, BaseFilterOpEmpty,
}

func ParseBaseFilterOp(s string) (BaseFilterOp, bool) {
	switch BaseFilterOp(s) {
	case BaseFilterOpEq, BaseFilterOpNeq, BaseFilterOpContains, BaseFilterOpNotContains,
		BaseFilterOpStartsWith, BaseFilterOpGt, BaseFilterOpGte, BaseFilterOpLt,
		BaseFilterOpLte, BaseFilterOpIsAnyOf, BaseFilterOpIsNoneOf, BaseFilterOpBefore,
		BaseFilterOpAfter, BaseFilterOpIsBetween, BaseFilterOpNotEmpty, BaseFilterOpEmpty:
		return BaseFilterOp(s), true
	default:
		return "", false
	}
}

func (o *BaseFilterOp) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseFilterOp", ParseBaseFilterOp, o)
}

type BaseFilterConjunction string

const (
	BaseFilterConjunctionAnd BaseFilterConjunction = "and"
	BaseFilterConjunctionOr  BaseFilterConjunction = "or"
)

var AllBaseFilterConjunctions = []BaseFilterConjunction{
	BaseFilterConjunctionAnd,
	BaseFilterConjunctionOr,
}

func ParseBaseFilterConjunction(s string) (BaseFilterConjunction, bool) {
	switch BaseFilterConjunction(s) {
	case BaseFilterConjunctionAnd, BaseFilterConjunctionOr:
		return BaseFilterConjunction(s), true
	default:
		return "", false
	}
}

func (c *BaseFilterConjunction) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseFilterConjunction", ParseBaseFilterConjunction, c)
}

type BaseSelectOption struct {
	Value string  `json:"value"`
	Label *string `json:"label,omitempty"`
	Color *string `json:"color,omitempty"`
}

type BaseAgentColumnConfig struct {
	AgentId        *string `json:"agentId,omitempty"`
	PromptTemplate string  `json:"promptTemplate"`
	TargetColumnId *string `json:"targetColumnId,omitempty"`
	SpawnIssueRepo *string `json:"spawnIssueRepo,omitempty"`
}

// BaseDateRangeSeparators joins the two days of a date range written as text ("2026-01-01 -> 2026-01-05").
var BaseDateRangeSeparators = [2]string{"->", ".."}

type BaseColumnConstraints struct {
	Required          *bool       `json:"required,omitempty"`
	Unique            *bool       `json:"unique,omitempty"`
	StrictOptions     *bool       `json:"strictOptions,omitempty"`
	AllowCreateOption *bool       `json:"allowCreateOption,omitempty"`
	MaxSelected       *uint32     `json:"maxSelected,omitempty"`
	Min               *JsNumber   `json:"min,omitempty"`
	Max               *JsNumber   `json:"max,omitempty"`
	Precision         *uint32     `json:"precision,omitempty"`
	MinLen            *uint32     `json:"minLen,omitempty"`
	MaxLen            *uint32     `json:"maxLen,omitempty"`
	Pattern           *string     `json:"pattern,omitempty"`
	IncludeTime       *bool       `json:"includeTime,omitempty"`
	IsRange           *bool       `json:"isRange,omitempty"`
	MinDate           *string     `json:"minDate,omitempty"`
	MaxDate           *string     `json:"maxDate,omitempty"`
	AllowedRepo       *string     `json:"allowedRepo,omitempty"`
	AllowedNoteTypes  *[]NoteType `json:"allowedNoteTypes,omitempty"`
	RatingMax         *uint8      `json:"ratingMax,omitempty"`
}

type BaseColumn struct {
	ID           string                 `json:"id"`
	Name         string                 `json:"name"`
	Kind         BaseColumnKind         `json:"kind"`
	Options      *[]BaseSelectOption    `json:"options,omitempty"`
	AgentConfig  *BaseAgentColumnConfig `json:"agentConfig,omitempty"`
	Formula      *string                `json:"formula,omitempty"`
	Width        *uint32                `json:"width,omitempty"`
	IsPrimary    *bool                  `json:"isPrimary,omitempty"`
	Description  *string                `json:"description,omitempty"`
	DefaultValue *BaseCellValue         `json:"defaultValue,omitempty"`
	Constraints  *BaseColumnConstraints `json:"constraints,omitempty"`
	Frozen       *bool                  `json:"frozen,omitempty"`
}

type BaseCellValueTag string

const (
	BaseCellValueTagText      BaseCellValueTag = "text"
	BaseCellValueTagNumber    BaseCellValueTag = "number"
	BaseCellValueTagBool      BaseCellValueTag = "bool"
	BaseCellValueTagStrings   BaseCellValueTag = "strings"
	BaseCellValueTagProgress  BaseCellValueTag = "progress"
	BaseCellValueTagDateRange BaseCellValueTag = "dateRange"
	BaseCellValueTagIssueRef  BaseCellValueTag = "issueRef"
	BaseCellValueTagNoteRef   BaseCellValueTag = "noteRef"
	BaseCellValueTagAgentRef  BaseCellValueTag = "agentRef"
	BaseCellValueTagAgentRun  BaseCellValueTag = "agentRun"
	BaseCellValueTagCompare   BaseCellValueTag = "compare"
)

type BaseCellProgress struct {
	Current JsNumber  `json:"current"`
	Total   *JsNumber `json:"total,omitempty"`
}

type BaseCellDateRange struct {
	Start string  `json:"start"`
	End   *string `json:"end,omitempty"`
}

type BaseCellAgentRun struct {
	Status         string     `json:"status"`
	Summary        *string    `json:"summary,omitempty"`
	SessionId      *SessionId `json:"sessionId,omitempty"`
	SpawnedIssueId *IssueId   `json:"spawnedIssueId,omitempty"`
	UpdatedAt      int64      `json:"updatedAt"`
}

// ComparePair is one before/after pair in a compare cell.
type ComparePair struct {
	Label       string            `json:"label"`
	Before      *string           `json:"before,omitempty"`
	After       string            `json:"after"`
	Annotations []MediaAnnotation `json:"annotations,omitempty"`
}

// BaseCellValue is internally tagged by "_tag" (11 variants).
type BaseCellValue struct {
	Tag       BaseCellValueTag
	Text      string
	Number    JsNumber
	Bool      bool
	Strings   []string
	Progress  *BaseCellProgress
	DateRange *BaseCellDateRange
	IssueId   IssueId
	NoteId    NoteId
	AgentId   string
	AgentRun  *BaseCellAgentRun
	Shots     []ComparePair
}

func (v BaseCellValue) MarshalJSON() ([]byte, error) {
	switch v.Tag {
	case BaseCellValueTagText:
		return json.Marshal(struct {
			Tag   BaseCellValueTag `json:"_tag"`
			Value string           `json:"value"`
		}{Tag: v.Tag, Value: v.Text})
	case BaseCellValueTagNumber:
		return json.Marshal(struct {
			Tag   BaseCellValueTag `json:"_tag"`
			Value JsNumber         `json:"value"`
		}{Tag: v.Tag, Value: v.Number})
	case BaseCellValueTagBool:
		return json.Marshal(struct {
			Tag   BaseCellValueTag `json:"_tag"`
			Value bool             `json:"value"`
		}{Tag: v.Tag, Value: v.Bool})
	case BaseCellValueTagStrings:
		return json.Marshal(struct {
			Tag   BaseCellValueTag `json:"_tag"`
			Items []string         `json:"items"`
		}{Tag: v.Tag, Items: NonNilSlice(v.Strings)})
	case BaseCellValueTagProgress:
		if v.Progress == nil {
			return nil, fmt.Errorf("BaseCellValue(progress): nil payload")
		}
		return json.Marshal(struct {
			Tag     BaseCellValueTag `json:"_tag"`
			Current JsNumber         `json:"current"`
			Total   *JsNumber        `json:"total,omitempty"`
		}{Tag: v.Tag, Current: v.Progress.Current, Total: v.Progress.Total})
	case BaseCellValueTagDateRange:
		if v.DateRange == nil {
			return nil, fmt.Errorf("BaseCellValue(dateRange): nil payload")
		}
		return json.Marshal(struct {
			Tag   BaseCellValueTag `json:"_tag"`
			Start string           `json:"start"`
			End   *string          `json:"end,omitempty"`
		}{Tag: v.Tag, Start: v.DateRange.Start, End: v.DateRange.End})
	case BaseCellValueTagIssueRef:
		return json.Marshal(struct {
			Tag     BaseCellValueTag `json:"_tag"`
			IssueId IssueId          `json:"issueId"`
		}{Tag: v.Tag, IssueId: v.IssueId})
	case BaseCellValueTagNoteRef:
		return json.Marshal(struct {
			Tag    BaseCellValueTag `json:"_tag"`
			NoteId NoteId           `json:"noteId"`
		}{Tag: v.Tag, NoteId: v.NoteId})
	case BaseCellValueTagAgentRef:
		return json.Marshal(struct {
			Tag     BaseCellValueTag `json:"_tag"`
			AgentId string           `json:"agentId"`
		}{Tag: v.Tag, AgentId: v.AgentId})
	case BaseCellValueTagAgentRun:
		if v.AgentRun == nil {
			return nil, fmt.Errorf("BaseCellValue(agentRun): nil payload")
		}
		return json.Marshal(struct {
			Tag            BaseCellValueTag `json:"_tag"`
			Status         string           `json:"status"`
			Summary        *string          `json:"summary,omitempty"`
			SessionId      *SessionId       `json:"sessionId,omitempty"`
			SpawnedIssueId *IssueId         `json:"spawnedIssueId,omitempty"`
			UpdatedAt      int64            `json:"updatedAt"`
		}{
			Tag:            v.Tag,
			Status:         v.AgentRun.Status,
			Summary:        v.AgentRun.Summary,
			SessionId:      v.AgentRun.SessionId,
			SpawnedIssueId: v.AgentRun.SpawnedIssueId,
			UpdatedAt:      v.AgentRun.UpdatedAt,
		})
	case BaseCellValueTagCompare:
		return json.Marshal(struct {
			Tag   BaseCellValueTag `json:"_tag"`
			Shots []ComparePair    `json:"shots"`
		}{Tag: v.Tag, Shots: NonNilSlice(v.Shots)})
	default:
		return nil, fmt.Errorf("BaseCellValue: invalid _tag %q", v.Tag)
	}
}

func (v *BaseCellValue) UnmarshalJSON(data []byte) error {
	var tag struct {
		Tag BaseCellValueTag `json:"_tag"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Tag {
	case BaseCellValueTagText:
		var p struct {
			Value string `json:"value"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, Text: p.Value}
		return nil
	case BaseCellValueTagNumber:
		var p struct {
			Value JsNumber `json:"value"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, Number: p.Value}
		return nil
	case BaseCellValueTagBool:
		var p struct {
			Value bool `json:"value"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, Bool: p.Value}
		return nil
	case BaseCellValueTagStrings:
		var p struct {
			Items []string `json:"items"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, Strings: p.Items}
		return nil
	case BaseCellValueTagProgress:
		var p BaseCellProgress
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, Progress: &p}
		return nil
	case BaseCellValueTagDateRange:
		var p BaseCellDateRange
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, DateRange: &p}
		return nil
	case BaseCellValueTagIssueRef:
		var p struct {
			IssueId IssueId `json:"issueId"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, IssueId: p.IssueId}
		return nil
	case BaseCellValueTagNoteRef:
		var p struct {
			NoteId NoteId `json:"noteId"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, NoteId: p.NoteId}
		return nil
	case BaseCellValueTagAgentRef:
		var p struct {
			AgentId string `json:"agentId"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, AgentId: p.AgentId}
		return nil
	case BaseCellValueTagAgentRun:
		var p BaseCellAgentRun
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, AgentRun: &p}
		return nil
	case BaseCellValueTagCompare:
		var p struct {
			Shots []ComparePair `json:"shots"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, Shots: p.Shots}
		return nil
	default:
		return fmt.Errorf("BaseCellValue: invalid _tag %q", tag.Tag)
	}
}

// BaseRow accepts both "noteId" and alias "pageNoteId" on unmarshal, and always marshals "noteId".
type BaseRow struct {
	ID            string                   `json:"id"`
	Cells         map[string]BaseCellValue `json:"cells"`
	NoteId        NoteId                   `json:"noteId"`
	AnnotationRef *BaseAnnotationRef       `json:"annotationRef,omitempty"`
	CreatedAt     int64                    `json:"createdAt"`
	UpdatedAt     int64                    `json:"updatedAt"`
}

func (r BaseRow) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		ID            string                   `json:"id"`
		Cells         map[string]BaseCellValue `json:"cells"`
		NoteId        NoteId                   `json:"noteId"`
		AnnotationRef *BaseAnnotationRef       `json:"annotationRef,omitempty"`
		CreatedAt     int64                    `json:"createdAt"`
		UpdatedAt     int64                    `json:"updatedAt"`
	}{
		ID:            r.ID,
		Cells:         NonNilMap(r.Cells),
		NoteId:        r.NoteId,
		AnnotationRef: r.AnnotationRef,
		CreatedAt:     r.CreatedAt,
		UpdatedAt:     r.UpdatedAt,
	})
}

func (r *BaseRow) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID            string                   `json:"id"`
		Cells         map[string]BaseCellValue `json:"cells"`
		NoteId        *NoteId                  `json:"noteId"`
		PageNoteId    *NoteId                  `json:"pageNoteId"`
		AnnotationRef *BaseAnnotationRef       `json:"annotationRef,omitempty"`
		CreatedAt     int64                    `json:"createdAt"`
		UpdatedAt     int64                    `json:"updatedAt"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	noteID := ""
	if raw.NoteId != nil {
		noteID = *raw.NoteId
	} else if raw.PageNoteId != nil {
		noteID = *raw.PageNoteId
	}
	*r = BaseRow{
		ID:            raw.ID,
		Cells:         raw.Cells,
		NoteId:        noteID,
		AnnotationRef: raw.AnnotationRef,
		CreatedAt:     raw.CreatedAt,
		UpdatedAt:     raw.UpdatedAt,
	}
	return nil
}

type BaseFilterRule struct {
	ColumnId string       `json:"columnId"`
	Op       BaseFilterOp `json:"op"`
	Value    *string      `json:"value,omitempty"`
	Values   *[]string    `json:"values,omitempty"`
}

type BaseFilterGroup struct {
	Conjunction BaseFilterConjunction `json:"conjunction"`
	Rules       []BaseFilterRule      `json:"rules"`
	Groups      *[]BaseFilterGroup    `json:"groups,omitempty"`
}

func (g BaseFilterGroup) MarshalJSON() ([]byte, error) {
	type alias BaseFilterGroup
	cp := alias(g)
	cp.Rules = NonNilSlice(cp.Rules)
	return json.Marshal(cp)
}

type BaseSortRule struct {
	ColumnId string `json:"columnId"`
	Desc     bool   `json:"desc"`
}

type BaseSummaryConfig struct {
	ColumnId string        `json:"columnId"`
	Op       BaseSummaryOp `json:"op"`
}

type BaseDecoration struct {
	CoverAsset  *string   `json:"coverAsset,omitempty"`
	CoverFocalY *JsNumber `json:"coverFocalY,omitempty"`
	Icon        *string   `json:"icon,omitempty"`
	Accent      *string   `json:"accent,omitempty"`
	Subtitle    *string   `json:"subtitle,omitempty"`
}

type BaseGalleryAspectRatio string

const (
	BaseGalleryAspectRatioPortrait2x3   BaseGalleryAspectRatio = "2:3"
	BaseGalleryAspectRatioLandscape16x9 BaseGalleryAspectRatio = "16:9"
	BaseGalleryAspectRatioSquare1x1     BaseGalleryAspectRatio = "1:1"
	BaseGalleryAspectRatioAuto          BaseGalleryAspectRatio = "auto"
)

var AllBaseGalleryAspectRatios = []BaseGalleryAspectRatio{
	BaseGalleryAspectRatioPortrait2x3,
	BaseGalleryAspectRatioLandscape16x9,
	BaseGalleryAspectRatioSquare1x1,
	BaseGalleryAspectRatioAuto,
}

func ParseBaseGalleryAspectRatio(s string) (BaseGalleryAspectRatio, bool) {
	switch BaseGalleryAspectRatio(s) {
	case BaseGalleryAspectRatioPortrait2x3, BaseGalleryAspectRatioLandscape16x9, BaseGalleryAspectRatioSquare1x1, BaseGalleryAspectRatioAuto:
		return BaseGalleryAspectRatio(s), true
	default:
		return "", false
	}
}

func (r *BaseGalleryAspectRatio) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseGalleryAspectRatio", ParseBaseGalleryAspectRatio, r)
}

type BaseGalleryFit string

const (
	BaseGalleryFitCover   BaseGalleryFit = "cover"
	BaseGalleryFitContain BaseGalleryFit = "contain"
)

var AllBaseGalleryFits = []BaseGalleryFit{
	BaseGalleryFitCover,
	BaseGalleryFitContain,
}

func ParseBaseGalleryFit(s string) (BaseGalleryFit, bool) {
	switch BaseGalleryFit(s) {
	case BaseGalleryFitCover, BaseGalleryFitContain:
		return BaseGalleryFit(s), true
	default:
		return "", false
	}
}

func (f *BaseGalleryFit) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseGalleryFit", ParseBaseGalleryFit, f)
}

type BaseGalleryCardSize string

const (
	BaseGalleryCardSizeSm BaseGalleryCardSize = "sm"
	BaseGalleryCardSizeMd BaseGalleryCardSize = "md"
	BaseGalleryCardSizeLg BaseGalleryCardSize = "lg"
)

var AllBaseGalleryCardSizes = []BaseGalleryCardSize{
	BaseGalleryCardSizeSm,
	BaseGalleryCardSizeMd,
	BaseGalleryCardSizeLg,
}

func ParseBaseGalleryCardSize(s string) (BaseGalleryCardSize, bool) {
	switch BaseGalleryCardSize(s) {
	case BaseGalleryCardSizeSm, BaseGalleryCardSizeMd, BaseGalleryCardSizeLg:
		return BaseGalleryCardSize(s), true
	default:
		return "", false
	}
}

func (s *BaseGalleryCardSize) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseGalleryCardSize", ParseBaseGalleryCardSize, s)
}

type BaseGalleryConfig struct {
	CoverColumnId  *string                 `json:"coverColumnId,omitempty"`
	AspectRatio    *BaseGalleryAspectRatio `json:"aspectRatio,omitempty"`
	Fit            *BaseGalleryFit         `json:"fit,omitempty"`
	CardSize       *BaseGalleryCardSize    `json:"cardSize,omitempty"`
	VisibleColumns *[]string               `json:"visibleColumns,omitempty"`
	ShowSubtitle   *bool                   `json:"showSubtitle,omitempty"`
}

type BaseViewConfig struct {
	ID              string               `json:"id"`
	Name            string               `json:"name"`
	Kind            BaseViewKind         `json:"kind"`
	GroupBy         *string              `json:"groupBy,omitempty"`
	HiddenColumns   *[]string            `json:"hiddenColumns,omitempty"`
	ColumnOrder     *[]string            `json:"columnOrder,omitempty"`
	HideEmptyGroups *bool                `json:"hideEmptyGroups,omitempty"`
	Filters         *[]BaseFilterRule    `json:"filters,omitempty"`
	FilterGroup     *BaseFilterGroup     `json:"filterGroup,omitempty"`
	Sorts           *[]BaseSortRule      `json:"sorts,omitempty"`
	Summaries       *[]BaseSummaryConfig `json:"summaries,omitempty"`
	Gallery         *BaseGalleryConfig   `json:"gallery,omitempty"`
	Decoration      *BaseDecoration      `json:"decoration,omitempty"`
	RowDensity      *BaseRowDensity      `json:"rowDensity,omitempty"`
	ShowEmptyFields *bool                `json:"showEmptyFields,omitempty"`
}

type BaseSheet struct {
	ID         string           `json:"id"`
	Name       string           `json:"name"`
	Columns    []BaseColumn     `json:"columns"`
	Rows       []BaseRow        `json:"rows"`
	Views      []BaseViewConfig `json:"views"`
	Decoration *BaseDecoration  `json:"decoration,omitempty"`
}

func (s BaseSheet) MarshalJSON() ([]byte, error) {
	type alias BaseSheet
	cp := alias(s)
	cp.Columns = NonNilSlice(cp.Columns)
	cp.Rows = NonNilSlice(cp.Rows)
	cp.Views = NonNilSlice(cp.Views)
	return json.Marshal(cp)
}

type BaseSheetMeta struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	RowCount uint32 `json:"rowCount"`
}

type BaseTimelineTick struct {
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	LeftPct float64 `json:"leftPct"`
}

type BaseTimelineBar struct {
	RowId    string  `json:"rowId"`
	StartMs  int64   `json:"startMs"`
	EndMs    int64   `json:"endMs"`
	LeftPct  float64 `json:"leftPct"`
	WidthPct float64 `json:"widthPct"`
}

type BaseTimelineSpan struct {
	DateColumnId *string            `json:"dateColumnId,omitempty"`
	MinMs        int64              `json:"minMs"`
	MaxMs        int64              `json:"maxMs"`
	Ticks        []BaseTimelineTick `json:"ticks"`
	Bars         []BaseTimelineBar  `json:"bars"`
}

func (s BaseTimelineSpan) MarshalJSON() ([]byte, error) {
	type alias BaseTimelineSpan
	cp := alias(s)
	cp.Ticks = NonNilSlice(cp.Ticks)
	cp.Bars = NonNilSlice(cp.Bars)
	return json.Marshal(cp)
}

type BaseTimeline struct {
	Week  BaseTimelineSpan `json:"week"`
	Month BaseTimelineSpan `json:"month"`
}

type BaseDateBounds struct {
	IsRange bool    `json:"isRange"`
	Start   *string `json:"start,omitempty"`
	End     *string `json:"end,omitempty"`
}

type BaseRatingRange struct {
	Min JsNumber `json:"min"`
	Max JsNumber `json:"max"`
}

type BaseGroupSnapshot struct {
	Key           string         `json:"key"`
	Label         string         `json:"label"`
	RowIds        []string       `json:"rowIds"`
	Count         uint32         `json:"count"`
	Cell          *BaseCellValue `json:"cell,omitempty"`
	Uncategorized bool           `json:"uncategorized,omitempty"`
}

func (g BaseGroupSnapshot) MarshalJSON() ([]byte, error) {
	type alias BaseGroupSnapshot
	cp := alias(g)
	cp.RowIds = NonNilSlice(cp.RowIds)
	return json.Marshal(cp)
}

type BaseSummaryResult struct {
	ColumnId string        `json:"columnId"`
	Op       BaseSummaryOp `json:"op"`
	Value    string        `json:"value"`
}

type BaseViewRequest struct {
	ID      NoteId  `json:"id"`
	SheetId *string `json:"sheetId,omitempty"`
	ViewId  *string `json:"viewId,omitempty"`
	Query   *string `json:"query,omitempty"`
}

type BaseViewSnapshot struct {
	NoteId          NoteId              `json:"noteId"`
	Sheets          []BaseSheetMeta     `json:"sheets"`
	ActiveSheetId   string              `json:"activeSheetId"`
	ActiveViewId    string              `json:"activeViewId"`
	ActiveViewKind  BaseViewKind        `json:"activeViewKind"`
	ActiveView      BaseViewConfig      `json:"activeView"`
	Views           []BaseViewConfig    `json:"views"`
	Decoration      *BaseDecoration     `json:"decoration,omitempty"`
	Columns         []BaseColumn        `json:"columns"`
	PrimaryColumnId *string             `json:"primaryColumnId,omitempty"`
	Rows            []BaseRow           `json:"rows"`
	GroupColumnId   *string             `json:"groupColumnId,omitempty"`
	Groups          []BaseGroupSnapshot `json:"groups"`
	Summaries       []BaseSummaryResult `json:"summaries"`
	TotalRows       uint32              `json:"totalRows"`
	Timeline        *BaseTimeline       `json:"timeline,omitempty"`
}

func (s BaseViewSnapshot) MarshalJSON() ([]byte, error) {
	type alias BaseViewSnapshot
	cp := alias(s)
	cp.Sheets = NonNilSlice(cp.Sheets)
	cp.Views = NonNilSlice(cp.Views)
	cp.Columns = NonNilSlice(cp.Columns)
	cp.Rows = NonNilSlice(cp.Rows)
	cp.Groups = NonNilSlice(cp.Groups)
	cp.Summaries = NonNilSlice(cp.Summaries)
	return json.Marshal(cp)
}

type BaseUpsertRowRequest struct {
	ID         NoteId                   `json:"id"`
	SheetId    *string                  `json:"sheetId,omitempty"`
	RowId      *string                  `json:"rowId,omitempty"`
	Cells      map[string]BaseCellValue `json:"cells"`
	ClearCells []string                 `json:"clearCells,omitempty"`
	Origin     *string                  `json:"origin,omitempty"`
}

func (r BaseUpsertRowRequest) MarshalJSON() ([]byte, error) {
	type alias BaseUpsertRowRequest
	cp := alias(r)
	cp.Cells = NonNilMap(cp.Cells)
	return json.Marshal(cp)
}

type BaseTemplateKind string

const (
	BaseTemplateKindBlank       BaseTemplateKind = "blank"
	BaseTemplateKindBookShelf   BaseTemplateKind = "book_shelf"
	BaseTemplateKindGameLibrary BaseTemplateKind = "game_library"
	BaseTemplateKindAcceptance  BaseTemplateKind = "acceptance"
	BaseTemplateKindUiReview    BaseTemplateKind = "ui_review"
	BaseTemplateKindWatchlist   BaseTemplateKind = "watchlist"
)

var AllBaseTemplateKinds = []BaseTemplateKind{
	BaseTemplateKindBlank,
	BaseTemplateKindBookShelf,
	BaseTemplateKindGameLibrary,
	BaseTemplateKindAcceptance,
	BaseTemplateKindUiReview,
	BaseTemplateKindWatchlist,
}

func ParseBaseTemplateKind(s string) (BaseTemplateKind, bool) {
	switch BaseTemplateKind(s) {
	case BaseTemplateKindBlank,
		BaseTemplateKindBookShelf,
		BaseTemplateKindGameLibrary,
		BaseTemplateKindAcceptance,
		BaseTemplateKindUiReview,
		BaseTemplateKindWatchlist:
		return BaseTemplateKind(s), true
	default:
		return "", false
	}
}

func (k *BaseTemplateKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseTemplateKind", ParseBaseTemplateKind, k)
}

type BaseMutateOp string

const (
	BaseMutateOpAdd     BaseMutateOp = "add"
	BaseMutateOpUpdate  BaseMutateOp = "update"
	BaseMutateOpDelete  BaseMutateOp = "delete"
	BaseMutateOpReorder BaseMutateOp = "reorder"
	BaseMutateOpUpsert  BaseMutateOp = "upsert"
)

var AllBaseMutateOps = []BaseMutateOp{
	BaseMutateOpAdd,
	BaseMutateOpUpdate,
	BaseMutateOpDelete,
	BaseMutateOpReorder,
	BaseMutateOpUpsert,
}

func ParseBaseMutateOp(s string) (BaseMutateOp, bool) {
	switch BaseMutateOp(s) {
	case BaseMutateOpAdd, BaseMutateOpUpdate, BaseMutateOpDelete, BaseMutateOpReorder, BaseMutateOpUpsert:
		return BaseMutateOp(s), true
	default:
		return "", false
	}
}

func (o *BaseMutateOp) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseMutateOp", ParseBaseMutateOp, o)
}

type BaseCreateRequest struct {
	Title      string            `json:"title"`
	Template   *BaseTemplateKind `json:"template,omitempty"`
	Decoration *BaseDecoration   `json:"decoration,omitempty"`
	Sheets     *[]BaseSheet      `json:"sheets,omitempty"`
	ParentId   *NoteId           `json:"parentId,omitempty"`
	InTree     *bool             `json:"inTree,omitempty"`
	Channel    *string           `json:"channel,omitempty"`
	Issue      *string           `json:"issue,omitempty"`
	Announce   *bool             `json:"announce,omitempty"`
}

type BaseCreateResult struct {
	Note     Note             `json:"note"`
	Snapshot BaseViewSnapshot `json:"snapshot"`
}

type BaseColumnMutateRequest struct {
	ID        NoteId       `json:"id"`
	SheetId   *string      `json:"sheetId,omitempty"`
	Op        BaseMutateOp `json:"op"`
	Column    *BaseColumn  `json:"column,omitempty"`
	ColumnId  *string      `json:"columnId,omitempty"`
	ColumnIds *[]string    `json:"columnIds,omitempty"`
	Origin    *string      `json:"origin,omitempty"`
}

type BaseViewMutateRequest struct {
	ID              NoteId          `json:"id"`
	SheetId         *string         `json:"sheetId,omitempty"`
	Op              BaseMutateOp    `json:"op"`
	View            *BaseViewConfig `json:"view,omitempty"`
	ViewId          *string         `json:"viewId,omitempty"`
	SheetDecoration *BaseDecoration `json:"sheetDecoration,omitempty"`
	Origin          *string         `json:"origin,omitempty"`
}

type BaseRowMutateItem struct {
	RowId          *string                  `json:"rowId,omitempty"`
	Cells          map[string]BaseCellValue `json:"cells"`
	DocBlocks      *[]DocBlock              `json:"docBlocks,omitempty"`
	CoverAssetPath *string                  `json:"coverAssetPath,omitempty"`
	CoverColumnId  *string                  `json:"coverColumnId,omitempty"`
}

func (i BaseRowMutateItem) MarshalJSON() ([]byte, error) {
	type alias BaseRowMutateItem
	cp := alias(i)
	cp.Cells = NonNilMap(cp.Cells)
	return json.Marshal(cp)
}

type BaseRowMutateRequest struct {
	ID      NoteId               `json:"id"`
	SheetId *string              `json:"sheetId,omitempty"`
	Op      BaseMutateOp         `json:"op"`
	Rows    *[]BaseRowMutateItem `json:"rows,omitempty"`
	RowIds  *[]string            `json:"rowIds,omitempty"`
	Origin  *string              `json:"origin,omitempty"`
}

type BaseRunAgentColumnRequest struct {
	ID       NoteId    `json:"id"`
	SheetId  *string   `json:"sheetId,omitempty"`
	ColumnId string    `json:"columnId"`
	RowIds   *[]string `json:"rowIds,omitempty"`
	Origin   *string   `json:"origin,omitempty"`
}

type BaseRunAgentColumnResult struct {
	NoteId          NoteId   `json:"noteId"`
	SheetId         string   `json:"sheetId"`
	ColumnId        string   `json:"columnId"`
	Executed        uint32   `json:"executed"`
	UpdatedRowIds   []string `json:"updatedRowIds"`
	SpawnedIssueIds []string `json:"spawnedIssueIds"`
}

func (r BaseRunAgentColumnResult) MarshalJSON() ([]byte, error) {
	type alias BaseRunAgentColumnResult
	cp := alias(r)
	cp.UpdatedRowIds = NonNilSlice(cp.UpdatedRowIds)
	cp.SpawnedIssueIds = NonNilSlice(cp.SpawnedIssueIds)
	return json.Marshal(cp)
}
