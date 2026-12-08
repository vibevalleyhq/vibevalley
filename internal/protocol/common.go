package protocol

import (
	"encoding/json"
	"fmt"
	"strings"
)

type IssueId = string
type SessionId = string
type NoteId = string
type SuggestionId = string
type MessageId = string

// ParticipantKind discriminates ParticipantId.
type ParticipantKind string

const (
	ParticipantKindUser    ParticipantKind = "user"
	ParticipantKindAgent   ParticipantKind = "agent"
	ParticipantKindSession ParticipantKind = "session"
)

// ParticipantId is the unified collaboration participant identity:
// canonical wire format: "user:<id>", "agent:<profile>", "session:<id>".
type ParticipantId struct {
	Kind ParticipantKind
	ID   string
}

func ParticipantUser(id string) ParticipantId {
	return ParticipantId{Kind: ParticipantKindUser, ID: id}
}
func ParticipantAgent(p string) ParticipantId {
	return ParticipantId{Kind: ParticipantKindAgent, ID: p}
}
func ParticipantSession(id string) ParticipantId {
	return ParticipantId{Kind: ParticipantKindSession, ID: id}
}
func ParticipantLocalUser() ParticipantId {
	return ParticipantId{Kind: ParticipantKindUser, ID: "self"}
}

func ParticipantFromParts(kind, id string) (ParticipantId, bool) {
	if id == "" {
		return ParticipantId{}, false
	}
	switch ParticipantKind(kind) {
	case ParticipantKindUser, ParticipantKindAgent, ParticipantKindSession:
		return ParticipantId{Kind: ParticipantKind(kind), ID: id}, true
	default:
		return ParticipantId{}, false
	}
}

func ParseParticipantId(s string) (ParticipantId, bool) {
	kind, id, ok := strings.Cut(s, ":")
	if !ok {
		return ParticipantId{}, false
	}
	return ParticipantFromParts(kind, id)
}

func (p ParticipantId) KindStr() string { return string(p.Kind) }
func (p ParticipantId) RawId() string   { return p.ID }
func (p ParticipantId) IsHuman() bool   { return p.Kind == ParticipantKindUser }
func (p ParticipantId) IsAgent() bool {
	return p.Kind == ParticipantKindAgent || p.Kind == ParticipantKindSession
}
func (p ParticipantId) String() string { return string(p.Kind) + ":" + p.ID }

func (p ParticipantId) MarshalJSON() ([]byte, error) {
	if p.ID == "" || (p.Kind != ParticipantKindUser && p.Kind != ParticipantKindAgent && p.Kind != ParticipantKindSession) {
		return nil, fmt.Errorf("invalid ParticipantId: %+v", p)
	}
	return json.Marshal(p.String())
}

func (p *ParticipantId) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	parsed, ok := ParseParticipantId(s)
	if !ok {
		return fmt.Errorf("invalid ParticipantId %q; expected user:<id>, agent:<profile>, or session:<id>", s)
	}
	*p = parsed
	return nil
}

type Validation struct {
	Problem string `json:"problem"`
}

type ActorKind string

const (
	ActorKindUser   ActorKind = "user"
	ActorKindAgent  ActorKind = "agent"
	ActorKindSystem ActorKind = "system"
)

var AllActorKinds = []ActorKind{ActorKindUser, ActorKindAgent, ActorKindSystem}

func ParseActorKind(s string) (ActorKind, bool) {
	switch ActorKind(s) {
	case ActorKindUser, ActorKindAgent, ActorKindSystem:
		return ActorKind(s), true
	default:
		return "", false
	}
}

func (k *ActorKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ActorKind", ParseActorKind, k)
}

type AgentRole string

const (
	AgentRoleOrchestrator AgentRole = "orchestrator"
	AgentRoleWorker       AgentRole = "worker"
)

var AllAgentRoles = []AgentRole{AgentRoleOrchestrator, AgentRoleWorker}

func ParseAgentRole(s string) (AgentRole, bool) {
	switch AgentRole(s) {
	case AgentRoleOrchestrator, AgentRoleWorker:
		return AgentRole(s), true
	default:
		return "", false
	}
}

func (r *AgentRole) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "AgentRole", ParseAgentRole, r)
}

// Actor is internally tagged by "kind": user | agent | system.
type Actor struct {
	Kind    ActorKind  `json:"kind"`
	ID      string     `json:"id"`
	Role    *AgentRole `json:"role,omitempty"`
	Name    *string    `json:"name,omitempty"`
	ForUser *bool      `json:"forUser,omitempty"`
}

func ActorUser(id string, name *string) Actor {
	return Actor{Kind: ActorKindUser, ID: id, Name: name}
}

func ActorAgent(id string, role AgentRole, name *string, forUser *bool) Actor {
	return Actor{Kind: ActorKindAgent, ID: id, Role: &role, Name: name, ForUser: forUser}
}

func ActorSystem(id string, name *string) Actor {
	return Actor{Kind: ActorKindSystem, ID: id, Name: name}
}

func (a Actor) MarshalJSON() ([]byte, error) {
	switch a.Kind {
	case ActorKindUser:
		return json.Marshal(struct {
			Kind ActorKind `json:"kind"`
			ID   string    `json:"id"`
			Name *string   `json:"name,omitempty"`
		}{Kind: a.Kind, ID: a.ID, Name: a.Name})
	case ActorKindAgent:
		if a.Role == nil {
			return nil, fmt.Errorf("Actor(agent): missing role")
		}
		return json.Marshal(struct {
			Kind    ActorKind `json:"kind"`
			ID      string    `json:"id"`
			Role    AgentRole `json:"role"`
			Name    *string   `json:"name,omitempty"`
			ForUser *bool     `json:"forUser,omitempty"`
		}{Kind: a.Kind, ID: a.ID, Role: *a.Role, Name: a.Name, ForUser: a.ForUser})
	case ActorKindSystem:
		return json.Marshal(struct {
			Kind ActorKind `json:"kind"`
			ID   string    `json:"id"`
			Name *string   `json:"name,omitempty"`
		}{Kind: a.Kind, ID: a.ID, Name: a.Name})
	default:
		return nil, fmt.Errorf("Actor: invalid kind %q", a.Kind)
	}
}

func (a *Actor) UnmarshalJSON(data []byte) error {
	var raw struct {
		Kind    ActorKind  `json:"kind"`
		ID      string     `json:"id"`
		Role    *AgentRole `json:"role,omitempty"`
		Name    *string    `json:"name,omitempty"`
		ForUser *bool      `json:"forUser,omitempty"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Kind {
	case ActorKindUser, ActorKindSystem:
		*a = Actor{Kind: raw.Kind, ID: raw.ID, Name: raw.Name}
		return nil
	case ActorKindAgent:
		if raw.Role == nil {
			return fmt.Errorf("Actor(agent): missing role")
		}
		*a = Actor{Kind: raw.Kind, ID: raw.ID, Role: raw.Role, Name: raw.Name, ForUser: raw.ForUser}
		return nil
	default:
		return fmt.Errorf("Actor: invalid kind %q", raw.Kind)
	}
}

type Outcome string

const (
	OutcomeCompleted   Outcome = "completed"
	OutcomeFailed      Outcome = "failed"
	OutcomeInterrupted Outcome = "interrupted"
)

var AllOutcomes = []Outcome{OutcomeCompleted, OutcomeFailed, OutcomeInterrupted}

func ParseOutcome(s string) (Outcome, bool) {
	switch Outcome(s) {
	case OutcomeCompleted, OutcomeFailed, OutcomeInterrupted:
		return Outcome(s), true
	default:
		return "", false
	}
}

func (o *Outcome) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Outcome", ParseOutcome, o)
}

type Spent struct {
	Tokens int64     `json:"tokens"`
	Cny    *JsNumber `json:"cny,omitempty"`
}

type Retry struct {
	Attempt int64  `json:"attempt"`
	Of      *int64 `json:"of,omitempty"`
}

type Preview struct {
	Does []string `json:"does"`
}

func (p Preview) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Does []string `json:"does"`
	}{Does: NonNilSlice(p.Does)})
}

type Applied struct {
	Seq int64 `json:"seq"`
}

type KeySource string

const (
	KeySourceSettings KeySource = "settings"
	KeySourceConfig   KeySource = "config"
)

var AllKeySources = []KeySource{KeySourceSettings, KeySourceConfig}

func ParseKeySource(s string) (KeySource, bool) {
	switch KeySource(s) {
	case KeySourceSettings, KeySourceConfig:
		return KeySource(s), true
	default:
		return "", false
	}
}

func (k *KeySource) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "KeySource", ParseKeySource, k)
}

// KeyStatus always serializes `source` (null when absent) per Rust #[serialize_always].
type KeyStatus struct {
	Source *KeySource `json:"source"`
	Hint   *string    `json:"hint,omitempty"`
}

type Locale string

const (
	LocaleZh Locale = "zh"
	LocaleEn Locale = "en"
)

var AllLocales = []Locale{LocaleZh, LocaleEn}

func ParseLocale(s string) (Locale, bool) {
	switch Locale(s) {
	case LocaleZh, LocaleEn:
		return Locale(s), true
	default:
		return "", false
	}
}

func (l *Locale) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Locale", ParseLocale, l)
}

type CompareAnnotationSide string

const (
	CompareAnnotationSideBefore CompareAnnotationSide = "before"
	CompareAnnotationSideAfter  CompareAnnotationSide = "after"
	CompareAnnotationSideBoth   CompareAnnotationSide = "both"
)

var AllCompareAnnotationSides = []CompareAnnotationSide{
	CompareAnnotationSideBefore,
	CompareAnnotationSideAfter,
	CompareAnnotationSideBoth,
}

func ParseCompareAnnotationSide(s string) (CompareAnnotationSide, bool) {
	switch CompareAnnotationSide(s) {
	case CompareAnnotationSideBefore, CompareAnnotationSideAfter, CompareAnnotationSideBoth:
		return CompareAnnotationSide(s), true
	default:
		return "", false
	}
}

func (v *CompareAnnotationSide) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "CompareAnnotationSide", ParseCompareAnnotationSide, v)
}

type CompareAnnotationTone string

const (
	CompareAnnotationToneIssue CompareAnnotationTone = "issue"
	CompareAnnotationToneFixed CompareAnnotationTone = "fixed"
	CompareAnnotationToneNote  CompareAnnotationTone = "note"
)

var AllCompareAnnotationTones = []CompareAnnotationTone{
	CompareAnnotationToneIssue,
	CompareAnnotationToneFixed,
	CompareAnnotationToneNote,
}

func ParseCompareAnnotationTone(s string) (CompareAnnotationTone, bool) {
	switch CompareAnnotationTone(s) {
	case CompareAnnotationToneIssue, CompareAnnotationToneFixed, CompareAnnotationToneNote:
		return CompareAnnotationTone(s), true
	default:
		return "", false
	}
}

func (v *CompareAnnotationTone) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "CompareAnnotationTone", ParseCompareAnnotationTone, v)
}

type CompareImage struct {
	Attachment *string `json:"attachment,omitempty"`
	Url        *string `json:"url,omitempty"`
	Label      *string `json:"label,omitempty"`
}

type CompareAnnotation struct {
	N    int64                  `json:"n"`
	Side *CompareAnnotationSide `json:"side,omitempty"`
	Rect [4]float64             `json:"rect"`
	Tone *CompareAnnotationTone `json:"tone,omitempty"`
	Note string                 `json:"note"`
}

type CompareSpec struct {
	Title       *string              `json:"title,omitempty"`
	Before      *CompareImage        `json:"before,omitempty"`
	After       *CompareImage        `json:"after,omitempty"`
	Image       *CompareImage        `json:"image,omitempty"`
	Annotations *[]CompareAnnotation `json:"annotations,omitempty"`
}

type CompareMarkdownSegmentKind string

const (
	CompareMarkdownSegmentKindMarkdown CompareMarkdownSegmentKind = "markdown"
	CompareMarkdownSegmentKindCompare  CompareMarkdownSegmentKind = "compare"
)

type CompareMarkdownSegment struct {
	Kind CompareMarkdownSegmentKind `json:"kind"`
	Text string                     `json:"text,omitempty"`
	Raw  string                     `json:"raw,omitempty"`
	Spec *CompareSpec               `json:"spec,omitempty"`
}

func (s CompareMarkdownSegment) MarshalJSON() ([]byte, error) {
	switch s.Kind {
	case CompareMarkdownSegmentKindMarkdown:
		return json.Marshal(struct {
			Kind CompareMarkdownSegmentKind `json:"kind"`
			Text string                     `json:"text"`
		}{Kind: s.Kind, Text: s.Text})
	case CompareMarkdownSegmentKindCompare:
		if s.Spec == nil {
			return nil, fmt.Errorf("CompareMarkdownSegment(compare): nil Spec")
		}
		return json.Marshal(struct {
			Kind CompareMarkdownSegmentKind `json:"kind"`
			Raw  string                     `json:"raw"`
			Spec CompareSpec                `json:"spec"`
		}{Kind: s.Kind, Raw: s.Raw, Spec: *s.Spec})
	default:
		return nil, fmt.Errorf("CompareMarkdownSegment: invalid kind %q", s.Kind)
	}
}

func (s *CompareMarkdownSegment) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind CompareMarkdownSegmentKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Kind {
	case CompareMarkdownSegmentKindMarkdown:
		var v struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*s = CompareMarkdownSegment{Kind: tag.Kind, Text: v.Text}
		return nil
	case CompareMarkdownSegmentKindCompare:
		var v struct {
			Raw  string      `json:"raw"`
			Spec CompareSpec `json:"spec"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*s = CompareMarkdownSegment{Kind: tag.Kind, Raw: v.Raw, Spec: &v.Spec}
		return nil
	default:
		return fmt.Errorf("CompareMarkdownSegment: invalid kind %q", tag.Kind)
	}
}
