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

var starterEntryCounterKey = map[LedgerEntryKind]string{
	LedgerEntryKindCalled: "s_call",
	LedgerEntryKindHired:  "s_hire",
	LedgerEntryKindOpened: "s_open",
	LedgerEntryKindSplit:  "s_split",
	LedgerEntryKindVoice:  "s_voice",
	LedgerEntryKindBusy6:  "full_house",
}

func ProgressStep(folded Folded, entry LedgerEntry) (Folded, protocol.ProgressNews) {
	p := CloneProgress(folded.Progress)
	seen := folded.Seen.Clone()
	if seen.Daily == nil {
		seen.Daily = map[string]*DayActivity{}
	}
	at := entry.At()
	day := ""
	if at > 0 {
		day = LocalDay(at)
	}

	coins, session := applyLedgerEntry(&p, &seen, entry, at, day)
	atLeastCount(p.Counts, "steady", p.BestStreak)

	unlocked, unlockCoins := evaluateAchievementUnlocks(&p, at)
	coins += unlockCoins
	applyAgentTally(&p, entry)

	p.Coins += coins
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

func applyLedgerEntry(p *protocol.Progress, seen *Seen, entry LedgerEntry, at int64, day string) (int64, *protocol.SessionId) {
	if key, ok := starterEntryCounterKey[entry.Kind]; ok {
		atLeastCount(p.Counts, key, 1)
		return 0, nil
	}
	switch entry.Kind {
	case LedgerEntryKindHarvested:
		return applyHarvestedEntry(p, seen, entry.Harvested, at, day)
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
			atLeastCount(p.Counts, "s_tell", 1)
		}
	case LedgerEntryKindReviewed:
		applyReviewedEntry(seen, entry.Reviewed, day)
	case LedgerEntryKindFamily:
		return applyFamilyEntry(p.Counts, seen, entry.Family, day), nil
	case LedgerEntryKindHandoff:
		p.Counts["handoff"]++
	case LedgerEntryKindLevel:
		if e := entry.Level; e != nil {
			atLeastCount(p.Counts, "farm_level", e.Level)
		}
	case LedgerEntryKindTitled:
		applyTitledEntry(p, entry.Titled)
	case LedgerEntryKindPurchased:
		if e := entry.Purchased; e != nil {
			p.Coins = max(p.Coins-e.Price, 0)
			appendUnique(&p.Purchased, e.ItemId)
		}
	case LedgerEntryKindDailySettled:
		return applyDailySettledEntry(seen, entry.DailySettled, at), nil
	case LedgerEntryKindCheckPassed:
		if e := entry.CheckPassed; e != nil && day != "" {
			ensureDay(seen.Daily, day).TestsPassed[e.Key] = struct{}{}
		}
	case LedgerEntryKindReviewCompleted:
		if e := entry.ReviewCompleted; e != nil && day != "" {
			ensureDay(seen.Daily, day).ReviewsCompleted["review:"+e.Key] = struct{}{}
		}
	case LedgerEntryKindDelivered:
		applyDeliveredEntry(seen, entry.Delivered, day)
	}
	return 0, nil
}

func applyHarvestedEntry(p *protocol.Progress, seen *Seen, e *LedgerEntryHarvested, at int64, day string) (int64, *protocol.SessionId) {
	if e == nil {
		return 0, nil
	}
	p.Streak++
	p.BestStreak = max(p.BestStreak, p.Streak)
	coins := HarvestCoins(e.Commits, p.Streak)
	sid := e.Session
	counts := p.Counts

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
	recordHarvestTimeCounters(counts, at)
	if day != "" {
		ensureDay(seen.Daily, day).CleanHarvest["session:"+e.Session] = struct{}{}
	}
	return coins, &sid
}

func recordHarvestTimeCounters(counts map[string]int64, at int64) {
	hour, wd := localParts(at)
	if hour < 5 {
		atLeastCount(counts, "night_owl", 1)
	}
	if wd == 0 || wd == 6 {
		atLeastCount(counts, "weekend", 1)
	}
}

func applyReviewedEntry(seen *Seen, e *LedgerEntryReviewed, day string) {
	if e == nil {
		return
	}
	appendUnique(&seen.Reviewed, e.Session)
	if day != "" {
		ensureDay(seen.Daily, day).ReviewsCompleted["diff:"+e.Session] = struct{}{}
	}
}

func applyFamilyEntry(counts map[string]int64, seen *Seen, e *LedgerEntryFamily, day string) int64 {
	if e == nil {
		return 0
	}
	atLeastCount(counts, "big_graph", e.Merged)
	if e.Parallel {
		counts["parallel_graph"]++
	}
	if e.Merged > 0 && day != "" {
		ensureDay(seen.Daily, day).MilestoneDone["family:"+e.Issue] = struct{}{}
	}
	return taskCoins(e.Merged)
}

func applyTitledEntry(p *protocol.Progress, e *LedgerEntryTitled) {
	if e == nil {
		return
	}
	p.Title = nil
	if e.Achievement == nil || e.Tier == nil || *e.Tier == 0 {
		return
	}
	tier := *e.Tier
	for _, a := range Achievements() {
		if a.Id == *e.Achievement && a.Category != AchievementCategoryStarter && tierOf(p, a.Id) >= tier {
			p.Title = &protocol.ProgressTitle{Id: a.Id, Tier: tier}
			return
		}
	}
}

func applyDailySettledEntry(seen *Seen, e *LedgerEntryDailySettled, at int64) int64 {
	if e == nil {
		return 0
	}
	act := ensureDay(seen.Daily, e.Day)
	if _, exists := act.Settled[e.TaskId]; exists {
		return 0
	}
	act.Settled[e.TaskId] = at
	act.SettledCoins += e.Coins
	return e.Coins
}

func applyDeliveredEntry(seen *Seen, e *LedgerEntryDelivered, day string) {
	if e == nil || day == "" {
		return
	}
	act := ensureDay(seen.Daily, day)
	act.MilestoneDone["delivered:"+e.Issue] = struct{}{}
	if e.Clean {
		act.CleanHarvest["issue:"+e.Issue] = struct{}{}
	}
}

func evaluateAchievementUnlocks(p *protocol.Progress, at int64) ([]protocol.Unlock, int64) {
	var unlocked []protocol.Unlock
	var coins int64
	for _, a := range Achievements() {
		count := p.Counts[a.Id]
		had := tierOf(p, a.Id)
		for i, need := range a.Tiers {
			tier := int64(i + 1)
			if tier > had && count >= need {
				unlocked = append(unlocked, protocol.Unlock{Id: a.Id, Tier: tier, At: at})
				coins += tierCoins(a, tier)
			}
		}
	}
	return unlocked, coins
}

func applyAgentTally(p *protocol.Progress, entry LedgerEntry) {
	switch entry.Kind {
	case LedgerEntryKindHired:
		if entry.Hired != nil {
			bumpAgentTally(p, entry.Hired.Agent, func(t *protocol.AgentTally) { t.Hired++ })
		}
	case LedgerEntryKindHarvested:
		if entry.Harvested != nil {
			bumpAgentTally(p, entry.Harvested.Agent, func(t *protocol.AgentTally) { t.Harvested++ })
		}
	case LedgerEntryKindFailed:
		if entry.Failed != nil {
			bumpAgentTally(p, entry.Failed.Agent, func(t *protocol.AgentTally) { t.Failed++ })
		}
	}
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

func FamilyEntry(id string, children []*protocol.Issue) LedgerEntry {
	merged := make(map[string]bool)
	nodes := make([]DagNode, 0, len(children))
	for _, c := range children {
		if c.Delivered != nil {
			merged[c.Id] = true
		}
		nodes = append(nodes, DagNode{Id: c.Id, After: c.BlockedBy})
	}
	parallel := false
	for _, layer := range DagLayers(nodes) {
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
	return LedgerEntry{
		Kind: LedgerEntryKindFamily,
		Family: &LedgerEntryFamily{
			At:       0,
			Issue:    id,
			Merged:   int64(len(merged)),
			Parallel: parallel,
		},
	}
}

func nonEmptyStringPtr(s *string) *string {
	if s != nil && *s != "" {
		v := *s
		return &v
	}
	return nil
}

func EntriesFor(before *protocol.SpaceState, fact *protocol.Fact, after *protocol.SpaceState) []LedgerEntry {
	out := entriesForFact(before, fact, after)
	if workingHiredCount(before) < FullHouse && workingHiredCount(after) >= FullHouse {
		out = append(out, LedgerEntry{
			Kind:   LedgerEntryKindBusy6,
			Moment: &LedgerEntryMoment{At: 0},
		})
	}
	return out
}

func entriesForFact(before *protocol.SpaceState, fact *protocol.Fact, after *protocol.SpaceState) []LedgerEntry {
	switch fact.Type {
	case protocol.FactTypeSessionReported:
		return entriesForSessionReported(before, after, fact.SessionReported)
	case protocol.FactTypeCallChanged:
		if f := fact.CallChanged; f != nil && f.State == protocol.CallStateLive {
			return []LedgerEntry{{Kind: LedgerEntryKindOpened, Moment: &LedgerEntryMoment{At: 0}}}
		}
	case protocol.FactTypeSessionChanged:
		if f := fact.SessionChanged; f != nil && IsHired(f.Session) {
			return []LedgerEntry{{
				Kind:  LedgerEntryKindHired,
				Hired: &LedgerEntryHired{At: 0, Session: f.Session.Id, Agent: nonEmptyStringPtr(f.Session.Profile)},
			}}
		}
	case protocol.FactTypeIssueChanged:
		return entriesForIssueChanged(before, after, fact.IssueChanged)
	case protocol.FactTypeSessionLeft:
		return entriesForSessionLeft(before, fact.SessionLeft)
	case protocol.FactTypeMessageChanged:
		return entriesForMessageChanged(before, fact.MessageChanged)
	case protocol.FactTypeProgressChanged:
		return entriesForProgressChanged(before, fact.ProgressChanged)
	}
	return nil
}

func entriesForSessionReported(before, after *protocol.SpaceState, f *protocol.FactSessionReported) []LedgerEntry {
	if f == nil || f.Outcome != protocol.OutcomeFailed {
		return nil
	}
	h := sessionOf(after, f.Id)
	if h == nil {
		h = sessionOf(before, f.Id)
	}
	if h == nil || !IsHired(*h) {
		return nil
	}
	return []LedgerEntry{{
		Kind: LedgerEntryKindFailed,
		Failed: &LedgerEntryFailed{
			At:      0,
			Session: f.Id,
			Agent:   nonEmptyStringPtr(h.Profile),
		},
	}}
}

func entriesForIssueChanged(before, after *protocol.SpaceState, f *protocol.FactIssueChanged) []LedgerEntry {
	if f == nil {
		return nil
	}
	issue := f.Issue
	prev := findIssueByID(before.Issues, issue.Id)
	var out []LedgerEntry
	if latest, ok := newIssueConflictSession(prev, issue); ok {
		out = append(out, LedgerEntry{
			Kind:       LedgerEntryKindConflicted,
			Conflicted: &LedgerEntryConflicted{At: 0, Session: latest},
		})
	}
	if issue.Parent != nil && !hasIssueWithParent(before.Issues, *issue.Parent) {
		out = append(out, LedgerEntry{
			Kind:   LedgerEntryKindSplit,
			Moment: &LedgerEntryMoment{At: 0},
		})
	}
	wasDone := prev != nil && prev.Status == protocol.IssueStatusDone
	if issue.Status == protocol.IssueStatusDone && !wasDone {
		if children := childIssuesOf(after.Issues, issue.Id); len(children) > 0 {
			out = append(out, FamilyEntry(issue.Id, children))
		}
	}
	return out
}

func findIssueByID(issues []protocol.Issue, id string) *protocol.Issue {
	for i := range issues {
		if issues[i].Id == id {
			return &issues[i]
		}
	}
	return nil
}

func newIssueConflictSession(prev *protocol.Issue, issue protocol.Issue) (string, bool) {
	latest, ok := issue.LatestSessionId()
	if !ok || issue.Conflict == nil {
		return "", false
	}
	if prev != nil && prev.Conflict != nil {
		if pl, pok := prev.LatestSessionId(); pok && pl == latest {
			return "", false
		}
	}
	return latest, true
}

func hasIssueWithParent(issues []protocol.Issue, parentID string) bool {
	for i := range issues {
		if issues[i].Parent != nil && *issues[i].Parent == parentID {
			return true
		}
	}
	return false
}

func childIssuesOf(issues []protocol.Issue, parentID string) []*protocol.Issue {
	var children []*protocol.Issue
	for i := range issues {
		if issues[i].Parent != nil && *issues[i].Parent == parentID {
			children = append(children, &issues[i])
		}
	}
	return children
}

func entriesForSessionLeft(before *protocol.SpaceState, f *protocol.FactSessionLeft) []LedgerEntry {
	if f == nil || f.Closed == nil || *f.Closed != protocol.SessionCloseMerged || f.Merged == nil || *f.Merged <= 0 {
		return nil
	}
	h := sessionOf(before, f.Id)
	if h == nil || !IsHired(*h) {
		return nil
	}
	repo, _ := h.RepoName()
	var cny *protocol.JsNumber
	if h.Spent != nil {
		cny = h.Spent.Cny
	}
	return []LedgerEntry{{
		Kind: LedgerEntryKindHarvested,
		Harvested: &LedgerEntryHarvested{
			At:      0,
			Session: f.Id,
			Agent:   nonEmptyStringPtr(h.Profile),
			Repo:    repo,
			Runtime: h.Runtime,
			Commits: *f.Merged,
			Cny:     cny,
			Runs:    h.Runs,
		},
	}}
}

func entriesForMessageChanged(before *protocol.SpaceState, f *protocol.FactMessageChanged) []LedgerEntry {
	if f == nil {
		return nil
	}
	actor := f.Message.Actor
	if actor.Kind == protocol.ActorKindUser {
		return entriesForUserMessage(before, f)
	}
	if role := ActorRoleOf(actor); role != nil && *role == protocol.AgentRoleWorker && f.Answers != nil {
		return []LedgerEntry{{
			Kind: LedgerEntryKindHandoff,
			Handoff: &LedgerEntryHandoff{
				At:      0,
				Session: *f.Answers,
				To:      f.Message.From,
			},
		}}
	}
	return nil
}

func entriesForUserMessage(before *protocol.SpaceState, f *protocol.FactMessageChanged) []LedgerEntry {
	var out []LedgerEntry
	if f.Thread != nil {
		if h := sessionOnIssue(before, *f.Thread); h != nil {
			out = append(out, LedgerEntry{
				Kind: LedgerEntryKindTold,
				Told: &LedgerEntryTold{At: 0, Session: h.Id},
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
			out = append(out, LedgerEntry{
				Kind:   LedgerEntryKindCalled,
				Called: &LedgerEntryCalled{At: 0, Session: h.Id},
			})
		}
	}
	return out
}

func entriesForProgressChanged(before *protocol.SpaceState, f *protocol.FactProgressChanged) []LedgerEntry {
	if f == nil || f.Commits == nil {
		return nil
	}
	lvl, _ := LevelForCommits(f.Commits.Total)
	var beforeTotal int64
	if before.Commits != nil {
		beforeTotal = before.Commits.Total
	}
	was, _ := LevelForCommits(beforeTotal)
	if lvl <= was {
		return nil
	}
	return []LedgerEntry{{
		Kind:  LedgerEntryKindLevel,
		Level: &LedgerEntryLevel{At: 0, Level: lvl},
	}}
}
