package acp

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func openTestSQLiteRW(t *testing.T, path string) *sql.DB {
	t.Helper()
	u := &url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	dsn := u.String() + "?mode=rwc&_pragma=busy_timeout(1000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open test sqlite %s: %v", path, err)
	}
	return db
}

func createStepsDB(t *testing.T, path string) {
	t.Helper()
	db := openTestSQLiteRW(t, path)
	defer db.Close()
	_, err := db.Exec(`CREATE TABLE steps (
		idx integer PRIMARY KEY,
		step_type integer NOT NULL DEFAULT 0,
		status integer NOT NULL DEFAULT 0,
		has_subtrajectory numeric NOT NULL DEFAULT false,
		metadata blob,
		error_details blob,
		permissions blob,
		task_details blob,
		render_info blob,
		step_payload blob,
		step_format integer NOT NULL DEFAULT 0
	);`)
	if err != nil {
		t.Fatalf("create steps table: %v", err)
	}
}

func insertTestStep(t *testing.T, path string, idx, stepType int64, payload, errorDetails []byte) {
	t.Helper()
	db := openTestSQLiteRW(t, path)
	defer db.Close()
	_, err := db.Exec(
		`INSERT INTO steps (idx, step_type, step_payload, error_details) VALUES (?1, ?2, ?3, ?4)`,
		idx, stepType, payload, errorDetails,
	)
	if err != nil {
		t.Fatalf("insert step: %v", err)
	}
}

func TestConversationDBPathRejectsTraversal(t *testing.T) {
	gemini := "/tmp/gemini"
	got, ok := ConversationDBPath("abc-123", gemini, "antigravity-cli")
	want := filepath.Join(gemini, "antigravity-cli", "conversations", "abc-123.db")
	if !ok || got != want {
		t.Fatalf("got (%q, %v), want (%q, true)", got, ok, want)
	}
	for _, bad := range [][2]string{
		{"../escape", "antigravity-cli"},
		{"a/b", "antigravity-cli"},
		{"", "antigravity-cli"},
		{"abc", "../bad"},
	} {
		if _, ok := ConversationDBPath(bad[0], gemini, bad[1]); ok {
			t.Fatalf("expected rejection for (%q, %q)", bad[0], bad[1])
		}
	}
}

func TestDetects429QuotaExhaustedWithRetryHint(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	conv := filepath.Join(dir, "conversations")
	if err := os.MkdirAll(conv, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(conv, "sess-1.db")
	createStepsDB(t, dbPath)
	insertTestStep(t, dbPath, 0, 5, []byte("normal assistant turn"), nil)

	if idx, ok := LatestStepIndex(ctx, dbPath); !ok || idx != 0 {
		t.Fatalf("LatestStepIndex: got (%d, %v), want (0, true)", idx, ok)
	}
	if got := DetectSilentError(ctx, dbPath, -1); got != nil {
		t.Fatalf("expected nil silent error for normal step, got %+v", got)
	}

	proto := []byte("\x08\x11\x12\x80Error 429, Message: Resource has been exhausted, Status: RESOURCE_EXHAUSTED\nreason:QUOTA_EXHAUSTED quotaResetDelay:\"42s\"\x00\x01")
	insertTestStep(t, dbPath, 1, StepTypeErrorMessage, proto, nil)
	se := DetectSilentError(ctx, dbPath, 0)
	if se == nil {
		t.Fatalf("expected silent error")
	}
	if se.StatusCode == nil || *se.StatusCode != 429 || !se.QuotaExhausted || se.RetryHint == nil || *se.RetryHint != "42s" || se.InvalidThinkingSignature {
		t.Fatalf("unexpected silent error: %+v", se)
	}
	if !strings.Contains(se.Message, "429") || !strings.Contains(se.Message, "QUOTA_EXHAUSTED") || !strings.Contains(se.Message, "42s") {
		t.Fatalf("unexpected error message: %q", se.Message)
	}
}

func TestDetects503StatusCodeErrorAndIgnoresNormalStep(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	conv := filepath.Join(dir, "conversations")
	if err := os.MkdirAll(conv, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(conv, "sess-2.db")
	createStepsDB(t, dbPath)
	insertTestStep(t, dbPath, 2, StepTypeErrorMessage, nil, []byte("STATUS (code 503): Service Unavailable"))

	se := DetectSilentError(ctx, dbPath, 1)
	if se == nil || se.StatusCode == nil || *se.StatusCode != 503 || !strings.Contains(se.Message, "Service Unavailable") || se.QuotaExhausted {
		t.Fatalf("unexpected 503 silent error: %+v", se)
	}

	// Subsequent normal reply step supersedes earlier step_type=17.
	insertTestStep(t, dbPath, 3, 6, []byte("recovered"), nil)
	if got := DetectSilentError(ctx, dbPath, 1); got != nil {
		t.Fatalf("expected nil after recovery step, got %+v", got)
	}
}

func TestDetectsFirstTurnErrorWrittenAfterBriefWALDelay(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	conv := filepath.Join(dir, "conversations")
	if err := os.MkdirAll(conv, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(conv, "sess-delayed.db")
	createStepsDB(t, dbPath)

	done := make(chan struct{})
	go func() {
		defer close(done)
		time.Sleep(15 * time.Millisecond)
		insertTestStep(t, dbPath, 0, StepTypeErrorMessage, nil, []byte("STATUS (code 503): transient"))
	}()

	se := DetectSilentError(ctx, dbPath, -1)
	<-done
	if se == nil || se.StatusCode == nil || *se.StatusCode != 503 {
		t.Fatalf("expected delayed 503 error, got %+v", se)
	}
}

func TestDetectsInvalidThinkingSignature(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	conv := filepath.Join(dir, "conversations")
	if err := os.MkdirAll(conv, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(conv, "sess-3.db")
	createStepsDB(t, dbPath)
	insertTestStep(t, dbPath, 4, StepTypeErrorMessage, []byte("\x00Error 400, Message: Invalid thinking signature, Status: INVALID_THINKING_SIGNATURE"), nil)

	se := DetectSilentError(ctx, dbPath, 3)
	if se == nil || se.StatusCode == nil || *se.StatusCode != 400 || !se.InvalidThinkingSignature {
		t.Fatalf("expected invalid thinking signature error, got %+v", se)
	}
}

func TestRejectsSymlinkedDBAndMissingFilesSilently(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX symlink test")
	}
	ctx := context.Background()
	dir := t.TempDir()
	conv := filepath.Join(dir, "conversations")
	if err := os.MkdirAll(conv, 0o755); err != nil {
		t.Fatal(err)
	}
	realDB := filepath.Join(dir, "real.db")
	createStepsDB(t, realDB)
	insertTestStep(t, realDB, 1, StepTypeErrorMessage, []byte("STATUS (code 500): boom"), nil)

	linkDB := filepath.Join(conv, "linked.db")
	if err := os.Symlink(realDB, linkDB); err != nil {
		t.Fatal(err)
	}
	if _, ok := LatestStepIndex(ctx, linkDB); ok {
		t.Fatalf("symlink DB should be rejected")
	}
	if got := DetectSilentError(ctx, linkDB, 0); got != nil {
		t.Fatalf("symlink DB should return nil error, got %+v", got)
	}
	if got := DetectSilentError(ctx, filepath.Join(conv, "missing.db"), 0); got != nil {
		t.Fatalf("missing DB should return nil error, got %+v", got)
	}
	if subs := ListInvokedSubagents(ctx, linkDB, 16); len(subs) != 0 {
		t.Fatalf("symlink DB should return empty subagents, got %+v", subs)
	}
}

func encodeTestVarint(v uint64, out *[]byte) {
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		*out = append(*out, b)
		if v == 0 {
			break
		}
	}
}

func encodeTestLenField(fieldNo uint32, payload []byte, out *[]byte) {
	encodeTestVarint((uint64(fieldNo)<<3)|2, out)
	encodeTestVarint(uint64(len(payload)), out)
	*out = append(*out, payload...)
}

func TestListsInvokedSubagentsFromProtobufPayloadAndToleratesSchemaDrift(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	conv := filepath.Join(dir, "conversations")
	if err := os.MkdirAll(conv, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(conv, "sess-sub.db")
	createStepsDB(t, dbPath)

	var inner []byte
	encodeTestLenField(1, []byte("explore"), &inner)
	encodeTestLenField(2, []byte("Find all OAR session adapters in crates/runtime"), &inner)
	encodeTestLenField(3, []byte("5d4f594b-ca4a-4e3c-a081-171ddb1d2d1d"), &inner)
	encodeTestLenField(4, []byte("file:///Users/test/.gemini/antigravity-cli/brain/5d4f594b-ca4a-4e3c-a081-171ddb1d2d1d/.system_generated/logs/transcript.jsonl"), &inner)
	var wrapper []byte
	encodeTestLenField(127, inner, &wrapper)

	insertTestStep(t, dbPath, 10, StepTypeInvokeSubagent, wrapper, nil)
	insertTestStep(t, dbPath, 11, StepTypeInvokeSubagent, []byte{0xff, 0xff, 0xff, 0x07, 0x04}, nil)

	var inner2 []byte
	encodeTestLenField(1, []byte("verifier"), &inner2)
	encodeTestLenField(2, []byte("Run cargo test across the runtime crate"), &inner2)
	encodeTestLenField(4, []byte("/tmp/base/brain/worker-conv-99/.system_generated/logs/transcript.jsonl"), &inner2)
	insertTestStep(t, dbPath, 12, StepTypeInvokeSubagent, inner2, nil)

	found := ListInvokedSubagents(ctx, dbPath, 16)
	if len(found) != 2 {
		t.Fatalf("expected 2 subagents, got %d: %+v", len(found), found)
	}
	if found[0].StepIdx != 12 || found[0].Role == nil || *found[0].Role != "verifier" ||
		found[0].Prompt == nil || *found[0].Prompt != "Run cargo test across the runtime crate" ||
		found[0].ConversationID == nil || *found[0].ConversationID != "worker-conv-99" {
		t.Fatalf("unexpected found[0]: %+v", found[0])
	}
	if found[1].StepIdx != 10 || found[1].Role == nil || *found[1].Role != "explore" ||
		found[1].Prompt == nil || *found[1].Prompt != "Find all OAR session adapters in crates/runtime" ||
		found[1].ConversationID == nil || *found[1].ConversationID != "5d4f594b-ca4a-4e3c-a081-171ddb1d2d1d" {
		t.Fatalf("unexpected found[1]: %+v", found[1])
	}

	// Schema drift: DB without steps table returns empty silently.
	driftDB := filepath.Join(conv, "drift.db")
	ddb := openTestSQLiteRW(t, driftDB)
	_, err := ddb.Exec(`CREATE TABLE other_table (id integer PRIMARY KEY);`)
	_ = ddb.Close()
	if err != nil {
		t.Fatal(err)
	}
	if subs := ListInvokedSubagents(ctx, driftDB, 16); len(subs) != 0 {
		t.Fatalf("expected empty subagents on schema drift, got %+v", subs)
	}
}

func TestReusesCachedReadonlyConnectionAndInvalidatesOnInodeChange(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	conv := filepath.Join(dir, "conversations")
	if err := os.MkdirAll(conv, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(conv, "sess-cached.db")
	createStepsDB(t, dbPath)
	insertTestStep(t, dbPath, 1, 5, []byte("first"), nil)

	if idx, ok := LatestStepIndex(ctx, dbPath); !ok || idx != 1 {
		t.Fatalf("prime read: got (%d, %v)", idx, ok)
	}
	opensAfterFirst := readonlyOpenCount(dbPath)

	insertTestStep(t, dbPath, 2, 5, []byte("second"), nil)
	if idx, ok := LatestStepIndex(ctx, dbPath); !ok || idx != 2 {
		t.Fatalf("second read: got (%d, %v)", idx, ok)
	}
	if got := DetectSilentError(ctx, dbPath, 0); got != nil {
		t.Fatalf("unexpected silent error: %+v", got)
	}
	if subs := ListInvokedSubagents(ctx, dbPath, 4); len(subs) != 0 {
		t.Fatalf("unexpected subagents: %+v", subs)
	}
	if got := readonlyOpenCount(dbPath); got != opensAfterFirst {
		t.Fatalf("repeated polls on unchanged inode should reuse cached sqlite connection: got %d, want %d", got, opensAfterFirst)
	}

	// Replacing the file with a new inode invalidates the cached handle and reads fresh state.
	replacement := filepath.Join(conv, "sess-replacement.db")
	createStepsDB(t, replacement)
	insertTestStep(t, replacement, 99, 5, []byte("replaced"), nil)
	if err := os.Rename(replacement, dbPath); err != nil {
		t.Fatal(err)
	}
	if idx, ok := LatestStepIndex(ctx, dbPath); !ok || idx != 99 {
		t.Fatalf("replacement read: got (%d, %v), want (99, true)", idx, ok)
	}
	if got := readonlyOpenCount(dbPath); got <= opensAfterFirst {
		t.Fatalf("inode change must invalidate cached handle and reopen: got %d <= %d", got, opensAfterFirst)
	}
}
