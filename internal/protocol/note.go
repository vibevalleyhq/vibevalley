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
			return nil, fmt.Errorf("NotePreview(doc): nil payload")
		}
		cp := *p.Doc
		cp.Outline = NonNilSlice(cp.Outline)
		return MarshalTaggedValue("_tag", p.Tag, cp)
	case NotePreviewTagBase:
		if p.Base == nil {
			return nil, fmt.Errorf("NotePreview(base): nil payload")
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
			return nil, fmt.Errorf("NotePreview(canvas): nil payload")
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
