package mobile_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/gui/shell/mobile"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func respond(t *testing.T, r request, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	r.reply <- outcome{value: bridge.CallReply{Payload: raw}}
}

func TestMobileReviewShortcutAndBoardReturn(t *testing.T) {
	issue := protocol.NewIssue("r42", 42, "Review layout", 1700000000000)
	issue.Status = protocol.IssueStatusInReview
	h := newHarness(t, protocol.SliceBundle{Seq: 1, Board: protocol.BoardSlice{Seq: 1, Issues: []protocol.Issue{issue}}})
	h.click(t, locales.MobileTabBoard())
	h.click(t, locales.MobileViewReview("1"))
	h.Advance(time.Second)
	h.click(t, issue.Title)
	if h.s.SelectedIssueID.Peek() != issue.Id {
		t.Fatal(h.Texts())
	}
	h.click(t, locales.MobileReturnTo(locales.MobileTabBoard()))
	if h.s.ActiveTab.Peek() != shell.TabBoard || h.s.IssueDetailOpen.Peek() || !h.HasText(issue.Title) {
		t.Fatal(h.Texts())
	}
	h.clean(t)
}

func TestMobileNoShortcutOnEmptyBoard(t *testing.T) {
	h := newHarness(t, protocol.SliceBundle{Seq: 1, Board: protocol.BoardSlice{Seq: 1}})
	h.click(t, locales.MobileTabBoard())
	if h.HasText(locales.MobileViewReview("0")) {
		t.Fatal("empty lane offered review")
	}
	h.clean(t)
}

func TestMobileChannelPromptFollowsPicker(t *testing.T) {
	a, b := "Release", "Design"
	item := protocol.InboxItem{Id: "mention", Kind: protocol.InboxKindMention, Who: "Kai", Words: protocol.InboxWords{Title: "Question"}, Target: protocol.NewInboxTargetChat("a")}
	h := newHarness(t, protocol.SliceBundle{Seq: 1, Inbox: protocol.InboxSlice{Seq: 1, Items: []protocol.InboxItem{item}}, Collab: protocol.CollabSlice{Seq: 1, Chat: &protocol.Chat{Channels: []protocol.Channel{{Id: "a", Name: &a}, {Id: "b", Name: &b}}}}})
	h.click(t, locales.ChannelsReply())
	respond(t, h.next(t, protocol.EndpointChannelMessageList), []protocol.ChatMessage{})
	h.wait(t, locales.MobilePostTo("#Release"))
	h.click(t, locales.MobileChannelsHeader()+" · "+a)
	h.Advance(time.Second)
	h.click(t, b)
	h.Advance(time.Second)
	respond(t, h.next(t, protocol.EndpointChannelMessageList), []protocol.ChatMessage{})
	h.wait(t, locales.MobilePostTo("#Design"))
	if h.HasText(locales.MobilePostTo("#Release")) {
		t.Fatal(h.Texts())
	}
	h.clean(t)
}

func TestMobileNoteSummaryIssueAndReadingPosition(t *testing.T) {
	issue := protocol.NewIssue("r42", 42, "Review layout", 1700000000000)
	h := newHarness(t, protocol.SliceBundle{Seq: 1, Board: protocol.BoardSlice{Seq: 1, Issues: []protocol.Issue{issue}}})
	h.click(t, locales.MobileTabNotes())
	var notes []protocol.Note
	for i, excerpt := range []string{"Review icons", "Review navigation"} {
		notes = append(notes, protocol.Note{ID: fmt.Sprintf("n%d", i), Title: "Checklist", NoteType: protocol.NoteTypeDoc, Updated: 1700000000000 + int64(i)*86400000, Preview: &protocol.NotePreview{Tag: protocol.NotePreviewTagDoc, Doc: &protocol.NotePreviewDoc{Excerpt: excerpt}}})
	}
	respond(t, h.next(t, protocol.EndpointNoteList), notes)
	label := func(n protocol.Note) string {
		return locales.MobileNoteUpdated(time.UnixMilli(n.Updated).Local().Format("2006-01-02 15:04")) + " · " + n.Preview.Doc.Excerpt
	}
	h.wait(t, label(notes[1]))
	if !h.HasText(label(notes[0])) {
		t.Fatal(h.Texts())
	}
	h.click(t, label(notes[1]))
	content := protocol.NoteContent{Content: strings.Repeat("Reading list\n\n", 50) + "See #42 or #77."}
	file := h.next(t, protocol.EndpointNoteFileGet)
	if !strings.Contains(string(file.body), "n1") {
		t.Fatal(string(file.body))
	}
	respond(t, file, protocol.NoteFileContent{})
	respond(t, h.next(t, protocol.EndpointNoteContentGet), content)
	h.wait(t, "#42")
	scroll := h.s.ScrollState("mobile:notes:detail:n1")
	scroll.ScrollTo(0, scroll.MaxY())
	h.Frame()
	before := scroll.Y()
	if before <= 0 {
		t.Fatal("long note was not scrollable")
	}
	h.click(t, "#77")
	if !h.HasText(locales.MobileTargetUnavailable()) || h.s.ActiveTab.Peek() != shell.TabNotes {
		t.Fatal(h.Texts())
	}
	scroll.ScrollTo(0, scroll.MaxY())
	h.Frame()
	h.click(t, "#42")
	if h.s.SelectedIssueID.Peek() != issue.Id || h.s.ActiveTab.Peek() != shell.TabBoard {
		t.Fatal(h.Texts())
	}
	h.click(t, locales.MobileReturnTo(locales.MobileTabNotes()))
	for range 3 {
		select {
		case r := <-h.calls:
			switch r.op {
			case protocol.EndpointNoteList.Op():
				respond(t, r, notes)
			case protocol.EndpointNoteFileGet.Op():
				respond(t, r, protocol.NoteFileContent{})
			case protocol.EndpointNoteContentGet.Op():
				respond(t, r, content)
			default:
				t.Fatal(r.op)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("missing reader reload")
		}
	}
	h.wait(t, "#42")
	h.Frame()
	if scroll.Y() != before {
		t.Fatalf("reading position moved: %v -> %v", before, scroll.Y())
	}
	h.clean(t)
}

func TestMobileFarmStatusAndTime(t *testing.T) {
	h := newHarness(t, protocol.SliceBundle{Seq: 1, Farm: protocol.FarmFrame{Seq: 1, View: protocol.FarmView{Level: protocol.FarmLevel{Level: 3}, Plots: map[string]protocol.PlotView{"r42": {Number: 42, Title: "Review layout", Stage: protocol.IssueStageKindReviewing}}}, Progress: &protocol.Progress{Coins: 90}}})
	h.click(t, locales.MobileTabFarm())
	if !h.HasText(locales.MobileFarmLevel("3")+" · 90 "+locales.FarmCoins()) || !h.HasText(locales.MobileFarmNoon()) {
		t.Fatal(h.Texts())
	}
	if _, ok := h.AccessNamed(locales.MobileFarmChangeTime()); !ok {
		t.Fatal("missing time switch label")
	}
	h.click(t, locales.MobileFarmChangeTime())
	if !h.HasText(locales.MobileFarmDusk()) {
		t.Fatal(h.Texts())
	}
	h.click(t, locales.MobileFarmPlotCount("1"))
	h.Advance(time.Second)
	if !h.HasText("#42 · "+locales.SharedStatusInReview()) || !h.HasText("Review layout") {
		t.Fatal(h.Texts())
	}
	h.clean(t)
}

func TestMobileShopDisablesUnaffordableAndRefreshesAfterReject(t *testing.T) {
	h := newHarness(t, protocol.SliceBundle{Seq: 1})
	h.click(t, locales.MobileTabFarm())
	h.click(t, locales.FarmShop())
	h.Advance(time.Second)
	view := protocol.FarmShopView{Coins: 90, Items: []protocol.ShopItem{{Id: "gate", Kind: protocol.ShopItemKindDecoration, Title: "Gate", Price: 120}, {Id: "lamp", Kind: protocol.ShopItemKindDecoration, Title: "Lamp", Price: 60}}}
	respond(t, h.next(t, protocol.EndpointGameShopList), view)
	lack := locales.MobileFarmMissingCoins("30")
	h.wait(t, lack)
	if a, ok := h.AccessNamed(lack); !ok || !a.Disabled {
		t.Fatal(h.Texts())
	}
	h.click(t, lack)
	h.click(t, locales.MobileBuyAction()+" · 60")
	buy := h.next(t, protocol.EndpointGameShopBuy)
	if !strings.Contains(string(buy.body), "lamp") {
		t.Fatalf("unexpected purchase %s", buy.body)
	}
	buy.reply <- outcome{err: errors.New("insufficient coins")}
	view.Coins = 45
	respond(t, h.next(t, protocol.EndpointGameShopList), view)
	h.wait(t, locales.MobileFarmMissingCoins("15"))
	if a, ok := h.AccessNamed(locales.MobileFarmMissingCoins("75")); !ok || !a.Disabled {
		t.Fatal(h.Texts())
	}
	h.clean(t)
}
