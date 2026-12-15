package projects

import (
	"encoding/json"
	"testing"

	"vibevalley.dev/vibevalley/gui/components/chat"
)

func TestValueObjectKeysRoundTripAndPromptSignalCleanup(t *testing.T) {
	// 1. SessionUIKey JSON map key MarshalText / UnmarshalText round-trip.
	orig := map[SessionUIKey]string{
		SessionKey("sess-42"):               "live",
		RepoDraftKey("repo-a", "draft-tab"): "draft",
		RepoRootKey("repo-b"):               "root",
		DefaultSessionKey():                 "default",
	}
	raw, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("marshal SessionUIKey map: %v", err)
	}
	var restored map[SessionUIKey]string
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatalf("unmarshal SessionUIKey map: %v", err)
	}
	for k, want := range orig {
		if got := restored[k]; got != want {
			t.Fatalf("restored[%v] = %q, want %q", k, got, want)
		}
	}
	if sid, ok := SessionKey("sess-42").SessionID(); !ok || sid != "sess-42" {
		t.Fatalf("SessionID() = (%q, %v), want (sess-42, true)", sid, ok)
	}
	if _, ok := RepoDraftKey("repo-a", "d1").SessionID(); ok {
		t.Fatalf("expected RepoDraftKey.SessionID() to return false")
	}

	// 2. ImageSourceKey discriminates disk paths from attachment IDs without string prefix collisions.
	fileKey := FileImageKey("assets/diagram.png")
	attKey := AttachmentImageKey("att-99")
	if fileKey.IsAttachment() || fileKey.TabID() != "assets/diagram.png" {
		t.Fatalf("unexpected FileImageKey: %+v", fileKey)
	}
	if !attKey.IsAttachment() || attKey.TabID() != "attachment:att-99" {
		t.Fatalf("unexpected AttachmentImageKey: %+v", attKey)
	}

	// 3. Multi-question PromptSignalKey entries for a resolved request are all purged (zero signal leak).
	pg := New()
	_ = pg.promptInputSignal(chat.PromptSignalKey{Kind: chat.PromptSigInteraction, RequestID: "req-multi"})
	_ = pg.promptInputSignal(chat.PromptSignalKey{Kind: chat.PromptSigInteractionQuestion, RequestID: "req-multi", QuestionID: "q1"})
	_ = pg.promptInputSignal(chat.PromptSignalKey{Kind: chat.PromptSigInteractionQuestion, RequestID: "req-multi", QuestionID: "q2"})
	otherKey := chat.PromptSignalKey{Kind: chat.PromptSigPlan, RequestID: "req-other"}
	_ = pg.promptInputSignal(otherKey)

	pg.mu.Lock()
	pg.clearPromptStateLocked("req-multi")
	remaining := len(pg.PromptInputs)
	_, keptOther := pg.PromptInputs[otherKey]
	pg.mu.Unlock()

	if remaining != 1 || !keptOther {
		t.Fatalf("expected all req-multi signals purged and req-other retained, remaining=%d keptOther=%v", remaining, keptOther)
	}
}
