package game

import (
	"encoding/json"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestGameProgressDailyShopAndAchievements(t *testing.T) {
	SetLocale("zh")
	if len(Achievements()) == 0 {
		t.Fatalf("expected non-empty achievements catalog")
	}
	if got := HarvestCoins(3, 1); got <= 0 {
		t.Fatalf("expected positive harvest coins, got %d", got)
	}
	folded := NewFolded()
	var news protocol.ProgressNews
	folded, news = ProgressStep(folded, LedgerEntry{
		Kind: LedgerEntryKindHarvested,
		Harvested: &LedgerEntryHarvested{
			At:      1_700_000_000_000,
			Session: "w1",
			Commits: 2,
		},
	})
	_ = news
	if folded.Progress.Coins <= 0 {
		t.Fatalf("expected positive coins after harvest, got %d", folded.Progress.Coins)
	}
	standings := StandingsOf(&folded.Progress)
	if len(standings) != len(Achievements()) {
		t.Fatalf("standings len %d != achievements len %d", len(standings), len(Achievements()))
	}
	day := LocalDay(1_700_000_000_000)
	board := DailyBoardFor(folded.Seen.Daily, day)
	if len(board.Tasks) == 0 {
		t.Fatalf("expected daily tasks for day %s", day)
	}
	shop := ShopItemsView(nil, nil)
	if len(shop) == 0 {
		t.Fatalf("expected non-empty shop catalog")
	}
	decos := YardDecorationsFor([]string{shop[0].Id})
	_ = decos
}

func TestLedgerEntryAndAchievementJSONRoundTrip(t *testing.T) {
	entry := LedgerEntry{
		Kind: LedgerEntryKindHarvested,
		Harvested: &LedgerEntryHarvested{
			At:      1_700_000_000_000,
			Session: "s1",
			Repo:    "vibevalley",
			Commits: 3,
		},
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		t.Fatalf("marshal LedgerEntry: %v", err)
	}
	var got LedgerEntry
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal LedgerEntry: %v", err)
	}
	if got.Kind != LedgerEntryKindHarvested || got.Harvested == nil || got.Harvested.Commits != 3 {
		t.Fatalf("round-trip mismatch: %+v", got)
	}

	next := int64(5)
	standing := AchievementStanding{Id: "harvests", Tier: 1, Count: 2, Next: &next}
	sRaw, err := json.Marshal(standing)
	if err != nil {
		t.Fatalf("marshal AchievementStanding: %v", err)
	}
	var gotStanding AchievementStanding
	if err := json.Unmarshal(sRaw, &gotStanding); err != nil {
		t.Fatalf("unmarshal AchievementStanding: %v", err)
	}
	if gotStanding.Id != "harvests" || gotStanding.Next == nil || *gotStanding.Next != 5 {
		t.Fatalf("standing round-trip mismatch: %+v", gotStanding)
	}
}
