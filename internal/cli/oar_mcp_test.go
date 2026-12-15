package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestRuntimeMcpStdio(t *testing.T) {
	home := t.TempDir()

	// 1. `runtime --help` exposes `mcp`.
	code, runtimeHelp, errOut := runVV080CLI(context.Background(), home, "runtime", "--help")
	if code != ExitOK {
		t.Fatalf("runtime --help failed (%d): %s", code, errOut)
	}
	if !strings.Contains(runtimeHelp, "mcp") {
		t.Fatalf("expected mcp in runtime --help, got:\n%s", runtimeHelp)
	}

	// 2. End-to-end stdio JSON-RPC handshake + tools/list on `runtime mcp`.
	inputLines := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"cli-test","version":"1.0"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
	}, "\n") + "\n"

	args := []string{"runtime", "mcp"}
	var outBuf, errBuf bytes.Buffer
	exit := Run(context.Background(), args, RunOptions{
		Home:  home,
		Stdin: strings.NewReader(inputLines),
		Out:   &outBuf,
		Err:   &errBuf,
	})
	if exit != ExitOK {
		t.Fatalf("Run(%v) exited %d: %s", args, exit, errBuf.String())
	}
	lines := strings.Split(strings.TrimSpace(outBuf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("Run(%v) expected 2 JSON-RPC responses, got %d:\n%s", args, len(lines), outBuf.String())
	}
	var foundTools int
	for _, rawLine := range lines {
		var env struct {
			ID     int `json:"id"`
			Result struct {
				Tools []struct {
					Name string `json:"name"`
				} `json:"tools"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(rawLine), &env); err != nil {
			t.Fatalf("unmarshal response line %q: %v", rawLine, err)
		}
		if env.ID == 2 {
			foundTools = len(env.Result.Tools)
		}
	}
	if foundTools != 8 {
		t.Fatalf("expected 8 OAR MCP tools on id=2, got %d:\n%s", foundTools, outBuf.String())
	}
}
