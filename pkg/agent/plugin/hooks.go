package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"vibevalley.dev/vibevalley/pkg/agent"

	"github.com/MoeForge/moejs"
	"vibevalley.dev/vibevalley/pkg/agent/ai"
)

// ── Lifecycle Hooks ──────────────────────────────────────────────────────────

func (p *Plugin) OnBeforeTurn(ctx context.Context, hctx *agent.DurableHookCtx) (agent.HookOutcome, error) {
	payload := struct {
		ConversationID string `json:"conversationId"`
		TaskID         string `json:"taskId"`
		Step           int    `json:"step"`
		Iteration      uint32 `json:"iteration"`
		Prompt         string `json:"prompt"`
	}{}
	if hctx != nil {
		payload.ConversationID = hctx.ConversationID
		payload.TaskID = hctx.TaskID
		payload.Step = hctx.Step
		payload.Iteration = hctx.Iteration
		payload.Prompt = hctx.Prompt
	}
	return p.runOutcomeHooks(ctx, "before_turn", payload)
}

func (p *Plugin) OnBeforeTool(ctx context.Context, tctx *agent.ToolCallHookCtx) (agent.HookOutcome, error) {
	payload := struct {
		ToolCallID        string          `json:"toolCallId"`
		ToolName          string          `json:"toolName"`
		Args              json.RawMessage `json:"args"`
		IsMCP             bool            `json:"isMcp"`
		ResolvedNamespace string          `json:"resolvedNamespace,omitempty"`
		ResolvedTool      string          `json:"resolvedTool,omitempty"`
		ResolvedName      string          `json:"resolvedName,omitempty"`
		ResolvedArgs      json.RawMessage `json:"resolvedArgs,omitempty"`
	}{}
	if tctx != nil {
		payload.ToolCallID = tctx.ToolCallID
		payload.ToolName = tctx.ToolName
		payload.Args = tctx.Args
		payload.IsMCP = tctx.IsMCP
		if tctx.ToolName == GatewayToolCallName {
			if ns, tool, rargs, ok := ResolveCallIdentity(tctx.Args); ok {
				payload.ResolvedNamespace = ns
				payload.ResolvedTool = tool
				payload.ResolvedName = ns + "/" + tool
				payload.ResolvedArgs = rargs
			}
		}
	}
	if len(payload.Args) == 0 {
		payload.Args = json.RawMessage("{}")
	}
	return p.runOutcomeHooks(ctx, "before_tool", payload)
}

func (p *Plugin) OnAfterTool(ctx context.Context, tctx *agent.ToolCallHookCtx) (agent.HookOutcome, error) {
	payload := struct {
		ToolCallID        string          `json:"toolCallId"`
		ToolName          string          `json:"toolName"`
		Args              json.RawMessage `json:"args"`
		OutputText        string          `json:"outputText,omitempty"`
		IsError           bool            `json:"isError,omitempty"`
		ResolvedNamespace string          `json:"resolvedNamespace,omitempty"`
		ResolvedTool      string          `json:"resolvedTool,omitempty"`
		ResolvedName      string          `json:"resolvedName,omitempty"`
		ResolvedArgs      json.RawMessage `json:"resolvedArgs,omitempty"`
	}{}
	if tctx != nil {
		payload.ToolCallID = tctx.ToolCallID
		payload.ToolName = tctx.ToolName
		payload.Args = tctx.Args
		if tctx.ToolName == GatewayToolCallName {
			if ns, tool, rargs, ok := ResolveCallIdentity(tctx.Args); ok {
				payload.ResolvedNamespace = ns
				payload.ResolvedTool = tool
				payload.ResolvedName = ns + "/" + tool
				payload.ResolvedArgs = rargs
			}
		}
		if tctx.Output != nil {
			payload.OutputText = tctx.Output.Text
			payload.IsError = tctx.Output.IsError
		}
	}
	if len(payload.Args) == 0 {
		payload.Args = json.RawMessage("{}")
	}
	return p.runOutcomeHooks(ctx, "after_tool", payload)
}

func (p *Plugin) OnBeforeCompact(ctx context.Context, cctx *agent.CompactCtx) (agent.HookOutcome, error) {
	payload := struct {
		ConversationID  string `json:"conversationId"`
		EstimatedTokens int    `json:"estimatedTokens"`
	}{}
	if cctx != nil {
		payload.ConversationID = cctx.ConversationID
		payload.EstimatedTokens = cctx.EstimatedTokens
	}
	return p.runOutcomeHooks(ctx, "before_compact", payload)
}

func (p *Plugin) OnAfterRun(ctx context.Context, rctx *agent.RunEndCtx) (agent.HookOutcome, error) {
	payload := struct {
		ConversationID       string `json:"conversationId"`
		LastOutput           string `json:"lastOutput"`
		MaxIterationsReached bool   `json:"maxIterationsReached"`
	}{}
	if rctx != nil {
		payload.MaxIterationsReached = rctx.MaxIterationsReached
		if rctx.Hook != nil {
			payload.ConversationID = rctx.Hook.ConversationID
			payload.LastOutput = rctx.Hook.LastOutput
		}
	}
	return p.runOutcomeHooks(ctx, "after_run", payload)
}

func (p *Plugin) OnContext(ctx context.Context, hctx *agent.DurableHookCtx, messages *[]agent.AgentMessage) error {
	handlers := p.hooks["context"]
	if len(handlers) == 0 || messages == nil {
		return nil
	}
	payload := struct {
		ConversationID string `json:"conversationId"`
		Step           int    `json:"step"`
		MessageCount   int    `json:"messageCount"`
	}{MessageCount: len(*messages)}
	if hctx != nil {
		payload.ConversationID = hctx.ConversationID
		payload.Step = hctx.Step
	}
	raw, _ := json.Marshal(payload)

	type contextPatchDTO struct {
		AppendSystem string `json:"appendSystem,omitempty"`
	}
	var patches []contextPatchDTO
	err := p.runOnActor(ctx, func(rt *moejs.Runtime) error {
		evVal, err := rt.ParseJSON(raw)
		if err != nil {
			return err
		}
		for _, fn := range handlers {
			res, err := rt.CallFunction(fn, moejs.Undefined(), evVal)
			if err != nil {
				return formatMoEJSErr(rt, err)
			}
			if res.IsUndefined() || res.IsNull() {
				continue
			}
			enc, err := rt.AppendJSON(nil, res)
			if err != nil {
				return err
			}
			var patch contextPatchDTO
			if json.Unmarshal(enc, &patch) == nil && strings.TrimSpace(patch.AppendSystem) != "" {
				patches = append(patches, patch)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, patch := range patches {
		msg := agent.NewAgentMessage("vivian.plugin.context", ai.UserMessage(patch.AppendSystem))
		msg.IsDeltaSystem = true
		*messages = append(*messages, msg)
	}
	return nil
}

func (p *Plugin) runOutcomeHooks(ctx context.Context, event string, payload any) (agent.HookOutcome, error) {
	handlers := p.hooks[event]
	if len(handlers) == 0 {
		return agent.OutcomeContinue(), nil
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return agent.OutcomeContinue(), err
	}

	type hookResultDTO struct {
		Action      string          `json:"action"`
		Reason      string          `json:"reason"`
		Overridable bool            `json:"overridable"`
		Signal      string          `json:"signal"`
		UntilMS     *int64          `json:"untilMs"`
		Feedback    json.RawMessage `json:"feedback"`
	}
	outcome := agent.OutcomeContinue()
	err = p.runOnActor(ctx, func(rt *moejs.Runtime) error {
		evVal, err := rt.ParseJSON(raw)
		if err != nil {
			return err
		}
		for _, fn := range handlers {
			res, err := rt.CallFunction(fn, moejs.Undefined(), evVal)
			if err != nil {
				return formatMoEJSErr(rt, err)
			}
			if res.IsUndefined() || res.IsNull() {
				continue
			}
			enc, err := rt.AppendJSON(nil, res)
			if err != nil {
				return err
			}
			var dto hookResultDTO
			if err := json.Unmarshal(enc, &dto); err != nil {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(dto.Action)) {
			case "", "continue":
				continue
			case "deny":
				outcome = agent.OutcomeDeny(dto.Reason, dto.Overridable)
				return nil
			case "park":
				outcome = agent.OutcomePark(dto.Signal, dto.UntilMS)
				return nil
			case "retry":
				outcome = agent.OutcomeRetry(dto.Feedback)
				return nil
			}
		}
		return nil
	})
	if err != nil {
		return agent.OutcomeContinue(), err
	}
	return outcome, nil
}

// ── Module Compilation & Jailed ESM Linking ──────────────────────────────────

func compilePluginModule(ctx context.Context, relName, src string) (*moejs.Module, error) {
	lower := strings.ToLower(relName)
	code := src
	isTS := strings.HasSuffix(lower, ".ts")
	if strings.HasSuffix(lower, ".json") {
		quoted, err := json.Marshal(strings.TrimSpace(src))
		if err != nil {
			return nil, err
		}
		code = "export default JSON.parse(" + string(quoted) + ");\n"
		isTS = false
	}
	mod, err := moejs.CompileWith(relName, code, moejs.CompileOptions{
		TypeScript: isTS,
		Context:    ctx,
	})
	if err != nil {
		return nil, fmt.Errorf("compile %s: %w", relName, err)
	}
	return mod, nil
}

func linkPluginGraph(ctx context.Context, absDir string, entry *moejs.Module) (*moejs.Module, error) {
	cache := make(map[string]*moejs.Module)
	resolver := func(ref moejs.Referrer, spec string) (*moejs.Module, error) {
		if spec == "vivian:sdk" {
			if m, ok := cache[spec]; ok {
				return m, nil
			}
			m, err := compilePluginModule(ctx, "vivian.d.ts", embeddedVivianDTS)
			if err != nil {
				return nil, err
			}
			cache[spec] = m
			return m, nil
		}
		if absDir == "" {
			return nil, fmt.Errorf("cannot resolve import %q without a plugin directory", spec)
		}
		if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
			return nil, fmt.Errorf("external import %q is disallowed inside Vivian plugins (use relative imports)", spec)
		}
		refDir := absDir
		if ref != nil && ref.Name() != "" {
			refDir = filepath.Dir(filepath.Join(absDir, filepath.FromSlash(ref.Name())))
		}
		target, relPath, err := resolveJailedPluginFile(absDir, refDir, spec)
		if err != nil {
			return nil, err
		}
		if m, ok := cache[relPath]; ok {
			return m, nil
		}
		raw, err := os.ReadFile(target)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", relPath, err)
		}
		m, err := compilePluginModule(ctx, relPath, string(raw))
		if err != nil {
			return nil, err
		}
		cache[relPath] = m
		return m, nil
	}
	return moejs.Link(entry, resolver)
}

func resolveJailedPluginFile(absRoot, refDir, spec string) (string, string, error) {
	base := filepath.Clean(filepath.Join(refDir, filepath.FromSlash(spec)))
	candidates := []string{base}
	if filepath.Ext(base) == "" {
		candidates = append(candidates,
			base+".ts", base+".js", base+".json",
			filepath.Join(base, "index.ts"), filepath.Join(base, "index.js"),
		)
	} else if stem, ok := strings.CutSuffix(base, ".js"); ok {
		candidates = append(candidates, stem+".ts")
	}
	for _, cand := range candidates {
		clean := filepath.Clean(cand)
		if !isWithinDir(absRoot, clean) {
			return "", "", fmt.Errorf("import %q escapes plugin root", spec)
		}
		if info, err := os.Stat(clean); err == nil && !info.IsDir() {
			rel, _ := filepath.Rel(absRoot, clean)
			return clean, filepath.ToSlash(rel), nil
		}
	}
	return "", "", fmt.Errorf("module %q not found inside plugin directory", spec)
}

func formatMoEJSErr(rt *moejs.Runtime, err error) error {
	if exc, ok := err.(*moejs.Exception); ok && rt != nil {
		if st := strings.TrimSpace(rt.StackTrace(exc)); st != "" {
			return fmt.Errorf("%w\n%s", err, st)
		}
	}
	return err
}
