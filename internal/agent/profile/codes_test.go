package profile

import "testing"

func TestAssignWorkerAvatarCollisionProbing(t *testing.T) {
	first := AssignWorkerAvatar("backend", "Backend", nil)
	if !IsValidRoleAvatar(first) {
		t.Fatalf("invalid avatar: %q", first)
	}
	second := AssignWorkerAvatar("backend", "Backend", []string{first})
	if second == first {
		t.Fatalf("expected collision probing to pick distinct avatar, got %q", second)
	}
}

func TestNormalizeAndNextFreeCode(t *testing.T) {
	if got, ok := NormalizeCodeForRole("w-1", false); !ok || got != "W-01" {
		t.Fatalf("expected W-01, got %q/%v", got, ok)
	}
	if got, ok := NormalizeCodeForRole("O-12", true); !ok || got != "O-12" {
		t.Fatalf("expected O-12, got %q/%v", got, ok)
	}
	if _, ok := NormalizeCodeForRole("O-01", false); ok {
		t.Fatal("worker should reject O- prefix")
	}
	if got := NextFreeCode(false, []string{"W-01", "w-02"}); got != "W-03" {
		t.Fatalf("expected W-03, got %q", got)
	}
}

func TestDeriveExternalIDAndValidation(t *testing.T) {
	if got := DeriveExternalID("claude", "My Agent"); got != "claude-my-agent" {
		t.Fatalf("got %q", got)
	}
	if got := DeriveExternalID("claude", "claude-pro"); got != "claude-pro" {
		t.Fatalf("got %q", got)
	}
	if !GoodTemplateID("backend-2") || GoodTemplateID("-bad") || GoodTemplateID("Bad") {
		t.Fatal("GoodTemplateID mismatch")
	}
	if !ValidSkillID("my_skill-1") || ValidSkillID("..") || ValidSkillID("a/b") {
		t.Fatal("ValidSkillID mismatch")
	}
	if got := DefaultRuntimeProfileID("acp:opencode"); got != "runtime-opencode" {
		t.Fatalf("got %q", got)
	}
}
