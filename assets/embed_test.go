package assets

import (
	"encoding/json"
	"testing"
)

func TestServerAssetsEmbedded(t *testing.T) {
	files, err := ListServerFiles()
	if err != nil {
		t.Fatalf("ListServerFiles: %v", err)
	}
	if len(files) < 50 {
		t.Fatalf("expected >=50 embedded server asset files, got %d", len(files))
	}

	requiredJSON := []string{
		"agent/presets.json",
		"agent/presets.en.json",
		"agent/runtime_prompts.json",
		"agent/template_catalog.json",
		"agent/templates/index.json",
		"issue/phrases.json",
		"issue/starters.json",
		"orchestrator/prompts.json",
		"orchestrator/reply_intents.json",
		"orchestrator/source_heads.json",
		"orchestrator/words.json",
		"tools/descriptions.json",
		"tools/replies.json",
		"voice/prompt.json",
	}
	for _, rel := range requiredJSON {
		raw, err := ReadServerFile(rel)
		if err != nil {
			t.Fatalf("missing embedded asset %q: %v", rel, err)
		}
		if !json.Valid(raw) {
			t.Fatalf("invalid JSON in embedded asset %q", rel)
		}
	}

	skills, err := ListSkills("note/types")
	if err != nil || len(skills) < 5 {
		t.Fatalf("expected >=5 note type skill docs, got %d err=%v", len(skills), err)
	}
	orchSkills, err := ListSkills("orchestrator/skills")
	if err != nil || len(orchSkills) < 3 {
		t.Fatalf("expected >=3 orchestrator skills, got %d err=%v", len(orchSkills), err)
	}
}
