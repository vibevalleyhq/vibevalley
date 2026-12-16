package projects

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

func TestChatUIHeterogeneousCrewCardSteerStopInspectAndReportReceipt(t *testing.T) {
	pg, s, stub := newSeededProjectsHarness(t)
	repoDir := initTempGitRepoUX(t)

	var (
		sentCrewReq *protocol.SessionCrewSendInput
		stopCrewReq *protocol.SessionCrewStopInput
		traceReq    *protocol.SessionChildTranscriptInput
	)
	stub.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointSessionCrewSend.Op():
			var in protocol.SessionCrewSendInput
			if err := json.Unmarshal(payload, &in); err != nil {
				t.Fatalf("unmarshal SessionCrewSendInput: %v", err)
			}
			sentCrewReq = &in
			landed := sessionmodel.CrewDeliverySteer
			raw, _ := json.Marshal(protocol.SessionCrewSendResult{Accepted: true, Landed: &landed})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointSessionCrewStop.Op():
			var in protocol.SessionCrewStopInput
			if err := json.Unmarshal(payload, &in); err != nil {
				t.Fatalf("unmarshal SessionCrewStopInput: %v", err)
			}
			stopCrewReq = &in
			raw, _ := json.Marshal(protocol.SessionCrewStopResult{Stopped: true})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointSessionChildTranscript.Op():
			var in protocol.SessionChildTranscriptInput
			if err := json.Unmarshal(payload, &in); err != nil {
				t.Fatalf("unmarshal SessionChildTranscriptInput: %v", err)
			}
			traceReq = &in
			content := "Initial Go component written to card.go."
			raw, _ := json.Marshal(protocol.SessionChildTranscript{
				ConversationId: in.ConversationId,
				Steps: []protocol.SessionChildStep{
					{StepIndex: 1, Source: "assistant", Kind: "assistant", Content: &content},
				},
			})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointSessionCrew.Op():
			raw, _ := json.Marshal(protocol.SessionCrewSnapshot{
				MaxConcurrent: 4,
				Members: []sessionmodel.CrewMemberItem{
					{
						ID:          "mcode-1",
						Name:        "Builder",
						Role:        "Implement card.go skeleton",
						Runtime:     "minimax-code",
						Model:       "MiniMax-M2.5",
						Attribution: "opaque",
						Status:      "done",
						Tokens:      1420,
						DurationMs:  3200,
						Summary:     "card.go implemented and verified.",
					},
					{
						ID:          "codex-1",
						Name:        "VisualPolisher",
						Role:        "Tune dark mode palette contrast",
						Runtime:     "codex",
						Model:       "gpt-6.3-astra",
						Attribution: "nested",
						Status:      "running",
						Tokens:      860,
						DurationMs:  1900,
					},
				},
			})
			return bridge.CallReply{Payload: raw}, nil
		}
		return bridge.CallReply{}, nil
	}

	repo := BuildRepoEntry("demo", repoDir, nil, nil)
	repo.Layout.OpenChatSession("sess-crew", "antigravity", repoDir, new("Crew Orchestration"))
	if tab, ok := repo.Layout.FindChatBySessionID("sess-crew"); ok {
		repo.Layout.Activate(tab)
	}

	pg.mu.Lock()
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.SessionEventsLoaded["sess-crew"] = true
	pg.SessionEvents["sess-crew"] = []protocol.SessionEvent{
		{
			Seq:  1,
			Type: protocol.SessionEventTypeUserMessage,
			Text: "Coordinate minimax-code and codex to ship card.go",
			Time: 1730000000000,
		},
		{
			Seq:  2,
			Type: protocol.SessionEventTypeSubagentReport,
			Text: "card.go implemented and verified.",
			SubagentReport: &sessionmodel.SubagentReport{
				MemberID:       "mcode-1",
				Name:           "Builder",
				Runtime:        "minimax-code",
				ChildSessionID: "child-mcode-99",
				Turn:           1,
				Outcome:        sessionmodel.SubagentOutcomeCompleted,
				Body:           "card.go implemented and verified.",
			},
			Time: 1730000010000,
		},
		{
			Seq:  3,
			Type: protocol.SessionEventTypeAssistantMessage,
			Text: "Builder finished card.go; VisualPolisher (Codex) is now tuning the palette.",
			Time: 1730000015000,
		},
	}
	pg.SessionCrews["sess-crew"] = &protocol.SessionCrewSnapshot{
		MaxConcurrent: 4,
		Members: []sessionmodel.CrewMemberItem{
			{
				ID:          "mcode-1",
				Name:        "Builder",
				Role:        "Implement card.go skeleton",
				Runtime:     "minimax-code",
				Model:       "MiniMax-M2.5",
				Attribution: "opaque",
				Status:      "done",
				Tokens:      1420,
				DurationMs:  3200,
				Summary:     "card.go implemented and verified.",
			},
			{
				ID:          "codex-1",
				Name:        "VisualPolisher",
				Role:        "Tune dark mode palette contrast",
				Runtime:     "codex",
				Model:       "gpt-6.3-astra",
				Attribution: "nested",
				Status:      "running",
				Tokens:      860,
				DurationMs:  1900,
			},
		},
	}
	pg.restoreSessionUILocked(SessionKey("sess-crew"), "antigravity")
	pg.mu.Unlock()

	tt := myui.NewTester(func() {
		myui.Box().
			Style(style.Width(style.Percent(100)), style.Height(style.Percent(100))).
			Children(func() {
				pg.Render(s)
			})
	}, 1280, 820)
	defer tt.Close()

	tt.Frame()

	// 1. SubagentReportReceipt renders in the feed instead of a fake human bubble, and expands on click.
	if _, ok := tt.Find("chat-crew-receipt-2"); !ok {
		t.Fatalf("expected SubagentReportReceipt chat-crew-receipt-2 in ChatFeed")
	}
	if _, ok := tt.Find("oar-crew-card-sess-crew"); !ok {
		t.Fatalf("expected SubagentCrewCard oar-crew-card-sess-crew mounted in projects-crew-dock")
	}

	// 2. Clicking Builder member row fetches child transcript via session.childTranscript.
	if err := tt.Click("oar-crew-member-mcode-1"); err != nil {
		t.Fatalf("click oar-crew-member-mcode-1: %v", err)
	}
	tt.Frame()
	if traceReq == nil || traceReq.ConversationId != "mcode-1" {
		t.Fatalf("expected session.childTranscript called for mcode-1, got %+v", traceReq)
	}
	if !tt.HasText("Initial Go component written to card.go.") {
		t.Fatalf("expected inspected child transcript step rendered beneath SubagentCrewCard")
	}

	// 3. Clicking Steer on running VisualPolisher (codex-1) activates CrewSteerBanner, and Enter dispatches session.crew.send (mode=steer).
	if err := tt.Click("oar-crew-steer-codex-1"); err != nil {
		t.Fatalf("click oar-crew-steer-codex-1: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("chat-crew-steer-banner"); !ok {
		t.Fatalf("expected chat-crew-steer-banner mounted in composer")
	}
	pg.ChatDraft.Set("Keep locked copy untouched, only adjust contrast tokens")
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if sentCrewReq == nil || sentCrewReq.MemberId != "codex-1" || sentCrewReq.Mode == nil || *sentCrewReq.Mode != sessionmodel.CrewDeliverySteer {
		t.Fatalf("expected session.crew.send steer call for codex-1, got %+v", sentCrewReq)
	}
	if !strings.Contains(sentCrewReq.Message, "Keep locked copy untouched") {
		t.Fatalf("unexpected steer message: %q", sentCrewReq.Message)
	}
	if _, ok := tt.Find("chat-crew-steer-banner"); ok {
		t.Fatalf("expected chat-crew-steer-banner cleared after steer send")
	}

	// 4. Clicking Stop on running VisualPolisher (codex-1) dispatches session.crew.stop.
	if err := tt.Click("oar-crew-stop-codex-1"); err != nil {
		t.Fatalf("click oar-crew-stop-codex-1: %v", err)
	}
	tt.Frame()
	if stopCrewReq == nil || stopCrewReq.MemberId != "codex-1" {
		t.Fatalf("expected session.crew.stop called for codex-1, got %+v", stopCrewReq)
	}

	// 5. Collapse and re-expand the Crew dock.
	if err := tt.Click("oar-crew-collapse-sess-crew"); err != nil {
		t.Fatalf("click oar-crew-collapse-sess-crew: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("oar-crew-expand-sess-crew"); !ok {
		t.Fatalf("expected collapsed pill oar-crew-expand-sess-crew")
	}
	if err := tt.Click("oar-crew-expand-sess-crew"); err != nil {
		t.Fatalf("click oar-crew-expand-sess-crew: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("oar-crew-card-sess-crew"); !ok {
		t.Fatalf("expected SubagentCrewCard restored after clicking expand pill")
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked=%v static=%v", tt.Untracked(), tt.StaticEffects())
	}
}
