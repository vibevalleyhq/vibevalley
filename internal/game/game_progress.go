package game

import (
	"maps"
	"math"
	"slices"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	cheapCny  = 0.05
	FullHouse = 6
)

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

func ProgressStep(folded Folded, entry protocol.LedgerEntry) (Folded, protocol.ProgressNews) {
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
	case protocol.LedgerEntryKindHarvested:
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
	case protocol.LedgerEntryKindFailed:
		if e := entry.Failed; e != nil {
			p.Streak = 0
			appendUnique(&seen.Failed, e.Session)
		}
	case protocol.LedgerEntryKindConflicted:
		if e := entry.Conflicted; e != nil {
			appendUnique(&seen.Conflicted, e.Session)
		}
	case protocol.LedgerEntryKindTold:
		if e := entry.Told; e != nil {
			appendUnique(&seen.Told, e.Session)
			atLeastCount(counts, "s_tell", 1)
		}
	case protocol.LedgerEntryKindReviewed:
		if e := entry.Reviewed; e != nil {
			appendUnique(&seen.Reviewed, e.Session)
			if day != "" {
				ensureDay(seen.Daily, day).ReviewsCompleted["diff:"+e.Session] = struct{}{}
			}
		}
	case protocol.LedgerEntryKindFamily:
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
	case protocol.LedgerEntryKindHandoff:
		counts["handoff"]++
	case protocol.LedgerEntryKindCalled:
		atLeastCount(counts, "s_call", 1)
	case protocol.LedgerEntryKindHired:
		atLeastCount(counts, "s_hire", 1)
	case protocol.LedgerEntryKindOpened:
		atLeastCount(counts, "s_open", 1)
	case protocol.LedgerEntryKindSplit:
		atLeastCount(counts, "s_split", 1)
	case protocol.LedgerEntryKindVoice:
		atLeastCount(counts, "s_voice", 1)
	case protocol.LedgerEntryKindBusy6:
		atLeastCount(counts, "full_house", 1)
	case protocol.LedgerEntryKindLevel:
		if e := entry.Level; e != nil {
			atLeastCount(counts, "farm_level", e.Level)
		}
	case protocol.LedgerEntryKindTitled:
		if e := entry.Titled; e != nil {
			p.Title = nil
			var tier int64
			if e.Tier != nil {
				tier = *e.Tier
			}
			if e.Achievement != nil && tier != 0 {
				for _, a := range Achievements() {
					if a.Id == *e.Achievement && a.Category != protocol.AchievementCategoryStarter && tierOf(&p, a.Id) >= tier {
						p.Title = &protocol.ProgressTitle{Id: a.Id, Tier: tier}
						break
					}
				}
			}
		}
	case protocol.LedgerEntryKindPurchased:
		if e := entry.Purchased; e != nil {
			p.Coins = max(p.Coins-e.Price, 0)
			appendUnique(&p.Purchased, e.ItemId)
		}
	case protocol.LedgerEntryKindDailySettled:
		if e := entry.DailySettled; e != nil {
			act := ensureDay(seen.Daily, e.Day)
			if _, exists := act.Settled[e.TaskId]; !exists {
				act.Settled[e.TaskId] = at
				act.SettledCoins += e.Coins
				coins += e.Coins
			}
		}
	case protocol.LedgerEntryKindCheckPassed:
		if e := entry.CheckPassed; e != nil && day != "" {
			ensureDay(seen.Daily, day).TestsPassed[e.Key] = struct{}{}
		}
	case protocol.LedgerEntryKindReviewCompleted:
		if e := entry.ReviewCompleted; e != nil && day != "" {
			ensureDay(seen.Daily, day).ReviewsCompleted["review:"+e.Key] = struct{}{}
		}
	case protocol.LedgerEntryKindDelivered:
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
	case protocol.LedgerEntryKindHired:
		if entry.Hired != nil {
			bumpAgentTally(&p, entry.Hired.Agent, func(t *protocol.AgentTally) { t.Hired++ })
		}
	case protocol.LedgerEntryKindHarvested:
		if entry.Harvested != nil {
			bumpAgentTally(&p, entry.Harvested.Agent, func(t *protocol.AgentTally) { t.Harvested++ })
		}
	case protocol.LedgerEntryKindFailed:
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

func ProgressFold(entries []protocol.LedgerEntry) Folded {
	f := NewFolded()
	for _, e := range entries {
		f, _ = ProgressStep(f, e)
	}
	return f
}

func workingHiredCount(state *protocol.SpaceState) int {
	n := 0
	for _, h := range state.Sessions {
		if IsHired(h) && h.Phase.IsWorking() {
			n++
		}
	}
	return n
}

func FamilyEntry(id string, children []*protocol.Issue) protocol.LedgerEntry {
	merged := make(map[string]bool)
	nodes := make([]DagNode, 0, len(children))
	for _, c := range children {
		if c.Delivered != nil {
			merged[c.Id] = true
		}
		nodes = append(nodes, DagNode{Id: c.Id, After: c.BlockedBy})
	}
	parallel := false
	for _, layer := range dagLayers(nodes) {
		cnt := 0
		for _, nid := range layer {
			if merged[nid] {
				cnt++
			}
		}
		if cnt >= 2 {
			parallel = true
			break
		}
	}
	return protocol.LedgerEntry{
		Kind: protocol.LedgerEntryKindFamily,
		Family: &protocol.LedgerEntryFamily{
			At:       0,
			Issue:    id,
			Merged:   int64(len(merged)),
			Parallel: parallel,
		},
	}
}

func EntriesFor(before *protocol.SpaceState, fact *protocol.Fact, after *protocol.SpaceState) []protocol.LedgerEntry {
	var out []protocol.LedgerEntry
	nonEmptyPtr := func(s *string) *string {
		if s != nil && *s != "" {
			v := *s
			return &v
		}
		return nil
	}
	switch fact.Type {
	case protocol.FactTypeSessionReported:
		if f := fact.SessionReported; f != nil {
			h := sessionOf(after, f.Id)
			if h == nil {
				h = sessionOf(before, f.Id)
			}
			if h != nil && IsHired(*h) && f.Outcome == protocol.OutcomeFailed {
				out = append(out, protocol.LedgerEntry{
					Kind: protocol.LedgerEntryKindFailed,
					Failed: &protocol.LedgerEntryFailed{
						At:      0,
						Session: f.Id,
						Agent:   nonEmptyPtr(h.Profile),
					},
				})
			}
		}
	case protocol.FactTypeCallChanged:
		if f := fact.CallChanged; f != nil && f.State == protocol.CallStateLive {
			out = append(out, protocol.LedgerEntry{
				Kind:   protocol.LedgerEntryKindOpened,
				Moment: &protocol.LedgerEntryMoment{At: 0},
			})
		}
	case protocol.FactTypeSessionChanged:
		if f := fact.SessionChanged; f != nil && IsHired(f.Session) {
			out = append(out, protocol.LedgerEntry{
				Kind: protocol.LedgerEntryKindHired,
				Hired: &protocol.LedgerEntryHired{
					At:      0,
					Session: f.Session.Id,
					Agent:   nonEmptyPtr(f.Session.Profile),
				},
			})
		}
	case protocol.FactTypeIssueChanged:
		if f := fact.IssueChanged; f != nil {
			issue := f.Issue
			var prev *protocol.Issue
			for i := range before.Issues {
				if before.Issues[i].Id == issue.Id {
					prev = &before.Issues[i]
					break
				}
			}
			if latest, ok := issue.LatestSessionId(); ok && issue.Conflict != nil {
				prevSame := false
				if prev != nil && prev.Conflict != nil {
					if pl, pok := prev.LatestSessionId(); pok && pl == latest {
						prevSame = true
					}
				}
				if !prevSame {
					out = append(out, protocol.LedgerEntry{
						Kind:       protocol.LedgerEntryKindConflicted,
						Conflicted: &protocol.LedgerEntryConflicted{At: 0, Session: latest},
					})
				}
			}
			if issue.Parent != nil {
				hadSibling := false
				for _, bi := range before.Issues {
					if bi.Parent != nil && *bi.Parent == *issue.Parent {
						hadSibling = true
						break
					}
				}
				if !hadSibling {
					out = append(out, protocol.LedgerEntry{
						Kind:   protocol.LedgerEntryKindSplit,
						Moment: &protocol.LedgerEntryMoment{At: 0},
					})
				}
			}
			var children []*protocol.Issue
			for i := range after.Issues {
				if after.Issues[i].Parent != nil && *after.Issues[i].Parent == issue.Id {
					children = append(children, &after.Issues[i])
				}
			}
			wasDone := prev != nil && prev.Status == protocol.IssueStatusDone
			if issue.Status == protocol.IssueStatusDone && !wasDone && len(children) > 0 {
				out = append(out, FamilyEntry(issue.Id, children))
			}
		}
	case protocol.FactTypeSessionLeft:
		if f := fact.SessionLeft; f != nil {
			h := sessionOf(before, f.Id)
			if h != nil && IsHired(*h) && f.Closed != nil && *f.Closed == protocol.SessionCloseMerged && f.Merged != nil && *f.Merged > 0 {
				repo, _ := h.RepoName()
				var cny *protocol.JsNumber
				if h.Spent != nil {
					cny = h.Spent.Cny
				}
				out = append(out, protocol.LedgerEntry{
					Kind: protocol.LedgerEntryKindHarvested,
					Harvested: &protocol.LedgerEntryHarvested{
						At:      0,
						Session: f.Id,
						Agent:   nonEmptyPtr(h.Profile),
						Repo:    repo,
						Runtime: h.Runtime,
						Commits: *f.Merged,
						Cny:     cny,
						Runs:    h.Runs,
					},
				})
			}
		}
	case protocol.FactTypeMessageChanged:
		if f := fact.MessageChanged; f != nil {
			actor := f.Message.Actor
			if actor.Kind == protocol.ActorKindUser {
				if f.Thread != nil {
					if h := sessionOnIssue(before, *f.Thread); h != nil {
						out = append(out, protocol.LedgerEntry{
							Kind: protocol.LedgerEntryKindTold,
							Told: &protocol.LedgerEntryTold{At: 0, Session: h.Id},
						})
					}
				}
				for _, named := range f.Message.Mentions {
					if named == protocol.DefaultOrchestrator || named == protocol.Everyone {
						continue
					}
					if p, ok := protocol.ParseParticipantId(named); ok && p.IsHuman() {
						continue
					}
					if h := sessionOf(before, named); h != nil {
						out = append(out, protocol.LedgerEntry{
							Kind:   protocol.LedgerEntryKindCalled,
							Called: &protocol.LedgerEntryCalled{At: 0, Session: h.Id},
						})
					}
				}
			} else if role := ActorRoleOf(actor); role != nil && *role == protocol.AgentRoleWorker && f.Answers != nil {
				out = append(out, protocol.LedgerEntry{
					Kind: protocol.LedgerEntryKindHandoff,
					Handoff: &protocol.LedgerEntryHandoff{
						At:      0,
						Session: *f.Answers,
						To:      f.Message.From,
					},
				})
			}
		}
	case protocol.FactTypeProgressChanged:
		if f := fact.ProgressChanged; f != nil && f.Commits != nil {
			lvl, _ := LevelForCommits(f.Commits.Total)
			var beforeTotal int64
			if before.Commits != nil {
				beforeTotal = before.Commits.Total
			}
			was, _ := LevelForCommits(beforeTotal)
			if lvl > was {
				out = append(out, protocol.LedgerEntry{
					Kind:  protocol.LedgerEntryKindLevel,
					Level: &protocol.LedgerEntryLevel{At: 0, Level: lvl},
				})
			}
		}
	}
	if workingHiredCount(before) < FullHouse && workingHiredCount(after) >= FullHouse {
		out = append(out, protocol.LedgerEntry{
			Kind:   protocol.LedgerEntryKindBusy6,
			Moment: &protocol.LedgerEntryMoment{At: 0},
		})
	}
	return out
}

func CatchUp(state *protocol.SpaceState) []protocol.LedgerEntry {
	var total int64
	if state.Commits != nil {
		total = state.Commits.Total
	}
	lvl, _ := LevelForCommits(total)
	known := int64(1)
	if state.Progress != nil {
		if v, ok := state.Progress.Counts["farm_level"]; ok {
			known = v
		}
	}
	if lvl > known {
		return []protocol.LedgerEntry{{
			Kind:  protocol.LedgerEntryKindLevel,
			Level: &protocol.LedgerEntryLevel{At: 0, Level: lvl},
		}}
	}
	return nil
}
