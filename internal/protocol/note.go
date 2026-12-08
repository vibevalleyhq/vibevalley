package protocol

import (
	"encoding/json"
	"fmt"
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
