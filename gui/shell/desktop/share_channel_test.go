package shell

import (
	"context"
	"slices"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func TestShareToChannelRequiresExplicitCurrentRecipient(t *testing.T) {
	a, b := "Design", "Release"
	archive := int64(1)
	channels := []protocol.Channel{{Id: "a", Type: protocol.ChannelTypeChannel, Name: &a}, {Id: "b", Type: protocol.ChannelTypeChannel, Name: &b}, {Id: "dm", Type: protocol.ChannelTypeDirect}, {Id: "old", Type: protocol.ChannelTypeChannel, Archived: &archive}}
	var sent, keys []string
	var done func(error)
	tt := myui.NewTester(func() {
		open := ShareToChannel(design.LightPalette, "Review", func() []protocol.Channel { return channels }, func(req protocol.SayRequest, cb func(error)) {
			if req.SendKey == nil || *req.SendKey == "" {
				t.Fatal("missing send key")
			}
			keys = append(keys, *req.SendKey)
			sent = append(sent, req.Id+"/"+req.Text)
			done = cb
		})
		myui.Button("Share").OnClick(func() { open("draft") })
	}, 750, 600)
	defer tt.Close()
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s %v: %v", label, err, tt.Texts())
		}
		tt.Advance(350 * time.Millisecond)
		tt.Frame()
	}
	choose := func() {
		t.Helper()
		click(locales.ShareChooseChannel())
		if slices.Contains(tt.Texts(), "#dm") || slices.Contains(tt.Texts(), "#old") {
			t.Fatal("private thread or archived channel offered")
		}
		click("#Release")
	}
	click("Share")
	if !slices.Contains(tt.Texts(), "draft") {
		t.Fatalf("missing preview: %v", tt.Texts())
	}
	choose()
	click(locales.CommonCancel())
	slices.Reverse(channels)
	click("Share")
	if info, ok := tt.AccessNamed(locales.MobileSendAction()); !ok || !info.Disabled || len(sent) != 0 {
		t.Fatalf("implicit send or selection: %v %v", sent, tt.Texts())
	}
	choose()
	slices.Reverse(channels)
	click(locales.ShareSendTo(b))
	click(locales.ShareSendTo(b))
	if !slices.Equal(sent, []string{"b/draft"}) {
		t.Fatal(sent)
	}
	done(context.DeadlineExceeded)
	tt.Frame()
	if !slices.Contains(tt.Texts(), locales.ShareSendFailed()) || !slices.Contains(tt.Texts(), "draft") {
		t.Fatal(tt.Texts())
	}
	click(locales.ShareSendTo(b))
	if len(keys) != 2 || keys[1] != keys[0] {
		t.Fatal("retry must preserve the original send key")
	}
	done(context.DeadlineExceeded)
	tt.Frame()
	click(locales.ShareChooseChannel())
	click("#Design")
	if tt.HasText(locales.ShareSendFailed()) {
		t.Fatal("previous failure leaked across recipients")
	}
	click(locales.ShareSendTo(a))
	if len(keys) != 3 || keys[2] == keys[1] {
		t.Fatal("different recipient reused the send key")
	}
	done(context.DeadlineExceeded)
	tt.Frame()
	choose()
	channels = channels[:1]
	click(locales.ShareSendTo(b))
	if !slices.Contains(tt.Texts(), locales.ShareChannelChanged()) || len(sent) != 3 {
		t.Fatal(sent, tt.Texts())
	}
	click(locales.ShareChooseChannel())
	click("#Design")
	click(locales.ShareSendTo(a))
	done(nil)
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	if !slices.Equal(sent, []string{"b/draft", "b/draft", "a/draft", "a/draft"}) || slices.Contains(tt.Texts(), "draft") {
		t.Fatal(sent, tt.Texts())
	}
	if keys[3] == keys[2] {
		t.Fatal("reselecting after a recipient change reused the send key")
	}
	click("Share")
	click(locales.ShareChooseChannel())
	click("#Design")
	click(locales.ShareSendTo(a))
	if len(keys) != 5 || keys[4] == keys[3] {
		t.Fatal("new preview of the same content must generate a fresh send key")
	}
	done(nil)
	tt.Frame()
	if u, st := tt.Untracked(), tt.StaticEffects(); len(u)+len(st) != 0 {
		t.Errorf("untracked %v static %v", u, st)
	}
}
