package profile

import "testing"

func TestEmbeddedAssetsLoad(t *testing.T) {
	ids := BuiltInTemplateIDs()
	if len(ids) != 14 {
		t.Fatalf("expected 14 built-in templates, got %d: %v", len(ids), ids)
	}
	if ids[0] != "orchestrator" {
		t.Fatalf("expected orchestrator first, got %q", ids[0])
	}

	skills := ReadBuiltInSkillEntries("zh")
	if len(skills) < 5 {
		t.Fatalf("expected at least 5 built-in skills, got %d", len(skills))
	}
	for _, sk := range skills {
		if sk.ID == "" || sk.Name == "" || sk.Body == "" {
			t.Fatalf("incomplete built-in skill: %+v", sk)
		}
	}

	prompts, err := LoadPrompts()
	if err != nil {
		t.Fatalf("LoadPrompts: %v", err)
	}
	if prompts.System == "" || prompts.Workplace.Branch == "" {
		t.Fatal("expected non-empty embedded prompts")
	}
}
