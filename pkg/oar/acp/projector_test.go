package acp

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

func TestAcpUpdatesProjectTextToolsAndFileChanges(t *testing.T) {
	p := NewProjector()
	updates := []string{
		`{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"thinking"}}`,
		`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Writing "}}`,
		// opencode opens a call with empty input; the start waits for it.
		`{"sessionUpdate":"tool_call","toolCallId":"t1","title":"write","kind":"edit","status":"pending","rawInput":{}}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"in_progress","rawInput":{"filePath":"a.txt"}}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"completed","content":[{"type":"diff","path":"/w/a.txt","oldText":null,"newText":"hi"}]}`,
		`{"sessionUpdate":"tool_call","toolCallId":"t2","title":"bash","kind":"execute","status":"failed","rawInput":{"command":"false"},"rawOutput":{"output":"exit 1"}}`,
	}
	var out []core.EventKind
	for _, raw := range updates {
		out = append(out, p.Update(json.RawMessage(raw))...)
	}
	if len(out) != 7 {
		t.Fatalf("expected 7 events, got %d: %+v", len(out), out)
	}
	if out[0].Type != core.EventThinkingDelta || out[0].Text != "thinking" {
		t.Fatalf("event[0] mismatch: %+v", out[0])
	}
	if out[1].Type != core.EventTextDelta || out[1].Text != "Writing " {
		t.Fatalf("event[1] mismatch: %+v", out[1])
	}
	fp, _ := strOf(out[2].Input, "filePath")
	if out[2].Type != core.EventToolCallStarted || out[2].ID != "t1" || out[2].Name != "write" || fp != "a.txt" {
		t.Fatalf("event[2] mismatch: %+v", out[2])
	}
	if out[3].Type != core.EventToolCallFinished || out[3].ID != "t1" || !out[3].OK {
		t.Fatalf("event[3] mismatch: %+v", out[3])
	}
	if out[4].Type != core.EventFileChanged || !strings.HasSuffix(out[4].Path, "a.txt") || out[4].Change != core.FileCreated {
		t.Fatalf("event[4] mismatch: %+v", out[4])
	}
	if out[5].Type != core.EventToolCallStarted || out[5].ID != "t2" {
		t.Fatalf("event[5] mismatch: %+v", out[5])
	}
	if out[6].Type != core.EventToolCallFinished || out[6].ID != "t2" || out[6].OK || out[6].Output != "exit 1" {
		t.Fatalf("event[6] mismatch: %+v", out[6])
	}
}

// Regression: extensionless CAS image attachments failed ACP prompt projection with "unknown image type".
func TestRegressionPromptBlocksSniffsExtensionlessCASImages(t *testing.T) {
	dir := t.TempDir()
	casPNG := filepath.Join(dir, "d3fd959e622352a7b26c8666b0b38f430699ce6d41d1ac5466d04355b123594b")
	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR")
	if err := os.WriteFile(casPNG, pngBytes, 0o600); err != nil {
		t.Fatalf("write png: %v", err)
	}

	blocks, err := PromptBlocks(dir, true, []core.ContentBlock{core.ImageBlock(casPNG)})
	if err != nil {
		t.Fatalf("PromptBlocks failed: %v", err)
	}
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(blocks))
	}
	typ, _ := strOf(blocks[0], "type")
	mime, _ := strOf(blocks[0], "mimeType")
	data, _ := strOf(blocks[0], "data")
	wantB64 := base64.StdEncoding.EncodeToString(pngBytes)
	if typ != "image" || mime != "image/png" || data != wantB64 {
		t.Fatalf("unexpected image block: %s", string(blocks[0]))
	}

	casBad := filepath.Join(dir, "not_an_image_without_ext")
	if err := os.WriteFile(casBad, []byte("plain text bytes"), 0o600); err != nil {
		t.Fatalf("write bad file: %v", err)
	}
	_, err = PromptBlocks(dir, true, []core.ContentBlock{core.ImageBlock(casBad)})
	if err == nil || !strings.Contains(err.Error(), "unknown image type") {
		t.Fatalf("expected unknown image type error, got %v", err)
	}
}

func TestAcpPrefixedFileTitleEnrichesPathKindAndAction(t *testing.T) {
	p := NewProjectorForFlavor(FlavorAntigravity)
	updates := []string{
		`{"sessionUpdate":"tool_call","toolCallId":"f1","title":"File internal/desktop/views/image_lightbox.go","status":"in_progress","rawInput":{}}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"f1","status":"completed","content":[{"type":"diff","path":"internal/desktop/views/image_lightbox.go","oldText":null,"newText":"package views\n"}]}`,
	}
	var out []core.EventKind
	for _, raw := range updates {
		out = append(out, p.Update(json.RawMessage(raw))...)
	}
	if len(out) < 2 || out[0].Type != core.EventToolCallStarted {
		t.Fatalf("expected tool call started event, got %+v", out)
	}
	gotPath, _ := strOf(out[0].Input, "path")
	gotKind, _ := strOf(out[0].Input, "kind")
	if gotPath != "internal/desktop/views/image_lightbox.go" || gotKind != "edit" {
		t.Fatalf("expected enriched path & kind from File title, got input=%s", string(out[0].Input))
	}
	if act := core.ClassifyToolAction(out[0].Name, out[0].Input); act != core.ToolActionEditFile {
		t.Fatalf("expected ToolActionEditFile, got %q", act)
	}
}
