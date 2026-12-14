package game

import (
	"encoding/json"
	"fmt"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type AchievementCategory string

const (
	AchievementCategoryStarter AchievementCategory = "starter"
	AchievementCategoryHarvest AchievementCategory = "harvest"
	AchievementCategoryCraft   AchievementCategory = "craft"
	AchievementCategoryThrift  AchievementCategory = "thrift"
	AchievementCategoryTeam    AchievementCategory = "team"
	AchievementCategorySecret  AchievementCategory = "secret"
)

var AllAchievementCategories = []AchievementCategory{
	AchievementCategoryStarter,
	AchievementCategoryHarvest,
	AchievementCategoryCraft,
	AchievementCategoryThrift,
	AchievementCategoryTeam,
	AchievementCategorySecret,
}

func ParseAchievementCategory(s string) (AchievementCategory, bool) {
	switch AchievementCategory(s) {
	case AchievementCategoryStarter, AchievementCategoryHarvest, AchievementCategoryCraft,
		AchievementCategoryThrift, AchievementCategoryTeam, AchievementCategorySecret:
		return AchievementCategory(s), true
	default:
		return "", false
	}
}

func (c *AchievementCategory) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "AchievementCategory", ParseAchievementCategory, c)
}

type AchievementTier struct {
	Need    int64  `json:"need"`
	Title   string `json:"title"`
	Coins   int64  `json:"coins"`
	Reached string `json:"reached"`
}

type Achievement struct {
	Id       string              `json:"id"`
	Category AchievementCategory `json:"category"`
	Title    string              `json:"title"`
	Detail   string              `json:"detail"`
	Unit     *string             `json:"unit,omitempty"`
	Wearable bool                `json:"wearable"`
	Tiers    []AchievementTier   `json:"tiers"`
}

func (a Achievement) MarshalJSON() ([]byte, error) {
	type alias Achievement
	cp := alias(a)
	cp.Tiers = protocol.NonNilSlice(cp.Tiers)
	return json.Marshal(cp)
}

type AchievementStanding struct {
	Id    string `json:"id"`
	Tier  int64  `json:"tier"`
	Count int64  `json:"count"`
	Next  *int64 `json:"next,omitempty"`
}

type AchievementList struct {
	Items     []Achievement         `json:"items"`
	Standings []AchievementStanding `json:"standings"`
}

func (l AchievementList) MarshalJSON() ([]byte, error) {
	type alias AchievementList
	cp := alias(l)
	cp.Items = protocol.NonNilSlice(cp.Items)
	cp.Standings = protocol.NonNilSlice(cp.Standings)
	return json.Marshal(cp)
}

type LedgerEntryHarvested struct {
	At      int64              `json:"at"`
	Session protocol.SessionId `json:"session"`
	Agent   *string            `json:"agent,omitempty"`
	Repo    string             `json:"repo"`
	Runtime string             `json:"runtime"`
	Commits int64              `json:"commits"`
	Cny     *protocol.JsNumber `json:"cny,omitempty"`
	Runs    int64              `json:"runs"`
}

type LedgerEntryFailed struct {
	At      int64              `json:"at"`
	Session protocol.SessionId `json:"session"`
	Agent   *string            `json:"agent,omitempty"`
}

type LedgerEntryConflicted struct {
	At      int64              `json:"at"`
	Session protocol.SessionId `json:"session"`
}

type LedgerEntryTold struct {
	At      int64              `json:"at"`
	Session protocol.SessionId `json:"session"`
}

type LedgerEntryReviewed struct {
	At      int64              `json:"at"`
	Session protocol.SessionId `json:"session"`
}

type LedgerEntryFamily struct {
	At       int64            `json:"at"`
	Issue    protocol.IssueId `json:"issue"`
	Merged   int64            `json:"merged"`
	Parallel bool             `json:"parallel"`
}

type LedgerEntryHandoff struct {
	At      int64              `json:"at"`
	Session protocol.SessionId `json:"session"`
	To      string             `json:"to"`
}

type LedgerEntryCalled struct {
	At      int64              `json:"at"`
	Session protocol.SessionId `json:"session"`
}

type LedgerEntryHired struct {
	At      int64              `json:"at"`
	Session protocol.SessionId `json:"session"`
	Agent   *string            `json:"agent,omitempty"`
}

type LedgerEntryMomentKind string

const (
	LedgerEntryMomentKindOpened LedgerEntryMomentKind = "opened"
	LedgerEntryMomentKindSplit  LedgerEntryMomentKind = "split"
	LedgerEntryMomentKindVoice  LedgerEntryMomentKind = "voice"
	LedgerEntryMomentKindBusy6  LedgerEntryMomentKind = "busy6"
)

func ParseLedgerEntryMomentKind(s string) (LedgerEntryMomentKind, bool) {
	switch LedgerEntryMomentKind(s) {
	case LedgerEntryMomentKindOpened, LedgerEntryMomentKindSplit, LedgerEntryMomentKindVoice, LedgerEntryMomentKindBusy6:
		return LedgerEntryMomentKind(s), true
	default:
		return "", false
	}
}

func (k *LedgerEntryMomentKind) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "LedgerEntryMomentKind", ParseLedgerEntryMomentKind, k)
}

type LedgerEntryMoment struct {
	At int64 `json:"at"`
}

type LedgerEntryLevel struct {
	At    int64 `json:"at"`
	Level int64 `json:"level"`
}

type LedgerEntryTitled struct {
	At          int64   `json:"at"`
	Achievement *string `json:"achievement,omitempty"`
	Tier        *int64  `json:"tier,omitempty"`
}

type LedgerEntryPurchased struct {
	At       int64                 `json:"at"`
	ItemId   string                `json:"itemId"`
	ItemKind protocol.ShopItemKind `json:"itemKind"`
	Price    int64                 `json:"price"`
}

type LedgerEntryDailySettled struct {
	At       int64                  `json:"at"`
	Day      string                 `json:"day"`
	TaskId   string                 `json:"taskId"`
	TaskKind protocol.DailyTaskKind `json:"taskKind"`
	Coins    int64                  `json:"coins"`
}

type LedgerEntryCheckPassed struct {
	At  int64  `json:"at"`
	Key string `json:"key"`
}

type LedgerEntryReviewCompleted struct {
	At     int64  `json:"at"`
	Key    string `json:"key"`
	Passed bool   `json:"passed"`
}

type LedgerEntryDelivered struct {
	At    int64            `json:"at"`
	Issue protocol.IssueId `json:"issue"`
	Clean bool             `json:"clean"`
}

type LedgerEntryKind string

const (
	LedgerEntryKindHarvested       LedgerEntryKind = "harvested"
	LedgerEntryKindFailed          LedgerEntryKind = "failed"
	LedgerEntryKindConflicted      LedgerEntryKind = "conflicted"
	LedgerEntryKindTold            LedgerEntryKind = "told"
	LedgerEntryKindReviewed        LedgerEntryKind = "reviewed"
	LedgerEntryKindFamily          LedgerEntryKind = "family"
	LedgerEntryKindHandoff         LedgerEntryKind = "handoff"
	LedgerEntryKindCalled          LedgerEntryKind = "called"
	LedgerEntryKindHired           LedgerEntryKind = "hired"
	LedgerEntryKindOpened          LedgerEntryKind = "opened"
	LedgerEntryKindSplit           LedgerEntryKind = "split"
	LedgerEntryKindVoice           LedgerEntryKind = "voice"
	LedgerEntryKindBusy6           LedgerEntryKind = "busy6"
	LedgerEntryKindLevel           LedgerEntryKind = "level"
	LedgerEntryKindTitled          LedgerEntryKind = "titled"
	LedgerEntryKindPurchased       LedgerEntryKind = "purchased"
	LedgerEntryKindDailySettled    LedgerEntryKind = "dailySettled"
	LedgerEntryKindCheckPassed     LedgerEntryKind = "checkPassed"
	LedgerEntryKindReviewCompleted LedgerEntryKind = "reviewCompleted"
	LedgerEntryKindDelivered       LedgerEntryKind = "delivered"
)

type LedgerEntry struct {
	Kind            LedgerEntryKind             `json:"kind"`
	Harvested       *LedgerEntryHarvested       `json:"-"`
	Failed          *LedgerEntryFailed          `json:"-"`
	Conflicted      *LedgerEntryConflicted      `json:"-"`
	Told            *LedgerEntryTold            `json:"-"`
	Reviewed        *LedgerEntryReviewed        `json:"-"`
	Family          *LedgerEntryFamily          `json:"-"`
	Handoff         *LedgerEntryHandoff         `json:"-"`
	Called          *LedgerEntryCalled          `json:"-"`
	Hired           *LedgerEntryHired           `json:"-"`
	Moment          *LedgerEntryMoment          `json:"-"`
	Level           *LedgerEntryLevel           `json:"-"`
	Titled          *LedgerEntryTitled          `json:"-"`
	Purchased       *LedgerEntryPurchased       `json:"-"`
	DailySettled    *LedgerEntryDailySettled    `json:"-"`
	CheckPassed     *LedgerEntryCheckPassed     `json:"-"`
	ReviewCompleted *LedgerEntryReviewCompleted `json:"-"`
	Delivered       *LedgerEntryDelivered       `json:"-"`
}

func (e LedgerEntry) At() int64 {
	switch e.Kind {
	case LedgerEntryKindHarvested:
		if e.Harvested != nil {
			return e.Harvested.At
		}
	case LedgerEntryKindFailed:
		if e.Failed != nil {
			return e.Failed.At
		}
	case LedgerEntryKindConflicted:
		if e.Conflicted != nil {
			return e.Conflicted.At
		}
	case LedgerEntryKindTold:
		if e.Told != nil {
			return e.Told.At
		}
	case LedgerEntryKindReviewed:
		if e.Reviewed != nil {
			return e.Reviewed.At
		}
	case LedgerEntryKindFamily:
		if e.Family != nil {
			return e.Family.At
		}
	case LedgerEntryKindHandoff:
		if e.Handoff != nil {
			return e.Handoff.At
		}
	case LedgerEntryKindCalled:
		if e.Called != nil {
			return e.Called.At
		}
	case LedgerEntryKindHired:
		if e.Hired != nil {
			return e.Hired.At
		}
	case LedgerEntryKindOpened, LedgerEntryKindSplit, LedgerEntryKindVoice, LedgerEntryKindBusy6:
		if e.Moment != nil {
			return e.Moment.At
		}
	case LedgerEntryKindLevel:
		if e.Level != nil {
			return e.Level.At
		}
	case LedgerEntryKindTitled:
		if e.Titled != nil {
			return e.Titled.At
		}
	case LedgerEntryKindPurchased:
		if e.Purchased != nil {
			return e.Purchased.At
		}
	case LedgerEntryKindDailySettled:
		if e.DailySettled != nil {
			return e.DailySettled.At
		}
	case LedgerEntryKindCheckPassed:
		if e.CheckPassed != nil {
			return e.CheckPassed.At
		}
	case LedgerEntryKindReviewCompleted:
		if e.ReviewCompleted != nil {
			return e.ReviewCompleted.At
		}
	case LedgerEntryKindDelivered:
		if e.Delivered != nil {
			return e.Delivered.At
		}
	}
	return 0
}

func marshalTaggedKind[T any](kind LedgerEntryKind, payload *T) ([]byte, error) {
	head, err := json.Marshal(struct {
		Kind LedgerEntryKind `json:"kind"`
	}{kind})
	if err != nil || payload == nil {
		return head, err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	if len(body) <= 2 || body[0] != '{' || body[len(body)-1] != '}' {
		return head, nil
	}
	out := make([]byte, 0, len(head)+len(body))
	out = append(out, head[:len(head)-1]...)
	out = append(out, ',')
	out = append(out, body[1:]...)
	return out, nil
}

func unmarshalTagged[T any](data []byte, dst **T) error {
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*dst = &v
	return nil
}

func (e LedgerEntry) MarshalJSON() ([]byte, error) {
	switch e.Kind {
	case LedgerEntryKindHarvested:
		return marshalTaggedKind(e.Kind, e.Harvested)
	case LedgerEntryKindFailed:
		return marshalTaggedKind(e.Kind, e.Failed)
	case LedgerEntryKindConflicted:
		return marshalTaggedKind(e.Kind, e.Conflicted)
	case LedgerEntryKindTold:
		return marshalTaggedKind(e.Kind, e.Told)
	case LedgerEntryKindReviewed:
		return marshalTaggedKind(e.Kind, e.Reviewed)
	case LedgerEntryKindFamily:
		return marshalTaggedKind(e.Kind, e.Family)
	case LedgerEntryKindHandoff:
		return marshalTaggedKind(e.Kind, e.Handoff)
	case LedgerEntryKindCalled:
		return marshalTaggedKind(e.Kind, e.Called)
	case LedgerEntryKindHired:
		return marshalTaggedKind(e.Kind, e.Hired)
	case LedgerEntryKindOpened, LedgerEntryKindSplit, LedgerEntryKindVoice, LedgerEntryKindBusy6:
		return marshalTaggedKind(e.Kind, e.Moment)
	case LedgerEntryKindLevel:
		return marshalTaggedKind(e.Kind, e.Level)
	case LedgerEntryKindTitled:
		return marshalTaggedKind(e.Kind, e.Titled)
	case LedgerEntryKindPurchased:
		return marshalTaggedKind(e.Kind, e.Purchased)
	case LedgerEntryKindDailySettled:
		return marshalTaggedKind(e.Kind, e.DailySettled)
	case LedgerEntryKindCheckPassed:
		return marshalTaggedKind(e.Kind, e.CheckPassed)
	case LedgerEntryKindReviewCompleted:
		return marshalTaggedKind(e.Kind, e.ReviewCompleted)
	case LedgerEntryKindDelivered:
		return marshalTaggedKind(e.Kind, e.Delivered)
	default:
		return nil, fmt.Errorf("LedgerEntry: unknown kind %q", e.Kind)
	}
}

func (e *LedgerEntry) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind LedgerEntryKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*e = LedgerEntry{Kind: tag.Kind}
	switch tag.Kind {
	case LedgerEntryKindHarvested:
		return unmarshalTagged(data, &e.Harvested)
	case LedgerEntryKindFailed:
		return unmarshalTagged(data, &e.Failed)
	case LedgerEntryKindConflicted:
		return unmarshalTagged(data, &e.Conflicted)
	case LedgerEntryKindTold:
		return unmarshalTagged(data, &e.Told)
	case LedgerEntryKindReviewed:
		return unmarshalTagged(data, &e.Reviewed)
	case LedgerEntryKindFamily:
		return unmarshalTagged(data, &e.Family)
	case LedgerEntryKindHandoff:
		return unmarshalTagged(data, &e.Handoff)
	case LedgerEntryKindCalled:
		return unmarshalTagged(data, &e.Called)
	case LedgerEntryKindHired:
		return unmarshalTagged(data, &e.Hired)
	case LedgerEntryKindOpened, LedgerEntryKindSplit, LedgerEntryKindVoice, LedgerEntryKindBusy6:
		return unmarshalTagged(data, &e.Moment)
	case LedgerEntryKindLevel:
		return unmarshalTagged(data, &e.Level)
	case LedgerEntryKindTitled:
		return unmarshalTagged(data, &e.Titled)
	case LedgerEntryKindPurchased:
		return unmarshalTagged(data, &e.Purchased)
	case LedgerEntryKindDailySettled:
		return unmarshalTagged(data, &e.DailySettled)
	case LedgerEntryKindCheckPassed:
		return unmarshalTagged(data, &e.CheckPassed)
	case LedgerEntryKindReviewCompleted:
		return unmarshalTagged(data, &e.ReviewCompleted)
	case LedgerEntryKindDelivered:
		return unmarshalTagged(data, &e.Delivered)
	default:
		return fmt.Errorf("LedgerEntry: unknown kind %q", tag.Kind)
	}
}

type ChooseTitleRequest struct {
	Achievement *string `json:"achievement,omitempty"`
	Tier        *int64  `json:"tier,omitempty"`
}
