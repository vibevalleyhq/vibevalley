package projects

import (
	"testing"

	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

func TestBuildChatFeedRowsSynthesizesHeaderForHeadlessToolRun(t *testing.T) {
	sh := &state.App{Locale: protocol.LocaleEn}
	entries := []ChatFeedEntry{
		{Step: &protocol.SessionEvent{Seq: 1, Type: protocol.SessionEventTypeAssistantThinking, Text: "checking"}},
		{Step: &protocol.SessionEvent{Seq: 2, Type: protocol.SessionEventTypeToolCall, Tool: new("Bash"), Input: new(`{"command":"echo ok"}`), Ok: new(true)}},
		{Step: &protocol.SessionEvent{Seq: 3, Type: protocol.SessionEventTypeAssistantMessage, Text: "All tests passed."}},
		{Step: &protocol.SessionEvent{Seq: 4, Type: protocol.SessionEventTypeToolCall, Tool: new("Read"), Input: new(`{"file_path":"a.png"}`), Ok: new(true)}},
		{Step: &protocol.SessionEvent{Seq: 5, Type: protocol.SessionEventTypeToolCall, Tool: new("Read"), Input: new(`{"file_path":"b.png"}`), Ok: new(true)}},
		{Step: &protocol.SessionEvent{Seq: 6, Type: protocol.SessionEventTypeAssistantThinking, Text: "next step"}},
		{Step: &protocol.SessionEvent{Seq: 7, Type: protocol.SessionEventTypeToolCall, Tool: new("Bash"), Input: new(`{"command":"ls"}`), Ok: new(true)}},
	}

	rows, payload := buildChatFeedRows(sh, chatFeedOptions{SessionID: "s1"}, entries, nil)

	// First run starts with Thinking -> NO synthetic header.
	if rows[0].Kind != chatFeedRowStep || rows[0].Seq != 1 || rows[0].SpineAbove || !rows[0].SpineBelow {
		t.Fatalf("unexpected row 0: %+v", rows[0])
	}
	if rows[1].Kind != chatFeedRowStep || rows[1].Seq != 2 || !rows[1].SpineAbove || rows[1].SpineBelow {
		t.Fatalf("unexpected row 1: %+v", rows[1])
	}
	// Row 2 is AssistantMessage (breaks spine).
	if rows[2].Kind != chatFeedRowStep || rows[2].Seq != 3 || rows[2].SpineEnabled {
		t.Fatalf("unexpected row 2: %+v", rows[2])
	}
	// Row 3 MUST be a synthesized process header anchoring the two Read tool calls.
	if rows[3].Kind != chatFeedRowProcessHeader || rows[3].HeaderIcon != "file" || rows[3].HeaderLabel != locales.ChatSummarizeReadFiles(2) {
		t.Fatalf("expected synthesized Read 2 files header at row 3, got %+v", rows[3])
	}
	if !rows[3].SpineEnabled || rows[3].SpineAbove || !rows[3].SpineBelow {
		t.Fatalf("expected header spine Enabled=true Above=false Below=true, got %+v", rows[3])
	}
	// First Read row connects cleanly UP into the synthesized header.
	if rows[4].Kind != chatFeedRowStep || rows[4].Seq != 4 || !rows[4].SpineAbove || !rows[4].SpineBelow {
		t.Fatalf("expected Read #4 to connect above & below, got %+v", rows[4])
	}
	// rowIndexBySeq must reflect shifted indices after header insertion.
	if got := payload.rowIndexBySeq[4]; got != 4 {
		t.Fatalf("rowIndexBySeq[4] = %d, want 4", got)
	}
	if got := payload.rowIndexBySeq[7]; got != 7 {
		t.Fatalf("rowIndexBySeq[7] = %d, want 7", got)
	}
}

func TestSpineActiveHighlightsOnlyFinalRunningSegment(t *testing.T) {
	sh := &state.App{Locale: protocol.LocaleEn}
	entries := []ChatFeedEntry{
		{Step: &protocol.SessionEvent{Seq: 1, Type: protocol.SessionEventTypeAssistantThinking, Text: "step 1"}},
		{Step: &protocol.SessionEvent{Seq: 2, Type: protocol.SessionEventTypeToolCall, Tool: new("Read"), Input: new(`{"file_path":"a.go"}`), Ok: new(true)}},
		{Step: &protocol.SessionEvent{Seq: 3, Type: protocol.SessionEventTypeAssistantThinking, Text: "step 2"}},
		{Step: &protocol.SessionEvent{Seq: 4, Type: protocol.SessionEventTypeToolCall, Tool: new("Bash"), Input: new(`{"command":"go test"}`), Ok: nil}},
	}
	rows, _ := buildChatFeedRows(sh, chatFeedOptions{SessionID: "s1", Working: true}, entries, nil)
	if len(rows) != 4 {
		t.Fatalf("expected 4 spine rows, got %d", len(rows))
	}
	for i := range 3 {
		if rows[i].SpineActive {
			t.Fatalf("expected earlier completed row %d to stay calm (SpineActive=false)", i)
		}
	}
	if !rows[3].SpineActive {
		t.Fatalf("expected final running row 3 to have SpineActive=true")
	}
}
