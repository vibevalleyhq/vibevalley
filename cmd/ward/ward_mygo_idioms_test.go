package main

import (
	"testing"
)

func TestGuardMyGoIdiomsRules(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/mygoi\n\ngo 1.24\n")
	writeTestFile(t, dir, "fake/style/style.go", `package style
type Attr struct{}
func Of(attrs ...Attr) Attr { return Attr{} }
func Padding(_ float32) Attr { return Attr{} }
func Opacity(_ float32) Attr { return Attr{} }
type Dir int
const Horizontal Dir = 1
func Direction(_ Dir) Attr { return Attr{} }
`)
	writeTestFile(t, dir, "fake/ui/ui.go", `package ui
type Signal[T any] struct{ v T }
func (s *Signal[T]) Set(v T) { s.v = v }
func (s *Signal[T]) Get() T { return s.v }
type ScrollState struct{}
type Elem struct{}
func (e Elem) BaseStyle(_ ...any) Elem { return e }
func (e Elem) Children(fn func()) Elem { return e }
func (e Elem) Label(_ string) Elem { return e }
func (e Elem) OnClick(fn func()) Elem { return e }
func (e Elem) OnHover(fn func(bool)) Elem { return e }
func (e Elem) TrackScroll(_ *ScrollState) Elem { return e }
type ListElem struct{ Element Elem }
func List(_ []string) ListElem { return ListElem{} }
type MenuParts struct { Trigger Elem }
func Row() Elem { return Elem{} }
func MenuBase(_ *Signal[bool]) *MenuParts { return &MenuParts{} }
func Dynamic(fn func()) {}
func Show(cond func() bool, then func(), els ...func()) {}
func TextInput(_ *Signal[string]) Elem { return Elem{} }
func ScrollView() Elem { return Elem{} }
`)
	writeTestFile(t, dir, "gui/design/design.go", `package design
import (
	"example.com/mygoi/fake/style"
	myui "example.com/mygoi/fake/ui"
)
var pkgBundle = style.Of(style.Padding(4), style.Opacity(1))
func ScrollContainer(body func()) myui.ElementAlias { return myui.ScrollView().Children(body) }
func PersistentScroll(body func()) { myui.Dynamic(body) }
func BadDesignDynamic() {
	myui.Dynamic(func() { _ = pkgBundle })
}
`)
	// Fix type alias in design.go cleanly.
	writeTestFile(t, dir, "gui/design/design.go", `package design
import (
	"example.com/mygoi/fake/style"
	myui "example.com/mygoi/fake/ui"
)
var pkgBundle = style.Of(style.Padding(4), style.Opacity(1))
type PaperMenu struct { Trigger myui.Elem }
func Menu(open *myui.Signal[bool]) *PaperMenu { return &PaperMenu{Trigger: myui.MenuBase(open).Trigger} }
func ScrollContainer(body func()) myui.Elem { return myui.ScrollView().Children(body) }
func TextField(q *myui.Signal[string]) myui.Elem { return myui.TextInput(q) }
func PersistentScroll(body func()) { myui.Dynamic(body) }
func BadDesignDynamic() {
	myui.Dynamic(func() { _ = pkgBundle })
}
`)
	// Bad page triggering no-textinput-in-dynamic, no-scroll-in-dynamic, no-local-const-style-of, no-hover-signal-write, and no-retired-ui-path.
	// Plus clean Show/pkgBundle/variadic style.Of usages that must NOT trigger.
	writeTestFile(t, dir, "gui/pages/demo/demo.go", `package demo
// Stale comment referencing kit/ui/components and gui/components/biz.
import (
	"example.com/mygoi/fake/style"
	myui "example.com/mygoi/fake/ui"
	"example.com/mygoi/gui/design"
)
var okBundle = style.Of(style.Padding(8))
var okRowBundle = style.Of(style.Direction(style.Horizontal), style.Padding(4))
var badRowBundle = style.Of(style.Padding(4))
func Render(q *myui.Signal[string], hovered *myui.Signal[bool], open func() bool) {
	_ = okBundle
	// Bad: local const style.Of
	_ = style.Of(style.Opacity(1))
	// Clean: variadic runtime attrs spread
	attrs := []style.Attr{style.Padding(4)}
	_ = style.Of(attrs...)
	// Bad: TextInput + ScrollView inside Dynamic
	myui.Dynamic(func() {
		myui.TextInput(q)
		design.ScrollContainer(func() {})
	})
	// Clean: ScrollView/List inside Dynamic WITH persistent TrackScroll
	st := &myui.ScrollState{}
	renderTracked := func() {
		design.ScrollContainer(func() {}).TrackScroll(st)
		lv := myui.List(nil)
		lv.Element.TrackScroll(st)
	}
	myui.Dynamic(renderTracked)
	// Clean: TextField + ScrollView inside Show
	myui.Show(open, func() {
		design.TextField(q)
		myui.ScrollView()
	})
	// Bad: OnHover writing signal
	var el myui.Elem
	el.OnHover(func(h bool) {
		hovered.Set(h)
	})
	// Bad: design.Menu mounted outside Row().Children, Trigger configured inside
	badMenu := design.Menu(hovered)
	myui.Row().Children(func() {
		badMenu.Trigger.Label("bad")
	})
	// Clean: design.Menu mounted inside Row().Children in the same closure as Trigger
	var okMenu *design.PaperMenu
	myui.Row().Children(func() {
		okMenu = design.Menu(hovered)
		okMenu.Trigger.Label("ok")
	})
	// Bad: myui.Row().BaseStyle without style.Direction(style.Horizontal)
	myui.Row().Label("bad-row").BaseStyle(badRowBundle)
	// Clean: myui.Row().BaseStyle with style.Direction(style.Horizontal)
	myui.Row().Label("ok-row").BaseStyle(okRowBundle)
	_ = okMenu
}
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/mygoi"
	report, err := RunGuard(dir, []string{"./gui/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard failed: %v", err)
	}

	wantRules := []string{
		"no-dynamic-in-design",
		"no-textinput-in-dynamic",
		"no-scroll-in-dynamic",
		"no-local-const-style-of",
		"no-hover-signal-write",
		"no-menu-trigger-scope-mismatch",
		"row-base-style-direction",
		"no-raw-myui-control",
		"no-retired-ui-path",
	}
	for _, r := range wantRules {
		if !hasRule(report.Violations, r) {
			t.Errorf("expected violation for rule %q; got: %+v", r, report.Violations)
		}
	}
	if len(report.Violations) != len(wantRules) {
		t.Errorf("expected exactly %d violations (zero false positives on PersistentScroll/Show/okBundle/variadic), got %d: %+v",
			len(wantRules), len(report.Violations), report.Violations)
	}
}
