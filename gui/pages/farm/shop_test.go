package farm

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type shopTransport func(context.Context, string, json.RawMessage) (bridge.CallReply, error)

func (call shopTransport) Call(ctx context.Context, op string, body json.RawMessage) (bridge.CallReply, error) {
	return call(ctx, op, body)
}

func (shopTransport) SnapshotBundle() protocol.SliceBundle { return protocol.SliceBundle{} }

func (shopTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func TestShopPurchaseIsSingleFlightAndRetriesAfterFailure(t *testing.T) {
	b := bridge.NewBridge(nil)
	defer b.Close()
	s := &shell.Shell{Bridge: b}
	pg := New()
	defer pg.Close()
	pg.shopView.Coins = 100
	calls := 0
	// Headless shell calls finish synchronously. Exercise the second click
	// from inside the transport, before the first response can arrive.
	err := b.AttachEmbedded(shopTransport(func(ctx context.Context, op string, _ json.RawMessage) (bridge.CallReply, error) {
		calls++
		if op != protocol.EndpointGameShopBuy.Op() || calls > 2 {
			t.Fatalf("unexpected call %d to %s", calls, op)
		}
		if _, ok := ctx.Deadline(); !ok || !pg.shopBusy {
			t.Fatal("purchase must have a deadline and disable further requests")
		}
		if pg.BuyShopItem(s, "well") || pg.LoadShop(s) {
			t.Fatal("purchase accepted a duplicate or a competing refresh")
		}
		if calls == 1 {
			return bridge.CallReply{}, context.DeadlineExceeded
		}
		return bridge.CallReply{Payload: json.RawMessage(`{"coins":0,"items":[{"id":"well","title":"Well","owned":true}]}`)}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !pg.BuyShopItem(s, "well") || pg.shopBusy || pg.shopView.Coins != 100 || pg.lastMsg == "" {
		t.Fatal("failed purchase should leave the catalog intact and allow retry")
	}
	if !pg.BuyShopItem(s, "well") || calls != 2 || pg.shopBusy || pg.shopView.Coins != 0 || !strings.Contains(pg.lastMsg, "Well") {
		t.Fatal("retry did not apply the server's confirmed purchase")
	}
}

func TestShopTemplatesRequireExplicitRepositoryAndGroupedResponse(t *testing.T) {
	b := bridge.NewBridge(nil)
	defer b.Close()
	s := &shell.Shell{Bridge: b}
	pg := New()
	defer pg.Close()
	err := b.AttachEmbedded(shopTransport(func(ctx context.Context, op string, body json.RawMessage) (bridge.CallReply, error) {
		var req protocol.RepoTemplateListInput
		if op != protocol.EndpointRepoTemplateList.Op() || json.Unmarshal(body, &req) != nil || req.Id != "riverbank" {
			t.Fatalf("unexpected template request %s %s", op, body)
		}
		payload := json.RawMessage(`{"kinds":[{"templates":[{"title":"First"}]},{"templates":[{"title":"Second"}]}]}`)
		return bridge.CallReply{Payload: payload}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if pg.LoadRepoTemplates(s, "") || pg.lastMsg == "" {
		t.Fatal("missing repository should show a notice without issuing a request")
	}
	b.ApplyBundle(protocol.SliceMaskBoard, protocol.SliceBundle{Board: protocol.BoardSlice{
		RepoHealth: []protocol.RepoHealth{{Repo: "riverbank"}},
	}})
	if !pg.LoadRepoTemplates(s, "riverbank") || pg.shopBusy || !slices.Equal(pg.repoTemplates, []string{"First", "Second"}) {
		t.Fatalf("templates missing after load: %v, %s", pg.repoTemplates, pg.lastMsg)
	}
}

func TestPendingShopActionKeepsCloseAvailable(t *testing.T) {
	pg := New()
	defer pg.Close()
	pg.ShopOpen.Set(true)
	tt := myui.NewTester(func() {
		pg.shop(&shell.Shell{}, design.LightPalette, []protocol.ShopItem{{Id: "well", Title: "Well"}}, nil, "", true, func(string) {}, func() {})
	}, 400, 500)
	defer tt.Close()
	for _, label := range []string{"farm-shop-buy-well", "farm-shop-refresh", "farm-share-channel", "farm-repo-templates"} {
		if info, ok := tt.AccessNamed(label); !ok || !info.Disabled {
			t.Errorf("%s must be disabled while awaiting a reply", label)
		}
	}
	if err := tt.Click("farm-shop-close"); err != nil || pg.ShopOpen.Peek() {
		t.Fatalf("shop could not be dismissed while awaiting a reply: %v", err)
	}
}
