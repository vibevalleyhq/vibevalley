package protocol

import (
	"encoding/json"
	"strings"
)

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
