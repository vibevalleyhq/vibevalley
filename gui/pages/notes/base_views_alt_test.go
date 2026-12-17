package notes

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func baseViewRect(t *testing.T, tt *myui.Tester, label string) myui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("missing %q", label)
	}
	return r
}

func TestBaseBoardKeepsHeadersAndScrollsCards(t *testing.T) {
	opts := []protocol.BaseSelectOption{{Value: "Todo"}, {Value: "Doing"}, {Value: "Done"}}
	cols := []protocol.BaseColumn{
		{ID: "name", Kind: protocol.BaseColumnKindText},
		{ID: "status", Kind: protocol.BaseColumnKindSelect, Options: &opts},
	}
	rows := make([]protocol.BaseRow, 30)
	for i := range rows {
		rows[i] = protocol.BaseRow{ID: fmt.Sprintf("item-%d", i), Cells: map[string]protocol.BaseCellValue{
			"status": {Tag: protocol.BaseCellValueTagText, Text: "Todo"},
		}}
	}
	p := design.PaperPalette(false)
	tt := myui.NewTester(func() {
		myui.Column().Style(style.Height(style.Fill), style.Width(style.Fill)).Children(func() {
			myui.Box().Label("toolbar").Style(style.Height(48), style.NoShrink(true))
			renderBaseBoardView(p, nil, nil, "test", cols, rows)
		})
	}, 540, 320)
	defer tt.Close()
	tt.Frame()
	toolbar := baseViewRect(t, tt, "toolbar")
	todo := baseViewRect(t, tt, "待办")
	doing := baseViewRect(t, tt, "进行中")
	if todo.Y < toolbar.Y+toolbar.H || todo.Y != doing.Y || todo.Y > toolbar.Y+toolbar.H+24 {
		t.Fatalf("headers must line up below toolbar: toolbar=%v todo=%v doing=%v", toolbar, todo, doing)
	}
	first := baseViewRect(t, tt, "base-board-card-item-0")
	if first.Y < todo.Y+todo.H {
		t.Fatalf("first card overlaps header: %v %v", first, todo)
	}
	tt.Scroll(first.Center(), 0, 4000)
	last := baseViewRect(t, tt, "base-board-card-item-29")
	if last.Y < todo.Y+todo.H || last.Y+last.H > 320 || baseViewRect(t, tt, "待办") != todo {
		t.Fatalf("cannot reveal last card below fixed header: %v %v", todo, last)
	}
	tt.Scroll(last.Center(), 900, 0)
	done := baseViewRect(t, tt, "base-board-col-done")
	if done.X < 0 || done.X+done.W > 540 || done.W < 200 {
		t.Fatalf("final column not reachable at full width: %v", done)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("unexpected bindings: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestBaseGalleryKeepsFieldNamesHorizontal(t *testing.T) {
	cols := []protocol.BaseColumn{
		{ID: "title", Kind: protocol.BaseColumnKindText},
		{ID: "criteria", Name: "验收条件", Kind: protocol.BaseColumnKindText},
	}
	description := strings.Repeat("长文本需要换行。", 5)
	rows := []protocol.BaseRow{
		{ID: "row", Cells: map[string]protocol.BaseCellValue{
			"criteria": {Tag: protocol.BaseCellValueTagText, Text: description},
		}},
		{ID: "short"},
	}
	tt := myui.NewTester(func() { renderBaseGalleryView(design.PaperPalette(false), nil, nil, "gallery", cols, rows) }, 620, 400)
	defer tt.Close()
	tt.Frame()
	label := baseViewRect(t, tt, "验收条件")
	value := baseViewRect(t, tt, description)
	card := baseViewRect(t, tt, "base-gallery-card-row")
	if short := baseViewRect(t, tt, "base-gallery-card-short"); short.Y != card.Y || short.X < card.X+card.W {
		t.Fatalf("adjacent gallery cards should align at the top: long=%v short=%v", card, short)
	}
	if label.H > 20 || label.W < 40 || label.X+label.W > value.X || value.H <= label.H || value.X+value.W > card.X+card.W {
		t.Fatalf("field name should stay readable beside wrapped value: name=%v value=%v card=%v", label, value, card)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("unexpected bindings: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}
