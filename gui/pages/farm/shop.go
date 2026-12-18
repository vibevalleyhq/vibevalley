package farm

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// The catalog can be taller than the scene. Keep its controls on screen and
// preserve the browsing position when a purchase updates the farm snapshot.
func (pg *Page) shop(s *shell.Shell, p design.Palette, items []protocol.ShopItem, templates []string, msg string, busy bool, preview func(string), chooseRepo func()) {
	hudSurface(myui.Column(), p).Label("farm-shop-overlay").Style(
		style.Width(364), style.MaxWidth(style.Percent(100)),
		style.MinHeight(0), style.Overflow(style.Clip),
	).Children(func() {
		myui.Row().Style(
			style.Align(style.Center), style.Gap(5), style.Padding(9, 9, 9, 16),
			style.NoShrink(true), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line),
		).Children(func() {
			design.Text(locales.FarmCourtyardStall(), design.RoleTitle, p, style.Grow(1))
			if busy {
				design.Spinner(16, p.Accent)
			}
			hudButton(p, "farm-shop-refresh", "", "refresh", false, func() {
				pg.LoadShop(s)
			}).Disabled(busy).Tooltip(locales.CommonRefresh())
			hudButton(p, "farm-shop-close", "", "close", false, func() {
				pg.ShopOpen.Set(false)
				pg.repaintStage()
			}).Tooltip(locales.CommonClose())
		})
		design.ScrollContainer(p, func() {
			for _, item := range items {
				pg.shopItem(s, p, item, busy)
			}
			if len(templates) > 0 {
				design.Text(locales.FarmTemplates()+" · "+strings.Join(templates, " · "), design.RoleMuted, p, style.Padding(12))
			}
		}).TrackScroll(pg.shopScroll)
		myui.Column().Style(
			style.Padding(10), style.Gap(4), style.NoShrink(true),
			style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line),
		).Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				hudButton(p, "farm-share-channel", locales.FarmShareToChannel(), "chat", false, func() {
					if f := s.Bridge.Farm(); f != nil && f.Progress != nil {
						preview(locales.FarmShareReport(strconv.FormatInt(f.Progress.Coins, 10), strconv.FormatInt(f.Progress.Counts["issues_done"], 10)))
					} else {
						pg.mu.Lock()
						pg.lastMsg = locales.MobileTargetUnavailable()
						pg.mu.Unlock()
						s.BumpLocal(pg.hudRev)
					}
				}).Disabled(busy).Style(style.Disabled(style.Opacity(.5)))
				hudButton(p, "farm-repo-templates", locales.FarmRepoTemplates(), "repos", false, chooseRepo).Disabled(busy).Style(style.Disabled(style.Opacity(.5)))
			})
			if msg != "" {
				design.Ellipsis(msg, design.RoleMuted, p, style.PaddingX(6)).TooltipTruncated()
			}
		})
	})
}

func (pg *Page) shopItem(s *shell.Shell, p design.Palette, item protocol.ShopItem, busy bool) {
	myui.Row().Style(
		style.Padding(12, 14), style.Gap(12), style.Align(style.Center), style.Width(style.Percent(100)),
		style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line),
	).Children(func() {
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
			design.Text(item.Title, design.RoleHeading, p)
			if item.Detail != "" {
				design.Text(item.Detail, design.RoleMuted, p)
			}
		})
		if item.Owned {
			design.Text(locales.FarmOwned(), design.RoleHeading, p, style.TextColor(p.Accent), style.NoShrink(true))
			return
		}
		price := fmt.Sprintf("%d %s", item.Price, locales.FarmCoins())
		myui.Column().Style(style.Align(style.End), style.Gap(3), style.NoShrink(true)).Children(func() {
			hudButton(p, "farm-shop-buy-"+item.Id, locales.FarmBuy(), "", true, func() {
				pg.BuyShopItem(s, item.Id)
			}).Disabled(busy).Style(style.Disabled(style.Opacity(.5)))
			design.Text(price, design.RoleMuted, p, style.TextColor(p.WarnInk))
		})
	})
}
