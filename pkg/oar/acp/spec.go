package acp

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

// AcpFlavor selects protocol dialect and extensions for an ACP runtime.
type AcpFlavor uint8

const (
	FlavorGeneric AcpFlavor = iota
	FlavorAntigravity
)

// FlavorOf returns the ACP flavor for the given runtime ID.
func FlavorOf(runtimeID string) AcpFlavor {
	if runtimeID == "antigravity" || runtimeID == "acp:antigravity" {
		return FlavorAntigravity
	}
	return FlavorGeneric
}

// AcpAgentSpec describes how to launch one ACP agent subprocess.
type AcpAgentSpec struct {
	ID          string
	DisplayName string
	Command     string
	Args        []string
}

// NewAcpAgentSpec constructs an AcpAgentSpec.
func NewAcpAgentSpec(id, displayName, command string, args ...string) AcpAgentSpec {
	outArgs := make([]string, len(args))
	copy(outArgs, args)
	return AcpAgentSpec{
		ID:          id,
		DisplayName: displayName,
		Command:     command,
		Args:        outArgs,
	}
}

// AcpAgentSpecFromCommandLine parses one shell-style command line (`"my-agent --acp"`);
// single and double quotes group words and backslash escapes the next rune.
func AcpAgentSpecFromCommandLine(id, displayName, line string) (AcpAgentSpec, error) {
	words, err := splitCommandLine(line)
	if err != nil {
		return AcpAgentSpec{}, err
	}
	if len(words) == 0 {
		return AcpAgentSpec{}, core.UnsupportedError("command", "the ACP command line is empty")
	}
	return AcpAgentSpec{
		ID:          id,
		DisplayName: displayName,
		Command:     words[0],
		Args:        words[1:],
	}, nil
}

func splitCommandLine(line string) ([]string, error) {
	var words []string
	var current strings.Builder
	inWord := false
	var quote rune
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch {
		case quote != 0 && c == quote:
			quote = 0
		case (quote == '"' || quote == 0) && c == '\\':
			if i+1 < len(runes) {
				i++
				current.WriteRune(runes[i])
				inWord = true
			}
		case quote != 0:
			current.WriteRune(c)
		case c == '"' || c == '\'':
			quote = c
			inWord = true
		case unicode.IsSpace(c):
			if inWord {
				words = append(words, current.String())
				current.Reset()
				inWord = false
			}
		default:
			current.WriteRune(c)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, core.UnsupportedError("command", "unterminated quote")
	}
	if inWord {
		words = append(words, current.String())
	}
	return words, nil
}

// IsDSHRuntime reports whether runtimeID identifies DeepSeek Harness (`dsh --profile acp`).
func IsDSHRuntime(runtimeID string) bool {
	switch strings.ToLower(strings.TrimSpace(runtimeID)) {
	case "dsh", "acp:dsh", "deepseek", "acp:deepseek", "deepseek-harness", "acp:deepseek-harness":
		return true
	default:
		return false
	}
}

// BuiltinAgents returns the built-in ACP launch profiles.
func BuiltinAgents() []AcpAgentSpec {
	return []AcpAgentSpec{
		NewAcpAgentSpec("antigravity", "Antigravity CLI", "agy", "acp"),
		NewAcpAgentSpec("dsh", "DeepSeek Harness", "dsh", "--profile", "acp"),
		NewAcpAgentSpec("grok", "Grok CLI", "grok", "agent", "stdio"),
		NewAcpAgentSpec("codebuddy", "CodeBuddy CLI", "codebuddy", "--acp"),
		NewAcpAgentSpec("opencode", "OpenCode (ACP)", "opencode", "acp"),
		NewAcpAgentSpec("minimax-code", "MiniMax Code", "mcode", "acp"),
	}
}

type optionPair struct {
	kind     string
	optionID string
}

// OptionSet holds the agent's permission options, reduced to what a decision needs.
type OptionSet struct {
	options []optionPair
}

// OptionSetFromJSON decodes an ACP permission `options` array into an OptionSet.
func OptionSetFromJSON(options json.RawMessage) OptionSet {
	arr := decodeJSONArray(options)
	out := make([]optionPair, 0, len(arr))
	for _, item := range arr {
		kind, okK := strOf(item, "kind")
		optID, okID := strOf(item, "optionId")
		if okK && okID {
			out = append(out, optionPair{kind: kind, optionID: optID})
		}
	}
	return OptionSet{options: out}
}

func (s OptionSet) ofKind(kind string) (string, bool) {
	for _, opt := range s.options {
		if opt.kind == kind {
			return opt.optionID, true
		}
	}
	return "", false
}

// Pick chooses the option ID for decision; a nil *string with nil error answers "cancelled".
func (s OptionSet) Pick(decision core.PermissionDecision) (*string, error) {
	switch decision.Kind {
	case core.DecisionAllowOnce:
		if id, ok := s.ofKind("allow_once"); ok {
			return &id, nil
		}
		// The same path handles automatic approvals. Never widen a single
		// request to a persistent grant, even if that is the only option.
		return nil, core.UnsupportedError("AllowOnce", "the agent did not offer single-use approval for this request; deny it or review the scope of Always allow")
	case core.DecisionAllowAlways:
		if id, ok := s.ofKind("allow_always"); ok {
			return &id, nil
		}
		return nil, core.UnsupportedError("AllowAlways", "the agent offered no allow-always option for this request; answer AllowOnce")
	case core.DecisionDeny:
		if id, ok := s.ofKind("reject_once"); ok {
			return &id, nil
		}
		if id, ok := s.ofKind("reject_always"); ok {
			return &id, nil
		}
		return nil, nil
	default:
		return nil, core.UnsupportedError("PermissionDecision", "unknown permission decision")
	}
}

func normalizeModeID(id string) string {
	var b strings.Builder
	b.Grow(len(id))
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
		} else if c >= 'A' && c <= 'Z' {
			b.WriteByte(c + ('a' - 'A'))
		}
	}
	return b.String()
}

// MatchingMode finds a wire mode ID in available that corresponds to mode across generic ACP agents.
func MatchingMode(mode core.PermissionMode, available []string) (string, bool) {
	var wanted []string
	switch mode {
	case core.PermissionAsk:
		return "", false
	case core.PermissionAcceptEdits:
		wanted = []string{"acceptedits", "autoedit", "autoaccept", "autoacceptedits"}
	case core.PermissionBypass:
		wanted = []string{"bypasspermissions", "bypass", "yolo", "fullaccess", "dontask"}
	case core.PermissionPlan:
		wanted = []string{"plan", "planmode", "readonly"}
	default:
		return "", false
	}
	for _, id := range available {
		if slices.Contains(wanted, normalizeModeID(id)) {
			return id, true
		}
	}
	return "", false
}

func configOptionIn(options []json.RawMessage, category string) (json.RawMessage, bool) {
	for _, opt := range options {
		if c, ok := strOf(opt, "category"); ok && c == category {
			return opt, true
		}
		if id, ok := strOf(opt, "id"); ok && id == category {
			return opt, true
		}
	}
	return nil, false
}

func configOption(session json.RawMessage, category string) (json.RawMessage, bool) {
	obj := decodeJSONObj(session)
	if obj == nil {
		return nil, false
	}
	opts := decodeJSONArray(obj["configOptions"])
	if opts == nil {
		return nil, false
	}
	return configOptionIn(opts, category)
}

type valueName struct {
	value string
	name  string
}

func selectValues(option json.RawMessage) []valueName {
	obj := decodeJSONObj(option)
	if obj == nil {
		return nil
	}
	entries := decodeJSONArray(obj["options"])
	var out []valueName
	for _, entry := range entries {
		eObj := decodeJSONObj(entry)
		if eObj == nil {
			continue
		}
		// Either a flat option or a group of them.
		items := decodeJSONArray(eObj["options"])
		if items == nil {
			items = []json.RawMessage{entry}
		}
		for _, item := range items {
			if val, ok := strOf(item, "value"); ok {
				name, hasName := strOf(item, "name")
				if !hasName {
					name = val
				}
				out = append(out, valueName{value: val, name: name})
			}
		}
	}
	return out
}

// ExtractEffortConfig extracts supported effort levels and current default from ACP `configOptions`.
func ExtractEffortConfig(configOptions []json.RawMessage) ([]string, *string) {
	opt, ok := configOptionIn(configOptions, "thought_level")
	if !ok {
		opt, ok = configOptionIn(configOptions, "reasoning_effort")
	}
	if !ok {
		return []string{}, nil
	}
	vals := selectValues(opt)
	levels := make([]string, 0, len(vals))
	for _, vn := range vals {
		levels = append(levels, vn.value)
	}
	var def *string
	if cur, ok := strOf(opt, "currentValue"); ok {
		c := cur
		def = &c
	}
	return levels, def
}

// ModelsOf extracts advertised models from an ACP `session/new` / `session/resume` / `session/load` reply.
func ModelsOf(session json.RawMessage) []core.ModelInfo {
	cur, hasCur := currentModel(session)
	configOpts, _ := sessionConfigOptions(session)
	sessionEfforts, sessionDefEffort := ExtractEffortConfig(configOpts)
	var models []core.ModelInfo
	if opt, ok := configOption(session, "model"); ok {
		models = modelsFromConfigOption(opt, cur, hasCur, sessionEfforts, sessionDefEffort)
	} else if availRaw, ok := jsonPointer(session, "/models/availableModels"); ok {
		for _, m := range decodeJSONArray(availRaw) {
			id, hasID := strOf(m, "modelId")
			if !hasID {
				continue
			}
			name, hasName := strOf(m, "name")
			if !hasName {
				name = id
			}
			models = append(models, core.NewModelInfo(id, name))
		}
	}
	if hasCur {
		for i := range models {
			if models[i].ID == cur {
				models[i].IsDefault = true
			}
		}
	}
	if models == nil {
		return []core.ModelInfo{}
	}
	return models
}

func modelsFromConfigOption(opt json.RawMessage, cur string, hasCur bool, sessionEfforts []string, sessionDefEffort *string) []core.ModelInfo {
	optObj := decodeJSONObj(opt)
	var rawItems []json.RawMessage
	if optObj != nil {
		for _, entry := range decodeJSONArray(optObj["options"]) {
			eObj := decodeJSONObj(entry)
			if eObj == nil {
				continue
			}
			if sub := decodeJSONArray(eObj["options"]); sub != nil {
				rawItems = append(rawItems, sub...)
			} else {
				rawItems = append(rawItems, entry)
			}
		}
	}
	var models []core.ModelInfo
	for _, item := range rawItems {
		val, okVal := strOf(item, "value")
		if !okVal || strings.TrimSpace(val) == "" {
			continue
		}
		name, hasName := strOf(item, "name")
		if !hasName || strings.TrimSpace(name) == "" {
			name = val
		}
		mi := core.NewModelInfo(val, name)
		applyModelThinkingMeta(&mi, item, hasCur && val == cur, sessionEfforts, sessionDefEffort)
		models = append(models, mi)
	}
	return models
}

func applyModelThinkingMeta(mi *core.ModelInfo, item json.RawMessage, inEffect bool, sessionEfforts []string, sessionDefEffort *string) {
	thinkingRaw, hasThinking := jsonPointer(item, "/_meta/minimax-code~1model/thinking")
	if !hasThinking || isJSONNull(thinkingRaw) {
		return
	}
	var ownEfforts []string
	if tObj := decodeJSONObj(thinkingRaw); tObj != nil {
		for _, eo := range decodeJSONArray(tObj["effortOptions"]) {
			if s, okS := decodeJSONString(eo); okS && strings.TrimSpace(s) != "" {
				ownEfforts = append(ownEfforts, strings.TrimSpace(s))
			}
		}
	}
	if len(ownEfforts) > 0 {
		mi.EffortLevels = ownEfforts
	} else if inEffect && len(sessionEfforts) > 0 {
		mi.EffortLevels = append([]string(nil), sessionEfforts...)
	}
	if def, okDef := strOf(thinkingRaw, "defaultEffort"); okDef && slices.Contains(mi.EffortLevels, def) {
		d := def
		mi.DefaultEffort = &d
	} else if inEffect && sessionDefEffort != nil && slices.Contains(mi.EffortLevels, *sessionDefEffort) {
		d := *sessionDefEffort
		mi.DefaultEffort = &d
	}
}

func currentModel(session json.RawMessage) (string, bool) {
	if opt, ok := configOption(session, "model"); ok {
		if cur, ok := strOf(opt, "currentValue"); ok {
			return cur, true
		}
	}
	if raw, ok := jsonPointer(session, "/models/currentModelId"); ok {
		if s, ok := decodeJSONString(raw); ok {
			return s, true
		}
	}
	return "", false
}

func sessionConfigOptions(reply json.RawMessage) ([]json.RawMessage, bool) {
	obj := decodeJSONObj(reply)
	if obj == nil {
		return nil, false
	}
	arr := decodeJSONArray(obj["configOptions"])
	if arr == nil {
		return nil, false
	}
	return arr, true
}
