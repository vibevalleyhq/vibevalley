package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func runVV080CLI(ctx context.Context, home string, args ...string) (int, string, string) {
	var out, errBuf bytes.Buffer
	code := Run(ctx, args, RunOptions{
		Home:  home,
		Out:   &out,
		Err:   &errBuf,
		Stdin: strings.NewReader(""),
	})
	return code, out.String(), errBuf.String()
}

func decodeFailureTag(t *testing.T, errOut string) string {
	t.Helper()
	var env struct {
		Error struct {
			Tag     string `json:"tag"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(errOut)), &env); err != nil {
		t.Fatalf("expected structured failure JSON on stderr, got %q: %v", errOut, err)
	}
	return env.Error.Tag
}

func TestVV080_NoteExportWritesOutputFile(t *testing.T) {
	home := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/note/content/get":
			_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":{"version":3,"content":"# Exported Title\n\nBody text"}}`))
		case "/api/v1/note/export/html":
			_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":{"path":"/tmp/export.html","url":"/exports/export.html","filename":"export.html","bytes":128}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. Markdown export with -o and --json writes extracted markdown content and prints {id, path, bytes}.
	mdOut := filepath.Join(t.TempDir(), "nested", "doc.md")
	code, out, errOut := runVV080CLI(context.Background(), home,
		"--server", srv.URL, "--json", "note", "export", "note_md_1", "--format", "md", "-o", mdOut)
	if code != ExitOK {
		t.Fatalf("note export md -o failed (%d): out=%q err=%q", code, out, errOut)
	}
	gotMD, err := os.ReadFile(mdOut)
	if err != nil {
		t.Fatalf("read exported md: %v", err)
	}
	wantMD := "# Exported Title\n\nBody text"
	if string(gotMD) != wantMD {
		t.Fatalf("exported md = %q, want %q", string(gotMD), wantMD)
	}
	var confirm struct {
		ID    string `json:"id"`
		Path  string `json:"path"`
		Bytes int    `json:"bytes"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &confirm); err != nil {
		t.Fatalf("invalid confirmation JSON %q: %v", out, err)
	}
	if confirm.ID != "note_md_1" || confirm.Path != mdOut || confirm.Bytes != len(wantMD) {
		t.Fatalf("unexpected confirmation: %+v", confirm)
	}

	// 2. HTML export returning metadata JSON with -o writes the JSON bytes and prints human confirmation.
	htmlOut := filepath.Join(t.TempDir(), "export.json")
	code, out, errOut = runVV080CLI(context.Background(), home,
		"--server", srv.URL, "note", "export", "note_html_1", "--format", "html", "-o", htmlOut)
	if code != ExitOK {
		t.Fatalf("note export html -o failed (%d): out=%q err=%q", code, out, errOut)
	}
	gotHTML, err := os.ReadFile(htmlOut)
	if err != nil {
		t.Fatalf("read exported html metadata: %v", err)
	}
	if !strings.Contains(string(gotHTML), `"filename":"export.html"`) {
		t.Fatalf("unexpected exported html payload: %q", string(gotHTML))
	}
	if !strings.Contains(out, fmt.Sprintf("saved %d bytes to %s", len(gotHTML), htmlOut)) {
		t.Fatalf("unexpected human output: %q", out)
	}
}

func TestVV080_NoteJSONCommandsInjectPositionalID(t *testing.T) {
	home := t.TempDir()
	var lastPath string
	var lastBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		lastBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":{"ok":true}}`))
	}))
	defer srv.Close()

	cases := []struct {
		name     string
		args     []string
		wantPath string
		wantKey  string
		wantVal  string
	}{
		{
			name:     "base-upsert injects id",
			args:     []string{"note", "base-upsert", "note_base_1", `{"rowId":"r1","cells":{"a":1}}`},
			wantPath: "/api/v1/note/base/upsert_row",
			wantKey:  "id",
			wantVal:  "note_base_1",
		},
		{
			name:     "base-upsert preserves explicit noteId",
			args:     []string{"note", "base-upsert", "note_base_1", `{"noteId":"explicit_note","rowId":"r1"}`},
			wantPath: "/api/v1/note/base/upsert_row",
			wantKey:  "noteId",
			wantVal:  "explicit_note",
		},
		{
			name:     "file batch injects id",
			args:     []string{"note", "file", "batch", "note_file_2", `{"ops":[{"op":"write","path":"a.md"}]}`},
			wantPath: "/api/v1/note/file/batch",
			wantKey:  "id",
			wantVal:  "note_file_2",
		},
		{
			name:     "suggestion create injects id",
			args:     []string{"note", "suggestion", "create", "note_sug_3", `{"path":"README.md","baseRev":1}`},
			wantPath: "/api/v1/note/suggestion/create",
			wantKey:  "id",
			wantVal:  "note_sug_3",
		},
		{
			name:     "suggestion create preserves explicit id",
			args:     []string{"note", "suggestion", "create", "note_sug_3", `{"id":"custom_id","path":"README.md"}`},
			wantPath: "/api/v1/note/suggestion/create",
			wantKey:  "id",
			wantVal:  "custom_id",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lastPath = ""
			lastBody = nil
			fullArgs := append([]string{"--server", srv.URL, "--json"}, tc.args...)
			code, _, errOut := runVV080CLI(context.Background(), home, fullArgs...)
			if code != ExitOK {
				t.Fatalf("command failed (%d): %s", code, errOut)
			}
			if lastPath != tc.wantPath {
				t.Fatalf("path = %q, want %q", lastPath, tc.wantPath)
			}
			var decoded map[string]json.RawMessage
			if err := json.Unmarshal(lastBody, &decoded); err != nil {
				t.Fatalf("decode request body %q: %v", string(lastBody), err)
			}
			rawVal, ok := decoded[tc.wantKey]
			if !ok {
				t.Fatalf("expected key %q in body %s", tc.wantKey, string(lastBody))
			}
			var gotVal string
			if err := json.Unmarshal(rawVal, &gotVal); err != nil {
				t.Fatalf("unmarshal %q: %v", tc.wantKey, err)
			}
			if gotVal != tc.wantVal {
				t.Fatalf("%s = %q, want %q (body=%s)", tc.wantKey, gotVal, tc.wantVal, string(lastBody))
			}
			if tc.wantKey == "noteId" {
				if _, hasID := decoded["id"]; hasID {
					t.Fatalf("should not inject id when noteId is already present: %s", string(lastBody))
				}
			}
		})
	}
}

func TestVV080_IssueWatchFiltersByIssueIDOrNumber(t *testing.T) {
	home := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/slice/board" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		frames := []string{
			`{"seq":1,"issues":[{"id":"iss_other","number":10,"title":"Unrelated","status":"todo"}]}`,
			`{"seq":2,"issues":[{"id":"iss_other","number":10,"title":"Unrelated","status":"todo"},{"id":"iss_target","number":42,"title":"Target Bug","status":"in_progress"}]}`,
			`{"seq":3,"issues":[{"id":"iss_target","number":42,"title":"Target Bug","status":"done"}]}`,
		}
		for _, f := range frames {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", f)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer srv.Close()

	// Filter by issue number with leading '#'.
	_, out, _ := runVV080CLI(context.Background(), home,
		"--server", srv.URL, "--json", "issue", "watch", "#42")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 filtered JSON frames (seq 2 and seq 3), got %d: %q", len(lines), out)
	}
	if strings.Contains(out, "iss_other") || strings.Contains(out, "Unrelated") {
		t.Fatalf("filtered watch output leaked unrelated issue: %q", out)
	}
	var first struct {
		Seq   int64 `json:"seq"`
		Issue struct {
			ID     string `json:"id"`
			Number int64  `json:"number"`
			Status string `json:"status"`
		} `json:"issue"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatalf("invalid filtered JSON line %q: %v", lines[0], err)
	}
	if first.Seq != 2 || first.Issue.ID != "iss_target" || first.Issue.Number != 42 || first.Issue.Status != "in_progress" {
		t.Fatalf("unexpected first filtered frame: %+v", first)
	}

	// Filter by issue ID in human mode.
	_, humanOut, _ := runVV080CLI(context.Background(), home,
		"--server", srv.URL, "issue", "watch", "iss_target")
	if !strings.Contains(humanOut, "#42") || !strings.Contains(humanOut, "Target Bug") || strings.Contains(humanOut, "Unrelated") {
		t.Fatalf("unexpected human filtered output: %q", humanOut)
	}
}

func TestVV080_DryRunBlocksUploadsBeforeHTTP(t *testing.T) {
	home := t.TempDir()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	sampleFile := filepath.Join(t.TempDir(), "sample.bin")
	if err := os.WriteFile(sampleFile, []byte("secret-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		args []string
	}{
		{"media input upload", []string{"--dry-run", "--server", srv.URL, "media", "input", "upload", sampleFile}},
		{"attachment upload", []string{"--dry-run", "--server", srv.URL, "attachment", "upload", sampleFile}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, _, errOut := runVV080CLI(context.Background(), home, tc.args...)
			if code != ExitUsage {
				t.Fatalf("expected ExitUsage (%d), got %d (err=%s)", ExitUsage, code, errOut)
			}
			if tag := decodeFailureTag(t, errOut); tag != "NoDryRun" {
				t.Fatalf("expected tag NoDryRun, got %q", tag)
			}
		})
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 HTTP requests under --dry-run, got %d", hits.Load())
	}
}

func TestVV080_AttachmentGetJSONRequiresOutputFile(t *testing.T) {
	home := t.TempDir()
	var hits atomic.Int32
	binPayload := []byte{0x89, 'P', 'N', 'G', 0x00, 0x01, 0x02}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(binPayload)
	}))
	defer srv.Close()

	// Without -o under --json must fail with ExitUsage and write nothing to stdout or hit server.
	code, out, errOut := runVV080CLI(context.Background(), home,
		"--server", srv.URL, "--json", "attachment", "get", "att_1")
	if code != ExitUsage {
		t.Fatalf("expected ExitUsage (%d), got %d (err=%s)", ExitUsage, code, errOut)
	}
	if out != "" {
		t.Fatalf("expected empty stdout on BinaryOutputRequiresFile, got %q", out)
	}
	if tag := decodeFailureTag(t, errOut); tag != "BinaryOutputRequiresFile" {
		t.Fatalf("expected BinaryOutputRequiresFile, got %q", tag)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 HTTP requests when --json lacks -o, got %d", hits.Load())
	}

	// With -o under --json must succeed, write binary to disk, and emit valid JSON confirmation.
	dst := filepath.Join(t.TempDir(), "att.bin")
	code, out, errOut = runVV080CLI(context.Background(), home,
		"--server", srv.URL, "--json", "attachment", "get", "att_1", "-o", dst)
	if code != ExitOK {
		t.Fatalf("attachment get --json -o failed (%d): %s", code, errOut)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, binPayload) {
		t.Fatalf("downloaded bytes mismatch: got %x want %x", got, binPayload)
	}
	var confirm struct {
		ID    string `json:"id"`
		Path  string `json:"path"`
		Bytes int    `json:"bytes"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &confirm); err != nil {
		t.Fatalf("expected valid JSON confirmation on stdout, got %q: %v", out, err)
	}
	if confirm.ID != "att_1" || confirm.Path != dst || confirm.Bytes != len(binPayload) {
		t.Fatalf("unexpected confirmation: %+v", confirm)
	}
}

func TestVV080_InvalidJSONArgumentsReturnExitUsage(t *testing.T) {
	home := t.TempDir()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cases := []struct {
		name string
		args []string
	}{
		{"note base-upsert", []string{"--server", srv.URL, "note", "base-upsert", "n1", "{not-json"}},
		{"note file batch", []string{"--server", srv.URL, "note", "file", "batch", "n1", "[broken"}},
		{"note suggestion create", []string{"--server", srv.URL, "note", "suggestion", "create", "n1", `{"unterminated":`}},
		{"debug server-rpc", []string{"--server", srv.URL, "debug", "server-rpc", "issue.list", "{bad"}},
		{"debug call", []string{"--server", srv.URL, "debug", "call", "Shell.getState", "{bad"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, _, errOut := runVV080CLI(context.Background(), home, tc.args...)
			if code != ExitUsage {
				t.Fatalf("expected ExitUsage (%d), got %d (err=%s)", ExitUsage, code, errOut)
			}
			if tag := decodeFailureTag(t, errOut); tag != "InvalidJSON" {
				t.Fatalf("expected tag InvalidJSON, got %q (err=%s)", tag, errOut)
			}
		})
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 HTTP requests on invalid JSON args, got %d", hits.Load())
	}
}

func TestVV080_UnimplementedStubsHiddenFromHelp(t *testing.T) {
	home := t.TempDir()

	code, rootHelp, errOut := runVV080CLI(context.Background(), home, "--help")
	if code != ExitOK {
		t.Fatalf("--help failed (%d): %s", code, errOut)
	}
	if strings.Contains(rootHelp, "motion") {
		t.Fatalf("expected motion to be hidden from root --help, got:\n%s", rootHelp)
	}

	code, machineHelp, errOut := runVV080CLI(context.Background(), home, "machine", "--help")
	if code != ExitOK {
		t.Fatalf("machine --help failed (%d): %s", code, errOut)
	}
	if strings.Contains(machineHelp, "\n  up ") || strings.Contains(machineHelp, "machine up") {
		t.Fatalf("expected machine up to be hidden from machine --help, got:\n%s", machineHelp)
	}

	// Direct invocation preserves existing behavior.
	code, _, errOut = runVV080CLI(context.Background(), home, "motion", "init")
	if code != ExitOther || decodeFailureTag(t, errOut) != "Motion" {
		t.Fatalf("expected direct motion init to return ExitOther/Motion, got %d %s", code, errOut)
	}
	code, _, errOut = runVV080CLI(context.Background(), home, "machine", "up")
	if code != ExitOther || decodeFailureTag(t, errOut) != "NotImplemented" {
		t.Fatalf("expected direct machine up to return ExitOther/NotImplemented, got %d %s", code, errOut)
	}
}
