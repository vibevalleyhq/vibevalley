package projects

import (
	"fmt"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

func buildBenchFileTree3000() []widgets.TreeItemNode {
	roots := make([]widgets.TreeItemNode, 0, 30)
	for d := range 30 {
		dirPath := fmt.Sprintf("internal/pkg%02d", d)
		children := make([]widgets.TreeItemNode, 0, 100)
		for f := range 100 {
			filePath := fmt.Sprintf("%s/file_%03d.go", dirPath, f)
			children = append(children, widgets.TreeItemNode{
				ID:    filePath,
				Label: fmt.Sprintf("file_%03d.go", f),
			})
		}
		roots = append(roots, widgets.TreeItemNode{
			ID:       dirPath,
			Label:    fmt.Sprintf("pkg%02d", d),
			Children: children,
		})
	}
	return roots
}

func BenchmarkBuildComposerSnapshot3000Files(b *testing.B) {
	pg := New()
	changes := make([]GitChange, 20)
	for i := range changes {
		changes[i] = GitChange{
			Path:    fmt.Sprintf("internal/pkg%02d/file_%03d.go", i%30, i),
			Status:  "M",
			Added:   14,
			Removed: 5,
		}
	}
	repo := &RepoEntry{
		ID:      "repo-bench",
		Name:    "vibevalley",
		Path:    "/tmp/vibevalley",
		IsGit:   true,
		Branch:  "main",
		Tree:    buildBenchFileTree3000(),
		Changes: changes,
	}
	issues := make([]protocol.Issue, 300)
	for i := range issues {
		issues[i] = protocol.Issue{
			Id:     protocol.IssueId(fmt.Sprintf("iss-%d", i+1)),
			Number: int64(i + 1),
			Title:  fmt.Sprintf("Performance optimization issue #%d", i+1),
			Status: protocol.IssueStatusInProgress,
		}
	}
	opts := ChatComposerOptions{
		SessionID:     "sess-bench-1",
		Repo:          repo,
		ActiveRuntime: "claude",
		ActiveModel:   "claude-sonnet-4-6",
		Issues:        issues,
		Working:       true,
	}

	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		snap := buildComposerSnapshot(nil, pg, opts)
		if len(snap.MentionFiles) == 0 {
			b.Fatal("expected mention files")
		}
	}
}

func BenchmarkComputeSessionDerivedSnapshot200Events(b *testing.B) {
	events := make([]protocol.SessionEvent, 0, 200)
	bigOut := strings.Repeat("func hotPath(x int) int { return x * 2 }\n", 100)
	toolName := "edit_file"
	toolInput := `{"path":"internal/server/app.go","old_str":"foo","new_str":"bar"}`
	for i := range 200 {
		seq := int64(i + 1)
		ts := int64(1_700_000_000_000 + i*100)
		switch i % 5 {
		case 0:
			events = append(events, protocol.NewSessionEvent(seq, 1, ts, protocol.SessionEventTypeUserMessage, fmt.Sprintf("Please optimize step %d", i)))
		case 1:
			ev := protocol.NewSessionEvent(seq, 1, ts, protocol.SessionEventTypeToolCall, "")
			ev.Tool = &toolName
			ev.Input = &toolInput
			events = append(events, ev)
		case 2:
			ev := protocol.NewSessionEvent(seq, 1, ts, protocol.SessionEventTypeToolResult, "")
			callSeq := seq - 1
			ev.Call = &callSeq
			ev.Tool = &toolName
			ev.Output = &bigOut
			events = append(events, ev)
		default:
			events = append(events, protocol.NewSessionEvent(seq, 1, ts, protocol.SessionEventTypeAssistantMessage, fmt.Sprintf("## Step %d\nUpdated module cleanly with zero regressions.\n", i)))
		}
	}

	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		sig := sessionEventsSignature(events)
		snap := computeSessionDerivedSnapshot(events, sig)
		if snap == nil || len(snap.feedEntries) == 0 {
			b.Fatal("expected derived snapshot")
		}
	}
}

func BenchmarkUpdateSessionDerivedSnapshotStreamingTail200Events(b *testing.B) {
	events := make([]protocol.SessionEvent, 0, 200)
	bigOut := strings.Repeat("func hotPath(x int) int { return x * 2 }\n", 100)
	toolName := "edit_file"
	toolInput := `{"path":"internal/server/app.go","old_str":"foo","new_str":"bar"}`
	for i := range 200 {
		seq := int64(i + 1)
		ts := int64(1_700_000_000_000 + i*100)
		switch i % 5 {
		case 0:
			events = append(events, protocol.NewSessionEvent(seq, 1, ts, protocol.SessionEventTypeUserMessage, fmt.Sprintf("Please optimize step %d", i)))
		case 1:
			ev := protocol.NewSessionEvent(seq, 1, ts, protocol.SessionEventTypeToolCall, "")
			ev.Tool = &toolName
			ev.Input = &toolInput
			events = append(events, ev)
		case 2:
			ev := protocol.NewSessionEvent(seq, 1, ts, protocol.SessionEventTypeToolResult, "")
			callSeq := seq - 1
			ev.Call = &callSeq
			ev.Tool = &toolName
			ev.Output = &bigOut
			events = append(events, ev)
		default:
			events = append(events, protocol.NewSessionEvent(seq, 1, ts, protocol.SessionEventTypeAssistantMessage, fmt.Sprintf("## Step %d\nUpdated module cleanly with zero regressions.\n", i)))
		}
	}
	baseSig := sessionEventsSignature(events)
	baseSnap := computeSessionDerivedSnapshot(events, baseSig)
	tail := &events[len(events)-1]

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		tail.Revision = int64(i + 2)
		tail.Text = fmt.Sprintf("## Streaming chunk %d\nIncremental tail delta.", i)
		sig := sessionEventsSignature(events)
		snap := updateSessionDerivedSnapshotTail(baseSnap, events, sig)
		if snap == nil || len(snap.feedEntries) == 0 {
			b.Fatal("expected derived snapshot")
		}
		baseSnap = snap
	}
}

func TestUpdateSessionDerivedSnapshotTailMatchesFull(t *testing.T) {
	toolName := "edit_file"
	toolInput := `{"path":"internal/server/app.go","old_str":"a","new_str":"b"}`
	outStr := "ok"
	events := []protocol.SessionEvent{
		protocol.NewSessionEvent(1, 1, 1000, protocol.SessionEventTypeUserMessage, "hello"),
		func() protocol.SessionEvent {
			ev := protocol.NewSessionEvent(2, 1, 1010, protocol.SessionEventTypeToolCall, "")
			ev.Tool = &toolName
			ev.Input = &toolInput
			return ev
		}(),
		func() protocol.SessionEvent {
			ev := protocol.NewSessionEvent(3, 1, 1020, protocol.SessionEventTypeToolResult, "")
			c := int64(2)
			ev.Call = &c
			ev.Tool = &toolName
			ev.Output = &outStr
			return ev
		}(),
		protocol.NewSessionEvent(4, 1, 1030, protocol.SessionEventTypeAssistantMessage, "partial"),
	}
	base := computeSessionDerivedSnapshot(events, "")

	// Case A: in-place revision update
	events[3].Revision = 2
	events[3].Text = "partial + more"
	incA := updateSessionDerivedSnapshotTail(base, events, "")
	fullA := computeSessionDerivedSnapshot(events, "")
	if len(incA.feedEntries) != len(fullA.feedEntries) || incA.feedEntries[len(incA.feedEntries)-1].Step.Text != "partial + more" {
		t.Fatalf("in-place tail mismatch: inc=%+v full=%+v", incA.feedEntries, fullA.feedEntries)
	}

	// Case B: append new trailing assistant block
	events = append(events, protocol.NewSessionEvent(5, 1, 1040, protocol.SessionEventTypeAssistantThinking, "thinking..."))
	incB := updateSessionDerivedSnapshotTail(incA, events, "")
	fullB := computeSessionDerivedSnapshot(events, "")
	if len(incB.feedEntries) != len(fullB.feedEntries) || incB.feedEntries[len(incB.feedEntries)-1].Step.Text != "thinking..." {
		t.Fatalf("append tail mismatch: inc=%+v full=%+v", incB.feedEntries, fullB.feedEntries)
	}
}
