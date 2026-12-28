package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type recordedCall struct {
	Method string
	Path   string
	Query  string
	Auth   string
	Body   string
}

type mockCLIServer struct {
	srv   *httptest.Server
	mu    sync.Mutex
	calls []recordedCall
	resp  map[string]func(w http.ResponseWriter, r *http.Request, body []byte)
}

func newMockCLIServer(t *testing.T) *mockCLIServer {
	t.Helper()
	m := &mockCLIServer{
		resp: map[string]func(w http.ResponseWriter, r *http.Request, body []byte){},
	}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		m.mu.Lock()
		m.calls = append(m.calls, recordedCall{
			Method: r.Method,
			Path:   r.URL.Path,
			Query:  r.URL.RawQuery,
			Auth:   r.Header.Get("Authorization"),
			Body:   string(body),
		})
		handler := m.resp[r.URL.Path]
		m.mu.Unlock()
		if handler != nil {
			handler(w, r, body)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":{"ok":true,"path":"` + r.URL.Path + `"}}`))
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockCLIServer) handle(path string, fn func(w http.ResponseWriter, r *http.Request, body []byte)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resp[path] = fn
}

func (m *mockCLIServer) lastCall() recordedCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.calls) == 0 {
		return recordedCall{}
	}
	return m.calls[len(m.calls)-1]
}

func runCLIWith(home, stdin string, args ...string) (int, string, string) {
	var outBuf, errBuf bytes.Buffer
	code := Run(context.Background(), args, RunOptions{
		Home:  home,
		Out:   &outBuf,
		Err:   &errBuf,
		Stdin: strings.NewReader(stdin),
	})
	return code, outBuf.String(), errBuf.String()
}

func TestExitFormattingHelpersLineKVOneLineFormatList(t *testing.T) {
	if got := OneLine("  hello \n\t world   now "); got != "hello world now" {
		t.Fatalf("OneLine = %q", got)
	}
	if got := Line("a", "", "b", "c"); got != "a  b  c" {
		t.Fatalf("Line = %q", got)
	}
	kv := KVLines(KVRow{Key: "server", Val: "http://127.0.0.1"}, KVRow{Key: "empty", Val: ""}, KVRow{Key: "mode", Val: "local"})
	if kv != "server  http://127.0.0.1\nmode  local" {
		t.Fatalf("KVLines = %q", kv)
	}
	if got := FormatList([]string{}, "none", func(s string) string { return s }); got != "none" {
		t.Fatalf("FormatList empty = %q", got)
	}
	if got := FormatList([]string{"x", "y"}, "none", func(s string) string { return "-" + s }); got != "-x\n-y" {
		t.Fatalf("FormatList = %q", got)
	}
}

func TestReadTextInputInlineStdinAndAtFile(t *testing.T) {
	if got, fail := ReadTextInput("literal text", nil); fail != nil || got != "literal text" {
		t.Fatalf("inline ReadTextInput = (%q, %v)", got, fail)
	}
	if got, fail := ReadTextInput("-", strings.NewReader("from stdin\n")); fail != nil || got != "from stdin\n" {
		t.Fatalf("stdin ReadTextInput = (%q, %v)", got, fail)
	}
	f := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(f, []byte("from file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, fail := ReadTextInput("@"+f, nil); fail != nil || got != "from file" {
		t.Fatalf("@file ReadTextInput = (%q, %v)", got, fail)
	}
	if _, fail := ReadTextInput("@/no/such/file/xyz.md", nil); fail == nil || fail.Code != ExitOther {
		t.Fatalf("missing @file should return ExitOther, got %+v", fail)
	}
}

func TestWriteFileBytesCreatesParentDirs(t *testing.T) {
	target := filepath.Join(t.TempDir(), "nested", "sub", "out.bin")
	if fail := WriteFileBytes(target, []byte("hello bytes")); fail != nil {
		t.Fatalf("WriteFileBytes failed: %v", fail)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "hello bytes" {
		t.Fatalf("written bytes mismatch: %q err=%v", string(got), err)
	}
}

func TestURLSegmentRFC3986Encoding(t *testing.T) {
	if got := URLSegment("abc-123_4.5~6"); got != "abc-123_4.5~6" {
		t.Fatalf("unreserved chars modified: %q", got)
	}
	if got := URLSegment("my file/a+b%c"); got != "my%20file%2Fa%2Bb%25c" {
		t.Fatalf("URLSegment = %q", got)
	}
}

func TestIssueRefAndNonEmptyOptAndMinuteOf(t *testing.T) {
	if IssueRef(" #42 ") != "42" || IssueRef("iss_abc") != "iss_abc" {
		t.Fatalf("IssueRef unexpected results")
	}
	if _, ok, fail := NonEmptyOpt(nil, "--name"); ok || fail != nil {
		t.Fatalf("nil NonEmptyOpt should be (\"\", false, nil)")
	}
	blank := "   "
	if _, _, fail := NonEmptyOpt(&blank, "--name"); fail == nil || fail.Code != ExitUsage {
		t.Fatalf("blank NonEmptyOpt must fail with ExitUsage, got %+v", fail)
	}
	val := "  Alice  "
	if got, ok, fail := NonEmptyOpt(&val, "--name"); fail != nil || !ok || got != "Alice" {
		t.Fatalf("NonEmptyOpt trimmed = (%q, %v, %v)", got, ok, fail)
	}
	if MinuteOf(0) != "" {
		t.Fatalf("MinuteOf(0) should be empty")
	}
	ts := time.Date(2026, 6, 15, 9, 30, 0, 0, time.UTC).UnixMilli()
	if got := MinuteOf(ts); got != "2026-06-15 09:30" {
		t.Fatalf("MinuteOf = %q", got)
	}
}

func TestOutputJSONVsHumanFormatting(t *testing.T) {
	var jsonBuf, humanBuf bytes.Buffer
	outJSON := NewOutput(true, &jsonBuf, &bytes.Buffer{})
	outHuman := NewOutput(false, &humanBuf, &bytes.Buffer{})
	payload := map[string]int{"count": 3}

	outJSON.Show(payload, func() string { return "three items" })
	outHuman.Show(payload, func() string { return "three items" })

	if strings.TrimSpace(jsonBuf.String()) != `{"count":3}` {
		t.Fatalf("JSON output = %q", jsonBuf.String())
	}
	if strings.TrimSpace(humanBuf.String()) != "three items" {
		t.Fatalf("human output = %q", humanBuf.String())
	}
}

func TestFailurePrintToStructuredJSONEnvelope(t *testing.T) {
	var buf bytes.Buffer
	f := UsageFailure("InvalidValue", "bad input")
	f.Next = []NextHint{{Say: "Try again", Run: []string{"vibevalley", "doctor"}}}
	f.PrintTo(&buf)
	var env map[string]map[string]any
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("Failure.PrintTo produced invalid JSON: %v (%s)", err, buf.String())
	}
	if env["error"]["tag"] != "InvalidValue" || env["error"]["message"] != "bad input" {
		t.Fatalf("unexpected failure envelope: %+v", env)
	}
}

func TestAuthLoginPairURLConflictAndValidation(t *testing.T) {
	m := newMockCLIServer(t)
	home := t.TempDir()

	// Conflicting --pair-url and --code returns ExitUsage.
	code, _, errOut := runCLIWith(home, "", "auth", "login", "--code", "ABC234", "--pair-url", "vibevalley://pair?url="+url.QueryEscape(m.srv.URL)+"&code=ABC234")
	if code != ExitUsage || !strings.Contains(errOut, `"ConflictingOption"`) {
		t.Fatalf("expected ConflictingOption ExitUsage, got code=%d err=%s", code, errOut)
	}

	// Conflicting positional SERVER_URL vs --pair-url server returns ExitUsage.
	code, _, errOut = runCLIWith(home, "", "auth", "login", "http://127.0.0.1:9999", "--pair-url", "vibevalley://pair?url="+url.QueryEscape(m.srv.URL)+"&code=ABC234")
	if code != ExitUsage || !strings.Contains(errOut, `"ConflictingOption"`) {
		t.Fatalf("expected conflicting server URL ExitUsage, got code=%d err=%s", code, errOut)
	}

	// Missing all credentials returns ExitUsage/MissingArgument.
	code, _, errOut = runCLIWith(home, "", "auth", "login", m.srv.URL)
	if code != ExitUsage || !strings.Contains(errOut, `"MissingArgument"`) {
		t.Fatalf("expected MissingArgument ExitUsage, got code=%d err=%s", code, errOut)
	}
}

func TestAuthLoginWithTokenStoresDevice(t *testing.T) {
	m := newMockCLIServer(t)
	m.handle("/api/v1/remote/whoami", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.Header.Get("Authorization") != "Bearer vv_dev_tok_login" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"bizCode":401,"message":"unauthorized"}`))
			return
		}
		_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":{"caller":"device:dev_tok","serverName":"Home Studio","version":"1.0","device":{"id":"dev_tok","name":"cli-box","platform":"cli","scope":"remote:default"}}}`))
	})
	home := t.TempDir()
	code, out, errOut := runCLIWith(home, "", "--token", "vv_dev_tok_login", "auth", "login", m.srv.URL)
	if code != ExitOK || !strings.Contains(out, "dev_tok") || strings.Contains(out, "vv_dev_tok_login") {
		t.Fatalf("token login failed (%d): out=%s err=%s", code, out, errOut)
	}
	loaded, fail := LoadAuth(home)
	if fail != nil || loaded == nil || loaded.DeviceID != "dev_tok" {
		t.Fatalf("auth.json not persisted: %+v %v", loaded, fail)
	}
}

func TestAuthLoginDryRunRefused(t *testing.T) {
	home := t.TempDir()
	code, _, errOut := runCLIWith(home, "", "--dry-run", "auth", "login", "http://127.0.0.1:8890", "--code", "ABC234")
	if code != ExitUsage || !strings.Contains(errOut, `"NoDryRun"`) {
		t.Fatalf("expected NoDryRun ExitUsage, got code=%d err=%s", code, errOut)
	}
}

func TestAuthStatusReportsDisconnectedOnUnreachableServer(t *testing.T) {
	home := t.TempDir()
	code, out, errOut := runCLIWith(home, "", "--server", "http://127.0.0.1:1", "auth", "status", "--json")
	if code != ExitOK {
		t.Fatalf("auth status should print report even when unreachable: code=%d out=%s err=%s", code, out, errOut)
	}
	if !strings.Contains(out, `"connected":false`) {
		t.Fatalf("expected connected=false in auth status report: %s", out)
	}
}

func TestAuthLogoutWithoutStoredAuthReportsRemovedFalse(t *testing.T) {
	home := t.TempDir()
	code, out, errOut := runCLIWith(home, "", "auth", "logout", "--json")
	if code != ExitOK || !strings.Contains(out, `"removed":false`) {
		t.Fatalf("auth logout on empty home failed (%d): out=%s err=%s", code, out, errOut)
	}
}

func TestRemoteEnableDisableCodeAndRevokeCommands(t *testing.T) {
	m := newMockCLIServer(t)
	m.handle("/api/v1/remote/enable", func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":{"enabled":true,"listening":true,"url":"http://127.0.0.1:8890","bindAddr":"127.0.0.1","port":8890,"tailscaleOnline":false,"devices":[]}}`))
	})
	m.handle("/api/v1/remote/disable", func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":{"enabled":false,"listening":false,"devices":[]}}`))
	})
	m.handle("/api/v1/remote/pair/create", func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":{"code":"XY789Z","pairUrl":"vibevalley://pair?url=http%3A%2F%2F127.0.0.1%3A8890&code=XY789Z","expiresAt":1800000000000}}`))
	})
	home := t.TempDir()

	for _, args := range [][]string{
		{"--server", m.srv.URL, "remote", "enable", "--bind", "127.0.0.1", "--port", "8890", "--json"},
		{"--server", m.srv.URL, "remote", "code", "--scope", "remote:default", "--json"},
		{"--server", m.srv.URL, "remote", "revoke", "dev_123", "--json"},
		{"--server", m.srv.URL, "remote", "disable", "--json"},
	} {
		code, out, errOut := runCLIWith(home, "", args...)
		if code != ExitOK {
			t.Fatalf("%v failed (%d): out=%s err=%s", args, code, out, errOut)
		}
	}
}

func TestIssueCreateEditStatusDeleteAndStdinDescription(t *testing.T) {
	m := newMockCLIServer(t)
	home := t.TempDir()

	code, out, errOut := runCLIWith(home, "Body from stdin", "--server", m.srv.URL, "issue", "create", "Fix bug", "--description", "-", "--priority", "high", "--json")
	if code != ExitOK {
		t.Fatalf("issue create failed (%d): out=%s err=%s", code, out, errOut)
	}
	if last := m.lastCall(); last.Path != "/api/v1/issue/create" || !strings.Contains(last.Body, "Body from stdin") {
		t.Fatalf("unexpected issue create request: %+v", last)
	}

	code, _, errOut = runCLIWith(home, "", "--server", m.srv.URL, "issue", "show", "#7", "--json")
	if code != ExitOK || !strings.Contains(m.lastCall().Body, `"id":"7"`) {
		t.Fatalf("issue show #7 failed (%d): err=%s body=%s", code, errOut, m.lastCall().Body)
	}

	code, _, errOut = runCLIWith(home, "", "--server", m.srv.URL, "issue", "edit", "#7", "--title", "Updated title", "--json")
	if code != ExitOK || m.lastCall().Path != "/api/v1/issue/update" {
		t.Fatalf("issue edit failed (%d): err=%s call=%+v", code, errOut, m.lastCall())
	}

	code, _, errOut = runCLIWith(home, "", "--server", m.srv.URL, "issue", "status", "#7", "in_progress", "--json")
	if code != ExitOK || m.lastCall().Path != "/api/v1/issue/status/update" {
		t.Fatalf("issue status failed (%d): err=%s call=%+v", code, errOut, m.lastCall())
	}

	code, _, errOut = runCLIWith(home, "", "--server", m.srv.URL, "issue", "delete", "#7", "--json")
	if code != ExitOK || m.lastCall().Path != "/api/v1/issue/delete" {
		t.Fatalf("issue delete failed (%d): err=%s call=%+v", code, errOut, m.lastCall())
	}
}

func TestIssueCommentReviewDiffTimelineEvidenceAndTriage(t *testing.T) {
	m := newMockCLIServer(t)
	home := t.TempDir()

	cases := []struct {
		args     []string
		wantPath string
	}{
		{[]string{"issue", "comment", "list", "#3"}, "/api/v1/issue/comment/list"},
		{[]string{"issue", "comment", "add", "#3", "LGTM"}, "/api/v1/issue/comment/create"},
		{[]string{"issue", "comment", "delete", "cmt_1"}, "/api/v1/issue/comment/delete"},
		{[]string{"issue", "review", "#3", "approve", "--summary", "clean"}, "/api/v1/issue/review"},
		{[]string{"issue", "diff", "#3"}, "/api/v1/issue/diff/get"},
		{[]string{"issue", "timeline", "#3"}, "/api/v1/issue/timeline/get"},
		{[]string{"issue", "digest"}, "/api/v1/issue/digest/get"},
		{[]string{"issue", "triage", "list"}, "/api/v1/issue/triage/list"},
		{[]string{"issue", "triage", "confirm", "tri_1"}, "/api/v1/issue/triage/confirm"},
		{[]string{"issue", "triage", "dismiss", "tri_2"}, "/api/v1/issue/triage/dismiss"},
	}
	for _, tc := range cases {
		args := append([]string{"--server", m.srv.URL, "--json"}, tc.args...)
		code, _, errOut := runCLIWith(home, "", args...)
		if code != ExitOK {
			t.Fatalf("%v failed (%d): err=%s", tc.args, code, errOut)
		}
		if got := m.lastCall().Path; got != tc.wantPath {
			t.Fatalf("%v routed to %q, want %q", tc.args, got, tc.wantPath)
		}
	}
}

func TestIssueDryRunUnsupportedCommandReturnsExitUsage(t *testing.T) {
	m := newMockCLIServer(t)
	home := t.TempDir()
	code, _, errOut := runCLIWith(home, "", "--server", m.srv.URL, "--dry-run", "issue", "status", "#1", "done")
	if code != ExitUsage || !strings.Contains(errOut, `"NoDryRun"`) {
		t.Fatalf("expected ExitUsage/NoDryRun for issue status --dry-run, got code=%d err=%s", code, errOut)
	}
}

func TestChannelCreateDeleteMessageSendSearchAndPin(t *testing.T) {
	m := newMockCLIServer(t)
	home := t.TempDir()

	cases := []struct {
		args     []string
		wantPath string
	}{
		{[]string{"channel", "list"}, "/api/v1/channel/list"},
		{[]string{"channel", "create", "ops"}, "/api/v1/channel/create"},
		{[]string{"channel", "message", "send", "general", "hello world"}, "/api/v1/channel/message/send"},
		{[]string{"channel", "message", "list", "general", "--limit", "10"}, "/api/v1/channel/message/list"},
		{[]string{"channel", "message", "search", "hello", "--channel", "general"}, "/api/v1/channel/message/search"},
		{[]string{"channel", "message", "delete", "msg_1"}, "/api/v1/channel/message/delete"},
		{[]string{"channel", "pin", "set", "general", "msg_1", "--pinned"}, "/api/v1/channel/pin/set"},
		{[]string{"channel", "pin", "list", "general"}, "/api/v1/channel/pin/list"},
		{[]string{"channel", "direct", "coder"}, "/api/v1/channel/direct/create"},
		{[]string{"channel", "thread", "msg_1"}, "/api/v1/channel/thread/create"},
		{[]string{"channel", "archive", "ops"}, "/api/v1/channel/archive/set"},
		{[]string{"channel", "reaction", "msg_1", "👍"}, "/api/v1/channel/reaction/set"},
		{[]string{"channel", "delete", "ops"}, "/api/v1/channel/delete"},
	}
	for _, tc := range cases {
		args := append([]string{"--server", m.srv.URL, "--json"}, tc.args...)
		code, _, errOut := runCLIWith(home, "", args...)
		if code != ExitOK {
			t.Fatalf("%v failed (%d): err=%s", tc.args, code, errOut)
		}
		if got := m.lastCall().Path; got != tc.wantPath {
			t.Fatalf("%v routed to %q, want %q", tc.args, got, tc.wantPath)
		}
	}
}

func TestChatCommandListsWhenEmptyAndSendsWhenMessageGiven(t *testing.T) {
	m := newMockCLIServer(t)
	home := t.TempDir()

	code, _, errOut := runCLIWith(home, "", "--server", m.srv.URL, "chat", "--json")
	if code != ExitOK || m.lastCall().Path != "/api/v1/channel/message/list" {
		t.Fatalf("empty chat should list messages: code=%d err=%s call=%+v", code, errOut, m.lastCall())
	}

	code, _, errOut = runCLIWith(home, "", "--server", m.srv.URL, "chat", "Deploy staging", "--channel", "general", "--json")
	if code != ExitOK || m.lastCall().Path != "/api/v1/channel/message/send" {
		t.Fatalf("chat with message should send: code=%d err=%s call=%+v", code, errOut, m.lastCall())
	}
}

func TestNoteCreateShowReadUpdateMoveExportAndDelete(t *testing.T) {
	m := newMockCLIServer(t)
	home := t.TempDir()

	cases := []struct {
		args     []string
		wantPath string
	}{
		{[]string{"note", "list"}, "/api/v1/note/list"},
		{[]string{"note", "create", "Design Doc", "--type", "doc", "--content", "# Hi"}, "/api/v1/note/create"},
		{[]string{"note", "show", "note_1"}, "/api/v1/note/get"},
		{[]string{"note", "read", "note_1"}, "/api/v1/note/content/get"},
		{[]string{"note", "update", "note_1", "--title", "New Title"}, "/api/v1/note/update"},
		{[]string{"note", "move", "note_1", "--order", "2"}, "/api/v1/note/move"},
		{[]string{"note", "export", "note_1", "--format", "html"}, "/api/v1/note/export/html"},
		{[]string{"note", "export", "note_1", "--format", "md"}, "/api/v1/note/content/get"},
		{[]string{"note", "version", "note_1", "--content", "v2"}, "/api/v1/note/version/create"},
		{[]string{"note", "delete", "note_1"}, "/api/v1/note/delete"},
	}
	for _, tc := range cases {
		args := append([]string{"--server", m.srv.URL, "--json"}, tc.args...)
		code, _, errOut := runCLIWith(home, "", args...)
		if code != ExitOK {
			t.Fatalf("%v failed (%d): err=%s", tc.args, code, errOut)
		}
		if got := m.lastCall().Path; got != tc.wantPath {
			t.Fatalf("%v routed to %q, want %q", tc.args, got, tc.wantPath)
		}
	}
}

func TestNoteFileHistoryAndSuggestionSubcommands(t *testing.T) {
	m := newMockCLIServer(t)
	home := t.TempDir()

	cases := []struct {
		args     []string
		wantPath string
	}{
		{[]string{"note", "type", "list"}, "/api/v1/note/type/list"},
		{[]string{"note", "type", "read", "doc"}, "/api/v1/note/type/get"},
		{[]string{"note", "file", "list", "n1"}, "/api/v1/note/file/list"},
		{[]string{"note", "file", "write", "n1", "a.txt", "hello"}, "/api/v1/note/file/write"},
		{[]string{"note", "file", "get", "n1", "a.txt"}, "/api/v1/note/file/get"},
		{[]string{"note", "file", "delete", "n1", "a.txt"}, "/api/v1/note/file/delete"},
		{[]string{"note", "history", "list", "n1"}, "/api/v1/note/history/list"},
		{[]string{"note", "history", "preview", "n1", "v1"}, "/api/v1/note/history/preview"},
		{[]string{"note", "history", "restore", "n1", "v1"}, "/api/v1/note/history/restore"},
		{[]string{"note", "history", "compact", "n1"}, "/api/v1/note/history/compact"},
		{[]string{"note", "suggestion", "list", "n1"}, "/api/v1/note/suggestion/list"},
		{[]string{"note", "suggestion", "accept", "n1", "sug_1"}, "/api/v1/note/suggestion/accept"},
		{[]string{"note", "suggestion", "reject", "n1", "sug_2"}, "/api/v1/note/suggestion/reject"},
	}
	for _, tc := range cases {
		args := append([]string{"--server", m.srv.URL, "--json"}, tc.args...)
		code, _, errOut := runCLIWith(home, "", args...)
		if code != ExitOK {
			t.Fatalf("%v failed (%d): err=%s", tc.args, code, errOut)
		}
		if got := m.lastCall().Path; got != tc.wantPath {
			t.Fatalf("%v routed to %q, want %q", tc.args, got, tc.wantPath)
		}
	}
}

func TestRepoCreateMountUnmountListAndPrSubmit(t *testing.T) {
	m := newMockCLIServer(t)
	home := t.TempDir()

	cases := []struct {
		args     []string
		wantPath string
	}{
		{[]string{"repo", "list"}, "/api/v1/repo/list"},
		{[]string{"repo", "create", "demo", "--path", "/tmp/demo"}, "/api/v1/repo/create"},
		{[]string{"repo", "mount", "/tmp/ext", "--name", "ext"}, "/api/v1/repo/mount"},
		{[]string{"repo", "unmount", "ext"}, "/api/v1/repo/unmount"},
	}
	for _, tc := range cases {
		args := append([]string{"--server", m.srv.URL, "--json"}, tc.args...)
		code, _, errOut := runCLIWith(home, "", args...)
		if code != ExitOK {
			t.Fatalf("%v failed (%d): err=%s", tc.args, code, errOut)
		}
		if got := m.lastCall().Path; got != tc.wantPath {
			t.Fatalf("%v routed to %q, want %q", tc.args, got, tc.wantPath)
		}
	}
}

func TestSessionListShowEventsStopCompactRunCodeApproval(t *testing.T) {
	m := newMockCLIServer(t)
	home := t.TempDir()

	cases := []struct {
		args     []string
		wantPath string
	}{
		{[]string{"session", "list"}, "/api/v1/session/list"},
		{[]string{"session", "show", "sess_1"}, "/api/v1/session/get"},
		{[]string{"session", "events", "sess_1", "--limit", "20"}, "/api/v1/session/event/list"},
		{[]string{"session", "compact", "sess_1"}, "/api/v1/session/compact"},
		{[]string{"session", "run-code", "sess_1", "return 1"}, "/api/v1/session/run_code"},
		{[]string{"session", "approval", "list", "sess_1"}, "/api/v1/session/approval/list"},
		{[]string{"session", "approval", "resolve", "sess_1", "allow", "--task", "task_1", "--tool-call", "tc_1"}, "/api/v1/session/approval/resolve"},
		{[]string{"session", "stop", "sess_1"}, "/api/v1/session/stop"},
	}
	for _, tc := range cases {
		args := append([]string{"--server", m.srv.URL, "--json"}, tc.args...)
		code, _, errOut := runCLIWith(home, "", args...)
		if code != ExitOK {
			t.Fatalf("%v failed (%d): err=%s", tc.args, code, errOut)
		}
		if got := m.lastCall().Path; got != tc.wantPath {
			t.Fatalf("%v routed to %q, want %q", tc.args, got, tc.wantPath)
		}
	}
}

func TestAgentAndRuntimeAndMemoryCommands(t *testing.T) {
	m := newMockCLIServer(t)
	m.handle("/api/v1/agent/list", func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":[{"id":"ag_1","code":"worker","name":"Worker","runtime":"claude","model":"claude-sonnet-4-6","effort":"high","persona":"Be concise","enabled":true,"role":"worker","mode":"managed","personaMode":"append"}]}`))
	})
	m.handle("/api/v1/runtime/list", func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":[{"id":"claude","preset":{"id":"claude","label":"Claude Code"},"installation":{"status":"available"},"settings":{"enabled":true,"env":{}}}]}`))
	})
	home := t.TempDir()

	cases := []struct {
		args     []string
		wantPath string
	}{
		{[]string{"bot", "list"}, "/api/v1/agent/list"},
		{[]string{"agent", "list"}, "/api/v1/agent/list"},
		{[]string{"bot", "create", "--name", "Worker", "--runtime", "claude"}, "/api/v1/agent/create"},
		{[]string{"bot", "update", "ag_1", "--name", "Worker2"}, "/api/v1/agent/update"},
		{[]string{"agent", "update", "ag_1", "--model", "claude-opus-4-6"}, "/api/v1/agent/update"},
		{[]string{"agent", "delete", "ag_1"}, "/api/v1/agent/delete"},
		{[]string{"runtime", "list"}, "/api/v1/runtime/list"},
		{[]string{"runtime", "refresh"}, "/api/v1/runtime/refresh"},
		{[]string{"runtime", "refresh", "claude"}, "/api/v1/runtime/refresh"},
		{[]string{"memory", "list", "--agent", "ag_1"}, "/api/v1/memory/list"},
		{[]string{"memory", "create", "--agent", "ag_1", "--title", "Rule", "--content", "Use pure Go"}, "/api/v1/memory/create"},
		{[]string{"memory", "search", "pure Go", "--agent", "ag_1"}, "/api/v1/memory/search"},
		{[]string{"memory", "delete", "mem_1", "--agent", "ag_1"}, "/api/v1/memory/delete"},
	}
	for _, tc := range cases {
		args := append([]string{"--server", m.srv.URL, "--json"}, tc.args...)
		code, _, errOut := runCLIWith(home, "", args...)
		if code != ExitOK {
			t.Fatalf("%v failed (%d): err=%s", tc.args, code, errOut)
		}
		if got := m.lastCall().Path; got != tc.wantPath {
			t.Fatalf("%v routed to %q, want %q", tc.args, got, tc.wantPath)
		}
	}

	// Verify bot update read-merge-write preserves enabled=true, model, effort, and persona.
	code, _, errOut := runCLIWith(home, "", "--server", m.srv.URL, "--json", "bot", "update", "ag_1", "--name", "Renamed")
	if code != ExitOK {
		t.Fatalf("bot update failed: %s", errOut)
	}
	var upd protocol.Agent
	if err := json.Unmarshal([]byte(m.lastCall().Body), &upd); err != nil {
		t.Fatalf("decode bot update body: %v (%s)", err, m.lastCall().Body)
	}
	if upd.Name != "Renamed" || !upd.Enabled || upd.Model != "claude-sonnet-4-6" || upd.Effort != "high" || upd.Persona != "Be concise" {
		t.Fatalf("bot update lost existing fields: %+v", upd)
	}

	// Verify runtime refresh <id> sends typed RuntimeRefreshInput.
	code, _, errOut = runCLIWith(home, "", "--server", m.srv.URL, "--json", "runtime", "refresh", "claude")
	if code != ExitOK {
		t.Fatalf("runtime refresh claude failed: %s", errOut)
	}
	if !strings.Contains(m.lastCall().Body, `"id":"claude"`) {
		t.Fatalf("runtime refresh body missing id: %s", m.lastCall().Body)
	}
}

func TestCronListCreateEditDeleteCommands(t *testing.T) {
	m := newMockCLIServer(t)
	home := t.TempDir()

	cases := []struct {
		args     []string
		wantPath string
	}{
		{[]string{"cron", "list"}, "/api/v1/cron/list"},
		{[]string{"cron", "create", "--name", "Standup", "--schedule", "0 9 * * *", "--prompt", "Summarize"}, "/api/v1/cron/create"},
		{[]string{"cron", "edit", "cron_1", "--enabled=false"}, "/api/v1/cron/update"},
		{[]string{"cron", "delete", "cron_1"}, "/api/v1/cron/delete"},
	}
	for _, tc := range cases {
		args := append([]string{"--server", m.srv.URL, "--json"}, tc.args...)
		code, _, errOut := runCLIWith(home, "", args...)
		if code != ExitOK {
			t.Fatalf("%v failed (%d): err=%s", tc.args, code, errOut)
		}
		if got := m.lastCall().Path; got != tc.wantPath {
			t.Fatalf("%v routed to %q, want %q", tc.args, got, tc.wantPath)
		}
	}

	// Verify cron create sends typed CronRequest (when/text).
	code, _, errOut := runCLIWith(home, "", "--server", m.srv.URL, "--json", "cron", "create", "--name", "Standup", "--schedule", "every:30m", "--prompt", "Summarize")
	if code != ExitOK {
		t.Fatalf("cron create every failed: %s", errOut)
	}
	var cr protocol.CronRequest
	if err := json.Unmarshal([]byte(m.lastCall().Body), &cr); err != nil {
		t.Fatalf("decode cron create body: %v (%s)", err, m.lastCall().Body)
	}
	if cr.Text != "Summarize" || cr.When.Kind != protocol.CronWhenKindEvery || cr.When.Every == nil || cr.When.Every.Minutes != 30 {
		t.Fatalf("unexpected cron create payload: %+v", cr)
	}
}

func TestTypedChannelMessageSendPayload(t *testing.T) {
	m := newMockCLIServer(t)
	home := t.TempDir()
	code, _, errOut := runCLIWith(home, "", "--server", m.srv.URL, "--json", "channel", "message", "send", "general", "typed hello")
	if code != ExitOK {
		t.Fatalf("channel message send failed: %s", errOut)
	}
	var say protocol.SayRequest
	if err := json.Unmarshal([]byte(m.lastCall().Body), &say); err != nil {
		t.Fatalf("decode SayRequest: %v (%s)", err, m.lastCall().Body)
	}
	if say.Id != "general" || say.Text != "typed hello" {
		t.Fatalf("unexpected SayRequest: %+v", say)
	}
}

func TestSettingGetUpdateValidateAndMachineList(t *testing.T) {
	m := newMockCLIServer(t)
	m.handle("/api/v1/setting/get", func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":{"locale":"en","home":"/tmp/vv"}}`))
	})
	home := t.TempDir()

	for _, args := range [][]string{
		{"--server", m.srv.URL, "setting", "get", "--json"},
		{"--server", m.srv.URL, "setting", "validate", "--locale", "zh", "--json"},
		{"--server", m.srv.URL, "setting", "update", "--locale", "en", "--json"},
		{"--server", m.srv.URL, "machine", "list", "--json"},
	} {
		code, _, errOut := runCLIWith(home, "", args...)
		if code != ExitOK {
			t.Fatalf("%v failed (%d): err=%s", args, code, errOut)
		}
	}
}

func TestAttachmentUploadDownloadToFileAndStdout(t *testing.T) {
	m := newMockCLIServer(t)
	m.handle("/api/v1/attachment/att_bin", func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte("BINARY_PAYLOAD"))
	})
	home := t.TempDir()
	srcFile := filepath.Join(home, "sample.txt")
	if err := os.WriteFile(srcFile, []byte("hello upload"), 0o600); err != nil {
		t.Fatal(err)
	}

	m.handle("/api/v1/attachment/create", func(w http.ResponseWriter, r *http.Request, body []byte) {
		var req protocol.AttachmentUpload
		if err := json.Unmarshal(body, &req); err != nil || req.Name != "sample.txt" || req.Type != "text/plain" || req.Data != base64.StdEncoding.EncodeToString([]byte("hello upload")) || bytes.Contains(body, []byte(home)) {
			t.Errorf("unexpected attachment request %s: %v", body, err)
		}
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Authorization") != "Bearer remote-test" {
			t.Errorf("incorrect attachment request headers or method")
		}
		_, _ = w.Write([]byte(`{"bizCode":0,"data":{"id":"att_bin","type":"text/plain","name":"sample.txt","size":12}}`))
	})
	code, out, errOut := runCLIWith(home, "", "--server", m.srv.URL, "--token", "remote-test", "attachment", "upload", srcFile, "--content-type", "text/plain", "--json")
	var att protocol.Attachment
	if code != ExitOK || json.Unmarshal([]byte(out), &att) != nil || att.Id != "att_bin" || att.Name != "sample.txt" || att.Size != 12 {
		t.Fatalf("attachment upload failed (%d): err=%s out=%s", code, errOut, out)
	}

	// Download to stdout
	code, out, errOut = runCLIWith(home, "", "--server", m.srv.URL, "attachment", "get", "att_bin")
	if code != ExitOK || out != "BINARY_PAYLOAD" {
		t.Fatalf("attachment get stdout failed (%d): out=%q err=%s", code, out, errOut)
	}

	// Download to output file
	dstFile := filepath.Join(home, "dl", "out.bin")
	code, out, errOut = runCLIWith(home, "", "--server", m.srv.URL, "attachment", "get", "att_bin", "--output", dstFile)
	if code != ExitOK || !strings.Contains(out, "saved 14 bytes") {
		t.Fatalf("attachment get --output failed (%d): out=%q err=%s", code, out, errOut)
	}
	got, err := os.ReadFile(dstFile)
	if err != nil || string(got) != "BINARY_PAYLOAD" {
		t.Fatalf("downloaded file mismatch: %q err=%v", string(got), err)
	}
}

func TestMediaAndLibraryAndDebugServerCommands(t *testing.T) {
	m := newMockCLIServer(t)
	m.handle("/api/v1/slice/ops", func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		_, _ = w.Write([]byte(`{"seq":7,"jobs":[]}`))
	})
	home := t.TempDir()

	cases := []struct {
		args     []string
		wantPath string
	}{
		{[]string{"library", "list"}, "/api/v1/library/item/list"},
		{[]string{"library", "add", "Poster", "--url", "https://example.com/p.png"}, "/api/v1/library/item/add"},
		{[]string{"library", "delete", "lib_1"}, "/api/v1/library/item/delete"},
		{[]string{"media", "job", "list"}, "/api/v1/media/job/list"},
		{[]string{"media", "job", "show", "job_1"}, "/api/v1/media/job/get"},
		{[]string{"media", "job", "cancel", "job_1"}, "/api/v1/media/job/cancel"},
		{[]string{"media", "input", "list"}, "/api/v1/media/input/list"},
		{[]string{"media", "input", "delete", "in_1"}, "/api/v1/media/input/delete"},
		{[]string{"debug", "server-slice", "ops"}, "/api/v1/slice/ops"},
		{[]string{"debug", "server-rpc", "issue.list", "{}"}, "/api/v1/issue/list"},
	}
	for _, tc := range cases {
		args := append([]string{"--server", m.srv.URL, "--json"}, tc.args...)
		code, _, errOut := runCLIWith(home, "", args...)
		if code != ExitOK {
			t.Fatalf("%v failed (%d): err=%s", tc.args, code, errOut)
		}
		if got := m.lastCall().Path; got != tc.wantPath {
			t.Fatalf("%v routed to %q, want %q", tc.args, got, tc.wantPath)
		}
	}
}

func TestHTTPStatusCodeMappingToCLIExitCodes(t *testing.T) {
	m := newMockCLIServer(t)
	m.handle("/api/v1/issue/get", func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"bizCode":404,"message":"issue not found"}`))
	})
	m.handle("/api/v1/issue/delete", func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"bizCode":403,"message":"forbidden"}`))
	})
	home := t.TempDir()

	code404, _, err404 := runCLIWith(home, "", "--server", m.srv.URL, "issue", "show", "#999")
	if code404 != ExitMissing {
		t.Fatalf("expected ExitMissing (%d) for 404, got %d (err=%s)", ExitMissing, code404, err404)
	}
	code403, _, err403 := runCLIWith(home, "", "--server", m.srv.URL, "issue", "delete", "#1")
	if code403 != ExitRefused {
		t.Fatalf("expected ExitRefused (%d) for 403, got %d (err=%s)", ExitRefused, code403, err403)
	}
	// Unreachable server maps to ExitUnreachable.
	codeUnreach, _, errUnreach := runCLIWith(home, "", "--server", "http://127.0.0.1:1", "issue", "list")
	if codeUnreach != ExitUnreachable {
		t.Fatalf("expected ExitUnreachable (%d), got %d (err=%s)", ExitUnreachable, codeUnreach, errUnreach)
	}
}
