package mobile_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/mobile"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/client/vdp"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestMobileAppPairsOverHTTPAndRendersAllTabsCleanly(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case path == "remote.pair.exchange" || path == "remote/pair/exchange":
			res := protocol.RemotePairExchangeResult{
				Device: protocol.RemoteDeviceSummary{
					Id:       "dev_iphone_duo",
					Name:     "iPhone Duo",
					Platform: protocol.RemotePlatformIos,
					Scope:    protocol.ScopeRemoteClient,
				},
				Token:      "vv_dev_test_token_123",
				ServerName: "Studio-Mac",
				Version:    "0.9.0",
			}
			raw, _ := json.Marshal(res)
			_, _ = fmt.Fprintf(w, `{"seq":1,"data":%s}`, string(raw))

		case path == "remote.whoami" || path == "remote/whoami":
			res := protocol.RemoteWhoami{
				Caller:     "remote",
				ServerName: "Studio-Mac",
				Version:    "0.9.0",
				Channel:    "release",
			}
			raw, _ := json.Marshal(res)
			_, _ = fmt.Fprintf(w, `{"seq":1,"data":%s}`, string(raw))

		case path == "note.list" || path == "note/list":
			notes := []protocol.Note{
				{ID: "note_1", Title: "Mobile Architecture", NoteType: protocol.NoteTypeDoc, Version: 1},
			}
			raw, _ := json.Marshal(notes)
			_, _ = fmt.Fprintf(w, `{"seq":2,"data":%s}`, string(raw))

		case path == "channel.message.list" || path == "channel/message/list":
			msgs := []protocol.ChatMessage{
				{
					Id:      "m_1",
					Channel: "general",
					From:    "orchestrator",
					Name:    "Vivian",
					Text:    "Hello from **VibeValley** workstation!",
				},
			}
			raw, _ := json.Marshal(msgs)
			_, _ = fmt.Fprintf(w, `{"seq":2,"data":%s}`, string(raw))

		case path == "events":
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-r.Context().Done()
			return

		case strings.HasPrefix(path, "slice/"):
			name := strings.TrimPrefix(path, "slice/")
			switch protocol.SliceKind(name) {
			case protocol.SliceKindBoard:
				b := protocol.BoardSlice{
					Seq: 3,
					Issues: []protocol.Issue{
						protocol.NewIssue("iss_1", 42, "Ship iOS Simulator Companion", 1_700_000_000_000),
					},
				}
				if err := json.NewEncoder(w).Encode(b); err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
				}
			case protocol.SliceKindInbox:
				in := protocol.InboxSlice{
					Seq:  2,
					Call: protocol.CallStateIdle,
					Items: []protocol.InboxItem{
						{
							Id:     "in_1",
							Kind:   protocol.InboxKindReview,
							From:   protocol.NewInboxFromBot(protocol.InboxFromBot{Id: "bot-1", Name: "Bot"}),
							Who:    "Architect",
							Text:   "Review PR #42",
							Target: protocol.NewInboxTargetIssue("iss_1"),
							Words:  protocol.InboxWords{Title: "Ready for review on iPhone Duo"},
						},
					},
				}
				if err := json.NewEncoder(w).Encode(in); err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
				}
			case protocol.SliceKindCollab:
				chName := "general"
				c := protocol.CollabSlice{
					Seq: 2,
					Chat: &protocol.Chat{
						Channels: []protocol.Channel{{
							Id:     "general",
							Name:   &chName,
							Type:   protocol.ChannelTypeChannel,
							Notify: protocol.NotifyAll,
						}},
					},
				}
				if err := json.NewEncoder(w).Encode(c); err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
				}
			case protocol.SliceKindSessions, protocol.SliceKindOps, protocol.SliceKindFarm:
				_, _ = w.Write([]byte(`{"seq":1}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		default:
			_, _ = w.Write([]byte(`{"seq":4,"data":{}}`))
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	cfgDir := t.TempDir()
	uiQueue := make(chan func(), 128)
	app := mobile.NewApp(mobile.Options{
		PostUI:    func(fn func()) { uiQueue <- fn },
		ConfigDir: cfgDir,
	})
	defer app.Close()

	tt := myui.NewTester(app.View, 402, 874)
	defer tt.Close()
	tt.Frame()

	// Trigger deep-link pairing (`vibevalley://pair?url=...&code=AB23CD`).
	pairLink := fmt.Sprintf("vibevalley://pair?url=%s&code=AB23CD", srv.URL)
	app.HandleOpenURL(pairLink)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		st, _ := app.Store.Bridge.Status()
		for len(uiQueue) > 0 {
			(<-uiQueue)()
		}
		if st == bridge.ConnReady && !app.PairingBusy.Peek() {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if st, errMsg := app.Store.Bridge.Status(); st != bridge.ConnReady {
		t.Fatalf("expected mobile bridge ConnReady after pairing, got %s (%s)", st, errMsg)
	}

	// Render every mobile tab (Inbox, Chat, Board, Notes, Farm) through MyGo UI tester.
	for _, route := range []string{"/inbox", "/chat", "/board", "/notes", "/farm"} {
		app.Navigate(route)
		tt.Frame()
	}

	// Verify VDP gate works identically against mobile App.
	gate := vdp.NewGate(app, cfgDir)
	rep := gate.Dispatch(context.Background(), vdp.CommandRequest{
		ID:     "1",
		Method: "Shell.getState",
	})
	if !rep.OK {
		t.Fatalf("mobile VDP Shell.getState failed: %s", rep.Error)
	}
	if !strings.Contains(string(rep.Result), `"/farm"`) {
		t.Fatalf("expected VDP route /farm, got %s", string(rep.Result))
	}

	if untracked := tt.Untracked(); len(untracked) != 0 {
		t.Fatalf("unexpected untracked signal reads in mobile views: %v", untracked)
	}
	if staticEff := tt.StaticEffects(); len(staticEff) != 0 {
		t.Fatalf("unexpected static effects in mobile views: %v", staticEff)
	}
}

func TestMobileRouterSystemStackAndDetailHideTabs(t *testing.T) {
	iss := protocol.NewIssue("iss_42", 42, "Native router detail", 1_700_000_000_000)
	h := newHarness(t, protocol.SliceBundle{
		Seq:   1,
		Board: protocol.BoardSlice{Seq: 1, Issues: []protocol.Issue{iss}},
	})
	if !h.s.Store.Router.SystemStack {
		t.Fatal("expected Router.SystemStack to be enabled")
	}
	if _, ok := h.Find("mobile-bottom-tabs"); !ok {
		t.Fatal("expected bottom tabs on root /inbox route")
	}
	h.s.OpenIssue(iss.Id)
	h.Advance(300 * time.Millisecond)
	if h.s.RouteName() != "/board/iss_42" {
		t.Fatalf("expected route /board/iss_42, got %q", h.s.RouteName())
	}
	if _, ok := h.Find("mobile-bottom-tabs"); ok {
		t.Fatal("expected bottom tabs hidden on /board/{issueId} detail route")
	}
	h.s.CloseIssue()
	h.Advance(300 * time.Millisecond)
	if h.s.RouteName() != "/inbox" {
		t.Fatalf("expected route /inbox after CloseIssue, got %q", h.s.RouteName())
	}
	if _, ok := h.Find("mobile-bottom-tabs"); !ok {
		t.Fatal("expected bottom tabs restored after popping detail route")
	}
	h.clean(t)
}
