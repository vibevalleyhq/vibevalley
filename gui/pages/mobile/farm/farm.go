// Package farm implements VibeValley Mobile's Pocket Jiangnan Courtyard screen
// over internal/client/blocks.FarmStage (gui/engine 3D Low-Poly renderer) and Courtyard Shop sheet.
package farm

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	farmcomp "vibevalley.dev/vibevalley/gui/components/farm"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/device"
	"vibevalley.dev/vibevalley/gui/shell/mobile"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

// Screen holds retained Courtyard Shop sheet state for mobile Farm.
type Screen struct {
	shopOpen  *myui.Signal[bool]
	plotsOpen *myui.Signal[bool]
	busy      *myui.Signal[bool]
	notice    *myui.Signal[string]
	shopCoins *myui.Signal[int64]
	shopItems *myui.Signal[[]protocol.ShopItem]
}

// New creates a mobile Farm Screen controller.
func New() *Screen {
	return &Screen{
		shopOpen: myui.NewSignal(false), plotsOpen: myui.NewSignal(false), busy: myui.NewSignal(false), notice: myui.NewSignal(""),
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
	p := s.Env.Palette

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
				s.Store.MarkDirty()
			},
			func() {
				sc.shopOpen.Set(true)
				sc.loadShop(s)
				device.HapticSelection()
			},
			func() { sc.plotsOpen.Set(true) },
		)
	})
	shell.BottomSheet(sc.plotsOpen, locales.MobileFarmPlotTitle(), nil, p, func() {
		design.ScrollContainer(p, func() {
			myui.Column().Style(style.Width(style.Fill), style.Padding(16), style.Gap(10)).Children(func() {
				design.Text(locales.MobileFarmPlotTitle(), design.RoleTitle, p)
				myui.Dynamic(func() {
					_ = s.Store.FarmSeq.Get()
					frame := s.Store.Bridge.Farm()
					if frame == nil || len(frame.View.Plots) == 0 {
						design.Text(locales.MobileTargetUnavailable(), design.RoleMuted, p)
						return
					}
					for _, plot := range slices.SortedFunc(maps.Values(frame.View.Plots), func(a, b protocol.PlotView) int { return cmp.Compare(a.Number, b.Number) }) {
						shell.Card(fmt.Sprintf("mobile-plot-%d", plot.Number), p, func() {
							design.Text(fmt.Sprintf("#%d · %s", plot.Number, farmcomp.FarmPlotStatus(plot.Stage)), design.RoleHeading, p)
							design.Text(plot.Title, design.RoleBody, p)
						})
					}
				})
			})
		})
	})
	shell.BottomSheet(sc.shopOpen, locales.MobileFarmShopTitle(), []float32{0.6, 0.9}, p, func() {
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
					shell.Notice(sc.notice, p)
					myui.Dynamic(func() {
						coins := sc.shopCoins.Get()
						for _, item := range sc.shopItems.Get() {
							shell.Card("mobile-shop-item-"+item.Id, p, func() {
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
											btnLabel = locales.MobileFarmMissingCoins(strconv.FormatInt(item.Price-coins, 10))
										}
										shell.ActionButton(btnLabel, design.ButtonSecondary, p).
											Key("mobile-shop-buy-" + item.Id).
											Disabled(func() bool { return sc.busy.Get() || item.Owned || item.Price > coins }).
											OnClick(func() {
												sc.buyItem(s, item.Id)
											})
									})
							})
						}
					})
				})
		}).TrackScroll(s.ScrollState("mobile:farm:shop"))
	})
}

func (sc *Screen) loadShop(s *shell.Shell) { sc.updateShop(s, "") }
func (sc *Screen) buyItem(s *shell.Shell, id string) {
	for _, item := range sc.shopItems.Peek() {
		if id != "" && item.Id == id && !item.Owned && item.Price <= sc.shopCoins.Peek() {
			sc.updateShop(s, id)
			return
		}
	}
}

func (sc *Screen) updateShop(s *shell.Shell, id string) {
	if sc.busy.Peek() {
		return
	}
	sc.busy.Set(true)
	sc.notice.Set(locales.MobileLoading())
	_ = s.Tasks.Go("mobile-shop", func(ctx context.Context) {
		var view protocol.FarmShopView
		var err error
		rejected := false
		if id == "" {
			view, err = bridge.CallEndpoint[protocol.FarmShopView](ctx, s.Store.Bridge, protocol.EndpointGameShopList, nil)
		} else {
			view, err = bridge.CallEndpoint[protocol.FarmShopView](ctx, s.Store.Bridge, protocol.EndpointGameShopBuy, protocol.ShopPurchaseRequest{Id: id})
			if err != nil && ctx.Err() == nil {
				rejected = true
				view, err = bridge.CallEndpoint[protocol.FarmShopView](ctx, s.Store.Bridge, protocol.EndpointGameShopList, nil)
			}
		}
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		s.Store.DispatchUI(func() {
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
