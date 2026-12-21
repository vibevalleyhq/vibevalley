package game

import (
	"encoding/json"
	"slices"
	"sync"

	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/protocol"
)

const MaxFarmStations = 24

func ripeCrop(id string) protocol.Crop {
	if Fnv32a(id)%2 == 1 {
		return protocol.CropCarrot
	}
	return protocol.CropWheat
}

func mkBadge(text string, tone protocol.BadgeTone) *protocol.Badge {
	return &protocol.Badge{Text: text, Tone: tone}
}

// issuePlot applies issue-specific warning and review states to a crop.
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
