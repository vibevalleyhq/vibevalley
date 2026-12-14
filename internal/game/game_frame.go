package game

import (
	"encoding/json"
	"maps"
	"slices"
	"sync"

	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	gameHistoryLimit = 30
	gameFileLimit    = 24
	gameCommandLimit = 12
	MaxFarmStations  = 24
)

func EmptyPlay() protocol.SessionPlay {
	return protocol.SessionPlay{
		Station:  -1,
		Counts:   map[string]int64{},
		Files:    []string{},
		Commands: []string{},
		History:  []protocol.PlayAction{},
	}
}

func PlayOf(plays *map[string]protocol.SessionPlay, id string) protocol.SessionPlay {
	if plays != nil {
		if p, ok := (*plays)[id]; ok {
			return CloneSessionPlay(p)
		}
	}
	return EmptyPlay()
}

func CloneSessionPlay(p protocol.SessionPlay) protocol.SessionPlay {
	cp := p
	cp.Counts = make(map[string]int64, len(p.Counts))
	maps.Copy(cp.Counts, p.Counts)
	cp.Files = append([]string{}, p.Files...)
	cp.Commands = append([]string{}, p.Commands...)
	cp.History = append([]protocol.PlayAction{}, p.History...)
	return cp
}

func FreeStation(plays *map[string]protocol.SessionPlay, sessions []*protocol.Session, repo string, prefer *int64) int64 {
	taken := make(map[int64]bool, len(sessions))
	for _, h := range sessions {
		if FarmOf(*h) == repo {
			taken[PlayOf(plays, h.Id).Station] = true
		}
	}
	maxSt := int64(MaxFarmStations)
	if prefer != nil && *prefer >= 0 && *prefer < maxSt && !taken[*prefer] {
		return *prefer
	}
	for i := range maxSt {
		if !taken[i] {
			return i
		}
	}
	return -1
}

func rememberLimited(list []string, item string, limit int) []string {
	out := make([]string, 0, len(list)+1)
	for _, x := range list {
		if x != item {
			out = append(out, x)
		}
	}
	out = append(out, item)
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func lastN[A any](list []A, n int) []A {
	if len(list) <= n {
		return list
	}
	return append([]A{}, list[len(list)-n:]...)
}

func isToolSessionAction(a protocol.SessionAction) bool {
	switch a {
	case protocol.SessionActionRunCommand, protocol.SessionActionReadFile, protocol.SessionActionEditFile,
		protocol.SessionActionSearch, protocol.SessionActionWeb, protocol.SessionActionMcp,
		protocol.SessionActionWait, protocol.SessionActionOther:
		return true
	default:
		return false
	}
}

func PlayedRun(p protocol.SessionPlay, at int64) protocol.SessionPlay {
	next := CloneSessionPlay(p)
	next.History = lastN(append(next.History, protocol.PlayAction{
		At:     at,
		Action: protocol.SessionActionThinking,
		Label:  "",
	}), gameHistoryLimit)
	next.ToolsThisRun = 0
	next.RunStartedAt = &at
	return next
}

func PlayedDoing(p protocol.SessionPlay, at int64, action protocol.SessionAction, label string) protocol.SessionPlay {
	if len(p.History) > 0 {
		last := p.History[len(p.History)-1]
		if last.Action == action && last.Label == label {
			return CloneSessionPlay(p)
		}
	}
	next := CloneSessionPlay(p)
	next.History = lastN(append(next.History, protocol.PlayAction{
		At:     at,
		Action: action,
		Label:  label,
	}), gameHistoryLimit)
	if !isToolSessionAction(action) {
		return next
	}
	next.ToolsThisRun = p.ToolsThisRun + 1
	next.Counts[string(action)]++
	if (action == protocol.SessionActionEditFile || action == protocol.SessionActionReadFile) && label != "" {
		next.Files = rememberLimited(p.Files, label, gameFileLimit)
	} else if action == protocol.SessionActionRunCommand && label != "" {
		next.Commands = rememberLimited(p.Commands, label, gameCommandLimit)
	}
	return next
}

// Stationed moves session id to station when free, returning true when state changed.
func Stationed(state *protocol.SpaceState, id string, station int64) bool {
	h := sessionOf(state, id)
	if h == nil {
		return false
	}
	play := PlayOf(state.Plays, id)
	if play.Station == station {
		return false
	}
	others := make([]*protocol.Session, 0, len(state.Sessions))
	for i := range state.Sessions {
		if state.Sessions[i].Id != id {
			others = append(others, &state.Sessions[i])
		}
	}
	if FreeStation(state.Plays, others, FarmOf(*h), &station) != station {
		return false
	}
	if state.Plays == nil {
		m := map[string]protocol.SessionPlay{}
		state.Plays = &m
	}
	play.Station = station
	(*state.Plays)[id] = play
	return true
}

func xpToNext(level int64) int64 { return 10 * level }

func LevelForCommits(total int64) (level, xp int64) {
	level = 1
	rest := max(total, 0)
	for rest >= xpToNext(level) {
		rest -= xpToNext(level)
		level++
	}
	return level, rest
}

func farmLevelOf(commits *protocol.CommitCount) protocol.FarmLevel {
	var total int64
	if commits != nil {
		total = commits.Total
	}
	level, xp := LevelForCommits(total)
	return protocol.FarmLevel{Level: level, Xp: xp, Need: xpToNext(level)}
}

func ripeCrop(id string) protocol.Crop {
	if Fnv32a(id)%2 == 1 {
		return protocol.CropCarrot
	}
	return protocol.CropWheat
}

func cropGrowth(h protocol.Session, play protocol.SessionPlay) protocol.Crop {
	since := h.HiredAt
	if play.RunStartedAt != nil {
		since = *play.RunStartedAt
	}
	crop := protocol.CropSprout
	for _, played := range play.History {
		if played.At < since {
			continue
		}
		if played.Action == protocol.SessionActionEditFile && crop == protocol.CropSprout {
			crop = protocol.CropLeafy
		} else if played.Action == protocol.SessionActionRunCommand && crop == protocol.CropLeafy {
			crop = protocol.CropFlowering
		}
	}
	return crop
}

func mkBadge(text string, tone protocol.BadgeTone) *protocol.Badge {
	return &protocol.Badge{Text: text, Tone: tone}
}

func plotOf(h protocol.Session, issue *protocol.Issue, play protocol.SessionPlay) protocol.PlotView {
	if issue == nil || issue.Stage.State == protocol.IssueStageKindDone || issue.Stage.State == protocol.IssueStageKindCanceled {
		return plotOfSession(h, play)
	}
	retrying := h.Phase.Tag == protocol.PhaseKindWorking && h.Phase.Working != nil && h.Phase.Working.Retry != nil
	return issuePlot(issue, cropGrowth(h, play), h.Id, retrying)
}

// issuePlot applies issue-specific warning and review states to a crop.
// Live board stages and recorded session histories supply their own growth.
func issuePlot(issue *protocol.Issue, growth protocol.Crop, seed string, retrying bool) protocol.PlotView {
	a := issue.Stage
	switch a.State {
	case protocol.IssueStageKindDraft, protocol.IssueStageKindQueued, protocol.IssueStageKindWorking:
		if retrying {
			return protocol.PlotView{Crop: growth, Badge: mkBadge(coreMsgs().ServerGameBadgeRetrying(), protocol.BadgeToneStuck)}
		}
		if open := openFindings(issue); open > 0 {
			return protocol.PlotView{
				Crop: protocol.CropWeeds,
				Badge: &protocol.Badge{
					Text: coreMsgs().ServerGameBadgeWeeding(open),
					Tone: protocol.BadgeToneBug,
				},
			}
		}
		return protocol.PlotView{Crop: growth}
	case protocol.IssueStageKindAsking:
		return protocol.PlotView{Crop: protocol.CropDry, Badge: mkBadge(coreMsgs().SharedStageAsking(), protocol.BadgeToneWait)}
	case protocol.IssueStageKindReviewing:
		if issue.ReviewedAt != nil {
			return protocol.PlotView{Crop: ripeCrop(seed), Badge: mkBadge(coreMsgs().ServerGameBadgeRipe(), protocol.BadgeToneRipe)}
		}
		if len(a.Acts) > 0 {
			return protocol.PlotView{Crop: protocol.CropFlowering, Badge: mkBadge(coreMsgs().SharedStageReviewing(), protocol.BadgeToneWait)}
		}
		return protocol.PlotView{Crop: protocol.CropFlowering}
	case protocol.IssueStageKindStuck:
		if a.Stuck != nil {
			switch *a.Stuck {
			case protocol.StuckReasonConflict:
				return protocol.PlotView{Crop: protocol.CropWithered, Badge: mkBadge(coreMsgs().SharedStuckConflict(), protocol.BadgeToneBug)}
			case protocol.StuckReasonInterrupted:
				return protocol.PlotView{Crop: growth, Badge: mkBadge(coreMsgs().SharedStuckInterrupted(), protocol.BadgeToneStuck)}
			case protocol.StuckReasonQuiet:
				return protocol.PlotView{Crop: protocol.CropDry, Badge: mkBadge(coreMsgs().SharedStuckQuiet(), protocol.BadgeToneStuck)}
			}
		}
		return protocol.PlotView{Crop: protocol.CropWithered, Badge: mkBadge(coreMsgs().ServerGameBadgeBugs(), protocol.BadgeToneBug)}
	default:
		return protocol.PlotView{Crop: growth}
	}
}

func plotOfSession(h protocol.Session, play protocol.SessionPlay) protocol.PlotView {
	switch h.Phase.Tag {
	case protocol.PhaseKindWorking:
		if h.Phase.Working != nil && h.Phase.Working.QuietSince != nil {
			return protocol.PlotView{Crop: protocol.CropDry, Badge: mkBadge(coreMsgs().SharedStuckQuiet(), protocol.BadgeToneStuck)}
		}
		if h.Phase.Working != nil && h.Phase.Working.Retry != nil {
			return protocol.PlotView{Crop: cropGrowth(h, play), Badge: mkBadge(coreMsgs().ServerGameBadgeRetrying(), protocol.BadgeToneStuck)}
		}
		return protocol.PlotView{Crop: cropGrowth(h, play)}
	case protocol.PhaseKindDone:
		return protocol.PlotView{Crop: ripeCrop(h.Id), Badge: mkBadge(coreMsgs().ServerGameBadgeRipe(), protocol.BadgeToneRipe)}
	case protocol.PhaseKindFailed:
		return protocol.PlotView{Crop: protocol.CropWithered, Badge: mkBadge(coreMsgs().ServerGameBadgeBugs(), protocol.BadgeToneBug)}
	case protocol.PhaseKindResting:
		return protocol.PlotView{Crop: cropGrowth(h, play), Badge: mkBadge(coreMsgs().ServerGameBadgeRest(), protocol.BadgeToneRest)}
	default:
		return protocol.PlotView{Crop: protocol.CropEmpty}
	}
}

func LevelUps(before *int64, after int64) []protocol.GameEffect {
	if before == nil {
		return nil
	}
	from, _ := LevelForCommits(*before)
	to, _ := LevelForCommits(after)
	var out []protocol.GameEffect
	for lvl := from + 1; lvl <= to; lvl++ {
		out = append(out, protocol.GameEffect{
			Kind:    protocol.GameEffectKindLevelUp,
			LevelUp: &protocol.GameEffectLevelUp{Level: lvl},
		})
	}
	return out
}

func ProgressEffects(beforeCommits *int64, news *protocol.ProgressNews, progress *protocol.Progress, commits *protocol.CommitCount) []protocol.GameEffect {
	var out []protocol.GameEffect
	if commits != nil {
		out = append(out, LevelUps(beforeCommits, commits.Total)...)
	}
	if news != nil && progress != nil {
		if news.Coins != nil && *news.Coins != 0 {
			out = append(out, protocol.GameEffect{
				Kind: protocol.GameEffectKindReward,
				Reward: &protocol.GameEffectReward{
					SessionId: news.Session,
					Coins:     *news.Coins,
					Streak:    progress.Streak,
				},
			})
		}
		for _, u := range news.Unlocked {
			eff := achievementEffect(u.Id, u.Tier)
			out = append(out, protocol.GameEffect{
				Kind:        protocol.GameEffectKindAchievement,
				Achievement: &eff,
			})
		}
	}
	return out
}

func SessionFailedPenalty(session protocol.Session, outcome protocol.Outcome) *protocol.GameEffect {
	if outcome == protocol.OutcomeFailed && IsHired(session) {
		return &protocol.GameEffect{
			Kind:    protocol.GameEffectKindPenalty,
			Penalty: &protocol.GameEffectPenalty{SessionId: session.Id},
		}
	}
	return nil
}

// GameEffectsOf computes the farm effects triggered by fact from the state before it.
func GameEffectsOf(before *protocol.SpaceState, fact *protocol.Fact) []protocol.GameEffect {
	switch fact.Type {
	case protocol.FactTypeProgressChanged:
		if fact.ProgressChanged == nil {
			return []protocol.GameEffect{}
		}
		var beforeCommits *int64
		if before.Commits != nil {
			t := before.Commits.Total
			beforeCommits = &t
		}
		out := ProgressEffects(beforeCommits, fact.ProgressChanged.News, fact.ProgressChanged.Progress, fact.ProgressChanged.Commits)
		if out == nil {
			return []protocol.GameEffect{}
		}
		return out
	case protocol.FactTypeSessionReported:
		if fact.SessionReported == nil {
			return []protocol.GameEffect{}
		}
		if reporter := sessionOf(before, fact.SessionReported.Id); reporter != nil {
			if eff := SessionFailedPenalty(*reporter, fact.SessionReported.Outcome); eff != nil {
				return []protocol.GameEffect{*eff}
			}
		}
		return []protocol.GameEffect{}
	default:
		return []protocol.GameEffect{}
	}
}

// ViewOfState computes FarmView directly from SpaceState.
func ViewOfState(state *protocol.SpaceState) protocol.FarmView {
	return FarmViewOf(state.Issues, state.Sessions, state.Plays, state.Commits, state.Progress)
}

func FarmViewOf(
	issues []protocol.Issue,
	sessions []protocol.Session,
	plays *map[string]protocol.SessionPlay,
	commits *protocol.CommitCount,
	progress *protocol.Progress,
) protocol.FarmView {
	sessIssues := SessionIssuesMap(issues)
	latest := make(map[string]*protocol.Session)
	for i := range sessions {
		h := &sessions[i]
		if !IsFarmWorker(*h) {
			continue
		}
		issue := sessIssues[h.Id]
		key := plotKeyOf(*h, issue)
		if prev, ok := latest[key]; !ok || h.HiredAt >= prev.HiredAt {
			latest[key] = h
		}
	}
	plots := make(map[string]protocol.PlotView, len(latest))
	for key, h := range latest {
		issue := sessIssues[h.Id]
		plots[key] = plotOf(*h, issue, PlayOf(plays, h.Id))
	}
	played := make(map[string]protocol.SessionPlayView)
	for _, h := range sessions {
		if !IsFarmWorker(h) {
			continue
		}
		play := PlayOf(plays, h.Id)
		hist := make([]protocol.PlayActionView, len(play.History))
		for i, s := range play.History {
			hist[i] = protocol.PlayActionView{
				At:         s.At,
				Action:     s.Action,
				Label:      s.Label,
				ActionText: SharedActionText(string(s.Action)),
			}
		}
		played[h.Id] = protocol.SessionPlayView{
			Station:      play.Station,
			ToolsThisRun: play.ToolsThisRun,
			Counts:       play.Counts,
			Files:        play.Files,
			Commands:     play.Commands,
			RunStartedAt: play.RunStartedAt,
			History:      hist,
		}
	}
	var decorations []protocol.YardDecoration
	if progress != nil {
		decorations = YardDecorationsFor(progress.Purchased)
	}
	return protocol.FarmView{
		Level:       farmLevelOf(commits),
		Plots:       plots,
		Plays:       played,
		Decorations: decorations,
	}
}

type AchievementDef struct {
	Id         string              `json:"id"`
	Category   AchievementCategory `json:"category"`
	Title      string              `json:"title"`
	TierTitles []string            `json:"tierTitles,omitempty"`
	Detail     string              `json:"detail"`
	Tiers      []int64             `json:"tiers"`
	Coins      []int64             `json:"coins"`
	Unit       *string             `json:"unit,omitempty"`
}

type seedsFile struct {
	Achievements []AchievementDef `json:"achievements"`
}

var (
	seedsZhOnce sync.Once
	seedsZh     []AchievementDef
	seedsEnOnce sync.Once
	seedsEn     []AchievementDef
)

func Achievements() []AchievementDef {
	if Locale() == "en" {
		seedsEnOnce.Do(func() {
			var s seedsFile
			_ = json.Unmarshal(assets.MustReadServerFile("seeds/seeds.en.json"), &s)
			seedsEn = s.Achievements
		})
		return seedsEn
	}
	seedsZhOnce.Do(func() {
		var s seedsFile
		_ = json.Unmarshal(assets.MustReadServerFile("seeds/seeds.json"), &s)
		seedsZh = s.Achievements
	})
	return seedsZh
}

func tierTitle(a AchievementDef, tier int) string {
	if tier >= 1 && tier-1 < len(a.TierTitles) {
		return a.TierTitles[tier-1]
	}
	switch tier {
	case 2:
		return coreMsgs().ServerGameTierSilver(a.Title)
	case 3:
		return coreMsgs().ServerGameTierGold(a.Title)
	default:
		return a.Title
	}
}

func reachedText(a AchievementDef, tier int) string {
	switch a.Category {
	case AchievementCategoryStarter:
		return coreMsgs().ServerGameReachedStarter()
	case AchievementCategorySecret:
		return coreMsgs().ServerGameReachedSecret()
	default:
		switch tier {
		case 3:
			return coreMsgs().ServerGameReachedGold()
		case 2:
			return coreMsgs().ServerGameReachedSilver()
		default:
			return coreMsgs().ServerGameReachedUnlocked()
		}
	}
}

func AchievementInWords(a AchievementDef) Achievement {
	tiers := make([]AchievementTier, len(a.Tiers))
	for i, need := range a.Tiers {
		var coins int64
		if i < len(a.Coins) {
			coins = a.Coins[i]
		}
		tiers[i] = AchievementTier{
			Need:    need,
			Title:   tierTitle(a, i+1),
			Coins:   coins,
			Reached: reachedText(a, i+1),
		}
	}
	return Achievement{
		Id:       a.Id,
		Category: a.Category,
		Title:    a.Title,
		Detail:   a.Detail,
		Unit:     a.Unit,
		Wearable: a.Category != AchievementCategoryStarter,
		Tiers:    tiers,
	}
}

func achievementEffect(id string, tier int64) protocol.GameEffectAchievement {
	e := protocol.GameEffectAchievement{
		Achievement: id,
		Tier:        tier,
	}
	for _, a := range Achievements() {
		if a.Id != id {
			continue
		}
		words := AchievementInWords(a)
		e.Detail = a.Detail
		e.OneOff = len(a.Tiers) == 1
		if tier >= 1 && int(tier-1) < len(words.Tiers) {
			item := words.Tiers[tier-1]
			e.Title = item.Title
			e.Reached = item.Reached
			e.Coins = item.Coins
		}
	}
	return e
}

func StandingsOf(p *protocol.Progress) []AchievementStanding {
	defs := Achievements()
	out := make([]AchievementStanding, len(defs))
	for i, a := range defs {
		s := AchievementStanding{Id: a.Id}
		if p != nil {
			s.Count = p.Counts[a.Id]
			for _, u := range p.Unlocked {
				if u.Id == a.Id && u.Tier > s.Tier {
					s.Tier = u.Tier
				}
			}
		}
		if int(s.Tier) < len(a.Tiers) {
			n := a.Tiers[s.Tier]
			s.Next = &n
		}
		out[i] = s
	}
	return out
}

func appendUnique(list *[]string, item string) {
	if !slices.Contains(*list, item) {
		*list = append(*list, item)
	}
}
