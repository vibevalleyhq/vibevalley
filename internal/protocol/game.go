package protocol

import (
	"encoding/json"
	"fmt"
)

type PlayAction struct {
	At     int64         `json:"at"`
	Action SessionAction `json:"action"`
	Label  string        `json:"label"`
}

type PlayActionView struct {
	At         int64         `json:"at"`
	Action     SessionAction `json:"action"`
	Label      string        `json:"label"`
	ActionText string        `json:"actionText"`
}

type SessionPlay struct {
	Station      int64            `json:"station"`
	ToolsThisRun int64            `json:"toolsThisRun"`
	Counts       map[string]int64 `json:"counts"`
	Files        []string         `json:"files"`
	Commands     []string         `json:"commands"`
	RunStartedAt *int64           `json:"runStartedAt,omitempty"`
	History      []PlayAction     `json:"history"`
}

func (p SessionPlay) MarshalJSON() ([]byte, error) {
	type alias SessionPlay
	cp := alias(p)
	cp.Counts = NonNilMap(cp.Counts)
	cp.Files = NonNilSlice(cp.Files)
	cp.Commands = NonNilSlice(cp.Commands)
	cp.History = NonNilSlice(cp.History)
	return json.Marshal(cp)
}

type SessionPlayView struct {
	Station      int64            `json:"station"`
	ToolsThisRun int64            `json:"toolsThisRun"`
	Counts       map[string]int64 `json:"counts"`
	Files        []string         `json:"files"`
	Commands     []string         `json:"commands"`
	RunStartedAt *int64           `json:"runStartedAt,omitempty"`
	History      []PlayActionView `json:"history"`
}

func (p SessionPlayView) MarshalJSON() ([]byte, error) {
	type alias SessionPlayView
	cp := alias(p)
	cp.Counts = NonNilMap(cp.Counts)
	cp.Files = NonNilSlice(cp.Files)
	cp.Commands = NonNilSlice(cp.Commands)
	cp.History = NonNilSlice(cp.History)
	return json.Marshal(cp)
}

type CommitCount struct {
	Total int64  `json:"total"`
	Repos []Repo `json:"repos"`
}

func (c CommitCount) MarshalJSON() ([]byte, error) {
	type alias CommitCount
	cp := alias(c)
	cp.Repos = NonNilSlice(cp.Repos)
	return json.Marshal(cp)
}

type Unlock struct {
	Id   string `json:"id"`
	Tier int64  `json:"tier"`
	At   int64  `json:"at"`
}

type AgentTally struct {
	Hired     int64 `json:"hired"`
	Harvested int64 `json:"harvested"`
	Failed    int64 `json:"failed"`
}

type ProgressTitle struct {
	Id   string `json:"id"`
	Tier int64  `json:"tier"`
}

type ShopItemKind string

const (
	ShopItemKindDecoration ShopItemKind = "decoration"
	ShopItemKindTemplate   ShopItemKind = "template"
)

func ParseShopItemKind(s string) (ShopItemKind, bool) {
	switch ShopItemKind(s) {
	case ShopItemKindDecoration, ShopItemKindTemplate:
		return ShopItemKind(s), true
	default:
		return "", false
	}
}

func (k *ShopItemKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ShopItemKind", ParseShopItemKind, k)
}

type YardDecorationPlacement struct {
	Asset  string   `json:"asset"`
	X      JsNumber `json:"x"`
	Z      JsNumber `json:"z"`
	YawDeg JsNumber `json:"yawDeg"`
	Scale  JsNumber `json:"scale"`
}

type YardDecoration struct {
	Id     string   `json:"id"`
	Asset  string   `json:"asset"`
	Title  string   `json:"title"`
	X      JsNumber `json:"x"`
	Z      JsNumber `json:"z"`
	YawDeg JsNumber `json:"yawDeg"`
	Scale  JsNumber `json:"scale"`
}

type ShopItem struct {
	Id         string                   `json:"id"`
	Kind       ShopItemKind             `json:"kind"`
	Title      string                   `json:"title"`
	Detail     string                   `json:"detail"`
	Price      int64                    `json:"price"`
	Owned      bool                     `json:"owned"`
	Decoration *YardDecorationPlacement `json:"decoration,omitempty"`
	Template   *IssueTemplate           `json:"template,omitempty"`
}

type DailyTaskKind string

const (
	DailyTaskKindTestsPassed      DailyTaskKind = "tests_passed"
	DailyTaskKindReviewsCompleted DailyTaskKind = "reviews_completed"
	DailyTaskKindCleanHarvest     DailyTaskKind = "clean_harvest"
	DailyTaskKindMilestoneDone    DailyTaskKind = "milestone_done"
)

func ParseDailyTaskKind(s string) (DailyTaskKind, bool) {
	switch DailyTaskKind(s) {
	case DailyTaskKindTestsPassed, DailyTaskKindReviewsCompleted, DailyTaskKindCleanHarvest, DailyTaskKindMilestoneDone:
		return DailyTaskKind(s), true
	default:
		return "", false
	}
}

func (k *DailyTaskKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "DailyTaskKind", ParseDailyTaskKind, k)
}

type DailyTask struct {
	Id          string        `json:"id"`
	Kind        DailyTaskKind `json:"kind"`
	Title       string        `json:"title"`
	Detail      string        `json:"detail"`
	Progress    int64         `json:"progress"`
	Target      int64         `json:"target"`
	RewardCoins int64         `json:"rewardCoins"`
	Completed   bool          `json:"completed"`
	Settled     bool          `json:"settled"`
	SettledAt   *int64        `json:"settledAt,omitempty"`
}

type DailyTaskBoard struct {
	Day               string      `json:"day"`
	Tasks             []DailyTask `json:"tasks"`
	SettledCoinsToday int64       `json:"settledCoinsToday"`
}

func (b DailyTaskBoard) MarshalJSON() ([]byte, error) {
	type alias DailyTaskBoard
	cp := alias(b)
	cp.Tasks = NonNilSlice(cp.Tasks)
	return json.Marshal(cp)
}

type FarmShopView struct {
	Coins int64          `json:"coins"`
	Items []ShopItem     `json:"items"`
	Daily DailyTaskBoard `json:"daily"`
}

func (v FarmShopView) MarshalJSON() ([]byte, error) {
	type alias FarmShopView
	cp := alias(v)
	cp.Items = NonNilSlice(cp.Items)
	return json.Marshal(cp)
}

type ShopPurchaseRequest struct {
	Id string `json:"id"`
}

type Progress struct {
	Coins      int64                 `json:"coins"`
	Streak     int64                 `json:"streak"`
	BestStreak int64                 `json:"bestStreak"`
	Counts     map[string]int64      `json:"counts"`
	Unlocked   []Unlock              `json:"unlocked"`
	Title      *ProgressTitle        `json:"title,omitempty"`
	Agents     map[string]AgentTally `json:"agents"`
	Multiplier *JsNumber             `json:"multiplier,omitempty"`
	Purchased  []string              `json:"purchased,omitempty"`
	Daily      *DailyTaskBoard       `json:"daily,omitempty"`
}

func (p Progress) MarshalJSON() ([]byte, error) {
	type alias Progress
	cp := alias(p)
	cp.Counts = NonNilMap(cp.Counts)
	cp.Unlocked = NonNilSlice(cp.Unlocked)
	cp.Agents = NonNilMap(cp.Agents)
	return json.Marshal(cp)
}

type ProgressNews struct {
	Coins    *int64     `json:"coins,omitempty"`
	Session  *SessionId `json:"session,omitempty"`
	Unlocked []Unlock   `json:"unlocked"`
}

func (n ProgressNews) MarshalJSON() ([]byte, error) {
	type alias ProgressNews
	cp := alias(n)
	cp.Unlocked = NonNilSlice(cp.Unlocked)
	return json.Marshal(cp)
}

type FarmLevel struct {
	Level int64 `json:"level"`
	Xp    int64 `json:"xp"`
	Need  int64 `json:"need"`
}

type Crop string

const (
	CropEmpty     Crop = "empty"
	CropSeeded    Crop = "seeded"
	CropSprout    Crop = "sprout"
	CropLeafy     Crop = "leafy"
	CropFlowering Crop = "flowering"
	CropWheat     Crop = "wheat"
	CropCarrot    Crop = "carrot"
	CropWithered  Crop = "withered"
	CropWeeds     Crop = "weeds"
	CropDry       Crop = "dry"
	CropHarvested Crop = "harvested"
	CropLocked    Crop = "locked"
)

func ParseCrop(s string) (Crop, bool) {
	switch Crop(s) {
	case CropEmpty, CropSeeded, CropSprout, CropLeafy, CropFlowering, CropWheat,
		CropCarrot, CropWithered, CropWeeds, CropDry, CropHarvested, CropLocked:
		return Crop(s), true
	default:
		return "", false
	}
}

func (c *Crop) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Crop", ParseCrop, c)
}

type BadgeTone string

const (
	BadgeToneRipe  BadgeTone = "ripe"
	BadgeToneBug   BadgeTone = "bug"
	BadgeToneStuck BadgeTone = "stuck"
	BadgeToneRest  BadgeTone = "rest"
	BadgeToneWait  BadgeTone = "wait"
)

func ParseBadgeTone(s string) (BadgeTone, bool) {
	switch BadgeTone(s) {
	case BadgeToneRipe, BadgeToneBug, BadgeToneStuck, BadgeToneRest, BadgeToneWait:
		return BadgeTone(s), true
	default:
		return "", false
	}
}

func (t *BadgeTone) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BadgeTone", ParseBadgeTone, t)
}

type Badge struct {
	Text string    `json:"text"`
	Tone BadgeTone `json:"tone"`
}

type PlotView struct {
	Crop  Crop   `json:"crop"`
	Badge *Badge `json:"badge,omitempty"`
}

type FarmView struct {
	Level       FarmLevel                  `json:"level"`
	Plots       map[string]PlotView        `json:"plots"`
	Plays       map[string]SessionPlayView `json:"plays"`
	Decorations []YardDecoration           `json:"decorations,omitempty"`
}

func (v FarmView) MarshalJSON() ([]byte, error) {
	type alias FarmView
	cp := alias(v)
	cp.Plots = NonNilMap(cp.Plots)
	cp.Plays = NonNilMap(cp.Plays)
	return json.Marshal(cp)
}

type FarmFrame struct {
	Seq      int64        `json:"seq"`
	View     FarmView     `json:"view"`
	Progress *Progress    `json:"progress,omitempty"`
	Effects  []GameEffect `json:"effects"`
}

func (f FarmFrame) MarshalJSON() ([]byte, error) {
	type alias FarmFrame
	cp := alias(f)
	cp.Effects = NonNilSlice(cp.Effects)
	return json.Marshal(cp)
}

type GameEffectReward struct {
	SessionId *SessionId `json:"sessionId,omitempty"`
	Coins     int64      `json:"coins"`
	Streak    int64      `json:"streak"`
}

type GameEffectPenalty struct {
	SessionId SessionId `json:"sessionId"`
}

type GameEffectLevelUp struct {
	Level int64 `json:"level"`
}

type GameEffectAchievement struct {
	Achievement string `json:"achievement"`
	Tier        int64  `json:"tier"`
	Title       string `json:"title"`
	Reached     string `json:"reached"`
	Detail      string `json:"detail"`
	Coins       int64  `json:"coins"`
	OneOff      bool   `json:"oneOff"`
}

type GameEffectKind string

const (
	GameEffectKindReward      GameEffectKind = "reward"
	GameEffectKindPenalty     GameEffectKind = "penalty"
	GameEffectKindLevelUp     GameEffectKind = "levelUp"
	GameEffectKindAchievement GameEffectKind = "achievement"
)

type GameEffect struct {
	Kind        GameEffectKind         `json:"kind"`
	Reward      *GameEffectReward      `json:"-"`
	Penalty     *GameEffectPenalty     `json:"-"`
	LevelUp     *GameEffectLevelUp     `json:"-"`
	Achievement *GameEffectAchievement `json:"-"`
}

func (e GameEffect) MarshalJSON() ([]byte, error) {
	switch e.Kind {
	case GameEffectKindReward:
		return json.Marshal(struct {
			Kind GameEffectKind `json:"kind"`
			*GameEffectReward
		}{e.Kind, e.Reward})
	case GameEffectKindPenalty:
		return json.Marshal(struct {
			Kind GameEffectKind `json:"kind"`
			*GameEffectPenalty
		}{e.Kind, e.Penalty})
	case GameEffectKindLevelUp:
		return json.Marshal(struct {
			Kind GameEffectKind `json:"kind"`
			*GameEffectLevelUp
		}{e.Kind, e.LevelUp})
	case GameEffectKindAchievement:
		return json.Marshal(struct {
			Kind GameEffectKind `json:"kind"`
			*GameEffectAchievement
		}{e.Kind, e.Achievement})
	default:
		return nil, fmt.Errorf("GameEffect: unknown kind %q", e.Kind)
	}
}

func (e *GameEffect) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind GameEffectKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*e = GameEffect{Kind: tag.Kind}
	switch tag.Kind {
	case GameEffectKindReward:
		var v GameEffectReward
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		e.Reward = &v
	case GameEffectKindPenalty:
		var v GameEffectPenalty
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		e.Penalty = &v
	case GameEffectKindLevelUp:
		var v GameEffectLevelUp
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		e.LevelUp = &v
	case GameEffectKindAchievement:
		var v GameEffectAchievement
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		e.Achievement = &v
	default:
		return fmt.Errorf("GameEffect: unknown kind %q", tag.Kind)
	}
	return nil
}

type FactProgressChangedStation struct {
	Id      SessionId `json:"id"`
	Station int64     `json:"station"`
}

type FactProgressChanged struct {
	At       int64                       `json:"at"`
	Progress *Progress                   `json:"progress,omitempty"`
	News     *ProgressNews               `json:"news,omitempty"`
	Commits  *CommitCount                `json:"commits,omitempty"`
	Station  *FactProgressChangedStation `json:"station,omitempty"`
}
