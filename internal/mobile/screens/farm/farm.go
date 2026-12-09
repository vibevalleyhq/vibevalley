// Package farm implements VibeValley Mobile's Pocket Jiangnan Courtyard screen
// over internal/client/blocks.FarmStage (kit/pixel 2:1 isometric GPU renderer) and Courtyard Shop sheet.
package farm

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/mobile/device"
	"vibevalley.dev/vibevalley/internal/mobile/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	uimobile "vibevalley.dev/vibevalley/kit/ui/mobile"
	"vibevalley.dev/vibevalley/locales"
)

// Screen holds retained Courtyard Shop sheet state for mobile Farm.
type Screen struct {
	shopOpen  *myui.Signal[bool]
	shopCoins *myui.Signal[int64]
	shopItems *myui.Signal[[]protocol.ShopItem]
}

// New creates a mobile Farm Screen controller.
func New() *Screen {
	return &Screen{
		shopOpen:  myui.NewSignal(false),
		shopCoins: myui.NewSignal[int64](0),
		shopItems: myui.NewSignalFunc([]protocol.ShopItem{}, func(a, b []protocol.ShopItem) bool {
			return len(a) == len(b) && slices.EqualFunc(a, b, func(x, y protocol.ShopItem) bool {
				return x.Id == y.Id && x.Owned == y.Owned && x.Price == y.Price
			})
		}),
	}
}

// Render mounts the interactive Pixelcore 2:1 Jiangnan courtyard and shop bottom sheet.
func (sc *Screen) Render(s *shell.Shell) {
	p := s.Store.Env.Palette

	myui.Dynamic(func() {
		_ = s.Store.FarmSeq.Get()
		_ = s.Store.Rev.Get()
		frame := s.Store.Bridge.Farm()

		s.FarmStage.Render(
			frame,
			p,
			func() {
				s.FarmStage.CycleTimeOfDay()
				device.HapticSelection()
				s.Store.Bump()
			},
			func() {
				sc.shopOpen.Set(true)
				sc.loadShop(s)
				device.HapticSelection()
			},
		)
	})

	uimobile.BottomSheet(sc.shopOpen, locales.MobileFarmShopTitle(), []float32{0.6, 0.9}, p, func() {
		myui.Dynamic(func() {
			coins := sc.shopCoins.Get()
			items := sc.shopItems.Get()
			components.ScrollContainer(p, func() {
				myui.Column().
					Label("mobile-farm-shop-list").
					Style(style.Width(style.Fill), style.Padding(16), style.Gap(10)).
					Children(func() {
						myui.Text(fmt.Sprintf("%s · %d", locales.MobileFarmShopTitle(), coins)).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(16),
							style.FontWeight(600),
							style.TextColor(p.Ink),
						)
						for i := range items {
							item := items[i]
							uimobile.Card("mobile-shop-item-"+item.Id, p, func() {
								myui.Row().
									Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).
									Children(func() {
										myui.Column().Style(style.Grow(1), style.Gap(4)).Children(func() {
											myui.Text(item.Title).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(14),
												style.FontWeight(600),
												style.TextColor(p.Ink),
											)
											myui.Text(item.Detail).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(12),
												style.TextColor(p.Muted),
											)
										})
										btnLabel := fmt.Sprintf("%s · %d", locales.MobileBuyAction(), item.Price)
										if item.Owned {
											btnLabel = locales.MobileStatusDone()
										}
										components.ActionButton(btnLabel, components.ButtonSecondary, p).
											Label("mobile-shop-buy-" + item.Id).
											Disabled(item.Owned).
											OnClick(func() {
												sc.buyItem(s, item.Id)
											})
									})
							})
						}
					})
			})
		})
	})
}

func (sc *Screen) loadShop(s *shell.Shell) {
	_ = s.Tasks.Go("mobile-farm-shop-list", func(ctx context.Context) {
		rep, err := s.Store.Bridge.Call(ctx, protocol.EndpointGameShopList.Op(), nil)
		if err != nil {
			return
		}
		var view protocol.FarmShopView
		if json.Unmarshal(rep.Payload, &view) != nil {
			return
		}
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		s.Store.DispatchUI(func() {
			sc.shopCoins.Set(view.Coins)
			sc.shopItems.Set(slices.Clone(view.Items))
		})
	})
}

func (sc *Screen) buyItem(s *shell.Shell, id string) {
	_ = s.Tasks.Go("mobile-farm-shop-buy", func(ctx context.Context) {
		rep, err := s.Store.Bridge.Call(ctx, protocol.EndpointGameShopBuy.Op(), protocol.ShopPurchaseRequest{Id: id})
		if err != nil {
			return
		}
		var view protocol.FarmShopView
		if json.Unmarshal(rep.Payload, &view) != nil {
			return
		}
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		s.Store.DispatchUI(func() {
			sc.shopCoins.Set(view.Coins)
			sc.shopItems.Set(slices.Clone(view.Items))
			device.HapticSuccess()
			s.Store.Bump()
		})
	})
}
