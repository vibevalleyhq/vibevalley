package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/oar/mcp"
)

func acpError(contextStr string, err *core.JSONRPCError) string {
	return err.Format(contextStr)
}

func isAuthRequired(flavor AcpFlavor, err *core.JSONRPCError) bool {
	if err == nil {
		return false
	}
	code := err.Code
	switch flavor {
	case FlavorAntigravity:
		return isAntigravityAuthError(&code, err.Message, err.Data)
	default:
		return code == -32000
	}
}

// rpcReply holds the outcome of a JSON-RPC 2.0 request.
type rpcReply struct {
	result json.RawMessage
	err    *core.JSONRPCError
	ioErr  error
}

// permissionOutcomeWire models ACP `RequestPermissionOutcome`.
type permissionOutcomeWire struct {
	Outcome  string  `json:"outcome"`
	OptionID string  `json:"optionId,omitempty"`
	Meta     jsonObj `json:"_meta,omitempty"`
}

// permissionResponseWire models ACP `RequestPermissionResponse`.
type permissionResponseWire struct {
	Outcome permissionOutcomeWire `json:"outcome"`
	Meta    jsonObj               `json:"_meta,omitempty"`
}

func cancelledPermissionResponse() permissionResponseWire {
	return permissionResponseWire{
		Outcome: permissionOutcomeWire{Outcome: "cancelled"},
	}
}

func selectedPermissionResponse(optionID string, meta jsonObj) permissionResponseWire {
	return permissionResponseWire{
		Outcome: permissionOutcomeWire{
			Outcome:  "selected",
			OptionID: optionID,
			Meta:     meta,
		},
		Meta: meta,
	}
}

// permissionResponder sends exactly one JSON-RPC response for a `session/request_permission`.
type permissionResponder struct {
	conn      *jsonRPCConn
	id        json.RawMessage
	responded atomic.Bool
}

func (r *permissionResponder) respond(resp permissionResponseWire) error {
	if r == nil || r.conn == nil {
		return nil
	}
	if !r.responded.CompareAndSwap(false, true) {
		return nil
	}
	return r.conn.sendResponse(r.id, mustMarshalJSON(resp), nil)
}

// AgentSupportsHttpMcp reports whether an ACP `initialize` result or `agentCapabilities`
// object advertises HTTP MCP support (ACP v2 `session.mcp.http` or ACP v1 `mcpCapabilities.http`).
func AgentSupportsHttpMcp(caps json.RawMessage) bool {
	if isJSONNull(caps) {
		return false
	}
	target := caps
	if obj := decodeJSONObj(caps); obj != nil {
		if nested, ok := obj["agentCapabilities"]; ok && !isJSONNull(nested) {
			target = nested
		}
	}
	if v, ok := jsonPointer(target, "/session/mcp/http"); ok && !isJSONNull(v) {
		if b, isBool := decodeJSONBool(v); !isBool || b {
			return true
		}
	}
	if v, ok := jsonPointer(target, "/mcpCapabilities/http"); ok {
		if b, isBool := decodeJSONBool(v); isBool && b {
			return true
		}
	}
	return false
}

type acpKVWire struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type acpStdioV1Wire struct {
	Name    string      `json:"name"`
	Command string      `json:"command"`
	Args    []string    `json:"args"`
	Env     []acpKVWire `json:"env"`
}

type acpStdioV2Wire struct {
	Type    string      `json:"type"`
	Name    string      `json:"name"`
	Command string      `json:"command"`
	Args    []string    `json:"args"`
	Env     []acpKVWire `json:"env"`
}

type acpSkillsMetaWire struct {
	Scheme string `json:"scheme"`
}

type acpHTTPWire struct {
	Type    string      `json:"type"`
	Name    string      `json:"name"`
	URL     string      `json:"url"`
	Headers []acpKVWire `json:"headers"`
	Meta    jsonObj     `json:"_meta,omitempty"`
}

func encodeOneAcpMcpServer(flavor AcpFlavor, srv core.McpServer) (json.RawMessage, error) {
	isHTTP := srv.Kind == core.McpServerHttp || (srv.Kind == 0 && srv.URL != "")
	if !isHTTP {
		if strings.TrimSpace(srv.Name) == "" || strings.TrimSpace(srv.Command) == "" {
			return nil, core.ProtocolError("ACP stdio MCP server requires non-empty name and command")
		}
		args := srv.Args
		if args == nil {
			args = []string{}
		}
		envEntries := make([]acpKVWire, 0, len(srv.Env))
		for _, kv := range srv.Env {
			envEntries = append(envEntries, acpKVWire{Name: kv.Key, Value: kv.Value})
		}
		if flavor == FlavorAntigravity {
			return mustMarshalJSON(acpStdioV2Wire{
				Type:    "stdio",
				Name:    srv.Name,
				Command: srv.Command,
				Args:    args,
				Env:     envEntries,
			}), nil
		}
		return mustMarshalJSON(acpStdioV1Wire{
			Name:    srv.Name,
			Command: srv.Command,
			Args:    args,
			Env:     envEntries,
		}), nil
	}

	if strings.TrimSpace(srv.Name) == "" || strings.TrimSpace(srv.URL) == "" {
		return nil, core.ProtocolError("ACP HTTP MCP server requires non-empty name and url")
	}
	headerEntries := make([]acpKVWire, 0, len(srv.Headers))
	isStateless := false
	for _, kv := range srv.Headers {
		if strings.EqualFold(kv.Key, mcp.HeaderProtocolVersion) {
			if strings.TrimSpace(kv.Value) == mcp.ProtocolStateless {
				isStateless = true
			}
			// Standard ACP v1 MCP clients (e.g. @modelcontextprotocol/sdk in dsh) manage
			// MCP-Protocol-Version dynamically per request; injecting a static header causes
			// initialize version mismatches and duplicate comma-joined headers.
			if flavor != FlavorAntigravity {
				continue
			}
		}
		headerEntries = append(headerEntries, acpKVWire{Name: kv.Key, Value: kv.Value})
	}
	var meta jsonObj
	if isStateless {
		meta = jsonObj{
			mcp.MetaProtocolVersion: mustMarshalJSON(mcp.ProtocolStateless),
			mcp.ExtSkills: mustMarshalJSON(acpSkillsMetaWire{
				Scheme: mcp.SkillURIScheme,
			}),
		}
	}
	return mustMarshalJSON(acpHTTPWire{
		Type:    "http",
		Name:    srv.Name,
		URL:     srv.URL,
		Headers: headerEntries,
		Meta:    meta,
	}), nil
}

// EncodeAcpMcpServers encodes OAR McpServer specs into ACP `mcpServers` entries for the given flavor.
func EncodeAcpMcpServers(flavor AcpFlavor, servers []core.McpServer) ([]json.RawMessage, error) {
	out := make([]json.RawMessage, 0, len(servers))
	for _, srv := range servers {
		encoded, err := encodeOneAcpMcpServer(flavor, srv)
		if err != nil {
			return nil, err
		}
		out = append(out, encoded)
	}
	return out, nil
}

// EncodeAcpMcpServerConfigs encodes OAR McpServer specs into ACP `mcpServers` entries,
// omitting HTTP servers when supportsHttp is false.
func EncodeAcpMcpServerConfigs(servers []core.McpServer, supportsHttp bool) []json.RawMessage {
	out := make([]json.RawMessage, 0, len(servers))
	for _, srv := range servers {
		isHTTP := srv.Kind == core.McpServerHttp || (srv.Kind == 0 && srv.URL != "")
		if isHTTP && !supportsHttp {
			continue
		}
		encoded, err := encodeOneAcpMcpServer(FlavorGeneric, srv)
		if err != nil {
			continue
		}
		out = append(out, encoded)
	}
	return out
}

// ---- JSON-RPC 2.0 connection over LineChild ---------------------------------

type jsonRPCConn struct {
	child        *core.LineChild
	pendingCalls *core.PendingRPCCalls[string, rpcReply]
}

func newJSONRPCConn(child *core.LineChild) *jsonRPCConn {
	return &jsonRPCConn{
		child:        child,
		pendingCalls: core.NewPendingRPCCalls[string, rpcReply](),
	}
}

func (c *jsonRPCConn) sendNotification(method string, params json.RawMessage) error {
	return c.child.WriteJSON(core.JSONRPCNotification{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
	})
}

func (c *jsonRPCConn) sendResponse(id json.RawMessage, result json.RawMessage, errObj *core.JSONRPCError) error {
	return c.child.WriteJSON(core.JSONRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
		Error:   errObj,
	})
}

func (c *jsonRPCConn) sendRequest(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, *core.JSONRPCError, error) {
	id := c.pendingCalls.NextSeq()
	key := core.NumericJSONRPCIDKey(id)
	ch, cleanup := c.pendingCalls.Register(key)
	defer cleanup()

	if err := c.child.WriteJSON(core.JSONRPCRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	}); err != nil {
		return nil, nil, err
	}

	select {
	case rep := <-ch:
		if rep.ioErr != nil {
			return nil, nil, rep.ioErr
		}
		if rep.err != nil {
			return nil, rep.err, nil
		}
		return rep.result, nil, nil
	case <-ctx.Done():
		return nil, nil, core.IoError(ctx.Err().Error())
	}
}

func (c *jsonRPCConn) sendRequestAsync(method string, params json.RawMessage, onResult func(rpcReply)) error {
	id := c.pendingCalls.NextSeq()
	key := core.NumericJSONRPCIDKey(id)
	cleanup := c.pendingCalls.RegisterCallback(key, onResult)

	if err := c.child.WriteJSON(core.JSONRPCRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	}); err != nil {
		cleanup()
		return err
	}
	return nil
}

func (c *jsonRPCConn) dispatchLine(ctx context.Context, shared *acpShared, line string) {
	env, err := core.DecodeJSONRPCEnvelope([]byte(line))
	if err != nil {
		slog.Warn("acp: ignoring non-JSON-RPC line", "runtime_id", shared.runtimeID, "line_len", len(line))
		return
	}
	switch {
	case env.IsNotification():
		switch env.Method {
		case "session/update":
			shared.onUpdate(ctx, line, env.Params)
		case OpencodeChildUpdateMethod:
			shared.onOpencodeChildUpdate(ctx, line, env.Params)
		}
	case env.IsRequest():
		if env.Method == "session/request_permission" {
			resp := &permissionResponder{conn: c, id: cloneRaw(env.ID)}
			shared.onPermission(env.Params, resp)
			return
		}
		_ = c.sendResponse(env.ID, nil, &core.JSONRPCError{
			Code:    -32601,
			Message: fmt.Sprintf("method not found: %s", env.Method),
		})
	case env.IsResponse():
		key := core.CanonicalJSONRPCIDKey(env.ID)
		c.pendingCalls.Resolve(key, rpcReply{
			result: env.Result,
			err:    env.DecodeError(),
		})
	}
}

func (c *jsonRPCConn) failPending(err error) {
	c.pendingCalls.ResolveAllWith(func(_ string) rpcReply {
		return rpcReply{ioErr: err}
	})
}

type acpSystemPromptBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type acpSystemPromptWire struct {
	Mode    string                 `json:"mode"`
	Content []acpSystemPromptBlock `json:"content"`
}

type acpNewSessionParams struct {
	Cwd          string               `json:"cwd"`
	McpServers   []json.RawMessage    `json:"mcpServers"`
	SystemPrompt *acpSystemPromptWire `json:"systemPrompt,omitempty"`
	Meta         jsonObj              `json:"_meta,omitempty"`
}

type acpResumeOrLoadParams struct {
	SessionID    string               `json:"sessionId"`
	Cwd          string               `json:"cwd"`
	McpServers   []json.RawMessage    `json:"mcpServers"`
	SystemPrompt *acpSystemPromptWire `json:"systemPrompt,omitempty"`
	Meta         jsonObj              `json:"_meta,omitempty"`
}

type acpGenericInitParams struct {
	ProtocolVersion    int               `json:"protocolVersion"`
	ClientCapabilities agyInitClientCaps `json:"clientCapabilities"`
	ClientInfo         acpClientInfo     `json:"clientInfo"`
}

func dispatchPrompt(ctx context.Context, conn *jsonRPCConn, shared *acpShared, sessionID string, blocks []json.RawMessage) error {
	params := mustMarshalJSON(struct {
		SessionID string            `json:"sessionId"`
		Prompt    []json.RawMessage `json:"prompt"`
	}{
		SessionID: sessionID,
		Prompt:    blocks,
	})
	start := shared.turn.BeginPrompt()
	if shared.flavor == FlavorAntigravity && start.IsFirst {
		var startIdx *int64
		if dbPath := shared.getDBPath(); dbPath != "" {
			if idx, ok := LatestStepIndex(ctx, dbPath); ok {
				startIdx = &idx
			} else if _, err := os.Stat(dbPath); os.IsNotExist(err) {
				negOne := int64(-1)
				startIdx = &negOne
			}
		}
		shared.turnStartStepMu.Lock()
		shared.turnStartStepIdx = startIdx
		shared.turnStartStepMu.Unlock()
	}

	err := conn.sendRequestAsync("session/prompt", params, func(rep rpcReply) {
		if rep.ioErr != nil || rep.err != nil {
			outcome := shared.turn.OnPromptErr()
			if outcome.Kind == PromptErrFinish {
				reason := core.StopError
				var msg *string
				if outcome.AbortWanted {
					reason = core.StopAborted
				} else if rep.err != nil {
					m := acpError("session/prompt", rep.err)
					msg = &m
				} else if rep.ioErr != nil {
					m := fmt.Sprintf("session/prompt: %v", rep.ioErr)
					msg = &m
				}
				shared.turnFinished(reason, msg)
			}
			return
		}
		reply := rep.result
		rawStop, _ := strOf(reply, "stopReason")
		if sc := shared.corePtr.Load(); sc != nil {
			frame := sc.RecordRaw("session/prompt_result", nil, string(reply), reply)
			frame.Close()
		}
		switch shared.flavor {
		case FlavorGeneric:
			outcome := shared.turn.OnPromptOk(false)
			if outcome.Kind == PromptOkFinish {
				reason, errMsg := StopReasonFromReply(reply)
				shared.turnFinished(reason, errMsg)
			}
		case FlavorAntigravity:
			if shared.turn.TryFinishSteeredPrompt() {
				return
			}
			reason, errMsg := StopReasonFromReply(reply)
			shared.backgroundMu.Lock()
			hasOpenBg := shared.background.HasOpen()
			shared.backgroundMu.Unlock()
			checkSilent := rawStop == "end_turn" || rawStop == "refusal"
			if checkSilent {
				reason, errMsg = shared.checkSilentError(ctx, reason, errMsg, !hasOpenBg)
			} else if !hasOpenBg {
				shared.turnStartStepMu.Lock()
				shared.turnStartStepIdx = nil
				shared.turnStartStepMu.Unlock()
			}
			shared.backgroundMu.Lock()
			stillOpenBg := shared.background.HasOpen()
			shared.backgroundMu.Unlock()
			mayDetach := reason == core.StopCompleted && stillOpenBg
			outcome := shared.turn.OnPromptOk(mayDetach)
			if outcome.Kind == PromptOkFinish {
				shared.turnStartStepMu.Lock()
				shared.turnStartStepIdx = nil
				shared.turnStartStepMu.Unlock()
				shared.turnFinished(reason, errMsg)
			}
		}
	})
	if err != nil {
		shared.turn.RollbackPrompt()
		return err
	}
	return nil
}

func runConnection(
	shared *acpShared,
	child *core.LineChild,
	incoming <-chan string,
	opts core.SessionOptions,
	probeModels bool,
	ready chan<- openResult,
) {
	connCtx, connCancel := context.WithCancel(context.Background())
	defer connCancel()

	conn := newJSONRPCConn(child)
	readerDone := make(chan struct{})
	shared.tasks.Go("oar.acp_reader", func(_ context.Context) {
		defer close(readerDone)
		for line := range incoming {
			conn.dispatchLine(connCtx, shared, line)
		}
		conn.failPending(core.IoError(fmt.Sprintf("%s closed the connection", shared.runtimeID)))
	})

	var connErr error
	opened, err := handshake(connCtx, conn, shared, &opts, probeModels)
	if err != nil {
		select {
		case ready <- openResult{err: err}:
		default:
		}
	} else {
		connErr = serveACPConnection(connCtx, conn, shared, opened, readerDone, ready)
	}

	shared.markConnClosed()
	childErr := shared.proc.StderrText()
	message := fmt.Sprintf("%s closed the connection", shared.runtimeID)
	if connErr != nil {
		message = fmt.Sprintf("%s connection failed: %v", shared.runtimeID, connErr)
	}
	core.AppendStderr(&message, childErr)
	if authMsg := shared.getAuthNotice(); authMsg != "" {
		select {
		case ready <- openResult{err: core.NotAvailableError(authMsg)}:
		default:
		}
	} else {
		select {
		case ready <- openResult{err: core.ProtocolError(message)}:
		default:
		}
	}
	killCtx, killCancel := context.WithTimeout(context.Background(), 3*time.Second)
	shared.proc.KillChild(killCtx)
	killCancel()
	<-readerDone
	shared.proc.FinishExit(shared.corePtr.Load(), message)
}

func serveACPConnection(
	connCtx context.Context,
	conn *jsonRPCConn,
	shared *acpShared,
	opened *openedSession,
	readerDone <-chan struct{},
	ready chan<- openResult,
) error {
	sessionID := opened.sessionID
	shared.setAcpSessionID(sessionID)
	if opened.title != nil {
		shared.setSessionTitle(*opened.title, true)
	}
	shared.availableModesMu.Lock()
	shared.availableModes = append([]string(nil), opened.availableModes...)
	shared.availableModesMu.Unlock()
	shared.configOptionsMu.Lock()
	shared.configOptions = append([]json.RawMessage(nil), opened.configOptions...)
	shared.configOptionsMu.Unlock()
	shared.imageInput.Store(opened.imageInput)

	select {
	case ready <- openResult{opened: opened}:
	case <-readerDone:
	}

	for {
		select {
		case <-readerDone:
			return nil
		case cmd := <-shared.commands:
			done, err := handleACPCommand(connCtx, conn, shared, sessionID, cmd)
			if done || err != nil {
				return err
			}
		}
	}
}

func handleACPCommand(connCtx context.Context, conn *jsonRPCConn, shared *acpShared, sessionID string, cmd command) (bool, error) {
	switch cmd.kind {
	case cmdPrompt:
		return false, dispatchPrompt(connCtx, conn, shared, sessionID, cmd.blocks)
	case cmdSteer:
		return false, handleACPSteer(connCtx, conn, shared, sessionID, cmd)
	case cmdSetConfig:
		cfgCtx, cfgCancel := context.WithTimeout(connCtx, configTimeout)
		outcome := applyLiveConfig(cfgCtx, conn, shared, sessionID, cmd.model, cmd.effort, cmd.permissionMode)
		cfgCancel()
		if cmd.reply != nil {
			select {
			case cmd.reply <- outcome:
			default:
			}
		}
		return false, nil
	case cmdCancel:
		shared.cancelPending()
		shared.backgroundMu.Lock()
		shared.background.Clear()
		shared.backgroundMu.Unlock()
		cancelOutcome := shared.turn.OnCancel()
		cancelParams := mustMarshalJSON(struct {
			SessionID string `json:"sessionId"`
		}{SessionID: sessionID})
		if err := conn.sendNotification("session/cancel", cancelParams); err != nil {
			return false, err
		}
		if cancelOutcome == CancelFinishAborted {
			shared.turnFinished(core.StopAborted, nil)
		}
		return false, nil
	case cmdShutdown:
		return true, nil
	}
	return false, nil
}

func handleACPSteer(connCtx context.Context, conn *jsonRPCConn, shared *acpShared, sessionID string, cmd command) error {
	switch {
	case shared.flavor == FlavorAntigravity:
		return dispatchPrompt(connCtx, conn, shared, sessionID, cmd.blocks)
	case shared.opencodeV2Steer.Load():
		outcome := dispatchOpencodeV2Steer(connCtx, conn, sessionID, cmd.blocks)
		if cmd.reply != nil {
			select {
			case cmd.reply <- outcome:
			default:
			}
		}
		return nil
	default:
		params := mustMarshalJSON(struct {
			SessionID string            `json:"sessionId"`
			Prompt    []json.RawMessage `json:"prompt"`
		}{
			SessionID: sessionID,
			Prompt:    cmd.blocks,
		})
		return conn.sendNotification("session/steer", params)
	}
}
