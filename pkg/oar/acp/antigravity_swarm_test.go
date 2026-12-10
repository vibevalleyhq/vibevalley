package acp

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

func makeSwarmDir(t *testing.T, base, sessionID string) string {
	t.Helper()
	dir := filepath.Join(base, "brain", sessionID, ".system_generated", "swarm")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func makeLogsDir(t *testing.T, base, convID string) string {
	t.Helper()
	dir := filepath.Join(base, "brain", convID, ".system_generated", "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSwarmReaderDerivesStatesSortsMembersAndTailsBoardIncrementally(t *testing.T) {
	dir := t.TempDir()
	reader := NewSwarmReader(dir, "sess-root")
	if snap := reader.PollSnapshot(); snap != nil {
		t.Fatalf("expected nil before swarm.json exists, got %+v", snap)
	}

	swarm := makeSwarmDir(t, dir, "sess-root")
	if err := os.WriteFile(filepath.Join(swarm, "swarm.json"), []byte(`{"version":1,"backend":"local","swarm_id":"sw-42","created_at":"2026-11-22T01:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(swarm, "members.json"), []byte(`{
		"title": "Swarm V1",
		"members": {
			"zebra": {"conversation_id":"c-z","role":"worker","phase":"RUNNING","wake_mode":"mentions","wait_since":3,"last_read_seq":3,"killed":false,"model":"gemini-3-pro","workspace_mode":"inherit"},
			"coordinator": {"conversation_id":"c-coord","role":"coordinator","phase":"RUNNING","wake_mode":"working","killed":false,"applied_model":"gemini-4-neon","workspace_mode":"inherit"},
			"alpha": {"conversation_id":"c-a","role":"worker","phase":"STOPPED","wake_mode":"mentions","killed":false,"desired_model":"gemini-3-flash","workspace_mode":"share"},
			"old": {"conversation_id":"c-o","role":"worker","phase":"RUNNING","wake_mode":"working","killed":true,"workspace_mode":"branch"}
		}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(swarm, "plan.json"), []byte(`{
		"goal": {"title": "Ship Swarm V1", "line": "Zero DB tables"},
		"tasks": {"zebra": "Implement OAR layer"},
		"threads": [{"id": "t1", "title": "Layer 1+2", "goal": "OAR sidecar", "tasks": ["zebra"]}]
	}`), 0o600); err != nil {
		t.Fatal(err)
	}

	boardPath := filepath.Join(swarm, "board.jsonl")
	if err := os.WriteFile(boardPath, []byte("{\"seq\":1,\"agent\":\"coordinator\",\"text\":\"@zebra start\",\"time\":\"13:00:00\",\"kind\":\"brief\"}\n{\"seq\":2,\"agent\":\"zeb"), 0o600); err != nil {
		t.Fatal(err)
	}

	snap1 := reader.PollSnapshot()
	if snap1 == nil {
		t.Fatalf("expected snapshot")
	}
	if snap1.SwarmID != "sw-42" || snap1.Title == nil || *snap1.Title != "Swarm V1" {
		t.Fatalf("unexpected header: %+v", snap1)
	}
	if snap1.WorkingCount != 1 || snap1.WaitingCount != 1 || snap1.StoppedCount != 1 || snap1.KilledCount != 1 {
		t.Fatalf("unexpected counts: w=%d wait=%d stop=%d kill=%d", snap1.WorkingCount, snap1.WaitingCount, snap1.StoppedCount, snap1.KilledCount)
	}
	names := make([]string, len(snap1.Members))
	for i, m := range snap1.Members {
		names[i] = m.Name
	}
	if !slices.Equal(names, []string{"coordinator", "alpha", "old", "zebra"}) {
		t.Fatalf("member sort order mismatch: %q", names)
	}
	if snap1.Members[0].State != core.SwarmWorking || snap1.Members[0].Model == nil || *snap1.Members[0].Model != "gemini-4-neon" {
		t.Fatalf("unexpected coordinator: %+v", snap1.Members[0])
	}
	if snap1.Members[1].State != core.SwarmStopped || snap1.Members[2].State != core.SwarmKilled || snap1.Members[3].State != core.SwarmWaiting {
		t.Fatalf("unexpected member states: %+v", snap1.Members)
	}
	if snap1.Members[3].Task == nil || *snap1.Members[3].Task != "Implement OAR layer" {
		t.Fatalf("expected zebra task populated from plan")
	}
	if len(snap1.Messages) != 1 || snap1.Messages[0].Seq != 1 || snap1.Messages[0].Kind == nil || *snap1.Messages[0].Kind != "brief" || snap1.TotalMessages != 1 {
		t.Fatalf("unexpected snap1 messages: %+v", snap1.Messages)
	}

	// Finish writing line 2 + append line 3.
	f, err := os.OpenFile(boardPath, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("ra\",\"text\":\"[done] finished\",\"time\":\"13:01:00\"}\n{\"seq\":3,\"agent\":\"coordinator\",\"text\":\"@all nice\",\"time\":\"13:02:00\"}\n")
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}

	snap2 := reader.PollSnapshot()
	if len(snap2.Messages) != 3 || snap2.Messages[1].Seq != 2 || snap2.Messages[1].Agent != "zebra" || snap2.Messages[2].Seq != 3 || snap2.TotalMessages != 3 {
		t.Fatalf("incremental tail mismatch: %+v", snap2.Messages)
	}

	// Shrink / rewrite board.jsonl -> offset resets cleanly.
	if err := os.WriteFile(boardPath, []byte("{\"seq\":10,\"agent\":\"coordinator\",\"text\":\"fresh\",\"time\":\"14:00:00\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	snap3 := reader.PollSnapshot()
	if len(snap3.Messages) != 1 || snap3.Messages[0].Seq != 10 || snap3.TotalMessages != 1 {
		t.Fatalf("shrink reset mismatch: %+v", snap3.Messages)
	}

	// Window cap at BoardWindowCap (200) while preserving TotalMessages.
	var bulk strings.Builder
	for seq := 1; seq <= 230; seq++ {
		fmt.Fprintf(&bulk, "{\"seq\":%d,\"agent\":\"w\",\"text\":\"msg %d\",\"time\":\"14:00\"}\n", seq, seq)
	}
	if err := os.WriteFile(boardPath, []byte(bulk.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	snap4 := reader.PollSnapshot()
	if snap4.TotalMessages != 230 || len(snap4.Messages) != BoardWindowCap || snap4.Messages[0].Seq != 31 || snap4.Messages[len(snap4.Messages)-1].Seq != 230 {
		t.Fatalf("window cap mismatch: total=%d len=%d first=%d last=%d",
			snap4.TotalMessages, len(snap4.Messages), snap4.Messages[0].Seq, snap4.Messages[len(snap4.Messages)-1].Seq)
	}
}

func TestReadChildTranscriptEnforces256KiBTail4000CharCapAndSafety(t *testing.T) {
	dir := t.TempDir()
	logs := makeLogsDir(t, dir, "conv-big")
	path := filepath.Join(logs, "transcript.jsonl")

	var out strings.Builder
	filler := strings.Repeat("a", 3_500)
	for i := 1; i <= 95; i++ {
		fmt.Fprintf(&out,
			"{\"step_index\":%d,\"source\":\"MODEL\",\"type\":\"PLANNER_RESPONSE\",\"status\":\"DONE\",\"created_at\":\"13:00\",\"model\":\"gemini-4\",\"input_tokens\":100,\"cache_read_tokens\":50,\"output_tokens\":25,\"thinking\":\"plan %d\",\"content\":\"%s\",\"tool_calls\":[{\"name\":\"read_file\",\"args\":{\"Path\":\"src/lib.rs\"}}]}\n",
			i, i, filler,
		)
	}
	huge := "BEGIN-" + strings.Repeat("z", 4_500) + " data:image/png;base64,AAAABBBB"
	fmt.Fprintf(&out, "{\"step_index\":96,\"source\":\"MODEL\",\"type\":\"ERROR_MESSAGE\",\"error\":{\"message\":\"boom\"},\"content\":\"%s\"}\n", huge)
	out.WriteString("{\"step_index\":97,\"source\":\"MODEL\"") // truncated trailing line
	if out.Len() <= TranscriptByteCap {
		t.Fatalf("expected transcript > %d bytes, got %d", TranscriptByteCap, out.Len())
	}
	if err := os.WriteFile(path, []byte(out.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	steps := ReadChildTranscript(dir, "conv-big", 100)
	if len(steps) != MaxTranscriptStep {
		t.Fatalf("expected %d steps, got %d", MaxTranscriptStep, len(steps))
	}
	last := steps[len(steps)-1]
	if last.StepIndex != 96 || last.Error == nil || *last.Error != "boom" {
		t.Fatalf("unexpected last step: %+v", last)
	}
	if last.Content == nil || utf8.RuneCountInString(*last.Content) > StepTextCap+1 || !strings.HasSuffix(*last.Content, "…") {
		t.Fatalf("unexpected clamped content: %v", last.Content)
	}

	prev := steps[len(steps)-2]
	if prev.StepIndex != 95 || len(prev.ToolCalls) != 1 || prev.ToolCalls[0].Name != "read_file" ||
		prev.ToolCalls[0].Summary == nil || *prev.ToolCalls[0].Summary != "src/lib.rs" {
		t.Fatalf("unexpected prev step: %+v", prev)
	}

	small := ReadChildTranscript(dir, "conv-big", 5)
	if len(small) != 5 || small[0].StepIndex != 92 {
		t.Fatalf("small limit mismatch: len=%d first=%d", len(small), small[0].StepIndex)
	}

	if got := ReadChildTranscript(dir, "../escape", 10); len(got) != 0 {
		t.Fatalf("expected traversal rejection")
	}
	if got := ReadChildTranscript(dir, "a/b", 10); len(got) != 0 {
		t.Fatalf("expected separator rejection")
	}
	if runtime.GOOS != "windows" {
		linkedLogs := makeLogsDir(t, dir, "conv-link")
		if err := os.Symlink(path, filepath.Join(linkedLogs, "transcript.jsonl")); err != nil {
			t.Fatal(err)
		}
		if got := ReadChildTranscript(dir, "conv-link", 10); len(got) != 0 {
			t.Fatalf("expected symlink rejection")
		}
	}
}
