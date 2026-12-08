package protocol

import "encoding/json"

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
