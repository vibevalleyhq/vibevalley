package oar

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"

	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/oar/mcp"
)

const inventoryProbeTimeout = 15 * time.Second

// ToolEntry describes one tool discovered for a runtime without running a model turn.
type ToolEntry struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	McpServerID string          `json:"mcpServerId,omitempty"`
	Source      string          `json:"source,omitempty"`
	Enabled     *bool           `json:"enabled,omitempty"`
	Active      *bool           `json:"active,omitempty"`
	Loaded      *bool           `json:"loaded,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema,omitempty"`
}

// DiscoverTools queries the 4th native inventory (tools) for runtimeID without sending any model prompt.
// For Pi (when executable is available), it queries `pi --mode rpc --no-session` (`ViewRegistered`).
// For MCP-configured runtimes, it queries configured local stdio MCP servers via `tools/list` (`ViewMcpOnly`).
func DiscoverTools(ctx context.Context, runtimeID string, opts InventoryOptions) InventoryResult[ToolEntry] {
	now := core.NowMs()
	cwd, home, err := resolveInventoryDirs(opts)
	if err != nil {
		return InventoryResult[ToolEntry]{
			Kind:       InventoryUnavailable,
			ObservedAt: now,
			Reason:     err.Error(),
		}
	}
	bare := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(runtimeID)), "acp:")

	if bare == "pi" {
		if res, ok := discoverPiToolsLive(ctx, cwd, opts.Binary, now); ok {
			return res
		}
	}
	if bare == "claude" && opts.ProbeLive {
		if res, ok := discoverClaudeMcpToolsLive(ctx, cwd, opts.Binary, now); ok {
			return res
		}
	}

	specs, supported, partial := readConfiguredStdioMcpServers(bare, cwd, home)
	if !supported {
		return InventoryResult[ToolEntry]{
			Kind:       InventoryUnsupported,
			ObservedAt: now,
			Reason:     "runtime does not expose independent tool catalog discovery",
		}
	}

	var items []ToolEntry
	for _, srv := range specs {
		tools, ok := probeStdioMcpServerTools(ctx, cwd, srv)
		if !ok {
			partial = true
			continue
		}
		items = append(items, tools...)
	}
	slices.SortFunc(items, func(a, b ToolEntry) int {
		if c := strings.Compare(a.McpServerID, b.McpServerID); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	if items == nil {
		items = []ToolEntry{}
	}
	return InventoryResult[ToolEntry]{
		Kind:       InventoryOK,
		Items:      items,
		Cwd:        cwd,
		ObservedAt: now,
		View:       ViewMcpOnly,
		Partial:    partial,
	}
}

func discoverPiToolsLive(ctx context.Context, cwd, explicitBin string, now uint64) (InventoryResult[ToolEntry], bool) {
	bin := strings.TrimSpace(explicitBin)
	if bin == "" {
		var err error
		bin, err = core.RequireBinary("pi")
		if err != nil {
			return InventoryResult[ToolEntry]{}, false
		}
	}
	tCtx, cancel := context.WithTimeout(ctx, inventoryProbeTimeout)
	defer cancel()

	var (
		mu      sync.Mutex
		respCh  = make(chan piRPCResp, 1)
		settled bool
	)
	child, err := core.SpawnLineChild(core.SpawnSpec{
		Label:  "pi-discover-tools",
		Binary: bin,
		Args:   []string{"--mode", "rpc", "--no-session"},
		Cwd:    cwd,
	}, func(line string) {
		var env struct {
			Type    string          `json:"type"`
			ID      string          `json:"id"`
			Success bool            `json:"success"`
			Data    json.RawMessage `json:"data"`
			Error   string          `json:"error"`
		}
		if json.Unmarshal([]byte(line), &env) != nil || env.Type != "response" || env.ID != "gt" {
			return
		}
		mu.Lock()
		if !settled {
			settled = true
			respCh <- piRPCResp{success: env.Success, data: env.Data, errMsg: env.Error}
		}
		mu.Unlock()
	}, func(_ *int, _ string) {
		mu.Lock()
		if !settled {
			settled = true
			respCh <- piRPCResp{success: false, errMsg: "pi exited"}
		}
		mu.Unlock()
	})
	if err != nil {
		return InventoryResult[ToolEntry]{}, false
	}
	defer child.Kill(context.Background())

	_ = child.WriteJSON(struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	}{ID: "gt", Type: "get_tools"})

	select {
	case resp := <-respCh:
		if !resp.success {
			return InventoryResult[ToolEntry]{}, false
		}
		var payload struct {
			Tools []struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				Active      *bool           `json:"active"`
				Parameters  json.RawMessage `json:"parameters"`
				InputSchema json.RawMessage `json:"inputSchema"`
			} `json:"tools"`
		}
		if json.Unmarshal(resp.data, &payload) != nil {
			return InventoryResult[ToolEntry]{}, false
		}
		items := make([]ToolEntry, 0, len(payload.Tools))
		for _, t := range payload.Tools {
			if strings.TrimSpace(t.Name) == "" {
				continue
			}
			schema := t.InputSchema
			if len(schema) == 0 {
				schema = t.Parameters
			}
			items = append(items, ToolEntry{
				Name:        t.Name,
				Description: t.Description,
				Source:      "pi",
				Active:      t.Active,
				InputSchema: schema,
			})
		}
		return InventoryResult[ToolEntry]{
			Kind:       InventoryOK,
			Items:      items,
			Cwd:        cwd,
			ObservedAt: now,
			View:       ViewRegistered,
		}, true
	case <-tCtx.Done():
		return InventoryResult[ToolEntry]{
			Kind:       InventoryUnavailable,
			ObservedAt: now,
			Reason:     "pi get_tools timed out",
		}, true
	}
}

func discoverClaudeMcpToolsLive(ctx context.Context, cwd, explicitBin string, now uint64) (InventoryResult[ToolEntry], bool) {
	bin := strings.TrimSpace(explicitBin)
	if bin == "" {
		var err error
		bin, err = core.RequireBinary("claude")
		if err != nil {
			return InventoryResult[ToolEntry]{}, false
		}
	}
	tCtx, cancel := context.WithTimeout(ctx, inventoryProbeTimeout)
	defer cancel()

	var (
		mu      sync.Mutex
		pending = map[string]chan json.RawMessage{}
	)
	child, err := core.SpawnLineChild(core.SpawnSpec{
		Label:  "claude-discover-tools",
		Binary: bin,
		Args:   []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--no-session-persistence"},
		Cwd:    cwd,
	}, func(line string) {
		var msg struct {
			Type     string `json:"type"`
			Response *struct {
				RequestID string          `json:"request_id"`
				Subtype   string          `json:"subtype"`
				Response  json.RawMessage `json:"response"`
			} `json:"response"`
		}
		if json.Unmarshal([]byte(line), &msg) != nil || msg.Type != "control_response" || msg.Response == nil {
			return
		}
		mu.Lock()
		ch := pending[msg.Response.RequestID]
		delete(pending, msg.Response.RequestID)
		mu.Unlock()
		if ch != nil {
			if msg.Response.Subtype == "success" {
				ch <- msg.Response.Response
			} else {
				close(ch)
			}
		}
	}, func(_ *int, _ string) {
		mu.Lock()
		for k, ch := range pending {
			close(ch)
			delete(pending, k)
		}
		mu.Unlock()
	})
	if err != nil {
		return InventoryResult[ToolEntry]{}, false
	}
	defer child.Kill(context.Background())

	ask := func(id, subtype string) (json.RawMessage, bool) {
		ch := make(chan json.RawMessage, 1)
		mu.Lock()
		pending[id] = ch
		mu.Unlock()
		if child.WriteJSON(struct {
			Type      string `json:"type"`
			RequestID string `json:"request_id"`
			Request   struct {
				Subtype string `json:"subtype"`
			} `json:"request"`
		}{
			Type:      "control_request",
			RequestID: id,
			Request: struct {
				Subtype string `json:"subtype"`
			}{Subtype: subtype},
		}) != nil {
			return nil, false
		}
		select {
		case raw, ok := <-ch:
			return raw, ok && len(raw) > 0
		case <-tCtx.Done():
			return nil, false
		}
	}

	if _, ok := ask("init-1", "initialize"); !ok {
		return InventoryResult[ToolEntry]{}, false
	}
	mcpRaw, ok := ask("mcp-1", "mcp_status")
	if !ok {
		return InventoryResult[ToolEntry]{}, false
	}
	var status struct {
		McpServers []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
			Tools  []struct {
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"tools"`
		} `json:"mcpServers"`
	}
	if json.Unmarshal(mcpRaw, &status) != nil {
		return InventoryResult[ToolEntry]{}, false
	}
	var items []ToolEntry
	partial := false
	for _, srv := range status.McpServers {
		if srv.Status == "pending" || srv.Status == "failed" {
			partial = true
		}
		for _, tool := range srv.Tools {
			if tool.Name == "" {
				continue
			}
			items = append(items, ToolEntry{
				Name:        tool.Name,
				Description: tool.Description,
				McpServerID: srv.Name,
				Source:      "mcp",
			})
		}
	}
	if items == nil {
		items = []ToolEntry{}
	}
	return InventoryResult[ToolEntry]{
		Kind:       InventoryOK,
		Items:      items,
		Cwd:        cwd,
		ObservedAt: now,
		View:       ViewMcpOnly,
		Partial:    partial,
	}, true
}

type configuredStdioMcp struct {
	name    string
	command string
	args    []string
	env     []core.EnvVar
}

func readConfiguredStdioMcpServers(bare, cwd, home string) ([]configuredStdioMcp, bool, bool) {
	var spec *hostSpec
	for i := range mcpHostSpecs {
		if mcpHostSpecs[i].runtimeID == bare || string(mcpHostSpecs[i].id) == bare {
			spec = &mcpHostSpecs[i]
			break
		}
	}
	if spec == nil {
		return nil, false, false
	}
	seen := map[string]bool{}
	var out []configuredStdioMcp
	partial := false

	scan := func(path string) {
		if path == "" {
			return
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			if !os.IsNotExist(err) {
				partial = true
			}
			return
		}
		if spec.format == hostFormatTOML {
			var doc struct {
				McpServers map[string]struct {
					Command string            `toml:"command"`
					Args    []string          `toml:"args"`
					Env     map[string]string `toml:"env"`
					URL     string            `toml:"url"`
					Enabled *bool             `toml:"enabled"`
				} `toml:"mcp_servers"`
			}
			if toml.Unmarshal(raw, &doc) != nil {
				partial = true
				return
			}
			for name, entry := range doc.McpServers {
				if seen[name] || (entry.Enabled != nil && !*entry.Enabled) {
					continue
				}
				seen[name] = true
				if entry.URL != "" || entry.Command == "" {
					if entry.URL != "" {
						partial = true
					}
					continue
				}
				var envVars []core.EnvVar
				for k, v := range entry.Env {
					envVars = append(envVars, core.EnvVar{Key: k, Value: v})
				}
				out = append(out, configuredStdioMcp{name: name, command: entry.Command, args: entry.Args, env: envVars})
			}
			return
		}
		var doc struct {
			McpServers      map[string]json.RawMessage `json:"mcpServers"`
			DisabledServers []string                   `json:"disabledMcpServers"`
		}
		if json.Unmarshal(raw, &doc) != nil {
			partial = true
			return
		}
		for name, rawEntry := range doc.McpServers {
			if seen[name] || slices.Contains(doc.DisabledServers, name) {
				continue
			}
			seen[name] = true
			var entry struct {
				Command  string            `json:"command"`
				Args     []string          `json:"args"`
				Env      map[string]string `json:"env"`
				URL      string            `json:"url"`
				HTTPURL  string            `json:"httpUrl"`
				Disabled bool              `json:"disabled"`
				Enabled  *bool             `json:"enabled"`
			}
			if json.Unmarshal(rawEntry, &entry) != nil {
				partial = true
				continue
			}
			if entry.Disabled || (entry.Enabled != nil && !*entry.Enabled) {
				continue
			}
			if entry.URL != "" || entry.HTTPURL != "" || entry.Command == "" {
				if entry.URL != "" || entry.HTTPURL != "" {
					partial = true
				}
				continue
			}
			var envVars []core.EnvVar
			for k, v := range entry.Env {
				envVars = append(envVars, core.EnvVar{Key: k, Value: v})
			}
			out = append(out, configuredStdioMcp{name: name, command: entry.Command, args: entry.Args, env: envVars})
		}
	}

	if cwd != "" && spec.projConfigRel != "" {
		scan(filepath.Join(cwd, filepath.FromSlash(spec.projConfigRel)))
	}
	if home != "" && spec.userConfigRel != "" {
		scan(filepath.Join(home, filepath.FromSlash(spec.userConfigRel)))
	}
	return out, true, partial
}

func probeStdioMcpServerTools(ctx context.Context, cwd string, srv configuredStdioMcp) ([]ToolEntry, bool) {
	tCtx, cancel := context.WithTimeout(ctx, inventoryProbeTimeout)
	defer cancel()

	var (
		mu      sync.Mutex
		pending = map[int64]chan json.RawMessage{}
	)
	child, err := core.SpawnLineChild(core.SpawnSpec{
		Label:  "mcp-tools-" + srv.name,
		Binary: srv.command,
		Args:   srv.args,
		Cwd:    cwd,
		Env:    srv.env,
	}, func(line string) {
		var resp struct {
			ID     *int64          `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if json.Unmarshal([]byte(line), &resp) != nil || resp.ID == nil {
			return
		}
		mu.Lock()
		ch := pending[*resp.ID]
		delete(pending, *resp.ID)
		mu.Unlock()
		if ch != nil {
			if len(resp.Error) == 0 || string(resp.Error) == "null" {
				ch <- resp.Result
			} else {
				close(ch)
			}
		}
	}, func(_ *int, _ string) {
		mu.Lock()
		for id, ch := range pending {
			close(ch)
			delete(pending, id)
		}
		mu.Unlock()
	})
	if err != nil {
		return nil, false
	}
	defer child.Kill(context.Background())

	call := func(id int64, method string, params any) (json.RawMessage, bool) {
		ch := make(chan json.RawMessage, 1)
		mu.Lock()
		pending[id] = ch
		mu.Unlock()
		rpcID := mcp.IntID(id)
		if child.WriteJSON(mcp.RpcRequest{
			JSONRPC: mcp.JSONRPCVersion,
			ID:      &rpcID,
			Method:  method,
			Params:  mustMarshalRaw(params),
		}) != nil {
			return nil, false
		}
		select {
		case res, ok := <-ch:
			return res, ok && len(res) > 0
		case <-tCtx.Done():
			return nil, false
		}
	}

	_, ok := call(1, "initialize", struct {
		ProtocolVersion string         `json:"protocolVersion"`
		Capabilities    struct{}       `json:"capabilities"`
		ClientInfo      mcp.ServerInfo `json:"clientInfo"`
	}{
		ProtocolVersion: mcp.ProtocolStateless,
		ClientInfo:      mcp.ServerInfo{Name: "oar-inventory", Version: "0.1.0"},
	})
	if !ok {
		return nil, false
	}
	_ = child.WriteJSON(struct {
		JSONRPC string `json:"jsonrpc"`
		Method  string `json:"method"`
	}{JSONRPC: mcp.JSONRPCVersion, Method: "notifications/initialized"})

	resRaw, ok := call(2, "tools/list", struct{}{})
	if !ok {
		return nil, false
	}
	var list struct {
		Tools []mcp.ToolDef `json:"tools"`
	}
	if json.Unmarshal(resRaw, &list) != nil {
		return nil, false
	}
	out := make([]ToolEntry, 0, len(list.Tools))
	for _, t := range list.Tools {
		if t.Name == "" {
			continue
		}
		out = append(out, ToolEntry{
			Name:        t.Name,
			Description: t.Description,
			McpServerID: srv.name,
			Source:      "mcp",
			InputSchema: t.InputSchema,
		})
	}
	return out, true
}
