package acp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	authLinkPrefix   = "Open the following link to authenticate the ACP server:"
	clientVersionStr = "0.1.0"
)

type semver struct {
	major uint64
	minor uint64
	patch uint64
	pre   string
}

var minAntigravityVersion = semver{major: 1, minor: 5, patch: 0}

func (v semver) lessThan(other semver) bool {
	if v.major != other.major {
		return v.major < other.major
	}
	if v.minor != other.minor {
		return v.minor < other.minor
	}
	if v.patch != other.patch {
		return v.patch < other.patch
	}
	// SemVer: a pre-release version has lower precedence than a normal version.
	if v.pre == other.pre {
		return false
	}
	if v.pre == "" {
		return false
	}
	if other.pre == "" {
		return true
	}
	return v.pre < other.pre
}

func parseSemverToken(token string) (semver, bool) {
	trimmed := strings.TrimSpace(token)
	trimmed = strings.TrimLeft(trimmed, "vV")
	if trimmed == "" {
		return semver{}, false
	}
	// Strip build metadata.
	if plusIdx := strings.IndexByte(trimmed, '+'); plusIdx >= 0 {
		trimmed = trimmed[:plusIdx]
	}
	var pre string
	if dashIdx := strings.IndexByte(trimmed, '-'); dashIdx >= 0 {
		pre = trimmed[dashIdx+1:]
		trimmed = trimmed[:dashIdx]
	}
	parts := strings.Split(trimmed, ".")
	if len(parts) == 3 {
		maj, err1 := strconv.ParseUint(parts[0], 10, 64)
		min, err2 := strconv.ParseUint(parts[1], 10, 64)
		pat, err3 := strconv.ParseUint(parts[2], 10, 64)
		if err1 == nil && err2 == nil && err3 == nil {
			return semver{major: maj, minor: min, patch: pat, pre: pre}, true
		}
		return semver{}, false
	}
	if len(parts) == 2 && pre == "" {
		maj, err1 := strconv.ParseUint(parts[0], 10, 64)
		min, err2 := strconv.ParseUint(parts[1], 10, 64)
		if err1 == nil && err2 == nil {
			return semver{major: maj, minor: min, patch: 0}, true
		}
	}
	return semver{}, false
}

func parseSemver(raw string) (semver, bool) {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return unicode.IsSpace(r) || r == ',' || r == ';' || r == '(' || r == ')' || r == '[' || r == ']'
	})
	for _, tok := range fields {
		if v, ok := parseSemverToken(tok); ok {
			return v, true
		}
	}
	return semver{}, false
}

// CheckAntigravityInstallation verifies `agy >= 1.5.0`.
func CheckAntigravityInstallation(path string, version *string) core.Installation {
	if version == nil {
		return core.Installation{
			Kind:   core.InstallUnusable,
			Reason: fmt.Sprintf("`%s --version` returned no version; `agy >= 1.5.0` is required", path),
		}
	}
	raw := *version
	parsed, ok := parseSemver(raw)
	if !ok {
		return core.Installation{
			Kind:   core.InstallUnusable,
			Reason: fmt.Sprintf("could not parse Antigravity CLI version `%s`; `agy >= 1.5.0` is required", raw),
		}
	}
	if parsed.lessThan(minAntigravityVersion) {
		return core.Installation{
			Kind:   core.InstallUnusable,
			Reason: fmt.Sprintf("Antigravity CLI %s is below minimum supported version 1.5.0; upgrade `agy` to >= 1.5.0", raw),
		}
	}
	v := raw
	return core.Installation{
		Kind:    core.InstallAvailable,
		Version: &v,
		Path:    path,
	}
}

func antigravitySpawnArgs(baseArgs []string, opts *core.SessionOptions) []string {
	args := make([]string, len(baseArgs))
	copy(args, baseArgs)
	if !opts.InheritsNativePermissions() && opts.PermissionMode.Effective() == core.PermissionBypass && !slices.Contains(args, "--dangerously-skip-permissions") {
		args = append(args, "--dangerously-skip-permissions")
	}
	for _, dir := range opts.AdditionalDirectories {
		args = append(args, "--add-dir", dir)
	}
	return args
}

func antigravitySpawnEnv(opts *core.SessionOptions) []core.EnvVar {
	env := make([]core.EnvVar, len(opts.Env))
	copy(env, opts.Env)
	defaults := []core.EnvVar{
		{Key: "AGY_CLI_DISABLE_AUTO_UPDATE", Value: "1"},
		{Key: "PYTHONUNBUFFERED", Value: "1"},
	}
	for _, kv := range defaults {
		found := false
		for _, e := range env {
			if e.Key == kv.Key {
				found = true
				break
			}
		}
		if !found {
			env = append(env, kv)
		}
	}
	return env
}

func flagValue(args []string, names []string) (string, bool) {
	for i := range args {
		arg := args[i]
		for _, name := range names {
			if arg == name {
				if i+1 < len(args) {
					return args[i+1], true
				}
			} else if rest, ok := strings.CutPrefix(arg, name+"="); ok {
				return rest, true
			}
		}
	}
	return "", false
}

func lookupEnv(key string, env []core.EnvVar, baseEnv []core.EnvVar, hasBaseEnv bool) (string, bool) {
	for _, e := range slices.Backward(env) {
		if e.Key == key {
			if e.Value != "" {
				return e.Value, true
			}
			return "", false
		}
	}
	if hasBaseEnv {
		for _, b := range slices.Backward(baseEnv) {
			if b.Key == key {
				if b.Value != "" {
					return b.Value, true
				}
				return "", false
			}
		}
		return "", false
	}
	if v := os.Getenv(key); v != "" {
		return v, true
	}
	return "", false
}

func resolveAntigravityDBDirs(args []string, env []core.EnvVar, baseEnv []core.EnvVar, hasBaseEnv bool) (string, string, bool) {
	geminiDir, ok := flagValue(args, []string{"--gemini-dir", "--gemini_dir"})
	if !ok {
		if v, okEnv := lookupEnv("GEMINI_HOME", env, baseEnv, hasBaseEnv); okEnv {
			geminiDir = v
			ok = true
		} else if h, okHome := lookupEnv("HOME", env, baseEnv, hasBaseEnv); okHome {
			geminiDir = filepath.Join(h, ".gemini")
			ok = true
		}
	}
	if !ok {
		return "", "", false
	}
	appDataDir, okApp := flagValue(args, []string{"--app-data-dir", "--app_data_dir"})
	if !okApp {
		appDataDir = "antigravity-cli"
	}
	return geminiDir, appDataDir, true
}

// authURLLine detects the plain-text stdout authentication banner emitted by `agy acp`
// when signed out, before the line reaches JSON-RPC framing.
func authURLLine(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	rest, ok := strings.CutPrefix(trimmed, authLinkPrefix)
	if !ok {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

type agyInitFS struct {
	ReadTextFile  bool `json:"readTextFile"`
	WriteTextFile bool `json:"writeTextFile"`
}

type agyInitClientCaps struct {
	FS       agyInitFS `json:"fs"`
	Terminal bool      `json:"terminal"`
	Meta     jsonObj   `json:"_meta,omitempty"`
}

type acpClientInfo struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version"`
}

type agyInitializeParams struct {
	ProtocolVersion    int               `json:"protocolVersion"`
	ClientCapabilities agyInitClientCaps `json:"clientCapabilities"`
	ClientInfo         acpClientInfo     `json:"clientInfo"`
}

// antigravityInitializeParams builds ACP v2 `initialize` parameters tailored for `agy >= 1.5.0`.
func antigravityInitializeParams() json.RawMessage {
	return mustMarshalJSON(agyInitializeParams{
		ProtocolVersion: 2,
		ClientCapabilities: agyInitClientCaps{
			FS: agyInitFS{
				ReadTextFile:  false,
				WriteTextFile: false,
			},
			Terminal: false,
		},
		ClientInfo: acpClientInfo{
			Name:    "vibevalley",
			Title:   "VibeValley",
			Version: clientVersionStr,
		},
	})
}

// pickAntigravityAuthMethod chooses a non-interactive authentication method to invoke proactively
// before `session/new` or `session/resume`, if configured or backed by credentials.
func pickAntigravityAuthMethod(init json.RawMessage, env []core.EnvVar, baseEnv []core.EnvVar, hasBaseEnv bool) (string, bool) {
	for _, key := range []string{"AGY_ACP_AUTH_METHOD", "OAR_ANTIGRAVITY_AUTH_METHOD"} {
		if method, ok := lookupEnv(key, env, baseEnv, hasBaseEnv); ok {
			return method, true
		}
	}
	_, hasGeminiAPIKey := lookupEnv("GEMINI_API_KEY", env, baseEnv, hasBaseEnv)
	obj := decodeJSONObj(init)
	if obj == nil {
		return "", false
	}
	methods := decodeJSONArray(obj["authMethods"])
	for _, method := range methods {
		mObj := decodeJSONObj(method)
		if mObj == nil {
			continue
		}
		id, ok := getObjString(mObj, "id")
		if !ok {
			continue
		}
		var interactive *bool
		if b, ok := decodeJSONBool(mObj["interactive"]); ok {
			interactive = &b
		} else if metaRaw, ok := jsonPointer(method, "/_meta/interactive"); ok {
			if b, ok := decodeJSONBool(metaRaw); ok {
				interactive = &b
			}
		}
		if interactive != nil {
			if !*interactive {
				return id, true
			}
			continue
		}
		kind, _ := getObjString(mObj, "type")
		kind = strings.ToLower(kind)
		lowerID := strings.ToLower(id)
		isAPIKey := kind == "api_key" || kind == "apikey" || strings.Contains(lowerID, "api_key") || strings.Contains(lowerID, "api-key")
		if isAPIKey {
			if hasGeminiAPIKey {
				return id, true
			}
			continue
		}
		looksNonInteractive := kind == "token" || kind == "env" || kind == "env_var" ||
			kind == "service_account" || kind == "cached" || kind == "stored" ||
			kind == "agent" || kind == "none" ||
			strings.Contains(lowerID, "token") ||
			strings.Contains(lowerID, "service-account") ||
			strings.Contains(lowerID, "service_account") ||
			strings.Contains(lowerID, "cached") ||
			strings.Contains(lowerID, "stored")
		if looksNonInteractive {
			return id, true
		}
	}
	return "", false
}

func isAntigravityAuthError(code *int64, message string, data json.RawMessage) bool {
	if code != nil && *code == -32000 {
		return true
	}
	dataText := ""
	if !isJSONNull(data) {
		dataText = string(data)
	}
	combined := strings.ToLower(message + " " + dataText)
	if strings.Contains(combined, "no browser is available here") ||
		strings.Contains(combined, "authentication required") ||
		strings.Contains(combined, "not authenticated") ||
		strings.Contains(combined, "login required") {
		return true
	}
	return code != nil && *code == -32603 && (strings.Contains(combined, "authenticate") || strings.Contains(combined, "login") || strings.Contains(combined, "auth"))
}

func supportsAppendSystemPrompt(init json.RawMessage) bool {
	raw, ok := jsonPointer(init, "/agentCapabilities/_meta/antigravity/systemPrompt/append")
	if !ok {
		return false
	}
	b, ok := decodeJSONBool(raw)
	return ok && b
}

type agySystemPromptMeta struct {
	SystemPrompt struct {
		Append string `json:"append"`
	} `json:"systemPrompt"`
}

func buildAntigravitySessionMeta(init json.RawMessage, appendSystemPrompt *string) (jsonObj, bool) {
	if appendSystemPrompt == nil || *appendSystemPrompt == "" {
		return nil, false
	}
	if !supportsAppendSystemPrompt(init) {
		return nil, false
	}
	var sp agySystemPromptMeta
	sp.SystemPrompt.Append = *appendSystemPrompt
	return jsonObj{
		"antigravity": mustMarshalJSON(sp),
	}, true
}

// isInteractionRequest reports whether an ACP `session/request_permission` toolCall is
// an interactive multi-choice question (`interaction_*`). These MUST NEVER be auto-approved.
func isInteractionRequest(toolCall json.RawMessage) bool {
	id, ok := strOf(toolCall, "toolCallId")
	return ok && strings.HasPrefix(id, "interaction_")
}

func securityWarningOf(option json.RawMessage) (string, bool) {
	metaRaw, ok := jsonPointer(option, "/_meta/agy.security.warning")
	if !ok || isJSONNull(metaRaw) {
		return "", false
	}
	if s, ok := decodeJSONString(metaRaw); ok {
		trimmed := strings.TrimSpace(s)
		if trimmed != "" {
			return trimmed, true
		}
		return "", false
	}
	if arr := decodeJSONArray(metaRaw); arr != nil {
		var joined []string
		for _, item := range arr {
			if s, ok := decodeJSONString(item); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					joined = append(joined, trimmed)
				}
			}
		}
		if len(joined) > 0 {
			return strings.Join(joined, "; "), true
		}
	}
	return "", false
}

func extractSecurityWarnings(options json.RawMessage) []string {
	var warnings []string
	for _, opt := range decodeJSONArray(options) {
		if w, ok := securityWarningOf(opt); ok {
			if !slices.Contains(warnings, w) {
				warnings = append(warnings, w)
			}
		}
	}
	return warnings
}

func parseInteraction(toolCall json.RawMessage, options json.RawMessage) (string, []core.InteractionOption, bool) {
	tcObj := decodeJSONObj(toolCall)
	rawInput := json.RawMessage("null")
	if tcObj != nil {
		if ri, ok := tcObj["rawInput"]; ok {
			rawInput = ri
		}
	}
	riObj := decodeJSONObj(rawInput)
	question := ""
	for _, k := range []string{"question", "prompt", "message", "text"} {
		if s, ok := getObjString(riObj, k); ok && strings.TrimSpace(s) != "" {
			question = s
			break
		}
	}
	if question == "" {
		if title, ok := getObjString(tcObj, "title"); ok && strings.TrimSpace(title) != "" {
			question = title
		} else {
			question = "Question"
		}
	}

	var parsedOptions []core.InteractionOption
	for _, opt := range decodeJSONArray(options) {
		oObj := decodeJSONObj(opt)
		if oObj == nil {
			continue
		}
		id, ok := getObjString(oObj, "optionId")
		if !ok {
			id, ok = getObjString(oObj, "id")
		}
		if !ok {
			continue
		}
		label, okL := getObjString(oObj, "name")
		if !okL {
			label, okL = getObjString(oObj, "label")
		}
		if !okL {
			label = id
		}
		var desc *string
		if d, ok := getObjString(oObj, "description"); ok && strings.TrimSpace(d) != "" {
			dd := d
			desc = &dd
		} else if mdRaw, ok := jsonPointer(opt, "/_meta/description"); ok {
			if d, ok := decodeJSONString(mdRaw); ok && strings.TrimSpace(d) != "" {
				dd := d
				desc = &dd
			}
		}
		var kind *string
		if k, ok := getObjString(oObj, "kind"); ok {
			kk := k
			kind = &kk
		}
		var warning *string
		if w, ok := securityWarningOf(opt); ok {
			ww := w
			warning = &ww
		}
		parsedOptions = append(parsedOptions, core.InteractionOption{
			ID:          id,
			Label:       label,
			Description: desc,
			Kind:        kind,
			Warning:     warning,
		})
	}
	if parsedOptions == nil {
		parsedOptions = []core.InteractionOption{}
	}

	var explicitCustom *bool
	for _, k := range []string{"allowCustom", "allow_custom", "allowFreeText", "freeform"} {
		if riObj != nil {
			if b, ok := decodeJSONBool(riObj[k]); ok {
				explicitCustom = &b
				break
			}
		}
		if mRaw, ok := jsonPointer(toolCall, "/_meta/"+k); ok {
			if b, ok := decodeJSONBool(mRaw); ok {
				explicitCustom = &b
				break
			}
		}
	}
	hasCustomOption := false
	for _, o := range parsedOptions {
		lowID := strings.ToLower(o.ID)
		if lowID == "custom" || lowID == "other" || lowID == "freeform" {
			hasCustomOption = true
			break
		}
		if o.Kind != nil {
			lowK := strings.ToLower(*o.Kind)
			if lowK == "custom" || lowK == "other" || lowK == "freeform" {
				hasCustomOption = true
				break
			}
		}
	}
	allowCustom := hasCustomOption || len(parsedOptions) == 0
	if explicitCustom != nil {
		allowCustom = *explicitCustom
	}
	return question, parsedOptions, allowCustom
}

// clientAutoAllow implements Antigravity's client-side auto-approval policy for non-interaction tools.
func clientAutoAllow(mode core.PermissionMode, toolKind string) bool {
	switch mode.Effective() {
	case core.PermissionBypass:
		return true
	case core.PermissionAcceptEdits:
		switch toolKind {
		case "read", "search", "think", "edit", "delete", "move":
			return true
		default:
			return false
		}
	case core.PermissionAsk, core.PermissionPlan:
		switch toolKind {
		case "read", "search", "think":
			return true
		default:
			return false
		}
	default:
		return false
	}
}

type missingPlanModeError struct {
	available []string
}

func (e missingPlanModeError) Error() string {
	return fmt.Sprintf("antigravity has no plan mode (available modes: %q)", e.available)
}

func wireModeForAntigravity(mode core.PermissionMode, available []string, leavingPlan bool) (*string, error) {
	findNormalized := func(targets ...string) *string {
		for _, id := range available {
			if slices.Contains(targets, normalizeModeID(id)) {
				v := id
				return &v
			}
		}
		return nil
	}
	switch mode.Effective() {
	case core.PermissionPlan:
		if found := findNormalized("plan", "planmode", "readonly"); found != nil {
			return found, nil
		}
		return nil, missingPlanModeError{available: append([]string(nil), available...)}
	case core.PermissionAcceptEdits:
		if found := findNormalized("acceptedits"); found != nil {
			return found, nil
		}
		if leavingPlan {
			return findNormalized("default", "ask"), nil
		}
		return nil, nil
	case core.PermissionAsk, core.PermissionBypass:
		if leavingPlan {
			return findNormalized("default", "ask"), nil
		}
		return nil, nil
	default:
		return nil, nil
	}
}

