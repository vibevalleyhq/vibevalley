package core

import (
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type DecorationSpec struct {
	Asset  string
	X      float64
	Z      float64
	YawDeg float64
	Scale  float64
}

type ShopItemSpec struct {
	Id         string
	Kind       protocol.ShopItemKind
	Price      int64
	Decoration *DecorationSpec
}

var shopCatalog = []ShopItemSpec{
	{Id: "deco_stone_lantern", Kind: protocol.ShopItemKindDecoration, Price: 40, Decoration: &DecorationSpec{Asset: "p_lantern", X: 2.15, Z: -1.85, YawDeg: 12.0, Scale: 1.15}},
	{Id: "deco_flower_border", Kind: protocol.ShopItemKindDecoration, Price: 60, Decoration: &DecorationSpec{Asset: "p_flower_bush", X: -2.05, Z: 0.75, YawDeg: 18.0, Scale: 1.05}},
	{Id: "deco_bamboo_grove", Kind: protocol.ShopItemKindDecoration, Price: 80, Decoration: &DecorationSpec{Asset: "p_bamboo", X: 4.85, Z: -0.45, YawDeg: -14.0, Scale: 1.85}},
	{Id: "deco_weeping_willow", Kind: protocol.ShopItemKindDecoration, Price: 120, Decoration: &DecorationSpec{Asset: "p_willow", X: -1.65, Z: 3.15, YawDeg: 10.0, Scale: 1.80}},
	{Id: "deco_painted_boat", Kind: protocol.ShopItemKindDecoration, Price: 160, Decoration: &DecorationSpec{Asset: "p_boat", X: 1.10, Z: 4.45, YawDeg: 24.0, Scale: 1.18}},
	{Id: "deco_rockery", Kind: protocol.ShopItemKindDecoration, Price: 200, Decoration: &DecorationSpec{Asset: "p_terrace_hill", X: 3.05, Z: -4.55, YawDeg: -8.0, Scale: 1.30}},
	{Id: "tmpl_regression_guard", Kind: protocol.ShopItemKindTemplate, Price: 45},
	{Id: "tmpl_edge_hardening", Kind: protocol.ShopItemKindTemplate, Price: 65},
	{Id: "tmpl_subsystem_docs", Kind: protocol.ShopItemKindTemplate, Price: 75},
	{Id: "tmpl_perf_profile", Kind: protocol.ShopItemKindTemplate, Price: 90},
	{Id: "tmpl_security_audit", Kind: protocol.ShopItemKindTemplate, Price: 110},
}

func ShopCatalog() []ShopItemSpec {
	out := make([]ShopItemSpec, len(shopCatalog))
	copy(out, shopCatalog)
	return out
}

func ShopItemById(id string) (ShopItemSpec, bool) {
	for _, s := range shopCatalog {
		if s.Id == id {
			return s, true
		}
	}
	return ShopItemSpec{}, false
}

func fillDonePlaceholders(raw string, stack *protocol.RepoStack) string {
	var testCmd, lintCmd, buildCmd *string
	if stack != nil {
		testCmd = stack.Test
		lintCmd = stack.Lint
		buildCmd = stack.Build
	}
	replace := func(input, name string, cmd *string) string {
		token := "{" + name + "}"
		val := name
		if cmd != nil {
			val = "`" + *cmd + "`"
		} else if m, ok := Maybe("server.issue.template.commands." + name); ok {
			val = m
		}
		return strings.ReplaceAll(input, token, val)
	}
	out := replace(raw, "test", testCmd)
	out = replace(out, "lint", lintCmd)
	return replace(out, "build", buildCmd)
}

func TemplateForSpec(spec ShopItemSpec, stack *protocol.RepoStack) *protocol.IssueTemplate {
	if spec.Kind != protocol.ShopItemKindTemplate {
		return nil
	}
	title := T("server.game.shop.items." + spec.Id + ".title")
	rawDone := T("server.game.shop.items." + spec.Id + ".done")
	done := fillDonePlaceholders(rawDone, stack)
	text := T("server.issue.template.done", PStr("title", title), PStr("done", done))
	var blank *protocol.TemplateBlank
	if start := strings.Index(text, "〔"); start >= 0 {
		if relEnd := strings.Index(text[start:], "〕"); relEnd >= 0 {
			end := start + relEnd + len("〕")
			blank = &protocol.TemplateBlank{
				Start: protocol.JsNumber(jsLen(text[:start])),
				End:   protocol.JsNumber(jsLen(text[:end])),
			}
		}
	}
	return &protocol.IssueTemplate{
		Id:    spec.Id,
		Title: title,
		Done:  done,
		Text:  text,
		Blank: blank,
	}
}

func ShopItemsView(purchased []string, stack *protocol.RepoStack) []protocol.ShopItem {
	out := make([]protocol.ShopItem, 0, len(shopCatalog))
	for _, spec := range shopCatalog {
		owned := slices.Contains(purchased, spec.Id)
		var deco *protocol.YardDecorationPlacement
		if spec.Decoration != nil {
			d := spec.Decoration
			deco = &protocol.YardDecorationPlacement{
				Asset:  d.Asset,
				X:      protocol.JsNumber(d.X),
				Z:      protocol.JsNumber(d.Z),
				YawDeg: protocol.JsNumber(d.YawDeg),
				Scale:  protocol.JsNumber(d.Scale),
			}
		}
		out = append(out, protocol.ShopItem{
			Id:         spec.Id,
			Kind:       spec.Kind,
			Title:      T("server.game.shop.items." + spec.Id + ".title"),
			Detail:     T("server.game.shop.items." + spec.Id + ".detail"),
			Price:      spec.Price,
			Owned:      owned,
			Decoration: deco,
			Template:   TemplateForSpec(spec, stack),
		})
	}
	return out
}

func YardDecorationsFor(purchased []string) []protocol.YardDecoration {
	var out []protocol.YardDecoration
	for _, spec := range shopCatalog {
		if spec.Kind != protocol.ShopItemKindDecoration || spec.Decoration == nil {
			continue
		}
		if !slices.Contains(purchased, spec.Id) {
			continue
		}
		d := spec.Decoration
		out = append(out, protocol.YardDecoration{
			Id:     spec.Id,
			Asset:  d.Asset,
			Title:  T("server.game.shop.items." + spec.Id + ".title"),
			X:      protocol.JsNumber(d.X),
			Z:      protocol.JsNumber(d.Z),
			YawDeg: protocol.JsNumber(d.YawDeg),
			Scale:  protocol.JsNumber(d.Scale),
		})
	}
	return out
}

func PurchasedIssueTemplates(purchased []string, stack *protocol.RepoStack) []protocol.IssueTemplate {
	var out []protocol.IssueTemplate
	for _, spec := range shopCatalog {
		if spec.Kind != protocol.ShopItemKindTemplate || !slices.Contains(purchased, spec.Id) {
			continue
		}
		if tmpl := TemplateForSpec(spec, stack); tmpl != nil {
			out = append(out, *tmpl)
		}
	}
	return out
}
