package protocol

import (
	"encoding/json"
	"fmt"
	"strings"
)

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
