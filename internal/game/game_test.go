package game

import (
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
	folded, news = ProgressStep(folded, protocol.LedgerEntry{
		Kind: protocol.LedgerEntryKindHarvested,
		Harvested: &protocol.LedgerEntryHarvested{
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
