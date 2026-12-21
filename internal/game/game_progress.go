package game

import (
	"maps"
	"math"
	"slices"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const cheapCny = 0.05

func tierOf(p *protocol.Progress, id string) int64 {
	var best int64
	for _, u := range p.Unlocked {
		if u.Id == id && u.Tier > best {
			best = u.Tier
		}
	}
	return best
}

func tierCoins(a AchievementDef, tier int64) int64 {
	if tier >= 1 && int(tier-1) < len(a.Coins) {
		return a.Coins[tier-1]
	}
	return 0
}

func streakMultiplier(streak int64) float64 {
	v := 1.0 + 0.1*float64(max(streak-1, 0))
	if v > 2.0 {
		return 2.0
	}
	return v
}

func HarvestCoins(commits, streak int64) int64 {
	base := float64(30 + min(commits*5, 30))
	return int64(math.Round(base * streakMultiplier(streak)))
}

func taskCoins(merged int64) int64 { return 30 + 10*merged }

type Seen struct {
	Told       []string
	Failed     []string
	Conflicted []string
	Reviewed   []string
	Runtimes   []string
	Daily      map[string]*DayActivity
}

func (s Seen) Clone() Seen {
	cp := Seen{
		Told:       append([]string{}, s.Told...),
		Failed:     append([]string{}, s.Failed...),
		Conflicted: append([]string{}, s.Conflicted...),
		Reviewed:   append([]string{}, s.Reviewed...),
		Runtimes:   append([]string{}, s.Runtimes...),
		Daily:      make(map[string]*DayActivity, len(s.Daily)),
	}
	for k, v := range s.Daily {
		cp.Daily[k] = v.Clone()
	}
	return cp
}

type Folded struct {
	Progress protocol.Progress
	Seen     Seen
}

func NewFolded() Folded {
	m := protocol.JsNumber(1.0)
	return Folded{
		Progress: protocol.Progress{
			Counts:     map[string]int64{},
			Unlocked:   []protocol.Unlock{},
			Agents:     map[string]protocol.AgentTally{},
			Multiplier: &m,
		},
		Seen: Seen{Daily: map[string]*DayActivity{}},
	}
}

func CloneProgress(p protocol.Progress) protocol.Progress {
	cp := p
	cp.Counts = make(map[string]int64, len(p.Counts))
	maps.Copy(cp.Counts, p.Counts)
	cp.Unlocked = append([]protocol.Unlock{}, p.Unlocked...)
	cp.Agents = make(map[string]protocol.AgentTally, len(p.Agents))
	maps.Copy(cp.Agents, p.Agents)
	cp.Purchased = append([]string{}, p.Purchased...)
	return cp
}

func atLeastCount(counts map[string]int64, id string, val int64) {
	if counts[id] < val {
		counts[id] = val
	}
}

func bumpAgentTally(p *protocol.Progress, agent *string, fn func(*protocol.AgentTally)) {
	if agent == nil || *agent == "" {
		return
	}
	t := p.Agents[*agent]
	fn(&t)
	p.Agents[*agent] = t
}

func localParts(at int64) (hour, weekday int64) {
	t := time.UnixMilli(at).In(time.Local)
	return int64(t.Hour()), int64(t.Weekday())
}

func ensureDay(m map[string]*DayActivity, day string) *DayActivity {
	if a, ok := m[day]; ok {
		return a
	}
	a := NewDayActivity()
	m[day] = a
	return a
}

func ProgressStep(folded Folded, entry LedgerEntry) (Folded, protocol.ProgressNews) {
	p := CloneProgress(folded.Progress)
	seen := folded.Seen.Clone()
	if seen.Daily == nil {
		seen.Daily = map[string]*DayActivity{}
	}
	counts := p.Counts
	var coins int64
	var session *protocol.SessionId
	at := entry.At()
	day := ""
	if at > 0 {
		day = LocalDay(at)
	}

	switch entry.Kind {
	case LedgerEntryKindHarvested:
		if e := entry.Harvested; e != nil {
			p.Streak++
			if p.Streak > p.BestStreak {
				p.BestStreak = p.Streak
			}
			coins += HarvestCoins(e.Commits, p.Streak)
			sid := e.Session
			session = &sid
			told := slices.Contains(seen.Told, e.Session)
			failed := slices.Contains(seen.Failed, e.Session)
			counts["harvests"]++
			if e.Runs <= 1 && !told && !failed {
				counts["first_try"]++
			}
			if slices.Contains(seen.Conflicted, e.Session) {
				counts["untangle"]++
			}
			if failed {
				counts["comeback"]++
			}
			if e.Cny != nil && e.Cny.Get() < cheapCny {
				counts["thrifty"]++
			}
			if slices.Contains(seen.Reviewed, e.Session) {
				atLeastCount(counts, "s_review", 1)
			}
			appendUnique(&seen.Runtimes, e.Runtime)
			counts["every_machine"] = int64(len(seen.Runtimes))
			hour, wd := localParts(at)
			if hour < 5 {
				atLeastCount(counts, "night_owl", 1)
			}
			if wd == 0 || wd == 6 {
				atLeastCount(counts, "weekend", 1)
			}
			if day != "" {
				ensureDay(seen.Daily, day).CleanHarvest["session:"+e.Session] = struct{}{}
			}
		}
	case LedgerEntryKindFailed:
		if e := entry.Failed; e != nil {
			p.Streak = 0
			appendUnique(&seen.Failed, e.Session)
		}
	case LedgerEntryKindConflicted:
		if e := entry.Conflicted; e != nil {
			appendUnique(&seen.Conflicted, e.Session)
		}
	case LedgerEntryKindTold:
		if e := entry.Told; e != nil {
			appendUnique(&seen.Told, e.Session)
			atLeastCount(counts, "s_tell", 1)
		}
	case LedgerEntryKindReviewed:
		if e := entry.Reviewed; e != nil {
			appendUnique(&seen.Reviewed, e.Session)
			if day != "" {
				ensureDay(seen.Daily, day).ReviewsCompleted["diff:"+e.Session] = struct{}{}
			}
		}
	case LedgerEntryKindFamily:
		if e := entry.Family; e != nil {
			coins += taskCoins(e.Merged)
			atLeastCount(counts, "big_graph", e.Merged)
			if e.Parallel {
				counts["parallel_graph"]++
			}
			if e.Merged > 0 && day != "" {
				ensureDay(seen.Daily, day).MilestoneDone["family:"+e.Issue] = struct{}{}
			}
		}
	case LedgerEntryKindHandoff:
		counts["handoff"]++
	case LedgerEntryKindCalled:
		atLeastCount(counts, "s_call", 1)
	case LedgerEntryKindHired:
		atLeastCount(counts, "s_hire", 1)
	case LedgerEntryKindOpened:
		atLeastCount(counts, "s_open", 1)
	case LedgerEntryKindSplit:
		atLeastCount(counts, "s_split", 1)
	case LedgerEntryKindVoice:
		atLeastCount(counts, "s_voice", 1)
	case LedgerEntryKindBusy6:
		atLeastCount(counts, "full_house", 1)
	case LedgerEntryKindLevel:
		if e := entry.Level; e != nil {
			atLeastCount(counts, "farm_level", e.Level)
		}
	case LedgerEntryKindTitled:
		if e := entry.Titled; e != nil {
			p.Title = nil
			var tier int64
			if e.Tier != nil {
				tier = *e.Tier
			}
			if e.Achievement != nil && tier != 0 {
				for _, a := range Achievements() {
					if a.Id == *e.Achievement && a.Category != AchievementCategoryStarter && tierOf(&p, a.Id) >= tier {
						p.Title = &protocol.ProgressTitle{Id: a.Id, Tier: tier}
						break
					}
				}
			}
		}
	case LedgerEntryKindPurchased:
		if e := entry.Purchased; e != nil {
			p.Coins = max(p.Coins-e.Price, 0)
			appendUnique(&p.Purchased, e.ItemId)
		}
	case LedgerEntryKindDailySettled:
		if e := entry.DailySettled; e != nil {
			act := ensureDay(seen.Daily, e.Day)
			if _, exists := act.Settled[e.TaskId]; !exists {
				act.Settled[e.TaskId] = at
				act.SettledCoins += e.Coins
				coins += e.Coins
			}
		}
	case LedgerEntryKindCheckPassed:
		if e := entry.CheckPassed; e != nil && day != "" {
			ensureDay(seen.Daily, day).TestsPassed[e.Key] = struct{}{}
		}
	case LedgerEntryKindReviewCompleted:
		if e := entry.ReviewCompleted; e != nil && day != "" {
			ensureDay(seen.Daily, day).ReviewsCompleted["review:"+e.Key] = struct{}{}
		}
	case LedgerEntryKindDelivered:
		if e := entry.Delivered; e != nil && day != "" {
			act := ensureDay(seen.Daily, day)
			act.MilestoneDone["delivered:"+e.Issue] = struct{}{}
			if e.Clean {
				act.CleanHarvest["issue:"+e.Issue] = struct{}{}
			}
		}
	}
	atLeastCount(counts, "steady", p.BestStreak)

	var unlocked []protocol.Unlock
	for _, a := range Achievements() {
		count := counts[a.Id]
		had := tierOf(&p, a.Id)
		for i, need := range a.Tiers {
			tier := int64(i + 1)
			if tier > had && count >= need {
				unlocked = append(unlocked, protocol.Unlock{Id: a.Id, Tier: tier, At: at})
				coins += tierCoins(a, tier)
			}
		}
	}

	switch entry.Kind {
	case LedgerEntryKindHired:
		if entry.Hired != nil {
			bumpAgentTally(&p, entry.Hired.Agent, func(t *protocol.AgentTally) { t.Hired++ })
		}
	case LedgerEntryKindHarvested:
		if entry.Harvested != nil {
			bumpAgentTally(&p, entry.Harvested.Agent, func(t *protocol.AgentTally) { t.Harvested++ })
		}
	case LedgerEntryKindFailed:
		if entry.Failed != nil {
			bumpAgentTally(&p, entry.Failed.Agent, func(t *protocol.AgentTally) { t.Failed++ })
		}
	}

	p.Coins += coins
	p.Counts = counts
	p.Unlocked = append(p.Unlocked, unlocked...)
	mult := protocol.JsNumber(streakMultiplier(p.Streak))
	p.Multiplier = &mult
	if day != "" {
		b := DailyBoardFor(seen.Daily, day)
		p.Daily = &b
	}
	var newsCoins *int64
	if coins != 0 {
		newsCoins = &coins
	}
	if unlocked == nil {
		unlocked = []protocol.Unlock{}
	}
	return Folded{Progress: p, Seen: seen}, protocol.ProgressNews{
		Coins:    newsCoins,
		Session:  session,
		Unlocked: unlocked,
	}
}
