package protocol

import (
	"encoding/json"
	"fmt"
)

type RecallPreview struct {
	Lines []string `json:"lines"`
	Chars int64    `json:"chars"`
	Limit int64    `json:"limit"`
}

func (p RecallPreview) MarshalJSON() ([]byte, error) {
	type alias RecallPreview
	cp := alias(p)
	cp.Lines = NonNilSlice(cp.Lines)
	return json.Marshal(cp)
}

type MemoryKind string

const (
	MemoryKindNote    MemoryKind = "note"
	MemoryKindIssue   MemoryKind = "issue"
	MemoryKindProfile MemoryKind = "profile"
	MemoryKindEpisode MemoryKind = "episode"
)

var AllMemoryKinds = []MemoryKind{
	MemoryKindNote,
	MemoryKindIssue,
	MemoryKindProfile,
	MemoryKindEpisode,
}

func ParseMemoryKind(s string) (MemoryKind, bool) {
	switch MemoryKind(s) {
	case MemoryKindNote, MemoryKindIssue, MemoryKindProfile, MemoryKindEpisode:
		return MemoryKind(s), true
	default:
		return "", false
	}
}

func (k *MemoryKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MemoryKind", ParseMemoryKind, k)
}

type Memory struct {
	Id         string     `json:"id"`
	Agent      string     `json:"agent"`
	Kind       MemoryKind `json:"kind"`
	Text       string     `json:"text"`
	Author     ActorKind  `json:"author"`
	Repo       *string    `json:"repo,omitempty"`
	Session    *SessionId `json:"session,omitempty"`
	At         int64      `json:"at"`
	Recalled   int64      `json:"recalled"`
	RecalledAt *int64     `json:"recalledAt,omitempty"`
	Fading     bool       `json:"fading"`
	Source     *string    `json:"source,omitempty"`
	Scope      *string    `json:"scope,omitempty"`
	Title      *string    `json:"title,omitempty"`
	Importance *int64     `json:"importance,omitempty"`
	ReplacedBy *string    `json:"replacedBy,omitempty"`
}

type MemoryRequest struct {
	Text       string      `json:"text"`
	Repo       *string     `json:"repo,omitempty"`
	RequestKey *string     `json:"requestKey,omitempty"`
	Kind       *MemoryKind `json:"kind,omitempty"`
	Scope      *string     `json:"scope,omitempty"`
	Title      *string     `json:"title,omitempty"`
	Importance *int64      `json:"importance,omitempty"`
}

type MemoryScopeKind string

const (
	MemoryScopeKindGlobal  MemoryScopeKind = "global"
	MemoryScopeKindRepo    MemoryScopeKind = "repo"
	MemoryScopeKindFarm    MemoryScopeKind = "farm"
	MemoryScopeKindUnknown MemoryScopeKind = "unknown"
)

// MemoryScope is internally tagged by "kind": global | repo | farm | unknown.
type MemoryScope struct {
	Kind MemoryScopeKind `json:"kind"`
	Repo string          `json:"repo,omitempty"`
}

func MemoryScopeGlobal() MemoryScope { return MemoryScope{Kind: MemoryScopeKindGlobal} }
func MemoryScopeRepo(repo string) MemoryScope {
	return MemoryScope{Kind: MemoryScopeKindRepo, Repo: repo}
}
func MemoryScopeFarm() MemoryScope    { return MemoryScope{Kind: MemoryScopeKindFarm} }
func MemoryScopeUnknown() MemoryScope { return MemoryScope{Kind: MemoryScopeKindUnknown} }

func (s MemoryScope) MarshalJSON() ([]byte, error) {
	switch s.Kind {
	case MemoryScopeKindGlobal, MemoryScopeKindFarm, MemoryScopeKindUnknown:
		return json.Marshal(struct {
			Kind MemoryScopeKind `json:"kind"`
		}{Kind: s.Kind})
	case MemoryScopeKindRepo:
		return json.Marshal(struct {
			Kind MemoryScopeKind `json:"kind"`
			Repo string          `json:"repo"`
		}{Kind: s.Kind, Repo: s.Repo})
	default:
		return nil, fmt.Errorf("MemoryScope: unknown kind %q", s.Kind)
	}
}

func (s *MemoryScope) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind MemoryScopeKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Kind {
	case MemoryScopeKindGlobal, MemoryScopeKindFarm, MemoryScopeKindUnknown:
		*s = MemoryScope{Kind: tag.Kind}
		return nil
	case MemoryScopeKindRepo:
		var v struct {
			Repo string `json:"repo"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*s = MemoryScope{Kind: tag.Kind, Repo: v.Repo}
		return nil
	default:
		return fmt.Errorf("MemoryScope: unknown kind %q", tag.Kind)
	}
}

// MemoryFound is a memory a search found, with the source it came from and how well it matched.
type MemoryFound struct {
	Id         string      `json:"id"`
	Agent      string      `json:"agent"`
	Kind       MemoryKind  `json:"kind"`
	Text       string      `json:"text"`
	Author     ActorKind   `json:"author"`
	Repo       *string     `json:"repo,omitempty"`
	Session    *SessionId  `json:"session,omitempty"`
	At         int64       `json:"at"`
	Recalled   int64       `json:"recalled"`
	RecalledAt *int64      `json:"recalledAt,omitempty"`
	Fading     bool        `json:"fading"`
	Source     string      `json:"source"`
	Score      JsNumber    `json:"score"`
	Scope      MemoryScope `json:"scope"`
	Title      *string     `json:"title,omitempty"`
	Importance *int64      `json:"importance,omitempty"`
	ReplacedBy *string     `json:"replacedBy,omitempty"`
}

type MemorySearch struct {
	Found    []MemoryFound `json:"found"`
	Coverage []string      `json:"coverage"`
}

func (s MemorySearch) MarshalJSON() ([]byte, error) {
	type alias MemorySearch
	cp := alias(s)
	cp.Found = NonNilSlice(cp.Found)
	cp.Coverage = NonNilSlice(cp.Coverage)
	return json.Marshal(cp)
}

type MemoryList struct {
	Memories []Memory           `json:"memories"`
	Sources  []MemorySourceInfo `json:"sources"`
}

func (l MemoryList) MarshalJSON() ([]byte, error) {
	type alias MemoryList
	cp := alias(l)
	cp.Memories = NonNilSlice(cp.Memories)
	cp.Sources = NonNilSlice(cp.Sources)
	return json.Marshal(cp)
}

type MemoryListInput struct {
	Agent string `json:"agent"`
}

type MemoryRecallInput struct {
	Agent string  `json:"agent"`
	Repo  *string `json:"repo,omitempty"`
	Text  *string `json:"text,omitempty"`
}

type MemoryCreateInput struct {
	Agent      string      `json:"agent"`
	Text       string      `json:"text"`
	Repo       *string     `json:"repo,omitempty"`
	RequestKey *string     `json:"requestKey,omitempty"`
	Kind       *MemoryKind `json:"kind,omitempty"`
	Scope      *string     `json:"scope,omitempty"`
	Title      *string     `json:"title,omitempty"`
	Importance *int64      `json:"importance,omitempty"`
}

type MemorySearchInput struct {
	Agent *string `json:"agent,omitempty"`
	Repo  *string `json:"repo,omitempty"`
	Text  *string `json:"text,omitempty"`
}

type MemoryDeleteInput struct {
	Agent  string `json:"agent"`
	Memory string `json:"memory"`
}
