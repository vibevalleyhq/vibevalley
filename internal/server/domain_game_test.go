package server

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func openTestGameService(t *testing.T) (*gameService, *feed.StateFeed) {
	t.Helper()
	ctx := context.Background()
	sqlSvc, err := store.OpenStore(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("OpenService: %v", err)
	}
	t.Cleanup(func() { _ = sqlSvc.Close() })

	stateFeed := feed.NewStateFeed()
	t.Cleanup(stateFeed.Close)
	var svc *gameService
	svc = openGameService(ctx, gameDeps{
		KV:    sqlSvc.KV,
		Clock: kitcore.SystemClock{},
		SyncSlices: func(_ context.Context, mask protocol.SliceMask) {
			if mask&protocol.SliceMaskFarm != 0 && svc != nil {
				stateFeed.PublishFarm(svc.SnapshotFrame())
			}
		},
	})
	stateFeed.PublishFarm(svc.SnapshotFrame())
	return svc, stateFeed
}

func TestGameServiceConcurrentPublishRaceAndDeepClone(t *testing.T) {
	ctx := context.Background()
	svc, stateFeed := openTestGameService(t)

	// Verify deep-clone isolation: mutating a published snapshot must not affect internal ledger.
	svc.AwardCoins(ctx, 200, 50, "issues_done")
	svc.RecordPlay(ctx, "sess-1", protocol.SessionAction("read"), "README.md")
	snap := stateFeed.Farm().Load()
	if snap == nil || snap.Data.Progress == nil {
		t.Fatal("expected published FarmFrame")
	}
	snap.Data.Progress.Counts["issues_done"] = 99999
	snap.Data.Progress.Counts["injected"] = 1
	if play, ok := snap.Data.View.Plays["sess-1"]; ok {
		play.Counts["read"] = 99999
	}

	view := svc.ShopList()
	if view.Daily.Tasks[0].Progress != 1 {
		t.Fatalf("external snapshot mutation leaked into ledger: progress=%d, want 1", view.Daily.Tasks[0].Progress)
	}

	// Concurrent writers (AwardCoins, RecordPlay, ShopBuy) + lock-free Feed readers + JSON marshal.
	var wg sync.WaitGroup
	for g := range 6 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 25 {
				svc.AwardCoins(ctx, 1, 2, "issues_done")
				svc.RecordPlay(ctx, "sess-race", protocol.SessionAction("edit"), "file.go")
				if i%10 == 0 && id == 0 {
					_, _ = svc.ShopBuy(ctx, protocol.ShopPurchaseRequest{Id: "lantern-jiangnan"})
				}
			}
		}(g)
	}
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 60 {
				if cur := stateFeed.Farm().Load(); cur != nil {
					if _, err := json.Marshal(cur.Data); err != nil {
						t.Errorf("marshal FarmFrame: %v", err)
						return
					}
					_ = cur.RawJSON()
				}
			}
		}()
	}
	wg.Wait()

	final := stateFeed.Farm().Load()
	if final == nil || final.Data.Progress == nil {
		t.Fatal("missing final FarmFrame")
	}
	if got := final.Data.Progress.Counts["issues_done"]; got != 1+6*25 {
		t.Fatalf("unexpected issues_done count: got %d, want %d", got, 1+6*25)
	}
}

func TestGameShopBuyDeductsCoinsAndRecordsPlay(t *testing.T) {
	ctx := context.Background()
	svc, _ := openTestGameService(t)
	svc.AwardCoins(ctx, 500, 50, "bonus")
	before := svc.ShopList()
	if len(before.Items) == 0 {
		t.Fatalf("expected shop items")
	}
	var target protocol.ShopItem
	for _, it := range before.Items {
		if !it.Owned && it.Price <= before.Coins {
			target = it
			break
		}
	}
	if target.Id == "" {
		t.Fatalf("no purchasable shop item found in %+v", before.Items)
	}
	after, err := svc.ShopBuy(ctx, protocol.ShopPurchaseRequest{Id: target.Id})
	if err != nil {
		t.Fatalf("ShopBuy failed: %v", err)
	}
	if after.Coins != before.Coins-target.Price {
		t.Fatalf("coins = %d, want %d", after.Coins, before.Coins-target.Price)
	}
	svc.RecordPlay(ctx, "sess_play", protocol.SessionActionRunCommand, "Running tests")
}
