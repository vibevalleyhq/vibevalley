package protocol

import (
	"encoding/json"
	"fmt"
)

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
