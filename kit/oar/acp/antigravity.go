package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/kit/oar/core"
)

const (
	FieldTextLimit   = 8 * 1024
	PayloadByteLimit = 64 * 1024
	PayloadNodeLimit = 512

	authLinkPrefix   = "Open the following link to authenticate the ACP server:"
	usageTimeout     = 20 * time.Second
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
	if opts.PermissionMode.Effective() == core.PermissionBypass && !slices.Contains(args, "--dangerously-skip-permissions") {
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
	for i := 0; i < len(args); i++ {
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
	for i := len(env) - 1; i >= 0; i-- {
		if env[i].Key == key {
			if env[i].Value != "" {
				return env[i].Value, true
			}
			return "", false
		}
	}
	if hasBaseEnv {
		for i := len(baseEnv) - 1; i >= 0; i-- {
			if baseEnv[i].Key == key {
				if baseEnv[i].Value != "" {
					return baseEnv[i].Value, true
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

// ---- Tool payload normalization & truncation --------------------------------

var dataImageRE = regexp.MustCompile(`data:image/[a-zA-Z0-9.+-]+(?:;base64)?,[A-Za-z0-9+/=_%-]+`)

func stripInlineDataImages(text string) string {
	if !strings.Contains(text, "data:image/") {
		return text
	}
	return dataImageRE.ReplaceAllString(text, "[inline image omitted]")
}

func truncateUTF8Head(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	const suffix = "\n...[truncated]"
	if maxBytes <= len(suffix) {
		end := maxBytes
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		return text[:end]
	}
	end := maxBytes - len(suffix)
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + suffix
}

func truncateUTF8Tail(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	const prefix = "...[truncated]\n"
	if maxBytes <= len(prefix) {
		start := len(text) - maxBytes
		if start < 0 {
			start = 0
		}
		for start < len(text) && !utf8.RuneStart(text[start]) {
			start++
		}
		return text[start:]
	}
	start := len(text) - (maxBytes - len(prefix))
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	return prefix + text[start:]
}

func canonicalToolKey(key string) string {
	switch key {
	case "CommandLine", "command_line", "commandLine", "command":
		return "command"
	case "Cwd", "WorkingDirectory", "working_dir", "workingDir", "cwd":
		return "cwd"
	case "combinedOutput", "combined_output":
		return "output"
	case "exitCode", "exit_code":
		return "exitCode"
	default:
		return key
	}
}

func preferTailKey(key string) bool {
	switch key {
	case "output", "stdout", "stderr", "combinedOutput", "combined_output":
		return true
	default:
		return false
	}
}

type payloadBudget struct {
	nodes int
	bytes int
}

func newPayloadBudget() payloadBudget {
	return payloadBudget{
		nodes: PayloadNodeLimit,
		bytes: PayloadByteLimit,
	}
}

func (b *payloadBudget) takeNode() bool {
	if b.nodes <= 0 {
		return false
	}
	b.nodes--
	return true
}

func (b *payloadBudget) takeBytes(amount int) bool {
	if amount > b.bytes {
		return false
	}
	b.bytes -= amount
	return true
}

var truncatedJSONString = json.RawMessage(`"...[truncated]"`)

func normalizeValue(raw json.RawMessage, key string, budget *payloadBudget) json.RawMessage {
	if !budget.takeNode() {
		return truncatedJSONString
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return json.RawMessage("null")
	}
	switch trimmed[0] {
	case 't', 'f':
		return cloneRaw(trimmed)
	case '"':
		s, ok := decodeJSONString(trimmed)
		if !ok {
			return json.RawMessage("null")
		}
		cleaned := stripInlineDataImages(s)
		limit := FieldTextLimit
		if budget.bytes < limit {
			limit = budget.bytes
		}
		var capped string
		if preferTailKey(key) {
			capped = truncateUTF8Tail(cleaned, limit)
		} else {
			capped = truncateUTF8Head(cleaned, limit)
		}
		if len(capped) >= budget.bytes {
			budget.bytes = 0
		} else {
			budget.bytes -= len(capped)
		}
		return mustMarshalJSON(capped)
	case '[':
		items := decodeJSONArray(trimmed)
		capHint := len(items)
		if budget.nodes < capHint {
			capHint = budget.nodes
		}
		out := make([]json.RawMessage, 0, capHint)
		for _, item := range items {
			if budget.nodes == 0 || budget.bytes == 0 {
				out = append(out, truncatedJSONString)
				break
			}
			out = append(out, normalizeValue(item, "", budget))
		}
		return mustMarshalJSON(out)
	case '{':
		pairs, ok := decodeOrderedJSONObj(trimmed)
		if !ok {
			return json.RawMessage("{}")
		}
		// Canonicalize keys, keeping explicit canonical keys over aliases.
		canonical := make([]orderedKV, 0, len(pairs))
		for _, kv := range pairs {
			target := canonicalToolKey(kv.Key)
			idx := -1
			for i := range canonical {
				if canonical[i].Key == target {
					idx = i
					break
				}
			}
			if idx >= 0 {
				if kv.Key == target {
					canonical[idx].Val = kv.Val
				}
			} else {
				canonical = append(canonical, orderedKV{Key: target, Val: kv.Val})
			}
		}
		var outputVal json.RawMessage
		hasOutput := false
		for _, kv := range canonical {
			if kv.Key == "output" {
				outputVal = kv.Val
				hasOutput = true
				break
			}
		}
		out := make([]orderedKV, 0, len(canonical))
		for _, kv := range canonical {
			if kv.Key == "formatted_output" && hasOutput && jsonCanonicalEqual(kv.Val, outputVal) {
				continue
			}
			if budget.nodes == 0 || budget.bytes == 0 {
				out = append(out, orderedKV{Key: "_truncated", Val: json.RawMessage("true")})
				break
			}
			_ = budget.takeBytes(len(kv.Key) + 4)
			norm := normalizeValue(kv.Val, kv.Key, budget)
			out = append(out, orderedKV{Key: kv.Key, Val: norm})
		}
		return encodeOrderedJSONObj(out)
	default:
		// Number
		_ = budget.takeBytes(16)
		return cloneRaw(trimmed)
	}
}

func normalizeToolInput(raw json.RawMessage, kind string) json.RawMessage {
	budget := newPayloadBudget()
	normalized := normalizeValue(raw, "", &budget)
	if kind != "" {
		if isJSONNull(normalized) {
			return mustMarshalJSON(struct {
				Kind string `json:"kind"`
			}{Kind: kind})
		}
		if pairs, ok := decodeOrderedJSONObj(normalized); ok {
			hasKind := false
			for _, kv := range pairs {
				if kv.Key == "kind" {
					hasKind = true
					break
				}
			}
			if !hasKind {
				pairs = append(pairs, orderedKV{Key: "kind", Val: mustMarshalJSON(kind)})
				return encodeOrderedJSONObj(pairs)
			}
		}
	}
	return normalized
}

func normalizeToolText(text string, kind string) string {
	cleaned := stripInlineDataImages(text)
	if kind == "execute" {
		return truncateUTF8Tail(cleaned, FieldTextLimit)
	}
	return truncateUTF8Head(cleaned, FieldTextLimit)
}

func normalizeToolOutput(raw json.RawMessage, kind string) (string, bool) {
	if isJSONNull(raw) {
		return "", false
	}
	if s, ok := decodeJSONString(raw); ok {
		return normalizeToolText(s, kind), true
	}
	budget := newPayloadBudget()
	normalized := normalizeValue(raw, "", &budget)
	if out, ok := strOf(normalized, "output"); ok {
		return out, true
	}
	serialized := string(normalized)
	if len(serialized) > PayloadByteLimit {
		return truncateUTF8Head(serialized, PayloadByteLimit), true
	}
	return serialized, true
}

// ---- Background / schedule continuation tracking ----------------------------

// BackgroundTracker tracks open non-daemon execute, schedule, and async child tool calls
// so Antigravity turns stay open until detached continuation completes.
type BackgroundTracker struct {
	open map[string]struct{}
}

func isDaemonInput(rawInput json.RawMessage) bool {
	obj := decodeJSONObj(rawInput)
	if obj == nil {
		return false
	}
	for _, k := range []string{"IsDaemon", "isDaemon", "is_daemon"} {
		if b, ok := decodeJSONBool(obj[k]); ok && b {
			return true
		}
	}
	return false
}

func isScheduleTitle(title string) bool {
	lower := strings.ToLower(title)
	return lower == "schedule" || strings.HasPrefix(lower, "run schedule") || strings.HasPrefix(lower, "running schedule")
}

func isAsyncChildTool(title string) bool {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return false
	}
	afterColon := trimmed
	if idx := strings.LastIndexByte(trimmed, ':'); idx >= 0 {
		afterColon = trimmed[idx+1:]
	}
	bare := afterColon
	if idx := strings.LastIndexByte(afterColon, '.'); idx >= 0 {
		bare = afterColon[idx+1:]
	}
	switch strings.ToLower(strings.TrimSpace(bare)) {
	case "invoke_subagent", "start_subagent", "run_workflow", "swarm_wait":
		return true
	default:
		return false
	}
}

// OnToolUpdate absorbs one tool_call / tool_call_update status transition.
func (t *BackgroundTracker) OnToolUpdate(id, title, kind string, rawInput json.RawMessage, status string) {
	if status == "completed" || status == "failed" || status == "cancelled" {
		if t.open != nil {
			delete(t.open, id)
		}
		return
	}
	daemon := isDaemonInput(rawInput)
	trackable := (!daemon && (kind == "execute" || isScheduleTitle(title))) || isAsyncChildTool(title)
	if trackable {
		if t.open == nil {
			t.open = make(map[string]struct{})
		}
		t.open[id] = struct{}{}
	}
}

// HasOpen reports whether any background continuation tool is currently active.
func (t *BackgroundTracker) HasOpen() bool {
	return len(t.open) > 0
}

// Clear resets all tracked background tools.
func (t *BackgroundTracker) Clear() {
	clear(t.open)
}

// ---- Swarm & subagent ACP tool-call -> EventKind::Subagent* tracker ---------

type childToolKind uint8

const (
	childToolSwarm childToolKind = iota + 1
	childToolInvokeSubagent
	childToolSwarmWait
	childToolPostMessage
	childToolPassiveSignal
)

type childCallState struct {
	tool         childToolKind
	input        json.RawMessage
	emittedStart bool
	emittedEnd   bool
}

// ChildActivityTracker maps Antigravity ACP `tool_call` / `tool_call_update` frames
// for `/swarm` and `invoke_subagent` tools into structured `EventSubagent*` events.
type ChildActivityTracker struct {
	calls map[string]*childCallState
}

func classifyChildTool(title string) (childToolKind, bool) {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return 0, false
	}
	afterColon := trimmed
	if idx := strings.LastIndexByte(trimmed, ':'); idx >= 0 {
		afterColon = trimmed[idx+1:]
	}
	bare := afterColon
	if idx := strings.LastIndexByte(afterColon, '.'); idx >= 0 {
		bare = afterColon[idx+1:]
	}
	switch strings.ToLower(strings.TrimSpace(bare)) {
	case "swarm":
		return childToolSwarm, true
	case "invoke_subagent", "start_subagent":
		return childToolInvokeSubagent, true
	case "swarm_wait":
		return childToolSwarmWait, true
	case "post_message":
		return childToolPostMessage, true
	case "read_board", "define_subagent":
		return childToolPassiveSignal, true
	default:
		return 0, false
	}
}

func firstNonEmptyStr(obj jsonObj, keys ...string) (string, bool) {
	for _, k := range keys {
		if s, ok := getObjString(obj, k); ok {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				return trimmed, true
			}
		}
	}
	return "", false
}

func childOutputSummary(update json.RawMessage) *string {
	obj := decodeJSONObj(update)
	if obj == nil {
		return nil
	}
	if arr := decodeJSONArray(obj["content"]); arr != nil {
		var texts []string
		for _, item := range arr {
			s, ok := strOf(item, "text")
			if !ok {
				if cRaw, okPtr := jsonPointer(item, "/content/text"); okPtr {
					s, ok = decodeJSONString(cRaw)
				}
			}
			if ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					texts = append(texts, trimmed)
				}
			}
		}
		if len(texts) > 0 {
			res := truncateUTF8Head(stripInlineDataImages(strings.Join(texts, "\n")), 512)
			return &res
		}
	}
	if rawOut, ok := obj["rawOutput"]; ok && !isJSONNull(rawOut) {
		if s, ok := decodeJSONString(rawOut); ok {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				res := truncateUTF8Head(stripInlineDataImages(trimmed), 512)
				return &res
			}
		} else if mObj := decodeJSONObj(rawOut); mObj != nil {
			if s, ok := firstNonEmptyStr(mObj, "output", "message", "summary"); ok {
				res := truncateUTF8Head(stripInlineDataImages(s), 512)
				return &res
			}
		}
	}
	return nil
}

// OnToolUpdate absorbs one `tool_call` / `tool_call_update` frame and returns
// `(matchedChildTool, events)`.
func (t *ChildActivityTracker) OnToolUpdate(parentSessionID string, update json.RawMessage) (bool, []core.EventKind) {
	obj := decodeJSONObj(update)
	if obj == nil {
		return false, nil
	}
	callID, ok := getObjString(obj, "toolCallId")
	if !ok || callID == "" {
		return false, nil
	}
	title, _ := getObjString(obj, "title")
	if t.calls == nil {
		t.calls = make(map[string]*childCallState)
	}
	state, exists := t.calls[callID]
	if !exists {
		tool, okTool := classifyChildTool(title)
		if !okTool {
			return false, nil
		}
		state = &childCallState{
			tool:  tool,
			input: json.RawMessage("null"),
		}
		t.calls[callID] = state
	}
	if rawInput, has := obj["rawInput"]; has && !isEmptyInput(rawInput) {
		state.input = cloneRaw(rawInput)
	}

	status, _ := getObjString(obj, "status")
	terminal := status == "completed" || status == "failed" || status == "cancelled"
	inObj := decodeJSONObj(state.input)
	var events []core.EventKind

	switch state.tool {
	case childToolSwarm:
		action, hasAction := firstNonEmptyStr(inObj, "action")
		if !state.emittedStart && hasAction {
			state.emittedStart = true
			switch action {
			case "add":
				baseName, okName := firstNonEmptyStr(inObj, "name")
				if !okName {
					baseName = callID
				}
				var brief *string
				if b, okB := firstNonEmptyStr(inObj, "brief"); okB {
					trunc := truncateUTF8Head(stripInlineDataImages(b), 1024)
					brief = &trunc
				}
				tasksArr := decodeJSONArray(inObj["tasks"])
				count := uint64(1)
				if nVal, okN := decodeJSONUint64(inObj["n"]); okN {
					count = nVal
				}
				type spawnedWorker struct {
					name string
					task *string
				}
				var spawned []spawnedWorker
				if len(tasksArr) > 0 {
					for idx, item := range tasksArr {
						worker := fmt.Sprintf("%s-%d", baseName, idx+1)
						sliceTask := ""
						if s, okS := decodeJSONString(item); okS {
							sliceTask = strings.TrimSpace(s)
						}
						var task *string
						switch {
						case sliceTask != "" && brief != nil:
							v := truncateUTF8Head(sliceTask+": "+*brief, 1024)
							task = &v
						case sliceTask != "":
							v := sliceTask
							task = &v
						case brief != nil:
							v := *brief
							task = &v
						}
						spawned = append(spawned, spawnedWorker{name: worker, task: task})
					}
				} else if count > 1 {
					limit := count
					if limit > 16 {
						limit = 16
					}
					for i := uint64(1); i <= limit; i++ {
						var task *string
						if brief != nil {
							v := *brief
							task = &v
						}
						spawned = append(spawned, spawnedWorker{
							name: fmt.Sprintf("%s-%d", baseName, i),
							task: task,
						})
					}
				} else {
					spawned = append(spawned, spawnedWorker{name: baseName, task: brief})
				}
				for _, w := range spawned {
					agentName := w.name
					events = append(events,
						core.EventKind{
							Type:           core.EventSubagentSpawned,
							ParentThreadID: parentSessionID,
							ThreadID:       w.name,
							Task:           w.task,
							AgentName:      &agentName,
						},
						core.EventKind{
							Type:     core.EventSubagentStatusChanged,
							ThreadID: w.name,
							Status:   core.SubagentRunning,
						},
					)
				}
			case "kill":
				if target, okT := firstNonEmptyStr(inObj, "name"); okT {
					events = append(events, core.EventKind{
						Type:     core.EventSubagentStatusChanged,
						ThreadID: target,
						Status:   core.SubagentShutdown,
					})
				}
			}
		}
	case childToolInvokeSubagent:
		hasInput := !isJSONNull(state.input)
		if !state.emittedStart && (hasInput || status == "in_progress" || terminal) {
			state.emittedStart = true
			var agentName *string
			if n, okN := firstNonEmptyStr(inObj, "agent_type", "agentType", "role", "name", "subagent_type"); okN {
				nn := n
				agentName = &nn
			}
			var task *string
			if s, okS := firstNonEmptyStr(inObj, "prompt", "task", "instructions", "description"); okS {
				tt := truncateUTF8Head(stripInlineDataImages(s), 1024)
				task = &tt
			}
			events = append(events,
				core.EventKind{
					Type:           core.EventSubagentSpawned,
					ParentThreadID: parentSessionID,
					ThreadID:       callID,
					Task:           task,
					AgentName:      agentName,
				},
				core.EventKind{
					Type:     core.EventSubagentStatusChanged,
					ThreadID: callID,
					Status:   core.SubagentRunning,
				},
			)
		}
		if terminal && !state.emittedEnd {
			state.emittedEnd = true
			finalStatus := core.SubagentErrored
			switch status {
			case "completed":
				finalStatus = core.SubagentCompleted
			case "cancelled":
				finalStatus = core.SubagentInterrupted
			}
			events = append(events, core.EventKind{
				Type:       core.EventSubagentStatusChanged,
				ThreadID:   callID,
				Status:     finalStatus,
				MessageOpt: childOutputSummary(update),
			})
		}
	case childToolSwarmWait:
		if !terminal && !state.emittedStart {
			state.emittedStart = true
			events = append(events, core.EventKind{
				Type:     core.EventSubagentWait,
				ThreadID: parentSessionID,
				CallID:   callID,
				Targets:  []string{"board"},
				Waiting:  true,
			})
		} else if terminal && !state.emittedEnd {
			state.emittedEnd = true
			events = append(events, core.EventKind{
				Type:     core.EventSubagentWait,
				ThreadID: parentSessionID,
				CallID:   callID,
				Targets:  []string{"board"},
				Waiting:  false,
			})
		}
	case childToolPostMessage:
		if !state.emittedStart {
			if text, okT := firstNonEmptyStr(inObj, "text", "message"); okT {
				state.emittedStart = true
				events = append(events, core.EventKind{
					Type:     core.EventSubagentMessage,
					ThreadID: "swarm-board",
					TurnID:   callID,
					Text:     truncateUTF8Head(stripInlineDataImages(text), 1024),
				})
			}
		}
	case childToolPassiveSignal:
		// Tracked as matched child activity without emitting synthetic events.
	}

	if terminal {
		delete(t.calls, callID)
	}
	return true, events
}

// ---- Account usage / quota probing (`agy usage --json`) ---------------------

type wireUsageOutput struct {
	Status   *string           `json:"status"`
	Response *string           `json:"response"`
	Error    json.RawMessage   `json:"error"`
	Command  *wireUsageCommand `json:"command"`
}

type wireUsageCommand struct {
	Name *string        `json:"name"`
	Data *wireUsageData `json:"data"`
}

type wireUsageData struct {
	Groups []wireUsageGroup `json:"groups"`
}

type wireUsageGroup struct {
	Name    *string           `json:"name"`
	Buckets []wireUsageBucket `json:"buckets"`
}

type wireUsageBucket struct {
	ID                *string  `json:"id"`
	Name              *string  `json:"name"`
	Window            *string  `json:"window"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         *string  `json:"reset_time"`
}

func wireUsageErrorText(raw json.RawMessage) string {
	if isJSONNull(raw) {
		return ""
	}
	if s, ok := decodeJSONString(raw); ok {
		return s
	}
	if s, ok := strOf(raw, "message"); ok {
		return s
	}
	return ""
}

func hasAuthHint(text string) bool {
	lower := strings.ToLower(text)
	return strings.Contains(lower, "open the following link to authenticate") ||
		strings.Contains(lower, "not logged in") ||
		strings.Contains(lower, "not authenticated") ||
		strings.Contains(lower, "authentication required") ||
		strings.Contains(lower, "login required") ||
		strings.Contains(lower, "unauthenticated") ||
		strings.Contains(lower, "please log in") ||
		strings.Contains(lower, "please sign in")
}

func isNonSuccessAuthHint(status, detail, raw string) bool {
	if hasAuthHint(raw) || hasAuthHint(detail) {
		return true
	}
	statusLower := strings.ToLower(status)
	detailLower := strings.ToLower(detail)
	return strings.Contains(statusLower, "auth") ||
		strings.Contains(statusLower, "login") ||
		strings.Contains(detailLower, "authenticate") ||
		strings.Contains(detailLower, "login")
}

func normalizeGroupName(raw *string) string {
	if raw == nil {
		return ""
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if lower == "gemini models" || lower == "gemini" {
		return "Gemini"
	}
	if lower == "claude and gpt models" || lower == "claude and gpt" || lower == "claude/gpt" {
		return "Claude/GPT"
	}
	stripped := trimmed
	if s, ok := strings.CutSuffix(trimmed, " Models"); ok {
		stripped = s
	} else if s, ok := strings.CutSuffix(trimmed, " models"); ok {
		stripped = s
	}
	return strings.TrimSpace(stripped)
}

func normalizeUsageWindow(window, fallbackName, fallbackID *string) (string, *uint64, uint8) {
	const hourMs uint64 = 3_600_000
	const dayMs uint64 = 24 * hourMs
	u64 := func(v uint64) *uint64 { return &v }
	if window != nil {
		if raw := strings.TrimSpace(*window); raw != "" {
			switch strings.ToLower(raw) {
			case "5h", "5_hour", "five_hour":
				return "5h", u64(5 * hourMs), 0
			case "daily", "1d", "24h":
				return "24h", u64(dayMs), 1
			case "weekly", "7d", "seven_day", "1w":
				return "7d", u64(7 * dayMs), 2
			case "monthly", "30d":
				return "30d", u64(30 * dayMs), 3
			default:
				return raw, nil, 4
			}
		}
	}
	if fallbackName != nil {
		if name := strings.TrimSpace(*fallbackName); name != "" {
			lower := strings.ToLower(name)
			if strings.Contains(lower, "five hour") || strings.Contains(lower, "5h") || strings.Contains(lower, "5-hour") {
				return "5h", u64(5 * hourMs), 0
			}
			if strings.Contains(lower, "weekly") || strings.Contains(lower, "7d") || strings.Contains(lower, "7-day") {
				return "7d", u64(7 * dayMs), 2
			}
			return name, nil, 4
		}
	}
	if fallbackID != nil {
		if id := strings.TrimSpace(*fallbackID); id != "" {
			return id, nil, 5
		}
	}
	return "limit", nil, 5
}

func parseUsageJSON(raw string) (wireUsageOutput, error) {
	trimmed := strings.TrimSpace(raw)
	var out wireUsageOutput
	firstErr := json.Unmarshal([]byte(trimmed), &out)
	if firstErr == nil {
		return out, nil
	}
	start := strings.IndexByte(trimmed, '{')
	end := strings.LastIndexByte(trimmed, '}')
	if start >= 0 && end > start && (start > 0 || end+1 < len(trimmed)) {
		var nested wireUsageOutput
		if err := json.Unmarshal([]byte(trimmed[start:end+1]), &nested); err == nil {
			return nested, nil
		}
	}
	return wireUsageOutput{}, firstErr
}

// UsageOf parses the JSON (or auth banner text) emitted by `agy usage --json`.
func UsageOf(raw string) (core.AccountUsage, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return core.AccountUsage{
			Kind:   core.AccountUsageUnsupported,
			Reason: "quota_unavailable",
		}, nil
	}
	parsed, err := parseUsageJSON(trimmed)
	if err != nil {
		if hasAuthHint(trimmed) {
			return core.AccountUsage{
				Kind:   core.AccountUsageReauthRequired,
				Reason: "not_authenticated",
			}, nil
		}
		return core.AccountUsage{}, core.ProtocolError(fmt.Sprintf("could not parse antigravity usage output: %v", err))
	}

	if parsed.Status != nil && !strings.EqualFold(*parsed.Status, "SUCCESS") {
		detail := strings.TrimSpace(wireUsageErrorText(parsed.Error))
		if detail == "" && parsed.Response != nil {
			detail = strings.TrimSpace(*parsed.Response)
		}
		if isNonSuccessAuthHint(*parsed.Status, detail, trimmed) {
			return core.AccountUsage{
				Kind:   core.AccountUsageReauthRequired,
				Reason: "not_authenticated",
			}, nil
		}
		if detail == "" {
			return core.AccountUsage{}, core.ProtocolError(fmt.Sprintf("antigravity usage query returned status `%s`", *parsed.Status))
		}
		return core.AccountUsage{}, core.ProtocolError(fmt.Sprintf("antigravity usage query failed (%s): %s", *parsed.Status, detail))
	}

	if parsed.Command == nil || parsed.Command.Name == nil || *parsed.Command.Name != "usage" {
		return core.AccountUsage{
			Kind:   core.AccountUsageUnsupported,
			Reason: "quota_unavailable",
		}, nil
	}
	if parsed.Command.Data == nil || len(parsed.Command.Data.Groups) == 0 {
		return core.AccountUsage{
			Kind:   core.AccountUsageUnsupported,
			Reason: "quota_unavailable",
		}, nil
	}

	type rankedWindow struct {
		rank uint8
		idx  int
		win  core.UsageWindow
	}
	var windows []core.UsageWindow
	nonEmptyGroups := 0
	exhaustedGroups := 0

	for _, group := range parsed.Command.Data.Groups {
		prefix := normalizeGroupName(group.Name)
		var groupWins []rankedWindow
		for idx, bucket := range group.Buckets {
			if bucket.RemainingFraction == nil || math.IsNaN(*bucket.RemainingFraction) || math.IsInf(*bucket.RemainingFraction, 0) {
				continue
			}
			remaining := *bucket.RemainingFraction
			winLabel, durMs, rank := normalizeUsageWindow(bucket.Window, bucket.Name, bucket.ID)
			label := winLabel
			if prefix != "" {
				label = prefix + " · " + winLabel
			}
			clamped := 1.0 - remaining
			if clamped < 0.0 {
				clamped = 0.0
			} else if clamped > 1.0 {
				clamped = 1.0
			}
			usedRatio := math.Round(clamped*1e6) / 1e6
			var resetsAt *string
			if bucket.ResetTime != nil {
				if s := strings.TrimSpace(*bucket.ResetTime); s != "" {
					resetsAt = &s
				}
			}
			var id *string
			if bucket.ID != nil {
				if s := strings.TrimSpace(*bucket.ID); s != "" {
					id = &s
				}
			}
			groupWins = append(groupWins, rankedWindow{
				rank: rank,
				idx:  idx,
				win: core.UsageWindow{
					Label:      label,
					UsedRatio:  usedRatio,
					ResetsAt:   resetsAt,
					ID:         id,
					DurationMs: durMs,
				},
			})
		}
		if len(groupWins) == 0 {
			continue
		}
		slices.SortFunc(groupWins, func(a, b rankedWindow) int {
			if a.rank != b.rank {
				if a.rank < b.rank {
					return -1
				}
				return 1
			}
			return a.idx - b.idx
		})
		nonEmptyGroups++
		exhausted := false
		for _, rw := range groupWins {
			if rw.win.UsedRatio >= 1.0 {
				exhausted = true
			}
			windows = append(windows, rw.win)
		}
		if exhausted {
			exhaustedGroups++
		}
	}

	if len(windows) == 0 {
		return core.AccountUsage{
			Kind:   core.AccountUsageUnsupported,
			Reason: "quota_unavailable",
		}, nil
	}

	return core.AccountUsage{
		Kind:        core.AccountUsageAvailable,
		RateLimited: nonEmptyGroups > 0 && exhaustedGroups == nonEmptyGroups,
		Windows:     windows,
	}, nil
}

// ReadAccountUsage runs `agy usage --json` in a clean temp directory with
// auto-update disabled and a bounded timeout + process-group reaper.
func ReadAccountUsage(ctx context.Context, binary string) (core.AccountUsage, error) {
	cmd := exec.Command(binary, "usage", "--json")
	cmd.Dir = os.TempDir()
	cmd.Env = append(os.Environ(), "AGY_CLI_DISABLE_AUTO_UPDATE=1")
	out, err := core.RunOutputWithTimeout(ctx, cmd, usageTimeout, -1)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
			return core.AccountUsage{}, core.NotAvailableError(fmt.Sprintf("cannot start %s: %v", binary, err))
		}
		return core.AccountUsage{}, core.IoError(fmt.Sprintf("failed waiting for antigravity usage query: %v", err))
	}
	if out.TimedOut {
		return core.AccountUsage{}, core.IoError("antigravity did not answer the usage query in time")
	}

	stdout := out.StdoutLossy()
	stderr := out.StderrLossy()
	code, hasCode := out.Code()
	codeDesc := "None"
	if hasCode {
		codeDesc = fmt.Sprintf("Some(%d)", code)
	}

	if strings.TrimSpace(stdout) != "" {
		usage, parseErr := UsageOf(stdout)
		if parseErr == nil {
			if usage.Kind == core.AccountUsageUnsupported && hasAuthHint(stderr) {
				return core.AccountUsage{
					Kind:   core.AccountUsageReauthRequired,
					Reason: "not_authenticated",
				}, nil
			}
			return usage, nil
		}
		if hasAuthHint(stderr) {
			return core.AccountUsage{
				Kind:   core.AccountUsageReauthRequired,
				Reason: "not_authenticated",
			}, nil
		}
		if !out.Success() {
			detail := strings.TrimSpace(stderr)
			if detail == "" {
				return core.AccountUsage{}, core.ProtocolError(fmt.Sprintf("antigravity usage query failed (exit %s): %v", codeDesc, parseErr))
			}
			return core.AccountUsage{}, core.ProtocolError(fmt.Sprintf("antigravity usage query failed (exit %s): %s", codeDesc, detail))
		}
		return core.AccountUsage{}, parseErr
	}

	if hasAuthHint(stderr) {
		return core.AccountUsage{
			Kind:   core.AccountUsageReauthRequired,
			Reason: "not_authenticated",
		}, nil
	}
	if !out.Success() {
		detail := strings.TrimSpace(stderr)
		if detail == "" {
			detail = "no output"
		}
		return core.AccountUsage{}, core.ProtocolError(fmt.Sprintf("antigravity usage query failed (exit %s): %s", codeDesc, detail))
	}
	return core.AccountUsage{
		Kind:   core.AccountUsageUnsupported,
		Reason: "quota_unavailable",
	}, nil
}
