package env

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func TestResolveLocalMCPTokenAndAuthHeaderCommand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("VIBEVALLEY_TOKEN", "")

	if tok, ok := ResolveLocalMCPToken(home); ok || tok != "" {
		t.Fatalf("expected no token before announce, got (%q, %v)", tok, ok)
	}

	ann, err := Announce(home, "http://127.0.0.1:8789", "vv_loc_test_token_123")
	if err != nil {
		t.Fatalf("Announce: %v", err)
	}
	defer func() { _ = ann.Close() }()

	if tok, ok := ResolveLocalMCPToken(home); !ok || tok != "vv_loc_test_token_123" {
		t.Fatalf("ResolveLocalMCPToken = (%q, %v), want vv_loc_test_token_123", tok, ok)
	}

	cmdExpr := MCPAuthHeaderCommand(home)
	if !strings.HasPrefix(cmdExpr, "!") {
		t.Fatalf("MCPAuthHeaderCommand must start with !, got %q", cmdExpr)
	}
	if strings.Contains(cmdExpr, "vv_loc_test_token_123") {
		t.Fatalf("MCPAuthHeaderCommand must not embed plaintext token")
	}

	if runtime.GOOS != "windows" {
		if _, err := exec.LookPath("python3"); err == nil {
			out, err := exec.Command("sh", "-c", strings.TrimPrefix(cmdExpr, "!")).Output()
			if err != nil {
				t.Fatalf("exec MCPAuthHeaderCommand: %v", err)
			}
			if got := strings.TrimSpace(string(out)); got != "Bearer vv_loc_test_token_123" {
				t.Fatalf("command output = %q, want %q", got, "Bearer vv_loc_test_token_123")
			}

			// Env override takes precedence.
			t.Setenv("VIBEVALLEY_TOKEN", "vv_loc_env_override")
			out, err = exec.Command("sh", "-c", strings.TrimPrefix(cmdExpr, "!")).Output()
			if err != nil {
				t.Fatalf("exec MCPAuthHeaderCommand with env override: %v", err)
			}
			if got := strings.TrimSpace(string(out)); got != "Bearer vv_loc_env_override" {
				t.Fatalf("env override output = %q, want %q", got, "Bearer vv_loc_env_override")
			}
		}
	}
}
