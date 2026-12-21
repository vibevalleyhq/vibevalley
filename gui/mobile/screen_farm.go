package mobile

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/device"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type farmScreen struct {
	stageRev  *myui.Signal[uint64]
	shopOpen  *myui.Signal[bool]
	plotsOpen *myui.Signal[bool]
	busy      *myui.Signal[bool]
	notice    *myui.Signal[string]
	shopCoins *myui.Signal[int64]
	shopItems *myui.Signal[[]protocol.ShopItem]
}

func newFarmScreen() *farmScreen {
	return &farmScreen{
		stageRev:  myui.NewSignal[uint64](0),
		shopOpen:  myui.NewSignal(false),
		plotsOpen: myui.NewSignal(false),
		busy:      myui.NewSignal(false),
		notice:    myui.NewSignal(""),
		shopCoins: myui.NewSignal[int64](0),
		shopItems: myui.NewSignalFunc([]protocol.ShopItem{}, func(a, b []protocol.ShopItem) bool {
			return len(a) == len(b) && slices.EqualFunc(a, b, func(x, y protocol.ShopItem) bool {
				return x.Id == y.Id && x.Owned == y.Owned && x.Price == y.Price
			})
		}),
	}
}

func (sc *farmScreen) render(a *App, p design.Palette) {
	myui.Dynamic(func() {
		frame := a.Store.Farm.Get()
		_ = sc.stageRev.Get()

		a.FarmStage.Render(
			&frame,
			p,
			func() {
				a.FarmStage.CycleTimeOfDay()
				device.HapticSelection()
				sc.stageRev.Update(func(v uint64) uint64 { return v + 1 })
			},
			func() {
				sc.shopOpen.Set(true)
				sc.loadShop(a)
				device.HapticSelection()
			},
			func() { sc.plotsOpen.Set(true) },
		)
	})
	BottomSheet(sc.plotsOpen, locales.MobileFarmPlotTitle(), nil, p, func() {
		design.ScrollContainer(p, func() {
			myui.Column().Style(style.Width(style.Fill), style.Padding(16), style.Gap(10)).Children(func() {
				design.Text(locales.MobileFarmPlotTitle(), design.RoleTitle, p)
				myui.Dynamic(func() {
					frame := a.Store.Farm.Get()
					if len(frame.View.Plots) == 0 {
						design.Text(locales.MobileTargetUnavailable(), design.RoleMuted, p)
						return
					}
					for _, plot := range slices.SortedFunc(maps.Values(frame.View.Plots), func(x, y protocol.PlotView) int { return cmp.Compare(x.Number, y.Number) }) {
						Card(fmt.Sprintf("mobile-plot-%d", plot.Number), p, func() {
							design.Text(fmt.Sprintf("#%d · %s", plot.Number, rich.FarmPlotStatus(plot.Stage)), design.RoleHeading, p)
							design.Text(plot.Title, design.RoleBody, p)
						})
					}
				})
			})
		}).TrackScroll(a.ScrollState("mobile:farm:plots"))
	})
	BottomSheet(sc.shopOpen, locales.MobileFarmShopTitle(), []float32{0.6, 0.9}, p, func() {
		design.ScrollContainer(p, func() {
			myui.Column().
				Label("mobile-farm-shop-list").
				Style(style.Width(style.Fill), style.Padding(16), style.Gap(10)).
				Children(func() {
					myui.Text(func() string {
						return fmt.Sprintf("%s · %d %s", locales.MobileFarmShopTitle(), sc.shopCoins.Get(), locales.FarmCoins())
					}).Style(
						design.FontSans(),
						style.FontSize(16),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(p.Ink),
					)
					Notice(sc.notice, p)
					myui.Dynamic(func() {
						coins := sc.shopCoins.Get()
						for _, item := range sc.shopItems.Get() {
							Card("mobile-shop-item-"+item.Id, p, func() {
								myui.Row().
									Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).
									Children(func() {
										myui.Column().Style(style.Grow(1), style.Gap(4)).Children(func() {
											design.Text(item.Title, design.RoleHeading, p)
											design.Text(item.Detail, design.RoleMuted, p)
										})
										btnLabel := fmt.Sprintf("%s · %d", locales.MobileBuyAction(), item.Price)
										if item.Owned {
											btnLabel = locales.MobileStatusDone()
										} else if item.Price > coins {
											btnLabel = locales.MobileFarmMissingCoins(fmt.Sprint(item.Price - coins))
										}
										ActionButton(btnLabel, design.ButtonSecondary, p).
											Key("mobile-shop-buy-" + item.Id).
											Disabled(func() bool { return sc.busy.Get() || item.Owned || item.Price > coins }).
											OnClick(func() {
												sc.buyItem(a, item.Id)
											})
									})
							})
						}
					})
				})
		}).TrackScroll(a.ScrollState("mobile:farm:shop"))
	})
}

func (sc *farmScreen) loadShop(a *App) { sc.updateShop(a, "") }

func (sc *farmScreen) buyItem(a *App, id string) {
	for _, item := range sc.shopItems.Peek() {
		if id != "" && item.Id == id && !item.Owned && item.Price <= sc.shopCoins.Peek() {
			sc.updateShop(a, id)
			return
		}
	}
}

func (sc *farmScreen) updateShop(a *App, id string) {
	if sc.busy.Peek() {
		return
	}
	sc.busy.Set(true)
	sc.notice.Set(locales.MobileLoading())
	_ = a.Tasks.Go("mobile-shop", func(ctx context.Context) {
		var view protocol.FarmShopView
		var err error
		rejected := false
		if id == "" {
			view, err = a.Store.Bridge.Call(ctx, protocol.OpGameShopList, protocol.NoInput{})
		} else {
			view, err = a.Store.Bridge.Call(ctx, protocol.OpGameShopBuy, protocol.ShopPurchaseRequest{Id: id})
			if err != nil && ctx.Err() == nil {
				rejected = true
				view, err = a.Store.Bridge.Call(ctx, protocol.OpGameShopList, protocol.NoInput{})
			}
		}
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		a.Store.DispatchUI(func() {
			sc.busy.Set(false)
			if err != nil {
				sc.notice.Set(locales.MobileActionFailed())
				return
			}
			sc.notice.Set("")
			sc.shopCoins.Set(view.Coins)
			sc.shopItems.Set(slices.Clone(view.Items))
			if rejected {
				for _, item := range view.Items {
					if item.Id == id && (item.Price > view.Coins || item.Owned) {
						return
					}
				}
				sc.notice.Set(locales.MobileActionFailed())
				return
			}
			if id != "" && sc.shopOpen.Peek() {
				device.HapticSuccess()
			}
		})
	})
}
