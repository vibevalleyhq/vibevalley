package game

import (
	"fmt"
	"maps"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type DailyTaskSpec struct {
	Kind        protocol.DailyTaskKind
	Target      int64
	RewardCoins int64
}

var dailyPool = [4]DailyTaskSpec{
	{Kind: protocol.DailyTaskKindTestsPassed, Target: 1, RewardCoins: 25},
	{Kind: protocol.DailyTaskKindReviewsCompleted, Target: 1, RewardCoins: 20},
	{Kind: protocol.DailyTaskKindCleanHarvest, Target: 1, RewardCoins: 30},
	{Kind: protocol.DailyTaskKindMilestoneDone, Target: 1, RewardCoins: 25},
}

const DailyTaskCount = 3

// LocalDay returns YYYY-MM-DD in the given timezone (or time.Local if loc is nil) for ms timestamp at.
func LocalDay(at int64) string {
	return LocalDayIn(at, time.Local)
}

func LocalDayIn(at int64, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	return time.UnixMilli(at).In(loc).Format("2006-01-02")
}

// Fnv32a computes the 32-bit FNV-1a hash of s.
func Fnv32a(s string) uint32 {
	var h uint32 = 0x811c9dc5
	for i := 0; i < len(s); i++ {
		h = (h ^ uint32(s[i])) * 0x01000193
	}
	return h
}

func DailySpecsForDay(day string) []DailyTaskSpec {
	skip := int(Fnv32a(day)) % len(dailyPool)
	out := make([]DailyTaskSpec, 0, DailyTaskCount)
	for i, spec := range dailyPool {
		if i != skip {
			out = append(out, spec)
		}
	}
	return out
}

func DailyTaskId(day string, kind protocol.DailyTaskKind) string {
	return fmt.Sprintf("%s:%s", day, string(kind))
}

type DayActivity struct {
	TestsPassed      map[string]struct{}
	ReviewsCompleted map[string]struct{}
	CleanHarvest     map[string]struct{}
	MilestoneDone    map[string]struct{}
	Settled          map[string]int64
	SettledCoins     int64
}

func NewDayActivity() *DayActivity {
	return &DayActivity{
		TestsPassed:      map[string]struct{}{},
		ReviewsCompleted: map[string]struct{}{},
		CleanHarvest:     map[string]struct{}{},
		MilestoneDone:    map[string]struct{}{},
		Settled:          map[string]int64{},
	}
}

func (a *DayActivity) Clone() *DayActivity {
	if a == nil {
		return NewDayActivity()
	}
	cp := NewDayActivity()
	for k := range a.TestsPassed {
		cp.TestsPassed[k] = struct{}{}
	}
	for k := range a.ReviewsCompleted {
		cp.ReviewsCompleted[k] = struct{}{}
	}
	for k := range a.CleanHarvest {
		cp.CleanHarvest[k] = struct{}{}
	}
	for k := range a.MilestoneDone {
		cp.MilestoneDone[k] = struct{}{}
	}
	maps.Copy(cp.Settled, a.Settled)
	cp.SettledCoins = a.SettledCoins
	return cp
}

func (a *DayActivity) CountFor(kind protocol.DailyTaskKind) int64 {
	if a == nil {
		return 0
	}
	switch kind {
	case protocol.DailyTaskKindTestsPassed:
		return int64(len(a.TestsPassed))
	case protocol.DailyTaskKindReviewsCompleted:
		return int64(len(a.ReviewsCompleted))
	case protocol.DailyTaskKindCleanHarvest:
		return int64(len(a.CleanHarvest))
	case protocol.DailyTaskKindMilestoneDone:
		return int64(len(a.MilestoneDone))
	default:
		return 0
	}
}

func DailyBoardFor(byDay map[string]*DayActivity, day string) protocol.DailyTaskBoard {
	act := byDay[day]
	specs := DailySpecsForDay(day)
	tasks := make([]protocol.DailyTask, 0, len(specs))
	for _, spec := range specs {
		id := DailyTaskId(day, spec.Kind)
		raw := act.CountFor(spec.Kind)
		progress := min(raw, spec.Target)
		var settledAt *int64
		if act != nil {
			if ts, ok := act.Settled[id]; ok {
				settledAt = &ts
			}
		}
		settled := settledAt != nil
		completed := progress >= spec.Target || settled
		if settled {
			progress = spec.Target
		}
		key := string(spec.Kind)
		title, detail := gameDailyTexts(key)
		tasks = append(tasks, protocol.DailyTask{
			Id:          id,
			Kind:        spec.Kind,
			Title:       title,
			Detail:      detail,
			Progress:    progress,
			Target:      spec.Target,
			RewardCoins: spec.RewardCoins,
			Completed:   completed,
			Settled:     settled,
			SettledAt:   settledAt,
		})
	}
	var settledCoins int64
	if act != nil {
		settledCoins = act.SettledCoins
	}
	return protocol.DailyTaskBoard{
		Day:               day,
		Tasks:             tasks,
		SettledCoinsToday: settledCoins,
	}
}

func UnsettledDailyTasks(byDay map[string]*DayActivity, day string) []protocol.DailyTask {
	board := DailyBoardFor(byDay, day)
	var out []protocol.DailyTask
	for _, task := range board.Tasks {
		if task.Completed && !task.Settled {
			out = append(out, task)
		}
	}
	return out
}
