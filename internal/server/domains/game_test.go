package domains

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/storage"
	"vibevalley.dev/vibevalley/internal/storesql"
	"vibevalley.dev/vibevalley/kit/core"
)

func openTestGameService(t *testing.T) (*GameService, *Store) {
	t.Helper()
	ctx := context.Background()
	home := t.TempDir()
	sqlSvc, err := storesql.OpenService(ctx, home)
	if err != nil {
		t.Fatalf("OpenService: %v", err)
	}
	t.Cleanup(func() { _ = sqlSvc.Close() })

	clock := core.SystemClock{}
	stateFeed := feed.NewStateFeed()
	t.Cleanup(stateFeed.Close)
	tasks := core.NewTaskGroup(ctx)
	t.Cleanup(func() { tasks.Shutdown(2 * time.Second) })

	st := NewStore(sqlSvc, clock, home, filepath.Join(home, "work"), "0.9.0-test", stateFeed, storage.NewMemoryBackend(clock), tasks)
	return OpenGame(ctx, st), st
}

func TestGameServiceConcurrentPublishRaceAndDeepClone(t *testing.T) {
	ctx := context.Background()
	game, st := openTestGameService(t)

	// Verify deep-clone isolation: mutating a published snapshot must not affect internal ledger.
	game.AwardCoins(ctx, 200, 50, "issues_done")
	game.RecordPlay(ctx, "sess-1", protocol.SessionAction("read"), "README.md")
	snap := st.Feed.Farm().Load()
	if snap == nil || snap.Data.Progress == nil {
		t.Fatal("expected published FarmFrame")
	}
	snap.Data.Progress.Counts["issues_done"] = 99999
	snap.Data.Progress.Counts["injected"] = 1
	if play, ok := snap.Data.View.Plays["sess-1"]; ok {
		play.Counts["read"] = 99999
	}

	view := game.ShopList()
	if view.Daily.Tasks[0].Progress != 1 {
		t.Fatalf("external snapshot mutation leaked into ledger: progress=%d, want 1", view.Daily.Tasks[0].Progress)
	}

	// Concurrent writers (AwardCoins, RecordPlay, ShopBuy) + lock-free Feed readers + JSON marshal.
	var wg sync.WaitGroup
	stop := make(chan struct{})

	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					cur := st.Feed.Farm().Load()
					if cur == nil {
						continue
					}
					if _, err := json.Marshal(cur.Data); err != nil {
						t.Errorf("json.Marshal(FarmFrame): %v", err)
						return
					}
					if cur.Data.Progress != nil {
						for k, v := range cur.Data.Progress.Counts {
							_, _ = k, v
						}
					}
					for _, p := range cur.Data.View.Plays {
						for k, v := range p.Counts {
							_, _ = k, v
						}
					}
				}
			}
		}()
	}

	var writers sync.WaitGroup
	for w := 0; w < 4; w++ {
		writers.Add(1)
		go func(id int) {
			defer writers.Done()
			for i := 0; i < 40; i++ {
				game.AwardCoins(ctx, 10, 5, "issues_done")
				game.RecordPlay(ctx, "sess-1", protocol.SessionAction("edit"), "main.go")
				if i == 5 {
					_, _ = game.ShopBuy(ctx, protocol.ShopPurchaseRequest{Id: "lantern-jiangnan"})
				}
				if i == 10 {
					_, _ = game.ShopBuy(ctx, protocol.ShopPurchaseRequest{Id: "bamboo-bench"})
				}
			}
		}(w)
	}
	writers.Wait()
	close(stop)
	wg.Wait()

	final := st.Feed.Farm().Load()
	if final == nil || final.Data.Progress == nil {
		t.Fatal("expected final FarmFrame")
	}
	if len(final.Data.View.Decorations) != 2 {
		t.Fatalf("expected 2 purchased decorations, got %d", len(final.Data.View.Decorations))
	}
}
