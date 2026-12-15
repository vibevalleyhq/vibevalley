package mobile_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/mobile"
	"vibevalley.dev/vibevalley/gui/shell/mobile"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Responses are released by the test in an explicit order, even for canceled reads.
type request struct {
	op    string
	body  json.RawMessage
	reply chan outcome
}
type outcome struct {
	value bridge.CallReply
	err   error
}
type transport struct {
	bundle protocol.SliceBundle
	calls  chan request
	done   chan struct{}
}

func (tr *transport) SnapshotBundle() protocol.SliceBundle { return tr.bundle }
func (tr *transport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}
func (tr *transport) Call(_ context.Context, op string, body json.RawMessage) (bridge.CallReply, error) {
	r := request{op, body, make(chan outcome, 1)}
	tr.calls <- r
	select {
	case res := <-r.reply:
		return res.value, res.err
	case <-tr.done:
		return bridge.CallReply{}, context.Canceled
	}
}

type harness struct {
	*myui.Tester
	s     *shell.Shell
	calls chan request
	ui    chan func()
}

func newHarness(t *testing.T, b protocol.SliceBundle) *harness {
	t.Helper()
	tr := &transport{b, make(chan request, 30), make(chan struct{})}
	app := mobile.NewApp(shell.Options{ConfigDir: t.TempDir()})
	t.Cleanup(app.Close)
	t.Cleanup(func() { close(tr.done) })
	s := app.Shell
	if err := s.Store.Bridge.AttachEmbedded(tr); err != nil {
		t.Fatal(err)
	}
	s.Store.SyncSignalsFromBridge(protocol.SliceMaskAll)
	q := make(chan func(), 32)
	s.Store.SetPostUI(func(fn func()) { q <- fn })
	tt := myui.NewTester(s.View, 390, 844)
	t.Cleanup(tt.Close)
	tt.Frame()
	return &harness{tt, s, tr.calls, q}
}
func (h *harness) click(t *testing.T, label string) {
	t.Helper()
	if err := h.Click(label); err != nil {
		t.Fatalf("click %q: %v, texts %v", label, err, h.Texts())
	}
	h.Frame()
}
func (h *harness) next(t *testing.T, ep protocol.EndpointId) request {
	t.Helper()
	select {
	case r := <-h.calls:
		if r.op != ep.Op() {
			t.Fatalf("got %s want %s", r.op, ep.Op())
		}
		return r
	case <-time.After(2 * time.Second):
		t.Fatalf("missing %s", ep.Op())
	}
	return request{}
}
func (h *harness) wait(t *testing.T, find string) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		h.Frame()
		if _, ok := h.Find(find); ok {
			return
		}
		select {
		case fn := <-h.ui:
			fn()
		case <-deadline:
			t.Fatalf("missing %q, mounted %v", find, h.Texts())
		case <-time.After(time.Millisecond):
		}
	}
}
func (h *harness) clean(t *testing.T) {
	t.Helper()
	if len(h.calls) != 0 {
		t.Fatalf("unexpected call %s", (<-h.calls).op)
	}
	if len(h.Untracked()) > 0 || len(h.StaticEffects()) > 0 {
		t.Fatalf("untracked %v static %v", h.Untracked(), h.StaticEffects())
	}
}

func TestInboxGestureOpensOnlyAndReviewRetainsFindings(t *testing.T) {
	iss := protocol.NewIssue("r1", 8, "Shipping report", 1700000000000)
	iss.Status = protocol.IssueStatusInReview
	iss.Stage = protocol.IssueStage{State: protocol.IssueStageKindReviewing, Acts: []protocol.IssueAction{
		protocol.IssueActionMove(protocol.IssueActComplete, protocol.IssueStatusDone, protocol.ActWordsNone),
		protocol.IssueActionMove(protocol.IssueActReject, protocol.IssueStatusTodo, protocol.ActWordsRequired),
	}}
	item := protocol.InboxItem{Id: "review", Kind: protocol.InboxKindReview, Text: "Please review", Target: protocol.NewInboxTargetIssue(iss.Id)}
	h := newHarness(t, protocol.SliceBundle{Seq: 1, Board: protocol.BoardSlice{Seq: 1, Issues: []protocol.Issue{iss}}, Inbox: protocol.InboxSlice{Seq: 1, Items: []protocol.InboxItem{item}}})
	rect, ok := h.Find("Please review")
	if !ok {
		t.Fatalf("not mounted %v", h.Texts())
	}
	y := rect.Y + rect.H/2
	h.FingerDown(myui.Point{X: 332, Y: y})
	h.FingerMove(myui.Point{X: 295, Y: y})
	h.FingerMove(myui.Point{X: 190, Y: y})
	h.FingerUp(myui.Point{X: 190, Y: y})
	h.Advance(time.Second)
	tap := myui.Point{X: 339, Y: y}
	h.FingerDown(tap)
	h.FingerUp(tap)
	h.Advance(time.Second)
	if !h.s.IssueDetailOpen.Peek() {
		t.Fatalf("swipe action did not open detail %v", h.Texts())
	}
	h.clean(t)
	label := bizboard.ActLabel(iss.Stage, protocol.IssueActReject)
	h.click(t, label)
	h.click(t, locales.BoardReviewComment())
	h.Type("missing results")
	h.Frame()
	h.click(t, label)
	r := h.next(t, protocol.EndpointIssueReview)
	var req protocol.IssueReviewInput
	if err := json.Unmarshal(r.body, &req); err != nil || req.Id != iss.Id || req.Pass || req.Findings == nil || len(*req.Findings) != 1 || (*req.Findings)[0] != "missing results" {
		t.Fatalf("bad review %s", r.body)
	}
	r.reply <- outcome{err: errors.New("denied")}
	h.wait(t, locales.BoardReviewFailed())
	h.click(t, label)
	retry := h.next(t, protocol.EndpointIssueReview)
	if string(r.body) != string(retry.body) {
		t.Fatal("feedback did not survive failure")
	}
	retry.reply <- outcome{err: context.DeadlineExceeded}
	h.wait(t, locales.BoardResultUnknown())
	h.click(t, locales.MobileReturnTo(locales.MobileTabInbox()))
	if h.s.ActiveTab.Peek() != shell.TabInbox || h.s.IssueDetailOpen.Peek() {
		t.Fatal("back did not restore inbox")
	}
	h.clean(t)
}

func TestOrdinaryInboxItemCannotWriteOrRedirect(t *testing.T) {
	for _, kind := range []protocol.InboxKind{protocol.InboxKindMention, protocol.InboxKindFix} {
		t.Run(string(kind), func(t *testing.T) {
			item := protocol.InboxItem{Id: "missing", Kind: kind, Text: "Gone", Target: protocol.NewInboxTargetIssue("gone")}
			h := newHarness(t, protocol.SliceBundle{Seq: 1, Inbox: protocol.InboxSlice{Seq: 1, Items: []protocol.InboxItem{item}}})
			h.click(t, locales.MobileView())
			if h.s.ActiveTab.Peek() != shell.TabInbox || !h.HasText(locales.MobileTargetUnavailable()) {
				t.Fatalf("target failure lost %v", h.Texts())
			}
			h.clean(t)
		})
	}
}

func TestLateChannelReadAndSendStayWithTheirComposer(t *testing.T) {
	h := newHarness(t, protocol.SliceBundle{Seq: 1, Collab: protocol.CollabSlice{Seq: 1, Chat: &protocol.Chat{Channels: []protocol.Channel{{Id: "A"}, {Id: "B"}}}}})
	h.s.OpenChannel("A")
	h.Frame()
	a := h.next(t, protocol.EndpointChannelMessageList)
	h.click(t, locales.MobilePostTo("#A"))
	h.Type("draft A")
	h.Frame()
	h.click(t, locales.MobileSendAction())
	sendA := h.next(t, protocol.EndpointChannelMessageSend)
	h.s.OpenChannel("B")
	h.Frame()
	b := h.next(t, protocol.EndpointChannelMessageList)
	b.reply <- outcome{value: bridge.CallReply{Payload: json.RawMessage(`[{"id":"b1","channel":"B","name":"Bob","text":"from B","attachments":[{"name":"B.txt"}]}]`)}}
	h.wait(t, "B.txt")
	h.click(t, locales.MobilePostTo("#B"))
	h.Type("draft B")
	h.Frame()
	a.reply <- outcome{value: bridge.CallReply{Payload: json.RawMessage(`[{"id":"a1","channel":"A","name":"Alice","text":"from A","attachments":[{"name":"A.txt"}]}]`)}}
	sendA.reply <- outcome{err: errors.New("denied")}
	select {
	case fn := <-h.ui:
		fn()
	case <-time.After(time.Second):
		t.Fatal("missing send callback")
	}
	h.Frame()
	if h.HasText("A.txt") || !h.HasText("B.txt") || h.HasText(locales.MobileMessageFailed()) {
		t.Fatalf("stale A result in B %v", h.Texts())
	}
	h.click(t, locales.MobileSendAction())
	sendB := h.next(t, protocol.EndpointChannelMessageSend)
	sendB.reply <- outcome{}
	h.s.OpenChannel("A")
	h.Frame()
	reloadA := h.next(t, protocol.EndpointChannelMessageList)
	reloadA.reply <- outcome{value: bridge.CallReply{Payload: json.RawMessage("[]")}}
	h.wait(t, locales.MobileMessageFailed())
	h.click(t, locales.MobileSendAction())
	retryA := h.next(t, protocol.EndpointChannelMessageSend)
	var sa, sb, ra protocol.SayRequest
	for r, target := range map[*request]*protocol.SayRequest{&sendA: &sa, &sendB: &sb, &retryA: &ra} {
		if err := json.Unmarshal(r.body, target); err != nil {
			t.Fatal(err)
		}
	}
	if sa.Id != "A" || sb.Id != "B" || ra.Id != "A" || sa.Text != "draft A" || sb.Text != "draft B" || ra.Text != sa.Text || sa.SendKey == nil || ra.SendKey == nil || *sa.SendKey != *ra.SendKey {
		t.Fatalf("crossed composers %s %s %s", sendA.body, sendB.body, retryA.body)
	}
	retryA.reply <- outcome{err: context.DeadlineExceeded}
	h.wait(t, locales.MobileCheckStatus())
	h.click(t, locales.MobileCheckStatus())
	check := h.next(t, protocol.EndpointChannelMessageList)
	check.reply <- outcome{value: bridge.CallReply{Payload: json.RawMessage(fmt.Sprintf(`[{"id":"a1","channel":"A","sendKey":%q}]`, *sa.SendKey))}}
	h.wait(t, locales.MobileMessageSent())
	confirmed := h.next(t, protocol.EndpointChannelMessageList)
	confirmed.reply <- outcome{value: bridge.CallReply{Payload: json.RawMessage("[]")}}
	h.clean(t)
}
