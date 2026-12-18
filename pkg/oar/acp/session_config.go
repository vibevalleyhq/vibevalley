package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync/atomic"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

func sendSetConfigOption(ctx context.Context, conn *jsonRPCConn, sessionID, configID, value string) (json.RawMessage, *core.JSONRPCError, error) {
	params := mustMarshalJSON(struct {
		SessionID string `json:"sessionId"`
		ConfigID  string `json:"configId"`
		Value     string `json:"value"`
	}{
		SessionID: sessionID,
		ConfigID:  configID,
		Value:     value,
	})
	return conn.sendRequest(ctx, "session/set_config_option", params)
}

func sendSetMode(ctx context.Context, conn *jsonRPCConn, sessionID, modeID string) (*core.JSONRPCError, error) {
	params := mustMarshalJSON(struct {
		SessionID string `json:"sessionId"`
		ModeID    string `json:"modeId"`
	}{
		SessionID: sessionID,
		ModeID:    modeID,
	})
	_, rErr, ioErr := conn.sendRequest(ctx, "session/set_mode", params)
	return rErr, ioErr
}

func sendSetModel(ctx context.Context, conn *jsonRPCConn, sessionID, modelID string) (*core.JSONRPCError, error) {
	params := mustMarshalJSON(struct {
		SessionID string `json:"sessionId"`
		ModelID   string `json:"modelId"`
	}{
		SessionID: sessionID,
		ModelID:   modelID,
	})
	_, rErr, ioErr := conn.sendRequest(ctx, "session/set_model", params)
	return rErr, ioErr
}

func applyWireMode(ctx context.Context, conn *jsonRPCConn, sessionID string, modes []string, modeOption json.RawMessage, hasModeOption bool, wireMode string) error {
	if slices.Contains(modes, wireMode) {
		rErr, ioErr := sendSetMode(ctx, conn, sessionID, wireMode)
		if ioErr != nil {
			return core.UnsupportedError("permission_mode", ioErr.Error())
		}
		if rErr != nil {
			return core.UnsupportedError("permission_mode", acpError("the agent refused the mode", rErr))
		}
		return nil
	}
	if hasModeOption {
		if configID, ok := strOf(modeOption, "id"); ok {
			_, rErr, ioErr := sendSetConfigOption(ctx, conn, sessionID, configID, wireMode)
			if ioErr != nil {
				return core.UnsupportedError("permission_mode", ioErr.Error())
			}
			if rErr != nil {
				return core.UnsupportedError("permission_mode", acpError("the agent refused the mode", rErr))
			}
			return nil
		}
	}
	rErr, ioErr := sendSetMode(ctx, conn, sessionID, wireMode)
	if ioErr != nil {
		return core.UnsupportedError("permission_mode", ioErr.Error())
	}
	if rErr != nil {
		return core.UnsupportedError("permission_mode", acpError("the agent refused the mode", rErr))
	}
	return nil
}

func handshake(ctx context.Context, conn *jsonRPCConn, shared *acpShared, opts *core.SessionOptions, probeModels bool) (*openedSession, error) {
	h := &acpHandshaker{
		ctx:         ctx,
		conn:        conn,
		shared:      shared,
		opts:        opts,
		probeModels: probeModels,
		name:        shared.runtimeID,
	}
	if err := h.initialize(); err != nil {
		return nil, err
	}
	if err := h.authenticateIfNeeded(); err != nil {
		return nil, err
	}
	meta, sysPrompt, err := h.resolveSystemPrompt()
	if err != nil {
		return nil, err
	}
	mcpServers, err := EncodeAcpMcpServers(shared.flavor, opts.McpServers)
	if err != nil {
		return nil, err
	}
	if err := h.openSession(mcpServers, sysPrompt, meta); err != nil {
		return nil, err
	}
	h.probeModelEfforts()
	modelPtr, err := h.applyInitialModelAndEffort()
	if err != nil {
		return nil, err
	}
	availableModes, err := h.applyInitialPermissionMode()
	if err != nil {
		return nil, err
	}
	return h.buildOpenedSession(modelPtr, availableModes), nil
}

type acpHandshaker struct {
	ctx                    context.Context
	conn                   *jsonRPCConn
	shared                 *acpShared
	opts                   *core.SessionOptions
	probeModels            bool
	name                   string
	initReply              json.RawMessage
	capabilities           json.RawMessage
	imageInput             bool
	steerSupportedOverride *bool
	attributionOverride    core.AttributionTier
	sessionID              string
	sessionReply           json.RawMessage
	configOptions          []json.RawMessage
	probedModels           []core.ModelInfo
	hasProbed              bool
}

func (h *acpHandshaker) initialize() error {
	var params json.RawMessage
	if h.shared.flavor == FlavorAntigravity {
		params = antigravityInitializeParams()
	} else {
		var initMeta jsonObj
		if IsOpencodeRuntime(h.shared.runtimeID) {
			initMeta = jsonObj{OpencodeChildUpdatesCap: mustMarshalJSON(true)}
		}
		params = mustMarshalJSON(acpGenericInitParams{
			ProtocolVersion: 1,
			ClientCapabilities: agyInitClientCaps{
				FS:       agyInitFS{ReadTextFile: false, WriteTextFile: false},
				Terminal: false,
				Meta:     initMeta,
			},
			ClientInfo: acpClientInfo{Name: "vibevalley", Title: "VibeValley", Version: clientVersionStr},
		})
	}
	res, rErr, ioErr := h.conn.sendRequest(h.ctx, "initialize", params)
	if ioErr != nil {
		return core.ProtocolError(fmt.Sprintf("initialize: %v", ioErr))
	}
	if rErr != nil {
		return core.ProtocolError(acpError("initialize", rErr))
	}
	h.initReply = res
	if IsOpencodeRuntime(h.shared.runtimeID) {
		adv := OpencodeSteeringAdvertised(h.initReply)
		h.shared.opencodeV2Steer.Store(adv)
		h.steerSupportedOverride = &adv
		h.attributionOverride = core.AttributionNested
	}
	h.capabilities = json.RawMessage("null")
	if initObj := decodeJSONObj(h.initReply); initObj != nil {
		if c, ok := initObj["agentCapabilities"]; ok {
			h.capabilities = c
		}
	}
	if imgRaw, ok := jsonPointer(h.capabilities, "/promptCapabilities/image"); ok {
		if b, isBool := decodeJSONBool(imgRaw); isBool && b {
			h.imageInput = true
		}
	}
	return nil
}

func (h *acpHandshaker) sessionCapability(key string) bool {
	v, ok := jsonPointer(h.capabilities, "/sessionCapabilities/"+key)
	return ok && !isJSONNull(v)
}

func (h *acpHandshaker) authError(contextStr string, rErr *core.JSONRPCError) error {
	var methods []string
	if obj := decodeJSONObj(h.initReply); obj != nil {
		for _, m := range decodeJSONArray(obj["authMethods"]) {
			if n, ok := strOf(m, "name"); ok {
				methods = append(methods, n)
			} else if id, ok := strOf(m, "id"); ok {
				methods = append(methods, id)
			}
		}
	}
	hint := "Log in with the agent's own CLI first."
	if h.shared.flavor == FlavorAntigravity {
		hint = "Run `agy acp --login` first."
	}
	return core.NotAvailableError(fmt.Sprintf(
		"%s needs a login before it can open a session (%s): %s (methods: %s). %s",
		h.name, contextStr, rErr.Message, strings.Join(methods, ", "), hint,
	))
}

func (h *acpHandshaker) authenticateIfNeeded() error {
	if h.shared.flavor != FlavorAntigravity {
		return nil
	}
	methodID, ok := pickAntigravityAuthMethod(h.initReply, h.opts.Env, h.opts.BaseEnv, h.opts.HasBaseEnv)
	if !ok {
		return nil
	}
	authParams := mustMarshalJSON(struct {
		MethodID string `json:"methodId"`
	}{MethodID: methodID})
	_, rErr, ioErr := h.conn.sendRequest(h.ctx, "authenticate", authParams)
	if ioErr != nil {
		return core.NotAvailableError(fmt.Sprintf("authenticate: %v", ioErr))
	}
	if rErr != nil {
		if isAuthRequired(h.shared.flavor, rErr) {
			return h.authError("authenticate", rErr)
		}
		return core.NotAvailableError(acpError("authenticate", rErr))
	}
	return nil
}

func (h *acpHandshaker) resolveSystemPrompt() (jsonObj, *acpSystemPromptWire, error) {
	if h.shared.flavor == FlavorAntigravity {
		if h.opts.AppendSystemPrompt == nil || *h.opts.AppendSystemPrompt == "" {
			return nil, nil, nil
		}
		extra := *h.opts.AppendSystemPrompt
		if agyMeta, ok := buildAntigravitySessionMeta(h.initReply, &extra); ok {
			return agyMeta, nil, nil
		}
		if h.sessionCapability("systemPrompt") {
			return nil, &acpSystemPromptWire{Mode: "append", Content: []acpSystemPromptBlock{{Type: "text", Text: extra}}}, nil
		}
		return nil, nil, core.UnsupportedError("append_system_prompt", fmt.Sprintf("%s does not advertise `_meta.antigravity.systemPrompt.append`", h.name))
	}

	var mode, text string
	hasText := false
	switch {
	case h.opts.SystemPrompt != nil && h.opts.AppendSystemPrompt != nil:
		mode, text, hasText = "override", *h.opts.SystemPrompt+"\n\n"+*h.opts.AppendSystemPrompt, true
	case h.opts.SystemPrompt != nil:
		mode, text, hasText = "override", *h.opts.SystemPrompt, true
	case h.opts.AppendSystemPrompt != nil:
		mode, text, hasText = "append", *h.opts.AppendSystemPrompt, true
	}
	if hasText {
		if h.sessionCapability("systemPrompt") {
			return nil, &acpSystemPromptWire{Mode: mode, Content: []acpSystemPromptBlock{{Type: "text", Text: text}}}, nil
		}
		if h.name != "grok" && h.name != "acp:opencode" && h.name != "opencode" {
			optName := "append_system_prompt"
			if h.opts.SystemPrompt != nil {
				optName = "system_prompt"
			}
			return nil, nil, core.UnsupportedError(optName, fmt.Sprintf("%s does not accept a system prompt over ACP", h.name))
		}
	}
	var meta jsonObj
	if h.opts.SystemPrompt != nil {
		meta = make(jsonObj)
		meta["systemPrompt"] = mustMarshalJSON(*h.opts.SystemPrompt)
	}
	if h.opts.AppendSystemPrompt != nil {
		if meta == nil {
			meta = make(jsonObj)
		}
		meta["appendSystemPrompt"] = mustMarshalJSON(*h.opts.AppendSystemPrompt)
	}
	return meta, nil, nil
}

func (h *acpHandshaker) openError(contextStr string, rErr *core.JSONRPCError, ioErr error) error {
	if ioErr != nil {
		return core.ProtocolError(fmt.Sprintf("%s: %v", contextStr, ioErr))
	}
	if isAuthRequired(h.shared.flavor, rErr) {
		return h.authError(contextStr, rErr)
	}
	if h.opts.Resume != nil {
		return core.RejectedError("session_not_found: " + acpError(contextStr, rErr))
	}
	return core.ProtocolError(acpError(contextStr, rErr))
}

func (h *acpHandshaker) openSession(mcpServers []json.RawMessage, sysPrompt *acpSystemPromptWire, meta jsonObj) error {
	switch {
	case h.opts.Fork != nil && strings.TrimSpace(h.opts.Fork.SessionID) != "":
		return h.openForkSession(mcpServers, sysPrompt, meta)
	case h.opts.Resume == nil:
		return h.openNewSession(mcpServers, sysPrompt, meta)
	case h.sessionCapability("resume"):
		return h.openResumeSession(mcpServers, sysPrompt, meta)
	default:
		return h.openLoadSession(mcpServers, sysPrompt, meta)
	}
}

func (h *acpHandshaker) openForkSession(mcpServers []json.RawMessage, sysPrompt *acpSystemPromptWire, meta jsonObj) error {
	if h.opts.Fork.Through != nil && strings.TrimSpace(*h.opts.Fork.Through) != "" {
		return core.UnsupportedError("fork", fmt.Sprintf("%s supports whole-session fork only (fork.through is unsupported)", h.name))
	}
	if !h.sessionCapability("fork") {
		return core.UnsupportedError("fork", fmt.Sprintf("%s does not advertise session/fork", h.name))
	}
	params := mustMarshalJSON(acpResumeOrLoadParams{
		SessionID: strings.TrimSpace(h.opts.Fork.SessionID), Cwd: h.opts.Cwd,
		McpServers: mcpServers, SystemPrompt: sysPrompt, Meta: meta,
	})
	res, rErr, ioErr := h.conn.sendRequest(h.ctx, "session/fork", params)
	if ioErr != nil || rErr != nil {
		return h.openError("session/fork", rErr, ioErr)
	}
	sid, ok := strOf(res, "sessionId")
	if !ok || sid == "" {
		return core.ProtocolError("session/fork returned no sessionId")
	}
	h.sessionID, h.sessionReply = sid, res
	h.configOptions, _ = sessionConfigOptions(res)
	return nil
}

func (h *acpHandshaker) openNewSession(mcpServers []json.RawMessage, sysPrompt *acpSystemPromptWire, meta jsonObj) error {
	params := mustMarshalJSON(acpNewSessionParams{
		Cwd: h.opts.Cwd, McpServers: mcpServers, SystemPrompt: sysPrompt, Meta: meta,
	})
	res, rErr, ioErr := h.conn.sendRequest(h.ctx, "session/new", params)
	if ioErr != nil || rErr != nil {
		return h.openError("session/new", rErr, ioErr)
	}
	sid, ok := strOf(res, "sessionId")
	if !ok || sid == "" {
		return core.ProtocolError("session/new returned no sessionId")
	}
	h.sessionID, h.sessionReply = sid, res
	h.configOptions, _ = sessionConfigOptions(res)
	return nil
}

func (h *acpHandshaker) openResumeSession(mcpServers []json.RawMessage, sysPrompt *acpSystemPromptWire, meta jsonObj) error {
	resumeID := *h.opts.Resume
	params := mustMarshalJSON(acpResumeOrLoadParams{
		SessionID: resumeID, Cwd: h.opts.Cwd, McpServers: mcpServers, SystemPrompt: sysPrompt, Meta: meta,
	})
	res, rErr, ioErr := h.conn.sendRequest(h.ctx, "session/resume", params)
	if ioErr != nil || rErr != nil {
		return h.openError("session/resume", rErr, ioErr)
	}
	h.sessionID, h.sessionReply = resumeID, res
	h.configOptions, _ = sessionConfigOptions(res)
	return nil
}

func (h *acpHandshaker) openLoadSession(mcpServers []json.RawMessage, sysPrompt *acpSystemPromptWire, meta jsonObj) error {
	loadCap := false
	if cObj := decodeJSONObj(h.capabilities); cObj != nil {
		if b, ok := decodeJSONBool(cObj["loadSession"]); ok && b {
			loadCap = true
		}
	}
	if !loadCap && !h.sessionCapability("load") {
		return core.UnsupportedError("resume", fmt.Sprintf("%s can neither resume nor load a session", h.name))
	}
	resumeID := *h.opts.Resume
	params := mustMarshalJSON(acpResumeOrLoadParams{
		SessionID: resumeID, Cwd: h.opts.Cwd, McpServers: mcpServers, SystemPrompt: sysPrompt, Meta: meta,
	})
	replayGuard := h.shared.turn.EnterReplay()
	res, rErr, ioErr := h.conn.sendRequest(h.ctx, "session/load", params)
	replayGuard.Close()
	if ioErr != nil || rErr != nil {
		return h.openError("session/load", rErr, ioErr)
	}
	h.sessionID, h.sessionReply = resumeID, res
	h.configOptions, _ = sessionConfigOptions(res)
	return nil
}

// probeModelEfforts probes each advertised model once in the throwaway session on
// Antigravity and DeepSeek Harness so ModelInfo carries thought_level / reasoning_effort options.
func (h *acpHandshaker) probeModelEfforts() {
	if !h.probeModels || (h.shared.flavor != FlavorAntigravity && !IsDSHRuntime(h.shared.runtimeID)) {
		return
	}
	models := ModelsOf(h.sessionReply)
	modelConfigID := ""
	if opt, ok := configOptionIn(h.configOptions, "model"); ok {
		modelConfigID, _ = strOf(opt, "id")
	}
	initialModel, hasInitial := currentModel(h.sessionReply)
	if modelConfigID != "" {
		for i := range models {
			if hasInitial && initialModel == models[i].ID {
				models[i].EffortLevels, models[i].DefaultEffort = ExtractEffortConfig(h.configOptions)
				continue
			}
			res, rErr, ioErr := sendSetConfigOption(h.ctx, h.conn, h.sessionID, modelConfigID, models[i].ID)
			if ioErr == nil && rErr == nil {
				if updated, ok := sessionConfigOptions(res); ok {
					models[i].EffortLevels, models[i].DefaultEffort = ExtractEffortConfig(updated)
					h.configOptions = updated
				}
			}
		}
	}
	h.probedModels = models
	h.hasProbed = true
}

func (h *acpHandshaker) applyInitialModelAndEffort() (*string, error) {
	var modelPtr *string
	if cur, ok := currentModel(h.sessionReply); ok {
		modelPtr = &cur
	}
	if h.opts.Model != nil {
		wanted := *h.opts.Model
		if err := h.applyModelOption(wanted); err != nil {
			return nil, err
		}
		modelPtr = &wanted
	}
	if h.opts.Effort != nil {
		if err := h.applyEffortOption(*h.opts.Effort); err != nil {
			return nil, err
		}
	}
	return modelPtr, nil
}

func (h *acpHandshaker) applyModelOption(wanted string) error {
	if listed := ModelsOf(h.sessionReply); len(listed) > 0 {
		found := false
		for _, m := range listed {
			if m.ID == wanted {
				found = true
				break
			}
		}
		if !found {
			return core.UnsupportedError("model", fmt.Sprintf("%s does not list model `%s` (see list_models)", h.name, wanted))
		}
	}
	if opt, ok := configOptionIn(h.configOptions, "model"); ok {
		if configID, okID := strOf(opt, "id"); okID {
			res, rErr, ioErr := sendSetConfigOption(h.ctx, h.conn, h.sessionID, configID, wanted)
			if ioErr != nil {
				return core.UnsupportedError("model", ioErr.Error())
			}
			if rErr != nil {
				return core.UnsupportedError("model", acpError("the agent refused the model", rErr))
			}
			if updated, okU := sessionConfigOptions(res); okU {
				h.configOptions = updated
			}
		}
		return nil
	}
	rErr, ioErr := sendSetModel(h.ctx, h.conn, h.sessionID, wanted)
	if ioErr != nil {
		return core.UnsupportedError("model", ioErr.Error())
	}
	if rErr != nil {
		return core.UnsupportedError("model", acpError("the agent refused the model", rErr))
	}
	return nil
}

func (h *acpHandshaker) applyEffortOption(rawEffort string) error {
	wantedEffort := resolveSupportedEffort(rawEffort, h.configOptions)
	configID := ""
	if opt, ok := configOptionIn(h.configOptions, "thought_level"); ok {
		configID, _ = strOf(opt, "id")
	} else if opt, ok := configOptionIn(h.configOptions, "reasoning_effort"); ok {
		configID, _ = strOf(opt, "id")
	}
	if configID == "" {
		if h.shared.flavor == FlavorAntigravity {
			configID = "thought_level"
		} else {
			configID = "reasoning_effort"
		}
	}
	res, rErr, ioErr := sendSetConfigOption(h.ctx, h.conn, h.sessionID, configID, wantedEffort)
	if ioErr != nil {
		return core.UnsupportedError("effort", ioErr.Error())
	}
	if rErr != nil {
		return core.UnsupportedError("effort", acpError("the agent refused the reasoning effort", rErr))
	}
	if updated, okU := sessionConfigOptions(res); okU {
		h.configOptions = updated
	}
	return nil
}

func (h *acpHandshaker) applyInitialPermissionMode() ([]string, error) {
	var modes []string
	if availRaw, ok := jsonPointer(h.sessionReply, "/modes/availableModes"); ok {
		for _, m := range decodeJSONArray(availRaw) {
			if id, okID := strOf(m, "id"); okID {
				modes = append(modes, id)
			}
		}
	}
	modeOption, hasModeOption := configOptionIn(h.configOptions, "mode")
	var optionModes []string
	if hasModeOption {
		for _, vn := range selectValues(modeOption) {
			optionModes = append(optionModes, vn.value)
		}
	}
	availableModes := modes
	if len(availableModes) == 0 {
		availableModes = optionModes
	}
	if h.opts.InheritsNativePermissions() {
		return availableModes, nil
	}

	effMode := h.opts.PermissionMode.Effective()
	if h.shared.flavor == FlavorAntigravity {
		wireMode, err := wireModeForAntigravity(effMode, availableModes, false)
		if err != nil {
			return nil, core.UnsupportedError("permission_mode", err.Error())
		}
		if wireMode != nil {
			if err := applyWireMode(h.ctx, h.conn, h.sessionID, modes, modeOption, hasModeOption, *wireMode); err != nil {
				return nil, err
			}
		}
		return availableModes, nil
	}
	if effMode == core.PermissionAsk {
		return availableModes, nil
	}
	if err := h.applyGenericPermissionMode(effMode, modes, optionModes, modeOption, hasModeOption); err != nil {
		return nil, err
	}
	return availableModes, nil
}

func (h *acpHandshaker) applyGenericPermissionMode(effMode core.PermissionMode, modes, optionModes []string, modeOption json.RawMessage, hasModeOption bool) error {
	if matched, ok := MatchingMode(effMode, modes); ok {
		rErr, ioErr := sendSetMode(h.ctx, h.conn, h.sessionID, matched)
		if ioErr != nil {
			return core.UnsupportedError("permission_mode", ioErr.Error())
		}
		if rErr != nil {
			return core.UnsupportedError("permission_mode", acpError("the agent refused the mode", rErr))
		}
		return nil
	}
	if matched, ok := MatchingMode(effMode, optionModes); ok && hasModeOption {
		if configID, okID := strOf(modeOption, "id"); okID {
			_, rErr, ioErr := sendSetConfigOption(h.ctx, h.conn, h.sessionID, configID, matched)
			if ioErr != nil {
				return core.UnsupportedError("permission_mode", ioErr.Error())
			}
			if rErr != nil {
				return core.UnsupportedError("permission_mode", acpError("the agent refused the mode", rErr))
			}
			return nil
		}
	}
	if effMode != core.PermissionAcceptEdits && effMode != core.PermissionBypass && !IsDSHRuntime(h.shared.runtimeID) {
		known := append(append([]string(nil), modes...), optionModes...)
		return core.UnsupportedError("permission_mode", fmt.Sprintf("%s has no plan mode (its modes: %q)", h.name, known))
	}
	return nil
}

func (h *acpHandshaker) buildOpenedSession(modelPtr *string, availableModes []string) *openedSession {
	var title *string
	if t, ok := strOf(h.sessionReply, "title"); ok {
		if trimmed := strings.TrimSpace(t); trimmed != "" {
			title = &trimmed
		}
	}
	return &openedSession{
		sessionID:       h.sessionID,
		model:           modelPtr,
		title:           title,
		imageInput:      h.imageInput,
		session:         h.sessionReply,
		probedModels:    h.probedModels,
		hasProbed:       h.hasProbed,
		availableModes:  availableModes,
		configOptions:   h.configOptions,
		steerSupported:  h.steerSupportedOverride,
		attributionTier: h.attributionOverride,
	}
}

func applyLiveConfig(ctx context.Context, conn *jsonRPCConn, shared *acpShared, sessionID string, model, effort *string, permissionMode *core.PermissionMode) error {
	shared.configOptionsMu.Lock()
	configOptions := append([]json.RawMessage(nil), shared.configOptions...)
	shared.configOptionsMu.Unlock()

	if model != nil {
		wanted := *model
		if opt, ok := configOptionIn(configOptions, "model"); ok {
			if configID, okID := strOf(opt, "id"); okID {
				res, rErr, ioErr := sendSetConfigOption(ctx, conn, sessionID, configID, wanted)
				if ioErr != nil {
					return core.UnsupportedError("model", ioErr.Error())
				}
				if rErr != nil {
					return core.UnsupportedError("model", acpError("the agent refused the model", rErr))
				}
				if updated, okU := sessionConfigOptions(res); okU {
					configOptions = updated
				}
			}
		} else {
			rErr, ioErr := sendSetModel(ctx, conn, sessionID, wanted)
			if ioErr != nil {
				return core.UnsupportedError("model", ioErr.Error())
			}
			if rErr != nil {
				return core.UnsupportedError("model", acpError("the agent refused the model", rErr))
			}
		}
	}

	if effort != nil {
		wantedEffort := resolveSupportedEffort(*effort, configOptions)
		configID := ""
		if opt, ok := configOptionIn(configOptions, "thought_level"); ok {
			configID, _ = strOf(opt, "id")
		} else if opt, ok := configOptionIn(configOptions, "reasoning_effort"); ok {
			configID, _ = strOf(opt, "id")
		}
		if configID == "" {
			if shared.flavor == FlavorAntigravity {
				configID = "thought_level"
			} else {
				configID = "reasoning_effort"
			}
		}
		res, rErr, ioErr := sendSetConfigOption(ctx, conn, sessionID, configID, wantedEffort)
		if ioErr != nil {
			return core.UnsupportedError("effort", ioErr.Error())
		}
		if rErr != nil {
			return core.UnsupportedError("effort", acpError("the agent refused the reasoning effort", rErr))
		}
		if updated, okU := sessionConfigOptions(res); okU {
			configOptions = updated
		}
	}

	shared.configOptionsMu.Lock()
	shared.configOptions = append([]json.RawMessage(nil), configOptions...)
	shared.configOptionsMu.Unlock()

	if permissionMode != nil {
		wantedMode := permissionMode.Effective()
		shared.permissionModeMu.Lock()
		prevMode := shared.permissionMode
		shared.permissionModeMu.Unlock()

		shared.availableModesMu.Lock()
		available := append([]string(nil), shared.availableModes...)
		shared.availableModesMu.Unlock()

		modeOption, hasModeOption := configOptionIn(configOptions, "mode")
		switch shared.flavor {
		case FlavorAntigravity:
			wireMode, err := wireModeForAntigravity(wantedMode, available, prevMode == core.PermissionPlan)
			if err != nil {
				return core.UnsupportedError("permission_mode", err.Error())
			}
			if wireMode != nil {
				if err := applyWireMode(ctx, conn, sessionID, available, modeOption, hasModeOption, *wireMode); err != nil {
					return err
				}
			}
		default:
			if IsDSHRuntime(shared.runtimeID) && len(available) == 0 && !hasModeOption {
				if wantedMode != prevMode {
					return core.UnsupportedError("permission_mode", "dsh applies permission mode at process launch")
				}
			} else if wantedMode != core.PermissionAsk {
				if matched, ok := MatchingMode(wantedMode, available); ok {
					if err := applyWireMode(ctx, conn, sessionID, available, modeOption, hasModeOption, matched); err != nil {
						return err
					}
				} else if wantedMode == core.PermissionPlan {
					return core.UnsupportedError("permission_mode", fmt.Sprintf("%s has no plan mode (its modes: %q)", shared.runtimeID, available))
				}
			}
		}

		shared.permissionModeMu.Lock()
		shared.permissionMode = wantedMode
		shared.permissionModeMu.Unlock()
	}
	return nil
}

// resolveSupportedEffort maps standard UI effort aliases (e.g. "medium" -> "high",
// "xhigh" -> "max") onto the agent's advertised effort levels when the exact value
// is not listed (for example DeepSeek Harness advertises off/low/high/max).
func resolveSupportedEffort(wanted string, configOptions []json.RawMessage) string {
	levels, def := ExtractEffortConfig(configOptions)
	if len(levels) == 0 {
		return wanted
	}
	if slices.Contains(levels, wanted) {
		return wanted
	}
	var fallbacks []string
	switch strings.ToLower(strings.TrimSpace(wanted)) {
	case "medium":
		fallbacks = []string{"high", "low"}
	case "xhigh":
		fallbacks = []string{"max", "high"}
	case "minimal":
		fallbacks = []string{"low", "off"}
	case "none":
		fallbacks = []string{"off", "low"}
	default:
		return wanted
	}
	for _, cand := range fallbacks {
		if slices.Contains(levels, cand) {
			return cand
		}
	}
	if def != nil && *def != "" {
		return *def
	}
	return wanted
}

const (
	replayingBit   uint64 = 1 << 63
	abortWantedBit uint64 = 1 << 62
	detachedBit    uint64 = 1 << 61
	flagsMask      uint64 = replayingBit | abortWantedBit | detachedBit
	inFlightMask   uint64 = ^flagsMask
)

// PromptStart is returned when registering a newly dispatched `session/prompt`.
type PromptStart struct {
	// IsFirst is true when `in_flight` transitioned 0 -> 1 (first prompt of a turn).
	IsFirst bool
}

// PromptOkKind discriminates PromptOkOutcome variants.
type PromptOkKind uint8

const (
	// PromptOkStillInFlight means another steered prompt is still in flight; keep the turn open.
	PromptOkStillInFlight PromptOkKind = iota + 1
	// PromptOkDetached means the last prompt completed with open background work and no abort requested;
	// wait for `usage_update` or cancel.
	PromptOkDetached
	// PromptOkFinish means the last prompt finished the turn; emit TurnFinished now.
	PromptOkFinish
)

// PromptOkOutcome is returned when a `session/prompt` reply arrives with Ok.
type PromptOkOutcome struct {
	Kind        PromptOkKind
	AbortWanted bool
}

// PromptErrKind discriminates PromptErrOutcome variants.
type PromptErrKind uint8

const (
	// PromptErrStillInFlight means another steered prompt is still in flight; keep the turn open.
	PromptErrStillInFlight PromptErrKind = iota + 1
	// PromptErrFinish means the last prompt failed; emit TurnFinished (Aborted if AbortWanted, else Error).
	PromptErrFinish
)

// PromptErrOutcome is returned when a `session/prompt` reply arrives with Err.
type PromptErrOutcome struct {
	Kind        PromptErrKind
	AbortWanted bool
}

// UsageOutcomeKind discriminates UsageOutcome variants.
type UsageOutcomeKind uint8

const (
	UsageNoOp UsageOutcomeKind = iota + 1
	// UsageFinishDetached means a detached continuation finished; emit TurnFinished now.
	UsageFinishDetached
)

// UsageOutcome is returned when a root `usage_update` arrives on Antigravity.
type UsageOutcome struct {
	Kind        UsageOutcomeKind
	AbortWanted bool
}

// CancelOutcome is returned when Cancel is processed by the connection loop.
type CancelOutcome uint8

const (
	// CancelPending means either a prompt is still in flight or no detached turn was waiting.
	CancelPending CancelOutcome = iota + 1
	// CancelFinishAborted means a detached continuation was active with zero in-flight prompts;
	// emit TurnFinished(StopAborted) now.
	CancelFinishAborted
)

// ReplayGuard clears replayingBit when Close is called (via defer), even if `session/load` fails.
type ReplayGuard struct {
	machine *TurnMachine
	closed  atomic.Bool
}

// Close clears the replaying bit idempotently.
func (g *ReplayGuard) Close() {
	if g == nil || g.machine == nil {
		return
	}
	if g.closed.CompareAndSwap(false, true) {
		g.machine.SetReplaying(false)
	}
}

// TurnMachine is a single-word bit-packed atomic CAS state machine for ACP turn lifecycle.
//
// It converges `replaying`, `abort_wanted`, `detached_continuation`, and `in_flight_prompts`
// into a single uint64 so prompt completion, Antigravity detached-continuation `usage_update`,
// and `abort`/Cancel cannot race into double `TurnFinished` emissions or stuck detached turns.
type TurnMachine struct {
	state atomic.Uint64
}

// AcpTurnMachine aliases TurnMachine to mirror Rust's `AcpTurnMachine` name.
type AcpTurnMachine = TurnMachine

// NewTurnMachine constructs an idle TurnMachine.
func NewTurnMachine() *TurnMachine {
	return &TurnMachine{}
}

func casUpdate[R any](m *TurnMachine, fn func(cur uint64) (uint64, R)) R {
	cur := m.state.Load()
	for {
		next, out := fn(cur)
		if next == cur {
			return out
		}
		if m.state.CompareAndSwap(cur, next) {
			return out
		}
		cur = m.state.Load()
	}
}

// EnterReplay sets the replaying bit and returns a ReplayGuard whose Close clears it.
func (m *TurnMachine) EnterReplay() *ReplayGuard {
	m.SetReplaying(true)
	return &ReplayGuard{machine: m}
}

// SetReplaying sets or clears the replaying bit.
func (m *TurnMachine) SetReplaying(active bool) {
	casUpdate(m, func(cur uint64) (uint64, struct{}) {
		var next uint64
		if active {
			next = cur | replayingBit
		} else {
			next = cur &^ replayingBit
		}
		return next, struct{}{}
	})
}

// IsReplaying reports whether session history replay is in progress.
func (m *TurnMachine) IsReplaying() bool {
	return (m.state.Load() & replayingBit) != 0
}

// InFlight returns the current in-flight prompt count.
func (m *TurnMachine) InFlight() uint64 {
	return m.state.Load() & inFlightMask
}

// IsDetached reports whether a detached continuation is currently open.
func (m *TurnMachine) IsDetached() bool {
	return (m.state.Load() & detachedBit) != 0
}

// IsAbortWanted reports whether an abort has been requested for the active turn.
func (m *TurnMachine) IsAbortWanted() bool {
	return (m.state.Load() & abortWantedBit) != 0
}

// BeginPrompt registers a newly dispatched prompt, clearing any stale detachedBit
// while preserving replayingBit and abortWantedBit.
func (m *TurnMachine) BeginPrompt() PromptStart {
	return casUpdate(m, func(cur uint64) (uint64, PromptStart) {
		inFlight := cur & inFlightMask
		if inFlight >= inFlightMask {
			panic("in-flight prompt count overflow")
		}
		nextInFlight := inFlight + 1
		next := (cur & (replayingBit | abortWantedBit)) | nextInFlight
		return next, PromptStart{IsFirst: inFlight == 0}
	})
}

// RollbackPrompt reverts a BeginPrompt call when sending the request fails synchronously.
func (m *TurnMachine) RollbackPrompt() {
	casUpdate(m, func(cur uint64) (uint64, struct{}) {
		inFlight := cur & inFlightMask
		var nextInFlight uint64
		if inFlight > 0 {
			nextInFlight = inFlight - 1
		}
		return (cur & flagsMask) | nextInFlight, struct{}{}
	})
}

// TryFinishSteeredPrompt is the fast path for steered turns: if inFlight > 1,
// it atomically decrements by 1 and returns true so intermediate prompt completions
// skip turn-end checks.
func (m *TurnMachine) TryFinishSteeredPrompt() bool {
	return casUpdate(m, func(cur uint64) (uint64, bool) {
		inFlight := cur & inFlightMask
		if inFlight > 1 {
			return (cur & flagsMask) | (inFlight - 1), true
		}
		return cur, false
	})
}

// OnPromptOk records a `session/prompt` Ok completion.
//
// Atomically checks inFlight and abortWantedBit together so an interleaved abort
// can never leave the turn stuck in detachedBit.
func (m *TurnMachine) OnPromptOk(mayDetach bool) PromptOkOutcome {
	return casUpdate(m, func(cur uint64) (uint64, PromptOkOutcome) {
		inFlight := cur & inFlightMask
		abortWanted := (cur & abortWantedBit) != 0
		var nextInFlight uint64
		if inFlight > 0 {
			nextInFlight = inFlight - 1
		}
		if nextInFlight > 0 {
			return (cur & flagsMask) | nextInFlight, PromptOkOutcome{Kind: PromptOkStillInFlight}
		}
		replay := cur & replayingBit
		if mayDetach && !abortWanted {
			return replay | detachedBit, PromptOkOutcome{Kind: PromptOkDetached}
		}
		return replay, PromptOkOutcome{Kind: PromptOkFinish, AbortWanted: abortWanted}
	})
}

// OnPromptErr records a `session/prompt` Err completion.
func (m *TurnMachine) OnPromptErr() PromptErrOutcome {
	return casUpdate(m, func(cur uint64) (uint64, PromptErrOutcome) {
		inFlight := cur & inFlightMask
		abortWanted := (cur & abortWantedBit) != 0
		var nextInFlight uint64
		if inFlight > 0 {
			nextInFlight = inFlight - 1
		}
		if nextInFlight > 0 {
			return (cur & flagsMask) | nextInFlight, PromptErrOutcome{Kind: PromptErrStillInFlight}
		}
		replay := cur & replayingBit
		return replay, PromptErrOutcome{Kind: PromptErrFinish, AbortWanted: abortWanted}
	})
}

// OnUsageUpdate handles a root `usage_update`: finishes the turn if and only if
// inFlight == 0 and detachedBit is set in the same atomic snapshot.
func (m *TurnMachine) OnUsageUpdate() UsageOutcome {
	return casUpdate(m, func(cur uint64) (uint64, UsageOutcome) {
		inFlight := cur & inFlightMask
		detached := (cur & detachedBit) != 0
		if inFlight == 0 && detached {
			abortWanted := (cur & abortWantedBit) != 0
			return cur & replayingBit, UsageOutcome{Kind: UsageFinishDetached, AbortWanted: abortWanted}
		}
		return cur, UsageOutcome{Kind: UsageNoOp}
	})
}

// RequestAbort marks abort requested from AcpDriver.Abort prior to queuing cancel.
func (m *TurnMachine) RequestAbort() {
	casUpdate(m, func(cur uint64) (uint64, struct{}) {
		return cur | abortWantedBit, struct{}{}
	})
}

// OnCancel processes cancel on the connection loop.
//
//   - If inFlight == 0 && detached: consumes detached and clears abortWanted, returning CancelFinishAborted.
//   - If inFlight == 0 && !detached: clears stale abortWanted and returns CancelPending.
//   - If inFlight > 0: ensures abortWanted stays set for the in-flight prompt.
func (m *TurnMachine) OnCancel() CancelOutcome {
	return casUpdate(m, func(cur uint64) (uint64, CancelOutcome) {
		inFlight := cur & inFlightMask
		detached := (cur & detachedBit) != 0
		if inFlight == 0 {
			next := cur & replayingBit
			if detached {
				return next, CancelFinishAborted
			}
			return next, CancelPending
		}
		return cur | abortWantedBit, CancelPending
	})
}

// String formats a human-readable snapshot of the turn state machine.
func (m *TurnMachine) String() string {
	bits := m.state.Load()
	return fmt.Sprintf("TurnMachine{in_flight:%d detached:%t abort_wanted:%t replaying:%t}",
		bits&inFlightMask,
		(bits&detachedBit) != 0,
		(bits&abortWantedBit) != 0,
		(bits&replayingBit) != 0,
	)
}

type jsonObj = map[string]json.RawMessage

func decodeJSONObj(raw json.RawMessage) jsonObj {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil
	}
	var obj jsonObj
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return nil
	}
	return obj
}

func decodeJSONArray(raw json.RawMessage) []json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(trimmed, &arr); err != nil {
		return nil
	}
	return arr
}

func decodeJSONString(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return "", false
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return "", false
	}
	return s, true
}

func decodeJSONBool(raw json.RawMessage) (bool, bool) {
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("true")) {
		return true, true
	}
	if bytes.Equal(trimmed, []byte("false")) {
		return false, true
	}
	return false, false
}

func decodeJSONUint64(raw json.RawMessage) (uint64, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return 0, false
	}
	var v uint64
	if err := json.Unmarshal(trimmed, &v); err != nil {
		return 0, false
	}
	return v, true
}

func isJSONNull(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

func isJSONObject(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

func isJSONArray(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '['
}

func isJSONString(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '"'
}

func getObjString(obj jsonObj, key string) (string, bool) {
	if obj == nil {
		return "", false
	}
	raw, ok := obj[key]
	if !ok {
		return "", false
	}
	return decodeJSONString(raw)
}

func strOf(raw json.RawMessage, key string) (string, bool) {
	return getObjString(decodeJSONObj(raw), key)
}

// jsonPointer resolves an RFC 6901 JSON pointer (e.g. "/models/availableModels"
// or "/_meta/opencode~1child-session") against raw.
func jsonPointer(raw json.RawMessage, ptr string) (json.RawMessage, bool) {
	if ptr == "" {
		return raw, len(bytes.TrimSpace(raw)) > 0
	}
	if ptr[0] != '/' {
		return nil, false
	}
	cur := raw
	parts := strings.SplitSeq(ptr[1:], "/")
	for part := range parts {
		unescaped := strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		obj := decodeJSONObj(cur)
		if obj == nil {
			return nil, false
		}
		next, ok := obj[unescaped]
		if !ok {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

func mustMarshalJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("null")
	}
	return b
}

func cloneRaw(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	cp := make(json.RawMessage, len(raw))
	copy(cp, raw)
	return cp
}

// orderedKV represents a single key-value pair decoded in wire order from a JSON object.
type orderedKV struct {
	Key string
	Val json.RawMessage
}

// decodeOrderedJSONObj decodes a JSON object while preserving original field order.
func decodeOrderedJSONObj(raw json.RawMessage) ([]orderedKV, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return nil, false
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, false
	}
	var out []orderedKV
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return nil, false
		}
		key, ok := kTok.(string)
		if !ok {
			return nil, false
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, false
		}
		out = append(out, orderedKV{Key: key, Val: val})
	}
	if _, err := dec.Token(); err != nil && err != io.EOF {
		return nil, false
	}
	return out, true
}

// encodeOrderedJSONObj encodes ordered key-value pairs into a valid JSON object.
func encodeOrderedJSONObj(pairs []orderedKV) json.RawMessage {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, kv := range pairs {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, _ := json.Marshal(kv.Key)
		buf.Write(kb)
		buf.WriteByte(':')
		val := bytes.TrimSpace(kv.Val)
		if len(val) == 0 {
			buf.WriteString("null")
		} else {
			buf.Write(val)
		}
	}
	buf.WriteByte('}')
	return buf.Bytes()
}

// jsonCanonicalEqual compares two raw JSON values for semantic equality.
func jsonCanonicalEqual(a, b json.RawMessage) bool {
	ta := bytes.TrimSpace(a)
	tb := bytes.TrimSpace(b)
	if bytes.Equal(ta, tb) {
		return true
	}
	if len(ta) == 0 || len(tb) == 0 {
		return false
	}
	if ta[0] != tb[0] {
		return false
	}
	switch ta[0] {
	case '"':
		sa, oka := decodeJSONString(ta)
		sb, okb := decodeJSONString(tb)
		return oka && okb && sa == sb
	case '{':
		oa := decodeJSONObj(ta)
		ob := decodeJSONObj(tb)
		if oa == nil || ob == nil || len(oa) != len(ob) {
			return false
		}
		for k, va := range oa {
			vb, ok := ob[k]
			if !ok || !jsonCanonicalEqual(va, vb) {
				return false
			}
		}
		return true
	case '[':
		aa := decodeJSONArray(ta)
		ab := decodeJSONArray(tb)
		if len(aa) != len(ab) {
			return false
		}
		for i := range aa {
			if !jsonCanonicalEqual(aa[i], ab[i]) {
				return false
			}
		}
		return true
	default:
		return bytes.Equal(ta, tb)
	}
}
