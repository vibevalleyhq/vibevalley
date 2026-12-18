package acp

import (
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

func sanitizePayload(data []byte) string {
	if len(data) > payloadScanLimit {
		data = data[:payloadScanLimit]
	}
	var out strings.Builder
	out.Grow(len(data))
	lastSpace := false
	lastNewline := false
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		data = data[size:]
		if r == '\n' || r == '\r' {
			if !lastNewline {
				out.WriteByte('\n')
				lastNewline = true
			}
			lastSpace = false
		} else if r == '\t' || r == ' ' || unicode.IsControl(r) || r == utf8.RuneError {
			if !lastSpace && !lastNewline {
				out.WriteByte(' ')
				lastSpace = true
			}
		} else {
			out.WriteRune(r)
			lastSpace = false
			lastNewline = false
		}
	}
	return out.String()
}

var (
	reErrorTuple = regexp.MustCompile(`Error\s+(\d{3})\s*,\s*Message:\s*([^\n]+?)(?:,\s*Status:\s*([A-Z0-9_]+))?(?:\n|$)`)
	reStatusCode = regexp.MustCompile(`STATUS\s*\(\s*code\s+(\d{3})\s*\)\s*:\s*([^\n]+)`)
	reRetryHint  = regexp.MustCompile(`(?:quotaResetTimeStamp|quotaResetDelay|retryDelay)["':=\s]+([0-9A-Za-z:\-.+]+)`)
)

// ParseErrorPayload extracts structured HTTP status, quota exhaustion, thinking-signature,
// and retry-hint metadata from raw `step_type = 17` SQLite bytes.
func ParseErrorPayload(data []byte) SilentError {
	if len(data) > errorProtoScanLimit {
		data = data[:errorProtoScanLimit]
	}
	return parseErrorBlobs(data)
}

func parseErrorBlobs(blobs ...[]byte) SilentError {
	var scanParts []string
	var fallbackParts []string
	preferred := ""

	for _, blob := range blobs {
		if len(blob) == 0 {
			continue
		}
		if pref, protoStrings, ok := extractProtoError(blob); ok {
			if preferred == "" && pref != "" {
				preferred = pref
			}
			if len(protoStrings) > 0 {
				scanParts = append(scanParts, strings.Join(protoStrings, "\n"))
			}
			continue
		}
		sanitized := sanitizePayload(blob)
		if sanitized != "" {
			scanParts = append(scanParts, sanitized)
			fallbackParts = append(fallbackParts, sanitized)
		}
	}

	text := strings.Join(scanParts, "\n")
	var statusCode *uint16
	extractedMsg := ""
	extractedStatus := ""

	if m := reErrorTuple.FindStringSubmatch(text); m != nil {
		if code, err := strconv.ParseUint(m[1], 10, 16); err == nil {
			c := uint16(code)
			statusCode = &c
		}
		extractedMsg = strings.TrimSpace(m[2])
		if len(m) > 3 {
			extractedStatus = strings.TrimSpace(m[3])
		}
	} else if m := reStatusCode.FindStringSubmatch(text); m != nil {
		if code, err := strconv.ParseUint(m[1], 10, 16); err == nil {
			c := uint16(code)
			statusCode = &c
		}
		extractedMsg = strings.TrimSpace(m[2])
	}

	quotaExhausted := strings.Contains(text, "QUOTA_EXHAUSTED") || strings.Contains(text, "reason:QUOTA_EXHAUSTED")
	invalidThinkingSig := strings.Contains(text, "INVALID_THINKING_SIGNATURE") || strings.Contains(strings.ToLower(text), "invalid thinking signature")

	var retryHint *string
	if m := reRetryHint.FindStringSubmatch(text); m != nil {
		if h := strings.TrimSpace(m[1]); h != "" {
			retryHint = &h
		}
	}

	message := extractedMsg
	if message == "" {
		switch {
		case invalidThinkingSig:
			message = "INVALID_THINKING_SIGNATURE: upstream rejected thinking signature"
		case quotaExhausted:
			message = "QUOTA_EXHAUSTED: model quota exhausted"
		case preferred != "":
			message = truncateErrorMessage(preferred)
		default:
			fallbackText := strings.Join(fallbackParts, "\n")
			for line := range strings.SplitSeq(fallbackText, "\n") {
				trimmed := strings.TrimSpace(line)
				if len(trimmed) >= 8 && !isErrorIdentifierNoiseLine(trimmed) {
					message = truncateErrorMessage(trimmed)
					break
				}
			}
			if message == "" {
				message = "Antigravity reported an upstream error"
			}
		}
	}

	if statusCode != nil {
		codeStr := strconv.FormatUint(uint64(*statusCode), 10)
		if !strings.Contains(message, codeStr) {
			message = fmt.Sprintf("HTTP %d: %s", *statusCode, message)
		}
	}
	if extractedStatus != "" && !strings.Contains(message, extractedStatus) {
		message += fmt.Sprintf(" (%s)", extractedStatus)
	}
	if quotaExhausted && !strings.Contains(message, "QUOTA_EXHAUSTED") {
		message += " [QUOTA_EXHAUSTED]"
	}
	if invalidThinkingSig && !strings.Contains(message, "INVALID_THINKING_SIGNATURE") {
		message += " [INVALID_THINKING_SIGNATURE]"
	}
	if retryHint != nil && !strings.Contains(message, *retryHint) {
		message += fmt.Sprintf(" (retry: %s)", *retryHint)
	}

	return SilentError{
		Message:                  message,
		StatusCode:               statusCode,
		QuotaExhausted:           quotaExhausted,
		RetryHint:                retryHint,
		InvalidThinkingSignature: invalidThinkingSig,
	}
}

func truncateErrorMessage(s string) string {
	trimmed := strings.TrimSpace(s)
	runes := []rune(trimmed)
	if len(runes) > 240 {
		runes = runes[:240]
	}
	return string(runes)
}

// extractProtoError decodes protobuf `step_type = 17` (`CortexStep`) or standalone error
// messages without leaking StepMetadata UUIDs or raw protobuf length/tag bytes.
func extractProtoError(blob []byte) (preferred string, allStrings []string, ok bool) {
	if _, printable := isPrintableUTF8(blob); printable {
		return "", nil, false
	}
	fields, valid := parseWireFields(blob)
	if !valid || len(fields) == 0 {
		return "", nil, false
	}

	hasErrorStepField := false
	for _, f := range fields {
		if f.fieldNumber == 24 {
			hasErrorStepField = true
			break
		}
	}

	if hasErrorStepField {
		for _, f := range fields {
			if f.fieldNumber != 24 {
				continue
			}
			if pref := extractErrorStepMessage(f.slice); preferred == "" && pref != "" {
				preferred = pref
			}
			var collected []protoStringField
			nodes := 0
			if collectProtoStrings(f.slice, 0, &collected, &nodes) {
				for _, sf := range collected {
					allStrings = append(allStrings, sf.text)
					if preferred == "" {
						if line := firstMeaningfulErrorLine(sf.text); line != "" {
							preferred = line
						}
					}
				}
			}
		}
		return preferred, allStrings, true
	}

	if pref := extractUserErrorMessage(fields); pref != "" {
		preferred = pref
	}
	var collected []protoStringField
	nodes := 0
	if !collectProtoStrings(blob, 0, &collected, &nodes) {
		return preferred, nil, preferred != ""
	}
	for _, sf := range collected {
		allStrings = append(allStrings, sf.text)
		if preferred == "" {
			if line := firstMeaningfulErrorLine(sf.text); line != "" {
				preferred = line
			}
		}
	}
	return preferred, allStrings, len(allStrings) > 0
}

// extractErrorStepMessage parses `CortexStep.error_message` (field 24) -> `error` (field 3).
func extractErrorStepMessage(stepErr []byte) string {
	subFields, ok := parseWireFields(stepErr)
	if !ok {
		return ""
	}
	for _, sub := range subFields {
		if sub.fieldNumber != 3 {
			continue
		}
		errFields, ok := parseWireFields(sub.slice)
		if !ok {
			continue
		}
		if msg := extractUserErrorMessage(errFields); msg != "" {
			return msg
		}
	}
	return extractUserErrorMessage(subFields)
}

// extractUserErrorMessage prioritizes user-facing message (field 1), short technical
// error (field 2), raw model error (field 9), and detailed error first line (field 3).
func extractUserErrorMessage(fields []wireField) string {
	var f1, f2, f3, f9 string
	for _, f := range fields {
		text, ok := isPrintableUTF8(f.slice)
		if !ok {
			continue
		}
		trimmed := strings.TrimSpace(text)
		if trimmed == "" || isErrorIdentifierNoise(trimmed) {
			continue
		}
		switch f.fieldNumber {
		case 1:
			if f1 == "" {
				f1 = firstMeaningfulErrorLine(trimmed)
			}
		case 2:
			if f2 == "" {
				f2 = firstMeaningfulErrorLine(trimmed)
			}
		case 3:
			if f3 == "" {
				f3 = firstMeaningfulErrorLine(trimmed)
			}
		case 9:
			if f9 == "" {
				f9 = firstMeaningfulErrorLine(trimmed)
			}
		}
	}
	for _, candidate := range []string{f1, f2, f9, f3} {
		if candidate != "" {
			return candidate
		}
	}
	return ""
}

func firstMeaningfulErrorLine(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !isErrorIdentifierNoiseLine(trimmed) {
			return trimmed
		}
	}
	return ""
}

func looksLikeUUIDWithSuffix(s string) bool {
	if len(s) <= 37 || s[36] != '-' || !looksLikeUUID(s[:36]) {
		return false
	}
	for i := 37; i < len(s); i++ {
		b := s[i]
		if !((b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F') || b == '-') {
			return false
		}
	}
	return true
}

func looksLikeHexID(s string) bool {
	if len(s) < 16 || len(s) > 64 {
		return false
	}
	for i := range len(s) {
		b := s[i]
		if !((b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')) {
			return false
		}
	}
	return true
}

func isErrorIdentifierNoise(s string) bool {
	trimmed := strings.TrimSpace(s)
	return trimmed == "" || looksLikeUUID(trimmed) || looksLikeUUIDWithSuffix(trimmed) || looksLikeHexID(trimmed)
}

func isErrorIdentifierNoiseLine(line string) bool {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return true
	}
	for _, tok := range fields {
		cleaned := strings.Trim(tok, "$'\",:;()[]{}*#@!?.+-_/")
		if cleaned == "" {
			continue
		}
		allDigits := true
		for i := range len(cleaned) {
			if cleaned[i] < '0' || cleaned[i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits || isErrorIdentifierNoise(cleaned) {
			continue
		}
		return false
	}
	return true
}

const usageTimeout = 20 * time.Second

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
