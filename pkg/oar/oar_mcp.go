package oar

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/oar/mcp"
)

const maxMcpWaitTimeout = 10 * time.Minute

// NewMCPHandler creates an MCPHandler backed by an isolated Crew.
func newOarMcpHandlerImpl(opts MCPOptions) *MCPHandler {
	baseReg := opts.Crew.Runtimes
	if baseReg == nil {
		baseReg = DefaultRuntimes()
	}
	filteredReg := baseReg
	if len(opts.AllowedRuntimes) > 0 {
		filteredReg = NewRegistry()
		for _, id := range opts.AllowedRuntimes {
			trimmed := strings.TrimSpace(id)
			if trimmed == "" {
				continue
			}
			if rt := baseReg.Get(trimmed); rt != nil {
				filteredReg.Register(rt)
			}
		}
	}
	crewOpts := opts.Crew
	crewOpts.Runtimes = filteredReg
	h := &MCPHandler{
		crew:     newCrew(crewOpts),
		registry: filteredReg,
	}
	h.Info = mcp.NewServerInfo("oar-mcp", "0.1.0")
	return h
}

// Crew returns the underlying multi-runtime subagent Crew.
func (h *MCPHandler) Crew() *Crew { return h.crew }

// Close shuts down every subagent managed by this MCP handler.
func (h *MCPHandler) Close(ctx context.Context) {
	h.crew.Close(ctx)
}

// ListTools advertises the 8 standard `oar mcp` subagent delegation tools.
func (h *MCPHandler) ListTools(context.Context, *mcp.RequestContext) ([]mcp.ToolDef, *mcp.RpcError) {
	return []mcp.ToolDef{
		{
			Name:         "runtimes",
			Description:  "List offered coding-agent runtimes, their local installation state, and whether each is spawnable.",
			InputSchema:  json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
			OutputSchema: json.RawMessage(`{"type":"object","properties":{"runtimes":{"type":"array"}},"required":["runtimes"]}`),
		},
		{
			Name:        "run",
			Description: "Spawn (or resume/fork) a subagent on any offered runtime and wait for its first turn report.",
			InputSchema: json.RawMessage(`{
				"type":"object",
				"properties":{
					"runtime":{"type":"string","description":"Target runtime id (e.g. antigravity, codex, claude, pi)."},
					"task":{"type":"string","description":"Task prompt sent to the subagent."},
					"images":{"type":"array","items":{"type":"string"},"description":"Optional local image file paths attached to the prompt."},
					"name":{"type":"string","description":"Optional human-readable subagent name."},
					"cwd":{"type":"string","description":"Optional working directory override."},
					"model":{"type":"string","description":"Optional runtime-native model id."},
					"effort":{"type":"string","description":"Optional reasoning effort level."},
					"serviceTier":{"type":"string","description":"Optional service tier (e.g. priority, flex, fast)."},
					"resume":{"type":"string","description":"Optional native session id from an earlier report to resume."},
					"fork":{"type":"string","description":"Optional native session id to fork from."},
					"ephemeral":{"type":"boolean","description":"When true, do not persist native session files."},
					"permissionMode":{"type":"string","enum":["plan","ask","acceptEdits","bypass"],"description":"Optional permission policy override for the subagent."}
				},
				"required":["runtime","task"]
			}`),
			OutputSchema: json.RawMessage(`{"type":"object"}`),
		},
		{
			Name:        "spawn",
			Description: "Spawn a subagent asynchronously in the background and return its handle immediately.",
			InputSchema: json.RawMessage(`{
				"type":"object",
				"properties":{
					"runtime":{"type":"string"},
					"task":{"type":"string"},
					"images":{"type":"array","items":{"type":"string"}},
					"name":{"type":"string"},
					"cwd":{"type":"string"},
					"model":{"type":"string"},
					"effort":{"type":"string"},
					"serviceTier":{"type":"string"},
					"resume":{"type":"string"},
					"fork":{"type":"string"},
					"ephemeral":{"type":"boolean"},
					"permissionMode":{"type":"string","enum":["plan","ask","acceptEdits","bypass"]}
				},
				"required":["runtime","task"]
			}`),
			OutputSchema: json.RawMessage(`{"type":"object"}`),
		},
		{
			Name:        "send",
			Description: "Send a follow-up, steer, or queued message to an existing subagent.",
			InputSchema: json.RawMessage(`{
				"type":"object",
				"properties":{
					"id":{"type":"string","description":"Subagent id returned by spawn or list."},
					"message":{"type":"string","description":"Message text to deliver."},
					"images":{"type":"array","items":{"type":"string"}},
					"mode":{"type":"string","enum":["followup","steer","queue"],"description":"Delivery mode (default followup)."}
				},
				"required":["id","message"]
			}`),
			OutputSchema: json.RawMessage(`{"type":"object"}`),
		},
		{
			Name:        "wait",
			Description: "Consume unread finished turn reports from subagents, waiting up to timeoutMs.",
			InputSchema: json.RawMessage(`{
				"type":"object",
				"properties":{
					"ids":{"type":"array","items":{"type":"string"},"description":"Optional subagent ids to filter by."},
					"timeoutMs":{"type":"integer","minimum":0,"description":"Maximum wait duration in milliseconds (capped at 600000)."}
				}
			}`),
			OutputSchema: json.RawMessage(`{"type":"object","properties":{"reports":{"type":"array"}},"required":["reports"]}`),
		},
		{
			Name:         "list",
			Description:  "List all spawned subagents and unread report references without consuming them.",
			InputSchema:  json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
			OutputSchema: json.RawMessage(`{"type":"object","properties":{"agents":{"type":"array"},"unread":{"type":"array"}},"required":["agents","unread"]}`),
		},
		{
			Name:        "interrupt",
			Description: "Interrupt the active turn of a running subagent.",
			InputSchema: json.RawMessage(`{
				"type":"object",
				"properties":{"id":{"type":"string"}},
				"required":["id"]
			}`),
			OutputSchema: json.RawMessage(`{"type":"object"}`),
		},
		{
			Name:        "close",
			Description: "Close and dispose a spawned subagent.",
			InputSchema: json.RawMessage(`{
				"type":"object",
				"properties":{"id":{"type":"string"}},
				"required":["id"]
			}`),
			OutputSchema: json.RawMessage(`{"type":"object"}`),
		},
	}, nil
}

type mcpSpawnArgs struct {
	Runtime        string   `json:"runtime"`
	Task           string   `json:"task"`
	Images         []string `json:"images"`
	Name           string   `json:"name"`
	Cwd            string   `json:"cwd"`
	Model          *string  `json:"model"`
	Effort         *string  `json:"effort"`
	ServiceTier    *string  `json:"serviceTier"`
	Resume         *string  `json:"resume"`
	Fork           *string  `json:"fork"`
	Ephemeral      bool     `json:"ephemeral"`
	PermissionMode *string  `json:"permissionMode"`
}

func parseCrewPermissionMode(raw *string) (*core.PermissionMode, *mcp.RpcError) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	var mode core.PermissionMode
	switch strings.ToLower(trimmed) {
	case "plan":
		mode = core.PermissionPlan
	case "ask":
		mode = core.PermissionAsk
	case "acceptedits", "accept_edits", "edits":
		mode = core.PermissionAcceptEdits
	case "bypass":
		mode = core.PermissionBypass
	default:
		return nil, mcp.InvalidParams(fmt.Sprintf("invalid permissionMode %q: expected plan, ask, acceptEdits, or bypass", trimmed))
	}
	return &mode, nil
}

func (a mcpSpawnArgs) toSpawnOptions() (SpawnOptions, *mcp.RpcError) {
	perm, rpcErr := parseCrewPermissionMode(a.PermissionMode)
	if rpcErr != nil {
		return SpawnOptions{}, rpcErr
	}
	var fork *core.SessionFork
	if a.Fork != nil && strings.TrimSpace(*a.Fork) != "" {
		fork = &core.SessionFork{SessionID: strings.TrimSpace(*a.Fork)}
	}
	return SpawnOptions{
		Runtime:        strings.TrimSpace(a.Runtime),
		Task:           a.Task,
		Images:         a.Images,
		Name:           strings.TrimSpace(a.Name),
		Cwd:            strings.TrimSpace(a.Cwd),
		Model:          a.Model,
		Effort:         a.Effort,
		ServiceTier:    a.ServiceTier,
		Resume:         a.Resume,
		Fork:           fork,
		Ephemeral:      a.Ephemeral,
		PermissionMode: perm,
	}, nil
}

// CallTool executes one of the 8 `oar mcp` subagent orchestration tools.
func (h *MCPHandler) CallTool(ctx context.Context, _ *mcp.RequestContext, name string, arguments json.RawMessage) (mcp.ToolCallResult, *mcp.RpcError) {
	decodeArgs := func(dst any) *mcp.RpcError {
		trimmed := bytes.TrimSpace(arguments)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			return nil
		}
		if err := json.Unmarshal(trimmed, dst); err != nil {
			return mcp.InvalidParams(fmt.Sprintf("invalid arguments for %s: %v", name, err))
		}
		return nil
	}

	switch name {
	case "runtimes":
		type runtimeRow struct {
			ID           string            `json:"id"`
			DisplayName  string            `json:"displayName"`
			Available    bool              `json:"available"`
			Spawnable    bool              `json:"spawnable"`
			Version      *string           `json:"version,omitempty"`
			Status       string            `json:"status"`
			Capabilities core.Capabilities `json:"capabilities"`
		}
		list := h.registry.List()
		rows := make([]runtimeRow, 0, len(list))
		for _, rt := range list {
			inst := rt.Installation(ctx)
			avail := inst.Kind == core.InstallAvailable
			rows = append(rows, runtimeRow{
				ID:           rt.ID(),
				DisplayName:  rt.DisplayName(),
				Available:    avail,
				Spawnable:    avail,
				Version:      inst.Version,
				Status:       string(inst.Kind),
				Capabilities: rt.Capabilities(),
			})
		}
		return mcp.StructuredToolResult(struct {
			Runtimes []runtimeRow `json:"runtimes"`
		}{Runtimes: rows}, false), nil

	case "run":
		var args mcpSpawnArgs
		if rpcErr := decodeArgs(&args); rpcErr != nil {
			return mcp.ToolCallResult{}, rpcErr
		}
		opts, rpcErr := args.toSpawnOptions()
		if rpcErr != nil {
			return mcp.ToolCallResult{}, rpcErr
		}
		res := h.crew.Spawn(ctx, opts)
		if res.Refused != nil {
			return mcp.StructuredToolResult(struct {
				Kind   string           `json:"kind"`
				Code   SpawnRefusalCode `json:"code"`
				Reason string           `json:"reason"`
			}{Kind: "refused", Code: res.Refused.Code, Reason: res.Refused.Reason}, true), nil
		}
		rep, err := h.crew.Next(ctx, res.Agent.ID())
		if err != nil {
			// Cancelled wait leaves any future report unconsumed for `wait`.
			return mcp.ErrorToolResult(err.Error()), nil
		}
		if rep == nil {
			return mcp.StructuredToolResult(res.Agent.Info(), false), nil
		}
		return mcp.StructuredToolResult(rep, false), nil

	case "spawn":
		var args mcpSpawnArgs
		if rpcErr := decodeArgs(&args); rpcErr != nil {
			return mcp.ToolCallResult{}, rpcErr
		}
		opts, rpcErr := args.toSpawnOptions()
		if rpcErr != nil {
			return mcp.ToolCallResult{}, rpcErr
		}
		res := h.crew.Spawn(ctx, opts)
		if res.Refused != nil {
			return mcp.StructuredToolResult(struct {
				Kind   string           `json:"kind"`
				Code   SpawnRefusalCode `json:"code"`
				Reason string           `json:"reason"`
			}{Kind: "refused", Code: res.Refused.Code, Reason: res.Refused.Reason}, true), nil
		}
		return mcp.StructuredToolResult(h.withUnreadNote(res.Agent.Info()), false), nil

	case "send":
		var args struct {
			ID      string   `json:"id"`
			Message string   `json:"message"`
			Images  []string `json:"images"`
			Mode    SendMode `json:"mode"`
		}
		if rpcErr := decodeArgs(&args); rpcErr != nil {
			return mcp.ToolCallResult{}, rpcErr
		}
		ag := h.crew.Get(strings.TrimSpace(args.ID))
		if ag == nil {
			return mcp.StructuredToolResult(SendResult{
				Accepted: false,
				Code:     "not_found",
				Reason:   fmt.Sprintf("unknown subagent `%s`", args.ID),
			}, true), nil
		}
		sr, err := ag.Send(ctx, args.Message, args.Images, args.Mode)
		if err != nil {
			return mcp.ErrorToolResult(err.Error()), nil
		}
		return mcp.StructuredToolResult(sr, !sr.Accepted), nil

	case "wait":
		var args struct {
			IDs       []string `json:"ids"`
			TimeoutMs *int64   `json:"timeoutMs"`
		}
		if rpcErr := decodeArgs(&args); rpcErr != nil {
			return mcp.ToolCallResult{}, rpcErr
		}
		timeout := defaultCrewWaitTimeout
		if args.TimeoutMs != nil {
			if *args.TimeoutMs <= 0 {
				timeout = -1 // immediate check without blocking
			} else {
				timeout = min(time.Duration(*args.TimeoutMs)*time.Millisecond, maxMcpWaitTimeout)
			}
		}
		reports, err := h.crew.Wait(ctx, WaitOptions{IDs: args.IDs, Timeout: timeout})
		if err != nil {
			return mcp.ErrorToolResult(err.Error()), nil
		}
		if reports == nil {
			reports = []SubagentReport{}
		}
		return mcp.StructuredToolResult(struct {
			Reports []SubagentReport `json:"reports"`
		}{Reports: reports}, false), nil

	case "list":
		agents := h.crew.List()
		if agents == nil {
			agents = []SubagentInfo{}
		}
		unread := h.crew.UnreadRefs()
		if unread == nil {
			unread = []UnreadReportRef{}
		}
		return mcp.StructuredToolResult(struct {
			Agents []SubagentInfo    `json:"agents"`
			Unread []UnreadReportRef `json:"unread"`
		}{
			Agents: agents,
			Unread: unread,
		}, false), nil

	case "interrupt":
		var args struct {
			ID string `json:"id"`
		}
		if rpcErr := decodeArgs(&args); rpcErr != nil {
			return mcp.ToolCallResult{}, rpcErr
		}
		ag := h.crew.Get(strings.TrimSpace(args.ID))
		if ag == nil {
			return mcp.ErrorToolResult(fmt.Sprintf("unknown subagent `%s`", args.ID)), nil
		}
		out, err := ag.Interrupt(ctx)
		if err != nil {
			return mcp.ErrorToolResult(err.Error()), nil
		}
		return mcp.StructuredToolResult(out, out.Status != core.ControlAccepted), nil

	case "close":
		var args struct {
			ID string `json:"id"`
		}
		if rpcErr := decodeArgs(&args); rpcErr != nil {
			return mcp.ToolCallResult{}, rpcErr
		}
		ag := h.crew.Get(strings.TrimSpace(args.ID))
		if ag == nil {
			return mcp.ErrorToolResult(fmt.Sprintf("unknown subagent `%s`", args.ID)), nil
		}
		_ = ag.Close(ctx)
		return mcp.StructuredToolResult(ag.Info(), false), nil

	default:
		return mcp.ErrorToolResult(fmt.Sprintf("unknown tool: %s", name)), nil
	}
}

func (h *MCPHandler) withUnreadNote(info SubagentInfo) any {
	unread := h.crew.UnreadRefs()
	if len(unread) == 0 {
		return info
	}
	return struct {
		SubagentInfo
		Unread []UnreadReportRef `json:"unread"`
	}{
		SubagentInfo: info,
		Unread:       unread,
	}
}

// ServeMCPStdio serves an MCPHandler over newline-delimited JSON-RPC on in/out.
// Concurrent requests run in parallel so long `run`/`wait` calls do not block `send`/`interrupt`/`list`,
// `notifications/cancelled` cancels matching in-flight requests without losing unread reports,
// and EOF or ctx cancellation cleanly closes every spawned subagent.
func serveOarMcpStdioImpl(ctx context.Context, in io.Reader, out io.Writer, handler *MCPHandler) error {
	if handler == nil {
		handler = NewMCPHandler(MCPOptions{})
	}
	defer handler.Close(context.Background())

	var (
		writeMu  sync.Mutex
		inflight = make(map[string]context.CancelFunc)
		infMu    sync.Mutex
		wg       sync.WaitGroup
	)
	defer func() {
		infMu.Lock()
		for _, cancel := range inflight {
			cancel()
		}
		infMu.Unlock()
		wg.Wait()
	}()

	writeLine := func(resp *mcp.RpcResponse) {
		if resp == nil {
			return
		}
		raw, err := json.Marshal(resp)
		if err != nil {
			return
		}
		writeMu.Lock()
		_, _ = out.Write(append(raw, '\n'))
		writeMu.Unlock()
	}

	reqKeyOf := func(rawID json.RawMessage) string {
		trimmed := bytes.TrimSpace(rawID)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			return ""
		}
		return string(trimmed)
	}

	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	reqCtx := &mcp.RequestContext{ProtocolVersion: mcp.ProtocolStateless}

	for scanner.Scan() {
		if ctx.Err() != nil {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var probe struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				RequestID json.RawMessage `json:"requestId"`
			} `json:"params"`
		}
		if json.Unmarshal([]byte(line), &probe) == nil && probe.Method == "notifications/cancelled" {
			if key := reqKeyOf(probe.Params.RequestID); key != "" {
				infMu.Lock()
				cancel := inflight[key]
				delete(inflight, key)
				infMu.Unlock()
				if cancel != nil {
					cancel()
				}
			}
			continue
		}

		if json.Unmarshal([]byte(line), &probe) == nil && probe.Method == "initialize" {
			resp := mcp.DispatchLine(ctx, handler, reqCtx, line)
			writeLine(resp)
			continue
		}

		key := reqKeyOf(probe.ID)
		callCtx, callCancel := context.WithCancel(ctx)
		if key != "" {
			infMu.Lock()
			inflight[key] = callCancel
			infMu.Unlock()
		}

		lineCopy := line
		callReqCtx := *reqCtx
		methodCopy := probe.Method
		wg.Go(func() {
			defer func() {
				callCancel()
				if key != "" {
					infMu.Lock()
					delete(inflight, key)
					infMu.Unlock()
				}
			}()
			resp := mcp.DispatchLine(callCtx, handler, &callReqCtx, lineCopy)
			if callCtx.Err() != nil && slices.Contains([]string{"tools/call"}, methodCopy) && ctx.Err() == nil {
				// Client sent notifications/cancelled: suppress answer and leave unread reports intact.
				return
			}
			writeLine(resp)
		})
	}
	return scanner.Err()
}
