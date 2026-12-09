package domains

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type gameLedger struct {
	Coins       int64                           `json:"coins"`
	XP          int64                           `json:"xp"`
	Streak      int64                           `json:"streak"`
	BestStreak  int64                           `json:"bestStreak"`
	Purchased   []string                        `json:"purchased"`
	Counts      map[string]int64                `json:"counts"`
	Plays       map[string]protocol.SessionPlay `json:"plays"`
	Decorations []protocol.YardDecoration       `json:"decorations"`
}

// GameService manages farm plays, coin ledger, shop purchases, and FarmSlice projections.
// Persists its ledger transactionally in storesql `domain_kv` (namespace "game", key "ledger").
type GameService struct {
	mu       sync.Mutex
	store    *Store
	ledger   gameLedger
	rev      uint64
	catalog  []protocol.ShopItem
	saveMu   sync.Mutex
	savedRev uint64
}

// OpenGame initializes the farm ledger from storesql `domain_kv` (or defaults) and publishes FarmSlice.
func OpenGame(ctx context.Context, store *Store) *GameService {
	g := &GameService{
		store: store,
		ledger: gameLedger{
			Coins:  100,
			Counts: map[string]int64{},
			Plays:  map[string]protocol.SessionPlay{},
		},
		catalog: defaultShopCatalog(),
	}
	if store != nil && store.SQL != nil && store.SQL.KV != nil {
		if raw, ok, err := store.SQL.KV.Get(ctx, "game", "ledger"); err == nil && ok {
			var loaded gameLedger
			if err := json.Unmarshal([]byte(raw), &loaded); err == nil {
				if loaded.Counts == nil {
					loaded.Counts = map[string]int64{}
				}
				if loaded.Plays == nil {
					loaded.Plays = map[string]protocol.SessionPlay{}
				}
				g.ledger = loaded
			}
		}
	}
	g.mu.Lock()
	frame := g.buildFrameLocked()
	g.mu.Unlock()
	g.publishFrame(ctx, frame)
	return g
}

func defaultShopCatalog() []protocol.ShopItem {
	return []protocol.ShopItem{
		{
			Id:     "lantern-jiangnan",
			Kind:   protocol.ShopItemKindDecoration,
			Title:  "Jiangnan Lantern",
			Detail: "Warm courtyard paper lantern.",
			Price:  40,
			Decoration: &protocol.YardDecorationPlacement{
				Asset: "lantern", X: 2, Z: 3, YawDeg: 0, Scale: 1,
			},
		},
		{
			Id:     "bamboo-bench",
			Kind:   protocol.ShopItemKindDecoration,
			Title:  "Bamboo Bench",
			Detail: "Quiet garden bench beside the pond.",
			Price:  60,
			Decoration: &protocol.YardDecorationPlacement{
				Asset: "bench", X: -2, Z: 1, YawDeg: 45, Scale: 1,
			},
		},
		{
			Id:     "tea-pavilion",
			Kind:   protocol.ShopItemKindDecoration,
			Title:  "Tea Pavilion",
			Detail: "Waterside tea pavilion for resting agents.",
			Price:  150,
			Decoration: &protocol.YardDecorationPlacement{
				Asset: "pavilion", X: 4, Z: -3, YawDeg: 90, Scale: 1,
			},
		},
	}
}

func (g *GameService) saveSnapshot(rev uint64, snap gameLedger) {
	g.saveMu.Lock()
	defer g.saveMu.Unlock()
	if rev < g.savedRev {
		return
	}
	if g.store != nil && g.store.SQL != nil && g.store.SQL.KV != nil {
		if raw, err := json.Marshal(snap); err == nil {
			_ = g.store.SQL.KV.Put(context.Background(), "game", "ledger", string(raw), g.store.NowMS())
		}
	}
	g.savedRev = rev
}

func cloneSessionPlay(p protocol.SessionPlay) protocol.SessionPlay {
	var runStartedAt *int64
	if p.RunStartedAt != nil {
		v := *p.RunStartedAt
		runStartedAt = &v
	}
	return protocol.SessionPlay{
		Station:      p.Station,
		ToolsThisRun: p.ToolsThisRun,
		Counts:       maps.Clone(p.Counts),
		Files:        slices.Clone(p.Files),
		Commands:     slices.Clone(p.Commands),
		RunStartedAt: runStartedAt,
		History:      slices.Clone(p.History),
	}
}

func (g *GameService) cloneLedgerLocked() gameLedger {
	plays := make(map[string]protocol.SessionPlay, len(g.ledger.Plays))
	for sid, p := range g.ledger.Plays {
		plays[sid] = cloneSessionPlay(p)
	}
	return gameLedger{
		Coins:       g.ledger.Coins,
		XP:          g.ledger.XP,
		Streak:      g.ledger.Streak,
		BestStreak:  g.ledger.BestStreak,
		Purchased:   slices.Clone(g.ledger.Purchased),
		Counts:      maps.Clone(g.ledger.Counts),
		Plays:       plays,
		Decorations: slices.Clone(g.ledger.Decorations),
	}
}

// ShopList returns the current FarmShopView.
func (g *GameService) ShopList() protocol.FarmShopView {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.shopViewLocked()
}

// ShopBuy purchases a catalog item if affordable and not yet owned.
func (g *GameService) ShopBuy(ctx context.Context, req protocol.ShopPurchaseRequest) (protocol.FarmShopView, *protocol.ApiError) {
	g.mu.Lock()
	var item *protocol.ShopItem
	for i := range g.catalog {
		if g.catalog[i].Id == req.Id {
			item = &g.catalog[i]
			break
		}
	}
	if item == nil {
		g.mu.Unlock()
		return protocol.FarmShopView{}, protocol.NewApiError(protocol.BizCodeNotFound, "shop item not found")
	}
	if slices.Contains(g.ledger.Purchased, item.Id) {
		g.mu.Unlock()
		return protocol.FarmShopView{}, protocol.NewApiError(protocol.BizCodeGameRefused, "item already owned")
	}
	if g.ledger.Coins < item.Price {
		g.mu.Unlock()
		return protocol.FarmShopView{}, protocol.NewApiError(protocol.BizCodeGameRefused, "insufficient coins")
	}
	g.ledger.Coins -= item.Price
	g.ledger.Purchased = append(g.ledger.Purchased, item.Id)
	if item.Decoration != nil {
		g.ledger.Decorations = append(g.ledger.Decorations, protocol.YardDecoration{
			Id:     item.Id,
			Asset:  item.Decoration.Asset,
			Title:  item.Title,
			X:      item.Decoration.X,
			Z:      item.Decoration.Z,
			YawDeg: item.Decoration.YawDeg,
			Scale:  item.Decoration.Scale,
		})
	}
	g.rev++
	rev := g.rev
	snap := g.cloneLedgerLocked()
	frame := g.buildFrameLocked()
	view := g.shopViewLocked()
	g.mu.Unlock()

	g.saveSnapshot(rev, snap)
	g.publishFrame(ctx, frame)
	return view, nil
}

// AwardCoins grants coins/XP (e.g. when an issue completes) and updates FarmSlice.
func (g *GameService) AwardCoins(ctx context.Context, coins, xp int64, counterKey string) {
	g.mu.Lock()
	g.ledger.Coins += coins
	g.ledger.XP += xp
	if counterKey != "" {
		g.ledger.Counts[counterKey]++
	}
	g.rev++
	rev := g.rev
	snap := g.cloneLedgerLocked()
	frame := g.buildFrameLocked()
	g.mu.Unlock()

	g.saveSnapshot(rev, snap)
	g.publishFrame(ctx, frame)
}

// RecordPlay updates a session's farm play state and publishes FarmSlice.
func (g *GameService) RecordPlay(ctx context.Context, sessionID string, action protocol.SessionAction, label string) {
	g.mu.Lock()
	play := g.ledger.Plays[sessionID]
	if play.Counts == nil {
		play.Counts = map[string]int64{}
	}
	play.ToolsThisRun++
	play.Counts[string(action)]++
	play.History = append(play.History, protocol.PlayAction{
		At:     g.store.NowMS(),
		Action: action,
		Label:  label,
	})
	if len(play.History) > 32 {
		play.History = play.History[len(play.History)-32:]
	}
	g.ledger.Plays[sessionID] = play
	g.rev++
	rev := g.rev
	snap := g.cloneLedgerLocked()
	frame := g.buildFrameLocked()
	g.mu.Unlock()

	g.saveSnapshot(rev, snap)
	g.publishFrame(ctx, frame)
}

func (g *GameService) shopViewLocked() protocol.FarmShopView {
	ownedSet := make(map[string]bool, len(g.ledger.Purchased))
	for _, id := range g.ledger.Purchased {
		ownedSet[id] = true
	}
	items := make([]protocol.ShopItem, len(g.catalog))
	for i, it := range g.catalog {
		it.Owned = ownedSet[it.Id]
		items[i] = it
	}
	day := g.store.Clock.Now().UTC().Format("2006-01-02")
	return protocol.FarmShopView{
		Coins: g.ledger.Coins,
		Items: items,
		Daily: protocol.DailyTaskBoard{
			Day: day,
			Tasks: []protocol.DailyTask{
				{
					Id:          "daily-harvest",
					Kind:        protocol.DailyTaskKindCleanHarvest,
					Title:       "Clean Harvest",
					Detail:      "Complete 1 issue cleanly today.",
					Progress:    g.ledger.Counts["issues_done"],
					Target:      1,
					RewardCoins: 25,
					Completed:   g.ledger.Counts["issues_done"] >= 1,
				},
			},
		},
	}
}

func (g *GameService) progressLocked() protocol.Progress {
	return protocol.Progress{
		Coins:      g.ledger.Coins,
		Streak:     g.ledger.Streak,
		BestStreak: g.ledger.BestStreak,
		Counts:     maps.Clone(g.ledger.Counts),
		Purchased:  slices.Clone(g.ledger.Purchased),
	}
}

func (g *GameService) buildFrameLocked() protocol.FarmFrame {
	level := g.ledger.XP/100 + 1
	xp := g.ledger.XP % 100
	plays := make(map[string]protocol.SessionPlayView, len(g.ledger.Plays))
	for sid, p := range g.ledger.Plays {
		hist := make([]protocol.PlayActionView, len(p.History))
		for i, h := range p.History {
			hist[i] = protocol.PlayActionView{
				At:         h.At,
				Action:     h.Action,
				Label:      h.Label,
				ActionText: string(h.Action),
			}
		}
		var runStartedAt *int64
		if p.RunStartedAt != nil {
			v := *p.RunStartedAt
			runStartedAt = &v
		}
		plays[sid] = protocol.SessionPlayView{
			Station:      p.Station,
			ToolsThisRun: p.ToolsThisRun,
			Counts:       maps.Clone(p.Counts),
			Files:        slices.Clone(p.Files),
			Commands:     slices.Clone(p.Commands),
			RunStartedAt: runStartedAt,
			History:      hist,
		}
	}
	prog := g.progressLocked()
	return protocol.FarmFrame{
		View: protocol.FarmView{
			Level:       protocol.FarmLevel{Level: level, Xp: xp, Need: 100},
			Plots:       map[string]protocol.PlotView{},
			Plays:       plays,
			Decorations: slices.Clone(g.ledger.Decorations),
		},
		Progress: &prog,
	}
}

// PublishFarm projects the current farm ledger snapshot into StateFeed's FarmSlice.
func (g *GameService) PublishFarm(ctx context.Context) {
	g.mu.Lock()
	frame := g.buildFrameLocked()
	g.mu.Unlock()
	g.publishFrame(ctx, frame)
}

func (g *GameService) publishFrame(ctx context.Context, frame protocol.FarmFrame) {
	frame.Seq = g.store.NextSliceSeq()
	g.store.Feed.PublishFarm(frame)
}
