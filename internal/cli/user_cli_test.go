package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/cli"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestCLITeamAuthAndUserCommands(t *testing.T) {
	ctx := context.Background()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/auth/bootstrap", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.AuthBootstrapRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		res := protocol.AuthLoginResult{
			User:       protocol.UserSummary{Id: "usr_1", ParticipantId: "user:usr_1", Handle: req.Handle, DisplayName: req.DisplayName, Role: protocol.UserRoleOwner, Status: protocol.UserStatusActive},
			Token:      "vv_ses_test_owner_token_0123456789abcdef",
			TokenId:    "tok_1",
			ServerName: "team-box",
			Version:    "0.1.0-go",
		}
		raw, _ := json.Marshal(res)
		_ = json.NewEncoder(w).Encode(protocol.EnvelopeRawOK(raw))
	})
	mux.HandleFunc("/api/v1/user/list", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer vv_ses_test_owner_token_0123456789abcdef" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		raw, _ := json.Marshal([]protocol.UserSummary{
			{Id: "usr_1", ParticipantId: "user:usr_1", Handle: "alice", DisplayName: "Alice", Role: protocol.UserRoleOwner, Status: protocol.UserStatusActive},
		})
		_ = json.NewEncoder(w).Encode(protocol.EnvelopeRawOK(raw))
	})
	mux.HandleFunc("/api/v1/auth/token/create", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := json.Marshal(protocol.UserTokenCreateResult{
			TokenSummary: protocol.UserTokenSummary{Id: "tok_pat_1", Kind: protocol.UserTokenKindPat, Name: "ci", TokenPrefix: "vv_pat_123456"},
			Token:        "vv_pat_1234567890abcdef",
		})
		_ = json.NewEncoder(w).Encode(protocol.EnvelopeRawOK(raw))
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	home := t.TempDir()
	runCLI := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := cli.Run(ctx, args, cli.RunOptions{Home: home, Out: &out, Err: &errBuf, Stdin: strings.NewReader("")})
		return code, out.String(), errBuf.String()
	}

	// 1. Bootstrap team owner saves vv_ses_ to <home>/auth.json.
	code, stdout, stderr := runCLI("auth", "bootstrap", ts.URL, "--handle", "alice", "--name", "Alice", "--password", "alice-secret-123")
	if code != cli.ExitOK {
		t.Fatalf("auth bootstrap exit=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "@alice") {
		t.Fatalf("unexpected bootstrap output: %s", stdout)
	}

	// 2. Subsequent `user list` automatically uses saved auth.json token.
	code, stdout, stderr = runCLI("user", "list")
	if code != cli.ExitOK || !strings.Contains(stdout, "@alice") {
		t.Fatalf("user list exit=%d stdout=%s stderr=%s", code, stdout, stderr)
	}

	// 3. Mint PAT via `auth token create`.
	code, stdout, stderr = runCLI("auth", "token", "create", "--name", "ci")
	if code != cli.ExitOK || !strings.Contains(stdout, "vv_pat_1234567890abcdef") {
		t.Fatalf("auth token create exit=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
}
